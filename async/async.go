// Package async provides a unified entry point for Krewire async primitives:
// resilience (circuit breaker & retry), queues (memory/DLQ), and cron/interval
// scheduling. Subpackages remain available for backward compatibility.
package async

import (
	"pkg.krewire.com/go/async/queue"
	"pkg.krewire.com/go/async/resilience"
	"pkg.krewire.com/go/async/schedule"
)

// Resilience.
type (
	BreakerState   = resilience.BreakerState
	CircuitBreaker = resilience.CircuitBreaker
	RetryOptions   = resilience.RetryOptions
)

var NewCircuitBreaker = resilience.NewCircuitBreaker

// Queue & DLQ.
type (
	Job          = queue.Job
	QueueDriver  = queue.Driver
	MemoryDriver = queue.MemoryDriver
	DLQDriver    = queue.DLQDriver
)

var (
	NewMemoryQueue = queue.NewMemoryDriver
	NewDLQDriver   = queue.NewDLQDriver
	BackoffDelay   = queue.BackoffDelay
)

// Scheduling.
type (
	CronExpr   = schedule.CronExpr
	TaskFunc   = schedule.TaskFunc
	TaskHandle = schedule.TaskHandle
	Scheduler  = schedule.Scheduler
)

var (
	ParseCron    = schedule.ParseCron
	NewScheduler = schedule.New
)
