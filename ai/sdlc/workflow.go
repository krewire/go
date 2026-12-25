package sdlc

import (
	"context"
	"errors"
	"sync"
	"time"

	"pkg.krewire.com/go/ai/core"
	"pkg.krewire.com/go/core/model"
)

// WorkflowOptions configures an SDLC workflow execution.
type WorkflowOptions struct {
	Workspace      string
	Brief          TaskBrief
	Provider       ai.Provider
	Model          string
	HumanApprover  Approver
	PlanApprover   func(ctx context.Context, plan *Plan) (bool, string, error)
	ReviewApprover func(ctx context.Context, review *ReviewSummary) (bool, string, error)
	OnEvent        func(event WorkflowEvent)
	Executor       CommandExecutor

	// Pluggable stage handlers (optional overrides for testing, subagent delegation, or specialized personas)
	UnderstandFn func(ctx context.Context, brief TaskBrief) error
	PlanFn       func(ctx context.Context, brief TaskBrief) (*Plan, error)
	ImplementFn  func(ctx context.Context, brief TaskBrief, plan *Plan, approver Approver) error
	ReviewFn     func(ctx context.Context, brief TaskBrief, diffs []FileDiff, evidence []VerificationResult) (*ReviewSummary, error)
}

// Workflow coordinates the end-to-end SDLC lifecycle with explicit stages and verification.
type Workflow struct {
	opts   WorkflowOptions
	mu     sync.Mutex
	status Status
	stage  Stage
	state  WorkflowResult

	snapshot *WorkspaceSnapshot
	cancelFn context.CancelFunc
	paused   bool
}

// NewWorkflow initializes a new governed SDLC workflow.
func NewWorkflow(opts WorkflowOptions) (*Workflow, error) {
	if err := opts.Brief.Validate(); err != nil {
		return nil, err
	}
	if opts.Workspace == "" {
		opts.Workspace = "."
	}
	if opts.Brief.MaxRetries <= 0 {
		opts.Brief.MaxRetries = 2
	}

	w := &Workflow{
		opts:   opts,
		status: StatusPending,
		stage:  StageUnderstand,
		state: WorkflowResult{
			TaskID:    opts.Brief.ID,
			Status:    StatusPending,
			Stage:     StageUnderstand,
			StartTime: time.Now(),
			Provenance: Provenance{
				TaskID:    opts.Brief.ID,
				AgentID:   "krew-sdlc-agent",
				Model:     opts.Model,
				Timestamp: time.Now(),
			},
			Ledger: model.NewVerificationLedger(opts.Brief.ID),
		},
	}

	if opts.Provider != nil {
		w.state.Provenance.Provider = opts.Provider.Name()
	}

	return w, nil
}

// emit sends a structured event to the registered event listener.
func (w *Workflow) emit(stage Stage, status Status, msg string, payload any) {
	w.mu.Lock()
	w.stage = stage
	w.status = status
	w.state.Stage = stage
	w.state.Status = status
	onEvent := w.opts.OnEvent
	w.mu.Unlock()

	if onEvent != nil {
		onEvent(WorkflowEvent{
			Stage:     stage,
			Status:    status,
			Message:   msg,
			Timestamp: time.Now(),
			Payload:   payload,
		})
	}
}

// Pause pauses the workflow execution safely between stages.
func (w *Workflow) Pause() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.paused = true
	w.status = StatusPaused
	w.state.Status = StatusPaused
	if w.cancelFn != nil {
		w.cancelFn()
	}
}

// Cancel safely terminates active workflow execution.
func (w *Workflow) Cancel() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.status = StatusCancelled
	w.state.Status = StatusCancelled
	w.state.Error = ErrWorkflowCancelled.Error()
	if w.cancelFn != nil {
		w.cancelFn()
	}
}

// Status returns current workflow status and stage.
func (w *Workflow) Status() (Status, Stage) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status, w.stage
}

// Result returns the current workflow state snapshot.
func (w *Workflow) Result() WorkflowResult {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state
}

// Run executes the complete governed SDLC workflow pipeline.
func (w *Workflow) Run(parentCtx context.Context) (*WorkflowResult, error) {
	timeout := w.opts.Brief.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Minute
	}

	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	w.mu.Lock()
	w.cancelFn = cancel
	w.paused = false
	w.mu.Unlock()
	defer cancel()

	// --- 1. Stage: Understand ---
	if err := w.runStageUnderstand(ctx); err != nil {
		if w.checkHalted() {
			return &w.state, w.haltError()
		}
		return w.fail(err)
	}
	if w.checkHalted() {
		return &w.state, w.haltError()
	}

	// --- 2. Stage: Plan ---
	if err := w.runStagePlan(ctx); err != nil {
		if w.checkHalted() {
			return &w.state, w.haltError()
		}
		return w.fail(err)
	}
	if w.checkHalted() {
		return &w.state, w.haltError()
	}

	// --- 3. Stage: Implement & 4. Stage: Verify (bounded retry loop) ---
	if err := w.runImplementAndVerify(ctx); err != nil {
		if w.checkHalted() {
			return &w.state, w.haltError()
		}
		return w.fail(err)
	}
	if w.checkHalted() {
		return &w.state, w.haltError()
	}

	// --- 5. Stage: Review ---
	if err := w.runStageReview(ctx); err != nil {
		if w.checkHalted() {
			return &w.state, w.haltError()
		}
		return w.fail(err)
	}
	if w.checkHalted() {
		return &w.state, w.haltError()
	}

	// --- 6. Stage: Report ---
	return w.runStageReport(ctx)
}

func (w *Workflow) checkHalted() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.paused || w.status == StatusCancelled
}

func (w *Workflow) haltError() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.paused {
		return ErrWorkflowPaused
	}
	return ErrWorkflowCancelled
}

func (w *Workflow) fail(err error) (*WorkflowResult, error) {
	w.mu.Lock()
	if errors.Is(err, ErrVerificationFailed) {
		w.status = StatusVerificationFailed
		w.state.Status = StatusVerificationFailed
	} else if w.paused {
		w.status = StatusPaused
		w.state.Status = StatusPaused
		err = ErrWorkflowPaused
	} else if errors.Is(err, context.Canceled) && w.status == StatusCancelled {
		err = ErrWorkflowCancelled
	} else {
		w.status = StatusFailed
		w.state.Status = StatusFailed
	}
	w.state.Error = err.Error()
	w.state.EndTime = time.Now()
	res := w.state
	st := w.status
	w.mu.Unlock()
	w.emit(w.stage, st, err.Error(), nil)
	return &res, err
}

// 1. Understand
