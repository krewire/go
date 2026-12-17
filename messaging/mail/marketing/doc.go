// Package marketing adds email-marketing primitives on top of mail:
// subscribers with double opt-in and a consent record, lists, signed
// one-click unsubscribe tokens with List-Unsubscribe headers, campaigns with
// an audience and a schedule, per-plan sending quotas reserved atomically
// through the Entitlements port, human approval of agent-drafted campaigns,
// and a worker-friendly outbox whose Dispatcher sends through any mail.Driver
// with throttling, retries, dead-lettering and bounce/complaint suppression.
//
// The package imports only the standard library and mail, so the mail module
// keeps its downward-only layering. Plans and entitlements live above it
// (commerce); they plug in by implementing Entitlements. The Dispatcher's
// batch job satisfies the cloud/worker Job interface structurally
// (Run(ctx) error), so it runs on a worker queue without importing it.
package marketing
