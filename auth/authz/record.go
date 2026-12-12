package authz

import "github.com/krewire/krewire/model"

// Record returns d without its rule trace: the compact form to attach to
// audit events. Like Decision it holds identifiers only.
func (d Decision) Record() Decision {
	d.Trace = nil
	return d
}

// Evidence projects d onto the shared verification evidence type so
// authorization outcomes can be chained into model.VerificationLedger
// alongside other security gates. Allowed decisions pass; denials block.
func (d Decision) Evidence() model.VerificationEvidence {
	ev := model.VerificationEvidence{
		GateID:      "authz:" + d.ResourceType + ":" + d.Action,
		Type:        model.GateTypeSecurity,
		Description: "resource authorization " + d.Policy,
		Command:     "authorize " + d.Subject + " " + d.Action + " " + d.ResourceType + "/" + d.ResourceID + "@" + d.ResourceTenant,
		Required:    true,
		Status:      model.GatePassed,
		Output:      string(d.Effect) + ": " + string(d.Reason),
	}
	if d.Rule != "" {
		ev.Output += " (rule " + d.Rule + ")"
	}
	if !d.Allowed() {
		ev.Status, ev.ExitCode = model.GateBlocked, 1
	}
	ev.EvidenceHash = ev.ComputeHash(d.Contract)
	return ev
}
