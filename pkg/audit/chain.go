package audit

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Outcome values for Event.Status.
const (
	OutcomeSuccess = "success"
	OutcomeFailure = "failure"
	OutcomeDenied  = "denied"
)

// Provenance records who an action was performed for and through whom, for
// operations initiated by the unified developer toolchain: the human who
// asked, the toolchain service identity that relayed the request, the agent
// that executed it, and the actor who approved it. Fields that do not apply
// are left empty.
type Provenance struct {
	// HumanID is the user who initiated the task.
	HumanID string `json:"human_id,omitempty"`
	// ServiceID is the toolchain service principal acting for the human.
	ServiceID string `json:"service_id,omitempty"`
	// AgentID is the agent principal that executed the action.
	AgentID string `json:"agent_id,omitempty"`
	// ApproverID is the actor who approved the delegation or action.
	ApproverID string `json:"approver_id,omitempty"`
	// DelegationID is the delegation grant the action was executed under.
	DelegationID string `json:"delegation_id,omitempty"`
	// TaskID and RunID link the action to the toolchain task contract.
	TaskID string `json:"task_id,omitempty"`
	RunID  string `json:"run_id,omitempty"`
}

// Checkpoint is a chain position recorded outside the ledger (a log
// pipeline, a ticket, object storage with retention). Verifying against a
// checkpoint detects truncation of the chain tail, which the chain alone
// cannot.
type Checkpoint struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// VerifyReport summarises a successful chain verification.
type VerifyReport struct {
	// Checked is the number of chained events verified.
	Checked int64 `json:"checked"`
	// Legacy counts events written before chaining was enabled; they carry
	// no integrity metadata and are not covered by the chain.
	Legacy int64 `json:"legacy"`
	// Unkeyed counts chained events hashed without an HMAC key.
	Unkeyed int64 `json:"unkeyed"`
	// Head is the last chained event; record it as a Checkpoint.
	Head Checkpoint `json:"head"`
}

// ErrIntegrity is wrapped by every chain verification failure.
var ErrIntegrity = errors.New("audit: integrity check failed")

// IntegrityError locates a chain verification failure.
type IntegrityError struct {
	Seq    int64
	Reason string
}

func (e *IntegrityError) Error() string {
	return fmt.Sprintf("audit: integrity check failed at seq %d: %s", e.Seq, e.Reason)
}

// Unwrap lets errors.Is match ErrIntegrity.
func (e *IntegrityError) Unwrap() error { return ErrIntegrity }

const (
	hashVersion = "v1"
	algSHA256   = "sha256"
	algHMAC     = "hmac-sha256"
)

// chainer computes and checks event hashes. With a key the hash is an
// HMAC-SHA256, so rewriting history needs the key as well as write access
// to the store.
type chainer struct {
	key []byte
}

func (c chainer) alg() string {
	if len(c.key) > 0 {
		return algHMAC
	}
	return algSHA256
}

// canonical is the exact byte string an event's hash covers. Metadata and
// provenance are covered in their stored JSON encoding.
func canonical(alg string, e *Event, metaJSON, provJSON string) []byte {
	b, _ := json.Marshal([]any{
		hashVersion, alg, e.Seq, e.PrevHash, e.ID, e.Timestamp.UnixNano(),
		e.ActorID, e.TenantID, e.Action, e.Resource, e.TargetID, e.Status,
		e.IPAddress, e.UserAgent, e.Source, metaJSON, provJSON,
	})
	return b
}

func (c chainer) sum(alg string, e *Event, metaJSON, provJSON string) (string, error) {
	msg := canonical(alg, e, metaJSON, provJSON)
	switch alg {
	case algHMAC:
		if len(c.key) == 0 {
			return "", fmt.Errorf("event is HMAC-chained but no audit HMAC key is configured")
		}
		m := hmac.New(sha256.New, c.key)
		m.Write(msg)
		return hashVersion + ":" + algHMAC + ":" + hex.EncodeToString(m.Sum(nil)), nil
	case algSHA256:
		s := sha256.Sum256(msg)
		return hashVersion + ":" + algSHA256 + ":" + hex.EncodeToString(s[:]), nil
	default:
		return "", fmt.Errorf("unknown hash algorithm %q", alg)
	}
}

// seal fills e.Hash for an event whose Seq and PrevHash are set.
func (c chainer) seal(e *Event, metaJSON, provJSON string) error {
	h, err := c.sum(c.alg(), e, metaJSON, provJSON)
	if err != nil {
		return err
	}
	e.Hash = h
	return nil
}

// verifier walks chained events in ascending Seq order.
type verifier struct {
	c        chainer
	report   VerifyReport
	keyed    bool
	anchors  map[int64]string
	lastSeq  int64
	lastHash string
}

func newVerifier(key []byte, anchors []Checkpoint) *verifier {
	v := &verifier{c: chainer{key: key}, anchors: map[int64]string{}}
	for _, a := range anchors {
		v.anchors[a.Seq] = a.Hash
	}
	return v
}

func (v *verifier) next(e *Event, metaJSON, provJSON string) error {
	fail := func(reason string) error { return &IntegrityError{Seq: e.Seq, Reason: reason} }
	if e.Seq != v.lastSeq+1 {
		return fail(fmt.Sprintf("expected seq %d: events are missing or reordered", v.lastSeq+1))
	}
	if e.PrevHash != v.lastHash {
		return fail("prev_hash does not match the preceding event")
	}
	parts := strings.SplitN(e.Hash, ":", 3)
	if len(parts) != 3 || parts[0] != hashVersion {
		return fail("malformed hash")
	}
	alg := parts[1]
	switch {
	case alg == algHMAC:
		v.keyed = true
	case alg == algSHA256 && v.keyed:
		return fail("unkeyed event after keyed events (downgrade)")
	case alg == algSHA256:
		v.report.Unkeyed++
	}
	want, err := v.c.sum(alg, e, metaJSON, provJSON)
	if err != nil {
		return fail(err.Error())
	}
	if !hmac.Equal([]byte(want), []byte(e.Hash)) {
		return fail("hash mismatch: the event was modified")
	}
	if a, ok := v.anchors[e.Seq]; ok && a != e.Hash {
		return fail("does not match the external checkpoint")
	}
	v.lastSeq, v.lastHash = e.Seq, e.Hash
	v.report.Checked++
	return nil
}

func (v *verifier) finish() (VerifyReport, error) {
	for seq := range v.anchors {
		if seq > v.lastSeq {
			return v.report, &IntegrityError{Seq: seq, Reason: fmt.Sprintf("checkpoint beyond chain head %d: events were truncated", v.lastSeq)}
		}
	}
	v.report.Head = Checkpoint{Seq: v.lastSeq, Hash: v.lastHash}
	return v.report, nil
}

// encodeMeta returns the stored JSON form of metadata ("{}" when empty).
func encodeMeta(m map[string]interface{}) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// encodeProvenance returns the stored JSON form of provenance ("" when
// empty).
func encodeProvenance(p *Provenance) string {
	if p == nil || *p == (Provenance{}) {
		return ""
	}
	b, _ := json.Marshal(p)
	return string(b)
}
