package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"pkg.krewire.com/go/data/storage"
)

// claim acquires a distributed lease on a task in KV storage.
func (q *KVQueue) claim(ctx context.Context, taskID JobID) bool {
	leaseKey := "worker/leases/" + string(taskID)
	now := q.now()

	claimToken := fmt.Sprintf("%s-%d", q.workerID, q.seq.Add(1))
	lease := taskLease{
		Owner:     claimToken,
		ExpiresAt: now.Add(q.leaseDuration),
	}
	b, err := json.Marshal(lease)
	if err != nil {
		return false
	}

	if akv, ok := q.kv.(storage.AtomicKV); ok {
		stored, err := akv.PutIfAbsent(ctx, leaseKey, b)
		if err != nil {
			return false
		}
		if !stored {
			val, ok, err := q.kv.Get(ctx, leaseKey)
			if err != nil || !ok {
				return false
			}
			var existing taskLease
			if err := json.Unmarshal(val, &existing); err != nil || existing.ExpiresAt.After(now) {
				return false
			}
			// Lease expired, delete and retry PutIfAbsent
			_ = q.kv.Delete(ctx, leaseKey)
			stored, err = akv.PutIfAbsent(ctx, leaseKey, b)
			if err != nil || !stored {
				return false
			}
		}
	} else {
		// Fallback for non-atomic stores
		val, ok, err := q.kv.Get(ctx, leaseKey)
		if err == nil && ok {
			var existing taskLease
			if err := json.Unmarshal(val, &existing); err == nil && existing.ExpiresAt.After(now) {
				return false
			}
		}
		if err := q.kv.Put(ctx, leaseKey, b); err != nil {
			return false
		}
		val, ok, err = q.kv.Get(ctx, leaseKey)
		if err != nil || !ok {
			return false
		}
		var confirmed taskLease
		if err := json.Unmarshal(val, &confirmed); err != nil || confirmed.Owner != claimToken {
			return false
		}
	}

	// Ensure the task still exists in KV
	_, taskOk, err := q.kv.Get(ctx, "worker/tasks/"+string(taskID))
	if err != nil || !taskOk {
		_ = q.kv.Delete(ctx, leaseKey)
		return false
	}

	return true
}

func (q *KVQueue) isActivelyLeased(ctx context.Context, id JobID, now time.Time) bool {
	leaseKey := "worker/leases/" + string(id)
	lval, lok, _ := q.kv.Get(ctx, leaseKey)
	if !lok {
		return false
	}
	var lease taskLease
	return json.Unmarshal(lval, &lease) == nil && lease.ExpiresAt.After(now)
}

func (q *KVQueue) findCandidates(ctx context.Context, now time.Time) ([]taskRecord, time.Duration, error) {
	keys, err := q.kv.List(ctx, "worker/tasks/")
	if err != nil {
		return nil, 0, err
	}

	var candidates []taskRecord
	var minFutureDelay time.Duration

	for _, k := range keys {
		val, ok, err := q.kv.Get(ctx, k)
		if err != nil || !ok {
			continue
		}
		var rec taskRecord
		if err := json.Unmarshal(val, &rec); err != nil {
			continue
		}

		if rec.RunAt.After(now) {
			diff := rec.RunAt.Sub(now)
			if minFutureDelay == 0 || diff < minFutureDelay {
				minFutureDelay = diff
			}
			continue
		}

		if q.isActivelyLeased(ctx, rec.ID, now) {
			continue
		}

		candidates = append(candidates, rec)
	}

	return candidates, minFutureDelay, nil
}

func (q *KVQueue) activateTask(rec taskRecord) *Task {
	var job Job
	if lj, ok := q.localJobs[rec.ID]; ok {
		job = lj
	} else {
		var err error
		job, err = q.registry.Resolve(rec.Type, rec.Payload)
		if err != nil {
			job = &PayloadJob{Type: rec.Type, Data: rec.Payload}
		}
	}

	task := &Task{
		ID:       rec.ID,
		Job:      job,
		Attempts: rec.Attempts,
		Options: Options{
			Priority: rec.Priority,
			Delay:    rec.Delay,
			Cron:     rec.Cron,
			Retry:    rec.Retry,
		},
		runAt: rec.RunAt,
		seq:   rec.Seq,
	}
	if rec.Cron != "" {
		if sched, err := ParseCron(rec.Cron); err == nil {
			task.cron = sched
		}
	}
	return task
}

func (q *KVQueue) claimReadyTask(ctx context.Context) (*Task, time.Duration, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	now := q.now()
	candidates, minFutureDelay, err := q.findCandidates(ctx, now)
	if err != nil || len(candidates) == 0 {
		return nil, minFutureDelay, err
	}

	// Highest priority first, then oldest seq (FIFO)
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority > candidates[j].Priority
		}
		return candidates[i].Seq < candidates[j].Seq
	})

	for _, cand := range candidates {
		if !q.claim(ctx, cand.ID) {
			continue
		}

		taskKey := "worker/tasks/" + string(cand.ID)
		tval, tok, err := q.kv.Get(ctx, taskKey)
		if err != nil || !tok {
			_ = q.kv.Delete(ctx, "worker/leases/"+string(cand.ID))
			continue
		}
		var rec taskRecord
		if err := json.Unmarshal(tval, &rec); err != nil {
			_ = q.kv.Delete(ctx, "worker/leases/"+string(cand.ID))
			continue
		}

		rec.Attempts++
		if b, err := json.Marshal(rec); err == nil {
			_ = q.kv.Put(ctx, taskKey, b)
		}

		task := q.activateTask(rec)
		q.inflight[task.ID] = task
		q.wake()
		return task, 0, nil
	}

	return nil, minFutureDelay, nil
}

// Dequeue delivers the highest priority ready task from persistent queue across distributed workers.
func (q *KVQueue) Dequeue(ctx context.Context) (*Task, error) {
	for {
		task, minWait, err := q.claimReadyTask(ctx)
		if err != nil {
			return nil, err
		}
		if task != nil {
			return task, nil
		}

		pollWait := q.pollInterval
		if minWait > 0 && minWait < pollWait {
			pollWait = minWait
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pollWait):
		case <-q.notify:
		}
	}
}
