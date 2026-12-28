package sdlc

import (
	"context"
	"fmt"
	"time"

	"pkg.krewire.com/go/core/model"
)

func (w *Workflow) runStageUnderstand(ctx context.Context) error {
	if w.checkHalted() {
		return w.haltError()
	}
	select {
	case <-ctx.Done():
		if w.checkHalted() {
			return w.haltError()
		}
		return ctx.Err()
	default:
	}
	w.emit(StageUnderstand, StatusInProgress, "Analyzing repository context and scope", nil)

	snap, err := TakeSnapshot(w.opts.Workspace, w.opts.Brief.Scope)
	if err != nil {
		return fmt.Errorf("failed taking workspace snapshot: %w", err)
	}
	w.mu.Lock()
	w.snapshot = snap
	w.mu.Unlock()

	if w.opts.UnderstandFn != nil {
		return w.opts.UnderstandFn(ctx, w.opts.Brief)
	}
	return nil
}

// 2. Plan
func (w *Workflow) runStagePlan(ctx context.Context) error {
	if w.checkHalted() {
		return w.haltError()
	}
	select {
	case <-ctx.Done():
		if w.checkHalted() {
			return w.haltError()
		}
		return ctx.Err()
	default:
	}
	w.emit(StagePlan, StatusInProgress, "Generating execution plan", nil)

	var plan *Plan
	var err error

	if w.opts.PlanFn != nil {
		plan, err = w.opts.PlanFn(ctx, w.opts.Brief)
	} else {
		// Default plan generation
		plan = &Plan{
			Summary: fmt.Sprintf("Implementation plan for: %s", w.opts.Brief.Title),
			Steps: []PlanStep{
				{
					ID:          "step-1",
					Description: w.opts.Brief.Objective,
					TargetFiles: w.opts.Brief.Scope,
					RiskLevel:   "medium",
				},
			},
		}
	}

	if err != nil {
		return fmt.Errorf("planning stage failed: %w", err)
	}

	w.mu.Lock()
	w.state.Plan = plan
	w.mu.Unlock()

	w.emit(StagePlan, StatusInProgress, "Plan generated", plan)

	// Approval gate for plan
	if w.opts.Brief.RequirePlan {
		w.emit(StagePlan, StatusAwaitingPlanApproval, "Waiting for human plan approval", plan)
		if w.opts.PlanApprover != nil {
			approved, reviewer, appErr := w.opts.PlanApprover(ctx, plan)
			if appErr != nil {
				return appErr
			}
			if !approved {
				return fmt.Errorf("%w: plan was rejected by %s", ErrApprovalDenied, reviewer)
			}
			w.mu.Lock()
			plan.Approved = true
			plan.ApprovedBy = reviewer
			plan.ApprovedAt = time.Now()
			w.mu.Unlock()
		} else {
			// Auto-approve if no interactive approver hook is supplied
			w.mu.Lock()
			plan.Approved = true
			plan.ApprovedBy = "system"
			plan.ApprovedAt = time.Now()
			w.mu.Unlock()
		}
	} else {
		w.mu.Lock()
		plan.Approved = true
		w.mu.Unlock()
	}

	return nil
}

// 3. Implement & 4. Verify loop
func (w *Workflow) runImplementAndVerify(ctx context.Context) error {
	maxRetries := w.opts.Brief.MaxRetries
	verifier := NewVerifier(w.opts.Workspace, w.opts.Executor)

	for attempt := 0; attempt <= maxRetries; attempt++ {
		select {
		case <-ctx.Done():
			if w.checkHalted() {
				return w.haltError()
			}
			return ctx.Err()
		default:
		}

		if w.checkHalted() {
			return w.haltError()
		}

		// Stage: Implement
		w.emit(StageImplement, StatusInProgress, fmt.Sprintf("Implementing changes (attempt %d/%d)", attempt+1, maxRetries+1), nil)

		approver := NewScopedApprover(w.opts.Brief, func() Stage { return StageImplement }, w.opts.HumanApprover)

		if w.opts.ImplementFn != nil {
			if err := w.opts.ImplementFn(ctx, w.opts.Brief, w.state.Plan, approver); err != nil {
				return fmt.Errorf("implementation error: %w", err)
			}
		}

		// Stage: Verify
		w.emit(StageVerify, StatusInProgress, "Running deterministic verification commands", nil)

		evidence, passed := verifier.Run(ctx, w.opts.Brief.VerificationCommands)
		w.mu.Lock()
		w.state.Evidence = evidence
		w.state.Provenance.VerificationEvidence = evidence

		if w.state.Ledger != nil {
			var modelGates []model.VerificationEvidence
			for _, res := range evidence {
				status := model.GatePassed
				if !res.Passed {
					status = model.GateFailed
				}
				ev := model.VerificationEvidence{
					GateID:     res.Command,
					Type:       model.GateTypeTest,
					Command:    res.Command,
					Required:   true,
					Status:     status,
					ExitCode:   res.ExitCode,
					Output:     res.Output,
					DurationMs: res.Duration.Milliseconds(),
				}
				ev.EvidenceHash = ev.ComputeHash(w.opts.Brief.ID)
				modelGates = append(modelGates, ev)
			}
			_, _ = w.state.Ledger.AppendBlock(w.opts.Brief.ID, modelGates)
		}
		w.mu.Unlock()

		if passed {
			w.emit(StageVerify, StatusInProgress, "All verification checks passed", evidence)
			return nil
		}

		// Verification failed
		w.emit(StageVerify, StatusVerificationFailed, fmt.Sprintf("Verification failed on attempt %d", attempt+1), evidence)

		if attempt >= maxRetries {
			w.mu.Lock()
			w.status = StatusVerificationFailed
			w.state.Status = StatusVerificationFailed
			w.state.Error = "verification checks failed: maximum retries reached"
			w.mu.Unlock()
			return fmt.Errorf("%w: checks failed after %d retries", ErrVerificationFailed, maxRetries)
		}
	}

	return ErrVerificationFailed
}

// 5. Review
func (w *Workflow) runStageReview(ctx context.Context) error {
	if w.checkHalted() {
		return w.haltError()
	}
	select {
	case <-ctx.Done():
		if w.checkHalted() {
			return w.haltError()
		}
		return ctx.Err()
	default:
	}
	w.emit(StageReview, StatusInProgress, "Preparing change review and diff summary", nil)

	// Compute workspace diffs
	var diffs []FileDiff
	if w.snapshot != nil {
		var err error
		diffs, err = w.snapshot.ComputeDiff()
		if err != nil {
			return fmt.Errorf("failed computing workspace diffs: %w", err)
		}
	}

	w.mu.Lock()
	w.state.Diffs = diffs
	w.mu.Unlock()

	var review *ReviewSummary
	if w.opts.ReviewFn != nil {
		var err error
		review, err = w.opts.ReviewFn(ctx, w.opts.Brief, diffs, w.state.Evidence)
		if err != nil {
			return fmt.Errorf("review generation failed: %w", err)
		}
	} else {
		review = &ReviewSummary{
			ChangeSummary:        fmt.Sprintf("%d file(s) modified across scope", len(diffs)),
			VerificationEvidence: w.state.Evidence,
			Risks:                []string{},
			UnresolvedQuestions:  []string{},
		}
	}

	w.mu.Lock()
	w.state.Review = review
	w.mu.Unlock()

	// Review Approval Gate
	if w.opts.Brief.RequireReview {
		w.emit(StageReview, StatusAwaitingReview, "Waiting for human change review", review)
		if w.opts.ReviewApprover != nil {
			approved, reviewer, err := w.opts.ReviewApprover(ctx, review)
			if err != nil {
				return err
			}
			if !approved {
				return fmt.Errorf("%w: changes rejected by %s", ErrApprovalDenied, reviewer)
			}
			w.mu.Lock()
			review.Approved = true
			review.ReviewedBy = reviewer
			review.ReviewedAt = time.Now()
			w.mu.Unlock()
		} else {
			w.mu.Lock()
			review.Approved = true
			review.ReviewedBy = "system"
			review.ReviewedAt = time.Now()
			w.mu.Unlock()
		}
	} else {
		w.mu.Lock()
		review.Approved = true
		w.mu.Unlock()
	}

	return nil
}

// 6. Report
func (w *Workflow) runStageReport(ctx context.Context) (*WorkflowResult, error) {
	if w.checkHalted() {
		return &w.state, w.haltError()
	}
	select {
	case <-ctx.Done():
		if w.checkHalted() {
			return &w.state, w.haltError()
		}
		return nil, ctx.Err()
	default:
	}
	w.mu.Lock()
	w.stage = StageReport
	w.status = StatusCompleted
	w.state.Stage = StageReport
	w.state.Status = StatusCompleted
	w.state.EndTime = time.Now()

	// Populate file provenance lists
	var created, modified []string
	for _, d := range w.state.Diffs {
		if d.Action == "created" {
			created = append(created, d.Path)
		} else {
			modified = append(modified, d.Path)
		}
	}
	w.state.Provenance.CreatedFiles = created
	w.state.Provenance.ModifiedFiles = modified

	result := w.state
	w.mu.Unlock()

	w.emit(StageReport, StatusCompleted, "Workflow completed successfully", result)
	return &result, nil
}
