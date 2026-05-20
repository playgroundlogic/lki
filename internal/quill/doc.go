// Package quill implements the LKI audit log (quill) per Chapter 10 of the
// format specification.
//
// Every intent invocation produces exactly one quill (audit entry), regardless
// of outcome (Allow, Deny, Error). Quills are appended to a JSONL file
// (.lki/quills/<cast_id>.jsonl) and are content-addressed: each entry's
// entry_id is the SHA-256 of the canonicalized entry body.
//
// The quill is the core value proposition of LKI for audit-aware deployments:
// every stoop is recorded with its PDP decisions, observed state, and outcome,
// making the agent's behavior verifiable and tamper-detectable.
package quill
