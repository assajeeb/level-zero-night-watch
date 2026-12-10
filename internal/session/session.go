package session

import (
	"encoding/json"
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/assajeeb/nightwatch/internal/features"
	"github.com/assajeeb/nightwatch/internal/rules"
	"github.com/assajeeb/nightwatch/internal/store"
)

// openHold is a reserved amount waiting for an analyst verdict.
type openHold struct {
	account  string
	amount   int64
	internal string // receiving A- account for INTERNAL transfers, "" otherwise
}

// Session is one night. Every field is guarded by mu; events are processed
// strictly one at a time, in seq order.
type Session struct {
	mu   sync.Mutex
	id   string
	sink store.Sink
	now  func() time.Time

	// ordering & idempotency
	next      int64
	procOrder int64
	done      map[int64]*stored
	givenUp   map[int64]bool
	pending   map[int64]*pending
	lastSeen  time.Time // wall clock of the last request (for idle eviction)
	timer     *time.Timer
	gapMS     int64

	// bank state
	started     bool
	holdCap     int64
	accounts    map[string]bool
	balance     map[string]int64
	frozen      map[string]bool
	holds       map[int64]*openHold
	holdsByHour map[int64]int64
	fraudPayees map[string]bool
	ruleset     *rules.Ruleset

	// history: every processed event, in seq order
	history []*features.Event
	bySeq   map[int64]*features.Event
}

func newSession(id string, sink store.Sink, now func() time.Time) *Session {
	return &Session{
		id: id, sink: sink, now: now,
		next: 1, done: map[int64]*stored{}, givenUp: map[int64]bool{}, pending: map[int64]*pending{},
		accounts: map[string]bool{}, balance: map[string]int64{}, frozen: map[string]bool{},
		holds: map[int64]*openHold{}, holdsByHour: map[int64]int64{}, fraudPayees: map[string]bool{},
		bySeq: map[int64]*features.Event{},
	}
}

// Body is the 200 response (Problem Statement §8.1).
type Body struct {
	Decision     string         `json:"decision"`
	ReasonCodes  []string       `json:"reason_codes"`
	MatchedRules []string       `json:"matched_rules"`
	Actions      []Action       `json:"actions"`
	BalanceAfter *int64         `json:"balance_after,omitempty"`
	Facts        map[string]any `json:"facts,omitempty"`
	Explanation  string         `json:"explanation,omitempty"`
}

type Action struct {
	Type      string `json:"type"`
	AccountID string `json:"account_id"`
}

var ackBody = func() []byte {
	b, _ := json.Marshal(Body{Decision: "ACK", ReasonCodes: []string{"NONE"}, MatchedRules: []string{}, Actions: []Action{}})
	return b
}()

func ack() Reply { return Reply{Status: 200, Body: ackBody} }

// step collects what one processed event wrote, for the write-behind store.
type step struct {
	b  store.Batch
	ts time.Time
	sq int64
}

func (st *step) ledger(s *Session, acct, kind string, amt int64) {
	st.b.Ledger = append(st.b.Ledger, store.LedgerRec{SessionID: s.id, AccountID: acct, Seq: st.sq, TS: st.ts,
		Kind: kind, Amount: amt, BalanceAfter: s.balance[acct]})
	st.snapshot(s, acct)
}

func (st *step) snapshot(s *Session, acct string) {
	st.b.AccountStates = append(st.b.AccountStates, store.AccountStateRec{SessionID: s.id, AccountID: acct,
		Seq: st.sq, Balance: s.balance[acct], Frozen: s.frozen[acct]})
}

// processLocked runs one event whose turn has come. Caller holds mu.
func (s *Session) processLocked(p *Parsed) Reply {
	s.procOrder++
	st := &step{b: store.Batch{SessionID: s.id}, ts: p.TS, sq: p.Seq}
	ev := &features.Event{Seq: p.Seq, Type: p.Type, TS: p.TS.Unix(), Raw: p.Raw}

	reply := s.dispatchLocked(p, ev, st)

	s.history = append(s.history, ev)
	s.bySeq[p.Seq] = ev
	s.done[p.Seq] = &stored{hash: p.Hash, reply: reply}

	st.b.Events = append(st.b.Events, store.EventRec{SessionID: s.id, Seq: p.Seq, ProcOrder: s.procOrder,
		Type: p.Type, TS: p.TS, PayloadHash: p.Hash, Payload: p.RawBytes})
	st.b.Responses = append(st.b.Responses, store.ResponseRec{SessionID: s.id, Seq: p.Seq, Status: reply.Status, Body: reply.Body})
	s.sink.Submit(st.b)
	return reply
}

func (s *Session) startLocked(p *Parsed, st *step) Reply {
	cfg := p.Raw["config"].(map[string]any)
	s.started = true
	s.holdCap, _ = cfg["hold_capacity_per_hour"].(int64)
	s.gapMS, _ = cfg["gap_timeout_ms"].(int64)
	for _, a := range cfg["accounts"].([]any) {
		am := a.(map[string]any)
		id := am["account_id"].(string)
		bal, _ := am["balance"].(int64)
		s.accounts[id] = true
		s.balance[id] = bal
		st.snapshot(s, id)
	}
	return s.rulesLocked(p, cfg["rules"], st)
}

// rulesLocked compiles a ruleset; on failure the previous one stays (or, on
// SESSION_START, a default-only ruleset).
func (s *Session) rulesLocked(p *Parsed, rawV any, st *step) Reply {
	rawJSON, _ := json.Marshal(rawV)
	var raw rules.RawRuleset
	err := json.Unmarshal(rawJSON, &raw)
	var rs *rules.Ruleset
	if err == nil {
		rs, err = compileSafe(raw)
	}
	rec := store.RulesetRec{SessionID: s.id, Seq: p.Seq, Version: raw.Version, Raw: rawJSON}
	if err != nil {
		if s.ruleset == nil {
			s.ruleset = &rules.Ruleset{Version: raw.Version, Default: raw.Default, Rules: []rules.CompiledRule{}}
		}
		st.b.Rulesets = append(st.b.Rulesets, rec)
		return errReply(422, ErrCompile)
	}
	s.ruleset = rs
	rec.Compiled, _ = json.Marshal(rs)
	rec.CompileOK, rec.Live = len(rs.Failed) == 0, true
	if len(rs.Failed) > 0 {
		log.Printf("session %s seq %d: ruleset %s live without uncompilable rules %v", s.id, p.Seq, rs.Version, rs.Failed)
	}
	st.b.Rulesets = append(st.b.Rulesets, rec)
	return ack()
}

// compileSafe never lets a compiler panic take the service down.
func compileSafe(raw rules.RawRuleset) (rs *rules.Ruleset, err error) {
	defer func() {
		if r := recover(); r != nil {
			rs, err = nil, fmt.Errorf("compiler panic: %v", r)
		}
	}()
	return rules.CompileRuleset(raw)
}

func (s *Session) verdictLocked(p *Parsed, st *step) {
	ref, _ := p.Raw["ref_seq"].(int64)
	verdict, _ := p.Raw["verdict"].(string)
	if verdict == "FRAUD" {
		if refEv, ok := s.bySeq[ref]; ok && refEv.Type == TTransfer {
			if payee, ok := refEv.Path("counterparty.account_id").(string); ok {
				s.fraudPayees[payee] = true
			}
		}
	}
	h, ok := s.holds[ref]
	if !ok {
		return
	}
	delete(s.holds, ref)
	switch verdict {
	case "FRAUD": // release the reservation
		s.balance[h.account] += h.amount
		st.ledger(s, h.account, "release", h.amount)
	case "LEGIT": // capture: the reservation becomes the final debit
		st.ledger(s, h.account, "capture", h.amount)
		if h.internal != "" {
			s.balance[h.internal] += h.amount
			st.ledger(s, h.internal, "credit", h.amount)
		}
	}
}

func (s *Session) moneyInLocked(p *Parsed, st *step) Reply {
	acct := p.Raw["account_id"].(string)
	amt := p.Raw["amount"].(int64)
	s.balance[acct] += amt
	st.ledger(s, acct, "credit", amt)
	bal := s.balance[acct]
	return bodyReply(Body{Decision: rules.Approve, ReasonCodes: []string{"NONE"}, MatchedRules: []string{}, Actions: []Action{},
		BalanceAfter: &bal, Explanation: fmt.Sprintf("APPROVE: money coming in, %d credited to %s.", amt, acct)})
}

func bodyReply(b Body) Reply {
	out, _ := json.Marshal(b)
	return Reply{Status: 200, Body: out}
}

func hourKey(ts time.Time) int64 { return ts.In(features.Dhaka).Unix() / 3600 }

func (s *Session) moneyOutLocked(p *Parsed, ev *features.Event, st *step) Reply {
	acct := p.Raw["account_id"].(string)
	amt := p.Raw["amount"].(int64)
	bal := s.balance[acct]

	// Step 2: frozen.
	if s.frozen[acct] {
		return bodyReply(Body{Decision: rules.Decline, ReasonCodes: []string{"ACCOUNT_FROZEN"}, MatchedRules: []string{},
			Actions: []Action{}, BalanceAfter: &bal, Explanation: fmt.Sprintf("DECLINE: account %s is frozen.", acct)})
	}
	// Step 3: funds.
	if bal < amt {
		return bodyReply(Body{Decision: rules.Decline, ReasonCodes: []string{"INSUFFICIENT_FUNDS"}, MatchedRules: []string{},
			Actions: []Action{}, BalanceAfter: &bal,
			Explanation: fmt.Sprintf("DECLINE: available balance %d is lower than the amount %d.", bal, amt)})
	}
	// Step 4: rules.
	facts := s.factLookup(ev, bal)
	res := rules.Evaluate(s.ruleset, facts.get)
	decision, reasons := res.Decision, res.Reasons
	factsOut := map[string]any{}
	var factList []string
	if s.ruleset != nil {
		for _, f := range s.ruleset.Facts {
			factsOut[f] = facts.get(f)
			factList = append(factList, fmt.Sprintf("%s=%s", f, fmtVal(factsOut[f])))
		}
	}
	var why string
	if len(res.Matched) > 0 {
		why = fmt.Sprintf("%s by %s (%s)", decision, strings.Join(res.Matched, ", "), strings.Join(reasons, ", "))
	} else {
		why = fmt.Sprintf("%s by default (%s): no rule matched", decision, strings.Join(reasons, ", "))
	}

	// Step 5: hold capacity.
	hk := hourKey(p.TS)
	if decision == rules.Hold && s.holdsByHour[hk] >= s.holdCap {
		decision, reasons = rules.Approve, []string{"HOLD_CAPACITY_EXCEEDED"}
		why += "; hold capacity for this hour used up, so APPROVE"
	}
	// Step 6: freeze.
	actions := []Action{}
	if decision == rules.Decline && res.Freeze {
		actions = append(actions, Action{Type: "FREEZE", AccountID: acct})
		s.frozen[acct] = true
		why += "; account frozen"
	}
	// Step 7: apply.
	switch decision {
	case rules.Approve:
		s.balance[acct] -= amt
		st.ledger(s, acct, "debit", amt)
		if dest := internalDest(p); dest != "" {
			s.balance[dest] += amt
			st.ledger(s, dest, "credit", amt)
		}
	case rules.Hold:
		s.holdsByHour[hk]++
		s.balance[acct] -= amt
		s.holds[p.Seq] = &openHold{account: acct, amount: amt, internal: internalDest(p)}
		st.ledger(s, acct, "reserve", amt)
	case rules.Decline:
		if len(actions) > 0 {
			st.snapshot(s, acct)
		}
	}
	after := s.balance[acct]
	if len(factList) > 0 {
		why += "; facts: " + strings.Join(factList, ", ")
	}
	return bodyReply(Body{Decision: decision, ReasonCodes: reasons, MatchedRules: res.Matched, Actions: actions,
		BalanceAfter: &after, Facts: factsOut, Explanation: why + "."})
}

func internalDest(p *Parsed) string {
	if p.Type != TTransfer {
		return ""
	}
	if rail, _ := p.Raw["rail"].(string); rail != "INTERNAL" {
		return ""
	}
	cp, _ := p.Raw["counterparty"].(map[string]any)
	d, _ := cp["account_id"].(string)
	return d
}

func fmtVal(v any) string {
	if v == nil {
		return "null"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// dispatchLocked runs the event's type-specific step. A panic (a bug) must
// never kill the process or wedge the night: it is logged and answered with
// 500 for this event only, and the night moves on.
func (s *Session) dispatchLocked(p *Parsed, ev *features.Event, st *step) (reply Reply) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("PANIC session %s seq %d (%s): %v\n%s", s.id, p.Seq, p.Type, r, debug.Stack())
			reply = errReply(500, "INTERNAL")
		}
	}()
	switch {
	case p.Type == TSessionStart:
		return s.startLocked(p, st)
	case p.Type == TRulesUpdate:
		return s.rulesLocked(p, p.Raw["rules"], st)
	case p.Type == TAnalystVerdict:
		s.verdictLocked(p, st)
		return ack()
	case IsMoneyIn(p.Type):
		return s.moneyInLocked(p, st)
	case IsMoneyOut(p.Type):
		return s.moneyOutLocked(p, ev, st)
	}
	return ack()
}
