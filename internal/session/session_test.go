package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

const cust = `"customer":{"id":"C-1","segment":"SALARIED","age_band":"26-35","account_age_days":100,"last_active_days":1,"avg_monthly_out":1000,"home_geo":"Dhaka"}`

func ts(min int) string {
	return time.Date(2026, 12, 10, 22, 0, 0, 0, time.FixedZone("", 6*3600)).Add(time.Duration(min) * time.Minute).Format("2006-01-02T15:04:05-07:00")
}

func start(sid string, gap int, cap int, rules string) string {
	if rules == "" {
		rules = `{"version":"R","default":{"decision":"APPROVE","reason":"NONE"},"rules":[]}`
	}
	return fmt.Sprintf(`{"session_id":%q,"seq":1,"type":"SESSION_START","ts":%q,"received_at":%q,"config":{"night_start":%q,"night_end":%q,"hold_capacity_per_hour":%d,"gap_timeout_ms":%d,"accounts":[{"account_id":"A-1","customer_id":"C-1","balance":1000},{"account_id":"A-2","customer_id":"C-2","balance":0}],"rules":%s}}`,
		sid, ts(0), ts(0), ts(0), ts(300), cap, gap, rules)
}

func login(sid string, seq, min int) string {
	return fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"LOGIN","ts":%q,"received_at":%q,%s,"device_id":"D","geo":"Dhaka","success":true}`, sid, seq, ts(min), ts(min), cust)
}

func transfer(sid string, seq, min int, amt int, rail, payee string) string {
	return fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"TRANSFER","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":%d,"rail":%q,"device_id":"D","geo":"Dhaka","counterparty":{"account_id":%q,"bank":"B","name":"N","first_seen":null}}`,
		sid, seq, ts(min), ts(min), cust, amt, rail, payee)
}

func body(t *testing.T, r Reply) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatalf("bad body %s", r.Body)
	}
	return m
}

func expectErr(t *testing.T, r Reply, status int, code string) {
	t.Helper()
	if r.Status != status || !strings.Contains(string(r.Body), code) {
		t.Fatalf("want %d %s, got %d %s", status, code, r.Status, r.Body)
	}
}

func TestGapGiveUpAndStale(t *testing.T) {
	m := NewManager(nil)
	if r := m.Handle([]byte(start("S", 200, 5, ""))); r.Status != 200 {
		t.Fatal(string(r.Body))
	}
	t0 := time.Now()
	r := m.Handle([]byte(login("S", 3, 2))) // seq 2 is lost
	if r.Status != 200 {
		t.Fatal(string(r.Body))
	}
	if d := time.Since(t0); d < 180*time.Millisecond || d > 2*time.Second {
		t.Fatalf("waited %v", d)
	}
	expectErr(t, m.Handle([]byte(login("S", 2, 1))), 409, ErrStale)
	// duplicate of 3 with a different received_at is the same payload
	dup := strings.Replace(login("S", 3, 2), `"received_at":"`+ts(2), `"received_at":"`+ts(9), 1)
	if r2 := m.Handle([]byte(dup)); string(r2.Body) != string(r.Body) {
		t.Fatal("duplicate differs")
	}
	expectErr(t, m.Handle([]byte(strings.Replace(login("S", 3, 2), `"geo":"Dhaka"`, `"geo":"Khulna"`, 1))), 409, ErrMismatch)
}

func TestOutOfOrderWave(t *testing.T) {
	m := NewManager(nil)
	m.Handle([]byte(start("W", 1500, 5, "")))
	var wg sync.WaitGroup
	res := make([]Reply, 6)
	for i := 5; i >= 2; i-- { // 5,4,3,2 arrive in reverse
		wg.Add(1)
		go func(i int) { defer wg.Done(); res[i] = m.Handle([]byte(transfer("W", i, i, 100, "NPSB", "X-1"))) }(i)
		time.Sleep(10 * time.Millisecond)
	}
	wg.Wait()
	for i := 2; i <= 5; i++ {
		b := body(t, res[i])
		if want := float64(1000 - 100*(i-1)); b["balance_after"] != want {
			t.Fatalf("seq %d balance %v want %v", i, b["balance_after"], want)
		}
	}
}

func TestPendingDuplicateWaits(t *testing.T) {
	m := NewManager(nil)
	m.Handle([]byte(start("D", 300, 5, "")))
	var wg sync.WaitGroup
	var a, b Reply
	wg.Add(2)
	go func() { defer wg.Done(); a = m.Handle([]byte(login("D", 3, 2))) }()
	go func() { defer wg.Done(); time.Sleep(20 * time.Millisecond); b = m.Handle([]byte(login("D", 3, 2))) }()
	wg.Wait()
	if a.Status != 200 || string(a.Body) != string(b.Body) {
		t.Fatalf("%s vs %s", a.Body, b.Body)
	}
}

func TestValidationAndInternal(t *testing.T) {
	m := NewManager(nil)
	expectErr(t, m.Handle([]byte(login("NOPE", 2, 1))), 400, ErrUnknownSession)
	m.Handle([]byte(start("V", 1500, 5, "")))
	expectErr(t, m.Handle([]byte(`{"session_id":"V"`)), 400, ErrMalformed)
	expectErr(t, m.Handle([]byte(`[1]`)), 400, ErrMalformed)
	expectErr(t, m.Handle([]byte(strings.Replace(transfer("V", 2, 1, 100, "NPSB", "X"), `"amount":100`, `"amount":0`, 1))), 400, ErrInvalid)
	expectErr(t, m.Handle([]byte(strings.Replace(transfer("V", 2, 1, 100, "NPSB", "X"), `"amount":100`, `"amount":1.5`, 1))), 400, ErrInvalid)
	expectErr(t, m.Handle([]byte(strings.Replace(transfer("V", 2, 1, 100, "NPSB", "X"), `"amount":100`, `"amount":null`, 1))), 400, ErrMissing)
	expectErr(t, m.Handle([]byte(transfer("V", 2, 1, 100, "SWIFT", "X"))), 400, ErrInvalid)
	expectErr(t, m.Handle([]byte(transfer("V", 2, 1, 100, "INTERNAL", "A-9"))), 400, ErrUnknownAccount)
	expectErr(t, m.Handle([]byte(strings.Replace(login("V", 2, 1), `"LOGIN"`, `"HACK"`, 1))), 400, ErrUnknownType)
	expectErr(t, m.Handle([]byte(strings.Replace(login("V", 2, 1), ts(1)+`","received_at`, "2026-12-10 22:01"+`","received_at`, 1))), 400, ErrInvalid)
	// The invalid events did not take seq 2's turn.
	r := m.Handle([]byte(transfer("V", 2, 1, 400, "INTERNAL", "A-2")))
	if b := body(t, r); b["balance_after"] != 600.0 || b["decision"] != "APPROVE" {
		t.Fatalf("%s", r.Body)
	}
	// INSUFFICIENT_FUNDS
	r = m.Handle([]byte(transfer("V", 3, 2, 601, "NPSB", "X")))
	if b := body(t, r); b["reason_codes"].([]any)[0] != "INSUFFICIENT_FUNDS" || b["balance_after"] != 600.0 {
		t.Fatalf("%s", r.Body)
	}
}

func TestHoldCapacityAndVerdicts(t *testing.T) {
	rules := `{"version":"R","default":{"decision":"HOLD","reason":"NONE"},"rules":[]}`
	m := NewManager(nil)
	m.Handle([]byte(start("H", 1500, 1, rules)))
	r := m.Handle([]byte(transfer("H", 2, 1, 100, "INTERNAL", "A-2")))
	if b := body(t, r); b["decision"] != "HOLD" || b["balance_after"] != 900.0 {
		t.Fatalf("%s", r.Body)
	}
	r = m.Handle([]byte(transfer("H", 3, 2, 100, "NPSB", "X-7")))
	if b := body(t, r); b["decision"] != "APPROVE" || b["reason_codes"].([]any)[0] != "HOLD_CAPACITY_EXCEEDED" || b["balance_after"] != 800.0 {
		t.Fatalf("%s", r.Body)
	}
	verdict := func(seq, ref int, v string) string {
		return fmt.Sprintf(`{"session_id":"H","seq":%d,"type":"ANALYST_VERDICT","ts":%q,"received_at":%q,"ref_seq":%d,"verdict":%q}`, seq, ts(seq), ts(seq), ref, v)
	}
	m.Handle([]byte(verdict(4, 2, "LEGIT")))
	m.Handle([]byte(verdict(5, 2, "FRAUD"))) // already resolved: no money effect
	s := m.get("H")
	if s.balance["A-1"] != 800 || s.balance["A-2"] != 100 {
		t.Fatalf("balances %v", s.balance)
	}
	if !s.fraudPayees["A-2"] {
		t.Fatal("FRAUD verdict on a transfer marks the payee")
	}
	// new hour: capacity again
	r = m.Handle([]byte(transfer("H", 6, 61, 100, "NPSB", "X-7")))
	if b := body(t, r); b["decision"] != "HOLD" {
		t.Fatalf("%s", r.Body)
	}
}

func TestUnlistedFieldsIgnored(t *testing.T) {
	p, code := Parse([]byte(strings.Replace(login("U", 2, 1), `"success":true`, `"success":true,"amount":500,"customer_extra":1`, 1)))
	if code != "" {
		t.Fatal(code)
	}
	if _, ok := p.Raw["amount"]; ok {
		t.Fatal("unlisted amount on LOGIN must be ignored")
	}
	q, _ := Parse([]byte(login("U", 2, 1)))
	if p.Hash != q.Hash {
		t.Fatal("unlisted fields must not change the payload identity")
	}
}

func TestEvictIdle(t *testing.T) {
	m := NewManager(nil)
	clock := time.Now()
	m.now = func() time.Time { return clock }
	m.Handle([]byte(start("E", 1500, 5, "")))
	if m.EvictIdle(time.Hour) != 0 {
		t.Fatal("fresh session evicted")
	}
	clock = clock.Add(2 * time.Hour)
	if m.EvictIdle(time.Hour) != 1 || m.get("E") != nil {
		t.Fatal("idle session kept")
	}
}
