// Package store is the Postgres write-behind persistence and audit layer.
// The hot path never waits on it: the session engine hands it Batches and
// moves on. On startup the engine restores sessions with LoadAll.
package store

import (
	"encoding/json"
	"time"
)

// EventRec is one accepted (processed or 422) event, in processing order.
type EventRec struct {
	SessionID   string
	Seq         int64
	ProcOrder   int64 // 1,2,3… order in which the session processed it
	Type        string
	TS          time.Time
	PayloadHash string          // sha256 hex of the canonical payload (no received_at)
	Payload     json.RawMessage // the event as received
}

// GiveUpRec records a seq the session gave up on (gap timeout).
type GiveUpRec struct {
	SessionID string
	Seq       int64
	ProcOrder int64
}

// ResponseRec is the stored response for (session_id, seq). Immutable.
type ResponseRec struct {
	SessionID string
	Seq       int64
	Status    int
	Body      json.RawMessage
}

// RulesetRec is a ruleset from SESSION_START or RULES_UPDATE.
type RulesetRec struct {
	SessionID string
	Seq       int64
	Version   string
	Raw       json.RawMessage
	Compiled  json.RawMessage // null when compilation failed
	CompileOK bool
	Live      bool // true when this ruleset became the live one
}

// LedgerRec is one money movement. Kind: debit|reserve|release|capture|credit.
type LedgerRec struct {
	SessionID    string
	AccountID    string
	Seq          int64 // the event that caused it
	TS           time.Time
	Kind         string
	Amount       int64
	BalanceAfter int64
}

// AccountStateRec is a snapshot after a balance or freeze change.
type AccountStateRec struct {
	SessionID string
	AccountID string
	Seq       int64
	Balance   int64
	Frozen    bool
}

// Batch is everything one processed step produced. Submitted in processing
// order; a store must apply batches of one session in submission order.
type Batch struct {
	SessionID     string
	Events        []EventRec
	GiveUps       []GiveUpRec
	Responses     []ResponseRec
	Rulesets      []RulesetRec
	Ledger        []LedgerRec
	AccountStates []AccountStateRec
}

// Sink receives batches. Submit must never block for long and never fail
// the caller; persistence errors are logged by the implementation.
type Sink interface {
	Submit(b Batch)
}

// Step is one entry of a session's processing log, used for restore.
type Step struct {
	Seq     int64
	GivenUp bool
	Payload json.RawMessage // nil when GivenUp
}

// SessionLog is the processing log of one session, in ProcOrder.
type SessionLog struct {
	SessionID string
	Steps     []Step
}

// NopSink discards everything (used when no DATABASE_URL is configured).
type NopSink struct{}

func (NopSink) Submit(Batch) {}
