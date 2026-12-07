package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/supervisor"
)

// Errors of the launch admission path.
var (
	// ErrInvalidProvenance is returned for malformed launch provenance.
	ErrInvalidProvenance = errors.New("invalid launch provenance")
	// ErrAgentApprovalRequired is returned for agent launches without a
	// task, an agent run and an approved approval reference.
	ErrAgentApprovalRequired = errors.New("agent-initiated launches require task_id, agent_run_id, approval_id and approval_decision \"approved\"")
	// ErrLaunchAuditUnavailable is returned when the launch cannot be
	// recorded in the audit ledger; launches are never unaudited.
	ErrLaunchAuditUnavailable = errors.New("launch audit record could not be written")
)

// AuditActionWorkloadLaunch is the audit action of every workload launch
// decision: admitted deploys, policy rejections and restores.
const AuditActionWorkloadLaunch = "cloud.workload.launch"

// provenanceReq is the client-supplied part of launch provenance. Actor,
// session and isolation fields are set by the server and cannot be sent.
type provenanceReq struct {
	Origin           string            `json:"origin"`
	Client           string            `json:"client"`
	TaskID           string            `json:"task_id"`
	AgentID          string            `json:"agent_id"`
	AgentRunID       string            `json:"agent_run_id"`
	ApprovalID       string            `json:"approval_id"`
	ApprovalDecision string            `json:"approval_decision"`
	ApprovedBy       string            `json:"approved_by"`
	PolicyContext    map[string]string `json:"policy_context"`
}

const (
	maxProvenanceField   = 256
	maxPolicyContextKeys = 32
)

// buildProvenance validates client provenance and binds it to the
// authenticated session. A nil request means a plain API launch.
func buildProvenance(req *provenanceReq, sess *identity.Session) (*controlplane.LaunchProvenance, error) {
	if req == nil {
		req = &provenanceReq{}
	}
	p := &controlplane.LaunchProvenance{
		Origin:           strings.TrimSpace(req.Origin),
		Client:           strings.TrimSpace(req.Client),
		TaskID:           strings.TrimSpace(req.TaskID),
		AgentID:          strings.TrimSpace(req.AgentID),
		AgentRunID:       strings.TrimSpace(req.AgentRunID),
		ApprovalID:       strings.TrimSpace(req.ApprovalID),
		ApprovalDecision: strings.TrimSpace(req.ApprovalDecision),
		ApprovedBy:       strings.TrimSpace(req.ApprovedBy),
	}
	if p.Origin == "" {
		p.Origin = controlplane.OriginAPI
	}
	switch p.Origin {
	case controlplane.OriginAPI, controlplane.OriginConsole, controlplane.OriginToolchain, controlplane.OriginAgent:
	default:
		return nil, fmt.Errorf("%w: origin %q (want api, console, toolchain or agent)", ErrInvalidProvenance, p.Origin)
	}
	for _, f := range []string{p.Client, p.TaskID, p.AgentID, p.AgentRunID, p.ApprovalID, p.ApprovalDecision, p.ApprovedBy} {
		if len(f) > maxProvenanceField || strings.ContainsAny(f, "\x00\r\n") {
			return nil, fmt.Errorf("%w: field too long or contains control characters", ErrInvalidProvenance)
		}
	}
	if len(req.PolicyContext) > maxPolicyContextKeys {
		return nil, fmt.Errorf("%w: at most %d policy_context entries", ErrInvalidProvenance, maxPolicyContextKeys)
	}
	if len(req.PolicyContext) > 0 {
		p.PolicyContext = make(map[string]string, len(req.PolicyContext))
		for k, v := range req.PolicyContext {
			if k == "" || len(k) > maxProvenanceField || len(v) > maxProvenanceField {
				return nil, fmt.Errorf("%w: invalid policy_context entry", ErrInvalidProvenance)
			}
			p.PolicyContext[k] = v
		}
	}
	// Agent identifiers only make sense on agent launches: a run that
	// labels itself "toolchain" must not skip the approval requirement.
	if (p.AgentID != "" || p.AgentRunID != "") && p.Origin != controlplane.OriginAgent {
		return nil, fmt.Errorf("%w: agent_id/agent_run_id require origin \"agent\"", ErrInvalidProvenance)
	}
	if p.Origin == controlplane.OriginAgent &&
		(p.TaskID == "" || p.AgentRunID == "" || p.ApprovalID == "" || p.ApprovalDecision != "approved") {
		return nil, ErrAgentApprovalRequired
	}
	if sess != nil {
		p.ActorID, p.SessionID = sess.UserID, sess.ID
	}
	return p, nil
}

// provenanceLabels turns provenance into supervisor instance labels.
func provenanceLabels(p *controlplane.LaunchProvenance) map[string]string {
	if p == nil {
		return nil
	}
	labels := map[string]string{"origin": p.Origin}
	for k, v := range map[string]string{
		"actor_id": p.ActorID, "task_id": p.TaskID, "agent_id": p.AgentID,
		"agent_run_id": p.AgentRunID, "approval_id": p.ApprovalID,
	} {
		if v != "" {
			labels[k] = v
		}
	}
	return labels
}

// admitLaunch applies the single admission policy to a launch for proj and
// stamps the decision into prov. Every launch path calls it: API and
// toolchain deploys, agent deploys, Git webhooks and restores.
func (s *Server) admitLaunch(proj *controlplane.Project, prov *controlplane.LaunchProvenance) error {
	trusted, err := s.store.IsTenantTrusted(proj.TenantID)
	if err != nil {
		return err
	}
	profile, err := s.supervisor.Admit(trusted)
	prov.IsolationMode = string(s.supervisor.IsolationMode())
	prov.IsolationProfile = string(profile)
	return err
}

// auditLaunch records a launch decision. A launch whose audit record
// cannot be written does not proceed.
func (s *Server) auditLaunch(ctx context.Context, proj *controlplane.Project, depID string, prov *controlplane.LaunchProvenance, status string, cause error) error {
	if s.auditLedger == nil {
		return ErrLaunchAuditUnavailable
	}
	meta := map[string]interface{}{
		"project_id":        proj.ID,
		"origin":            prov.Origin,
		"isolation_mode":    prov.IsolationMode,
		"isolation_profile": prov.IsolationProfile,
	}
	for k, v := range map[string]string{
		"session_id": prov.SessionID, "client": prov.Client, "task_id": prov.TaskID,
		"agent_id": prov.AgentID, "agent_run_id": prov.AgentRunID, "approval_id": prov.ApprovalID,
		"approval_decision": prov.ApprovalDecision, "approved_by": prov.ApprovedBy,
	} {
		if v != "" {
			meta[k] = v
		}
	}
	if len(prov.PolicyContext) > 0 {
		meta["policy_context"] = prov.PolicyContext
	}
	if cause != nil {
		meta["reason"] = cause.Error()
	}
	actor := prov.ActorID
	if actor == "" {
		actor = prov.Origin
	}
	if err := s.auditLedger.Record(ctx, &audit.Event{
		ActorID:  actor,
		TenantID: proj.TenantID,
		Action:   AuditActionWorkloadLaunch,
		Resource: "apps",
		TargetID: depID,
		Status:   status,
		Metadata: meta,
	}); err != nil {
		return fmt.Errorf("%w: %v", ErrLaunchAuditUnavailable, err)
	}
	return nil
}

// launchErrorStatus maps launch admission errors to HTTP statuses.
func launchErrorStatus(err error) int {
	switch {
	case errors.Is(err, ErrInvalidProvenance):
		return http.StatusBadRequest
	case errors.Is(err, ErrAgentApprovalRequired), errors.Is(err, supervisor.ErrUntrustedTenantDeploymentRejected):
		return http.StatusForbidden
	case errors.Is(err, supervisor.ErrMissingIsolationPrerequisites), errors.Is(err, ErrLaunchAuditUnavailable):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// handleDeploymentUsage reports a running deployment's resource usage and
// the limits enforced on it.
func (s *Server) handleDeploymentUsage(w http.ResponseWriter, r *http.Request) {
	depID := r.PathValue("id")
	tenantID := r.URL.Query().Get("tenant_id")
	if sess := middleware.SessionFromContext(r.Context()); sess != nil {
		if tenantID == "" {
			tenantID = sess.TenantID
		} else if tenantID != sess.TenantID && !s.evaluator.HasPermission(sess.Roles, "*", "*") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: tenant mismatch"})
			return
		}
	}
	if _, err := s.store.GetDeployment(tenantID, depID); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	u, err := s.supervisor.Usage(depID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "deployment has no workload process"})
		return
	}
	writeJSON(w, http.StatusOK, u)
}
