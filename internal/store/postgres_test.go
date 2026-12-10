package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// newTestDB creates a throwaway database on the server in TEST_DATABASE_URL
// and returns its DSN. Skips when the env var is unset.
func newTestDB(t *testing.T) string {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	defer conn.Close(ctx)
	name := fmt.Sprintf("nw_test_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create db: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c, err := pgx.Connect(ctx, admin)
		if err != nil {
			return
		}
		defer c.Close(ctx)
		_, _ = c.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatalf("TEST_DATABASE_URL must be a URL: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func ev(sid string, seq, order int64, typ, payload string) EventRec {
	return EventRec{
		SessionID: sid, Seq: seq, ProcOrder: order, Type: typ,
		TS:          time.Date(2026, 12, 10, 20, 0, int(seq), 0, time.UTC),
		PayloadHash: fmt.Sprintf("h%d", seq),
		Payload:     json.RawMessage(payload),
	}
}

func TestPostgresRoundTrip(t *testing.T) {
	dsn := newTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	p, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Session A: seq 1 (start), seq 3 arrives early, seq 2 given up, then 3.
	payload1 := `{"seq":1,"type":"SESSION_START",  "b":2,"a":1}` // odd spacing/order must round-trip exactly
	a := []Batch{
		{
			SessionID: "A",
			Events:    []EventRec{ev("A", 1, 1, "SESSION_START", payload1)},
			Responses: []ResponseRec{{SessionID: "A", Seq: 1, Status: 200, Body: json.RawMessage(`{"ok":true}`)}},
			Rulesets: []RulesetRec{{SessionID: "A", Seq: 1, Version: "v1", Raw: json.RawMessage(`{"rules":[]}`),
				Compiled: nil, CompileOK: false, Live: false}},
		},
		{
			SessionID: "A",
			GiveUps:   []GiveUpRec{{SessionID: "A", Seq: 2, ProcOrder: 2}},
		},
		{
			SessionID: "A",
			Events: []EventRec{ev("A", 3, 3, "TRANSFER",
				`{"seq":3,"customer":{"id":"c1"},"counterparty":{"account_id":"acc9"}}`)},
			Responses: []ResponseRec{{SessionID: "A", Seq: 3, Status: 200, Body: json.RawMessage(`{"decision":"ALLOW"}`)}},
			Ledger: []LedgerRec{
				{SessionID: "A", AccountID: "acc1", Seq: 3, TS: time.Now(), Kind: "debit", Amount: 500, BalanceAfter: 9500},
				{SessionID: "A", AccountID: "acc9", Seq: 3, TS: time.Now(), Kind: "credit", Amount: 500, BalanceAfter: 500},
			},
			AccountStates: []AccountStateRec{
				{SessionID: "A", AccountID: "acc1", Seq: 3, Balance: 9500},
				{SessionID: "A", AccountID: "acc1", Seq: 3, Balance: 9500, Frozen: true},
			},
		},
	}
	// Session B, interleaved, with a 422 event carrying invalid JSON.
	b := []Batch{
		{SessionID: "B", Events: []EventRec{ev("B", 1, 1, "SESSION_START", `{"seq":1}`)}},
		{SessionID: "B", Events: []EventRec{ev("B", 2, 2, "", `{not json`)},
			Responses: []ResponseRec{{SessionID: "B", Seq: 2, Status: 422, Body: json.RawMessage(`{"error":"bad"}`)}}},
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for _, x := range a {
			p.Submit(x)
		}
	}()
	go func() {
		defer wg.Done()
		for _, x := range b {
			p.Submit(x)
		}
	}()
	wg.Wait()
	// Duplicate submit of everything must be idempotent.
	for _, x := range append(append([]Batch{}, a...), b...) {
		p.Submit(x)
	}
	// A stale account state (older seq) must not move accounts backwards.
	p.Submit(Batch{SessionID: "A", AccountStates: []AccountStateRec{{SessionID: "A", AccountID: "acc1", Seq: 1, Balance: 1}}})

	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	p.Submit(a[0]) // after Close: must not panic

	p2, err := Open(ctx, dsn) // re-open: migrations are a no-op
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer p2.Close(ctx)
	if w, f, d := p.Stats(); f != 0 || d != 0 || w == 0 {
		t.Fatalf("stats written=%d failed=%d dropped=%d", w, f, d)
	}

	logs, err := p2.LoadAll(ctx)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(logs) != 2 || logs[0].SessionID != "A" || logs[1].SessionID != "B" {
		t.Fatalf("unexpected sessions: %+v", logs)
	}
	sa := logs[0].Steps
	if len(sa) != 3 || sa[0].Seq != 1 || sa[1].Seq != 2 || !sa[1].GivenUp || sa[1].Payload != nil || sa[2].Seq != 3 || sa[2].GivenUp {
		t.Fatalf("session A steps wrong: %+v", sa)
	}
	if string(sa[0].Payload) != payload1 {
		t.Fatalf("payload not preserved byte-exact: %s", sa[0].Payload)
	}
	if sb := logs[1].Steps; len(sb) != 2 || string(sb[1].Payload) != `{not json` {
		t.Fatalf("session B steps wrong: %+v", sb)
	}

	pool := p2.pool
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	for q, want := range map[string]int{
		"SELECT count(*) FROM events":                 4,
		"SELECT count(*) FROM give_ups":               1,
		"SELECT count(*) FROM responses":              3,
		"SELECT count(*) FROM rulesets":               1,
		"SELECT count(*) FROM ledger_entries":         2,
		"SELECT count(*) FROM account_state_versions": 3,
		"SELECT count(*) FROM sessions":               2,
		"SELECT count(*) FROM accounts WHERE frozen":  1,
	} {
		if got := count(q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	if got := count(`SELECT balance FROM accounts WHERE session_id='A' AND account_id='acc1'`); got != 9500 {
		t.Errorf("accounts moved backwards: balance=%d", got)
	}
	if got := count(`SELECT count(*) FROM events WHERE session_id='A' AND payload->'customer'->>'id'='c1'`); got != 1 {
		t.Errorf("jsonb payload query = %d", got)
	}

	// Immutability.
	for _, q := range []string{
		`UPDATE responses SET status = 500 WHERE session_id = 'A'`,
		`DELETE FROM responses`,
		`UPDATE events SET type = 'X'`,
		`DELETE FROM ledger_entries`,
		`UPDATE rulesets SET live = true`,
	} {
		if _, err := pool.Exec(ctx, q); err == nil {
			t.Errorf("expected %q to be rejected", q)
		}
	}
}

// TestSubmitNeverBlocks checks Submit is non-blocking when the DB is gone.
func TestSubmitNeverBlocks(t *testing.T) {
	dsn := newTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	p.pool.Close() // simulate DB loss: every write now fails
	start := time.Now()
	for i := 0; i < queueSize+1000; i++ {
		p.Submit(Batch{SessionID: "X", GiveUps: []GiveUpRec{{SessionID: "X", Seq: int64(i), ProcOrder: int64(i)}}})
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("Submit took %v", el)
	}
	cctx, ccancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer ccancel()
	_ = p.Close(cctx) // must return promptly even with failing writes
	if time.Since(start) > 5*time.Second {
		t.Fatalf("Close did not return promptly")
	}
}

// TestBadBatchIsolated: a batch violating a constraint must not take the
// other batches coalesced into the same transaction down with it.
func TestBadBatchIsolated(t *testing.T) {
	dsn := newTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := int64(1); i <= 50; i++ {
		b := Batch{SessionID: "S", Events: []EventRec{ev("S", i, i, "T", `{}`)}}
		if i == 25 {
			b.Ledger = []LedgerRec{{SessionID: "S", AccountID: "a", Seq: i, Kind: "bogus"}}
		}
		p.Submit(b)
	}
	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if w, f, _ := p.Stats(); w != 49 || f != 1 {
		t.Fatalf("written=%d failed=%d, want 49/1", w, f)
	}
}
