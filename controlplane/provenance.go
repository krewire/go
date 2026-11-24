package controlplane

// Launch origins. Clients may claim api, console, toolchain or agent; the
// server sets git_webhook itself, and restore events reuse the original
// deployment's provenance.
const (
	OriginAPI        = "api"
	OriginConsole    = "console"
	OriginToolchain  = "toolchain"
	OriginAgent      = "agent"
	OriginGitWebhook = "git_webhook"
)

// LaunchProvenance records who and what initiated a workload launch. The
// actor and session come from the authenticated request, never from the
// client; the isolation fields record the policy the launch was admitted
// under. Human, toolchain and agent launches share one authorization,
// admission and audit path and differ only in this metadata.
type LaunchProvenance struct {
	Origin    string `json:"origin"`
	ActorID   string `json:"actor_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// Client identifies the calling tool, e.g. "krew/0.4.0".
	Client string `json:"client,omitempty"`
	// TaskID is the toolchain task contract the launch belongs to.
	TaskID string `json:"task_id,omitempty"`
	// AgentID and AgentRunID identify the AI agent and its run.
	AgentID    string `json:"agent_id,omitempty"`
	AgentRunID string `json:"agent_run_id,omitempty"`
	// ApprovalID, ApprovalDecision and ApprovedBy reference the approval
	// that authorised an agent launch.
	ApprovalID       string `json:"approval_id,omitempty"`
	ApprovalDecision string `json:"approval_decision,omitempty"`
	ApprovedBy       string `json:"approved_by,omitempty"`
	// PolicyContext carries opaque policy identifiers from the toolchain.
	PolicyContext map[string]string `json:"policy_context,omitempty"`

	IsolationMode    string `json:"isolation_mode,omitempty"`
	IsolationProfile string `json:"isolation_profile,omitempty"`
}

func (p *LaunchProvenance) clone() *LaunchProvenance {
	if p == nil {
		return nil
	}
	c := *p
	if p.PolicyContext != nil {
		c.PolicyContext = make(map[string]string, len(p.PolicyContext))
		for k, v := range p.PolicyContext {
			c.PolicyContext[k] = v
		}
	}
	return &c
}
