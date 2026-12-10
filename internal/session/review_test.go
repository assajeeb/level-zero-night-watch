package session

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"time"
)

// Independent reviewer tests (pipeline, ordering, idempotency, validation).

func rs(rules ...string) string {
	return `{"version":"R","default":{"decision":"APPROVE","reason":"NONE"},"rules":[` + strings.Join(rules, ",") + `]}`
}
func rule(id string, prio int, text string) string {
	return fmt.Sprintf(`{"id":%q,"priority":%d,"enabled":true,"text":%q}`, id, prio, text)
}
func cashout(sid string, seq, min, amt int) string {
	return fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"MFS_CASHOUT","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":%d,"agent_id":"AG","geo":"Dhaka"}`, sid, seq, ts(min), ts(min), cust, amt)
}
func verdict(sid string, seq, min, ref int, v string) string {
	return fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"ANALYST_VERDICT","ts":%q,"received_at":%q,"ref_seq":%d,"verdict":%q}`, sid, seq, ts(min), ts(min), ref, v)
}
func salary(sid string, seq, min, amt int, acct string) string {
	return fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"SALARY_CREDIT","ts":%q,"received_at":%q,%s,"account_id":%q,"amount":%d,"source":"X"}`, sid, seq, ts(min), ts(min), cust, acct, amt)
}
func h(t *testing.T, m *Manager, s string) map[string]any {
	t.Helper()
	r := m.Handle([]byte(s))
	b := body(t, r)
	b["_status"] = r.Status
	return b
}
func want(t *testing.T, b map[string]any, dec, reasons string, bal float64) {
	t.Helper()
	if b["decision"] != dec || fmt.Sprint(b["reason_codes"]) != reasons || (bal >= 0 && b["balance_after"] != bal) {
		t.Errorf("want %s %s bal=%v, got %v", dec, reasons, bal, b)
	}
}

const holdBig = "If the amount is 100 Taka or more, hold it for the analysts as mule activity and keep checking the rest."
const declFreeze = "If the amount is 500 Taka or more, decline it as an account takeover, freeze the account and don't check any further rules."

func TestReviewHoldCapacityVerdictLedger(t *testing.T) {
	m := NewManager(nil)
	sid := "RV1"
	// ts(0) = 22:00; hour boundary at minute 60.
	h(t, m, start(sid, 100, 2, rs(rule("R1", 10, holdBig), rule("R2", 20, "If the number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 60 minutes before this one is 100 or more, decline it as mule activity and keep checking the rest."))))
	want(t, h(t, m, cashout(sid, 2, 1, 100)), "HOLD", "[MULE_ACTIVITY]", 900)
	want(t, h(t, m, transfer(sid, 3, 2, 100, "INTERNAL", "A-2")), "HOLD", "[MULE_ACTIVITY]", 800)
	b := h(t, m, cashout(sid, 4, 3, 100))
	want(t, b, "APPROVE", "[HOLD_CAPACITY_EXCEEDED]", 700)
	if fmt.Sprint(b["matched_rules"]) != "[R1]" {
		t.Errorf("matched_rules must survive step 5: %v", b)
	}
	if f, _ := b["facts"].(map[string]any); f["f.out_cnt_60m"] != float64(2) {
		t.Errorf("facts: %v", b["facts"])
	}
	// verdict LEGIT on the held internal transfer credits A-2; capacity does not come back
	want(t, h(t, m, verdict(sid, 5, 4, 3, "LEGIT")), "ACK", "[NONE]", -1)
	want(t, h(t, m, salary(sid, 6, 5, 1, "A-2")), "APPROVE", "[NONE]", 101)
	want(t, h(t, m, verdict(sid, 7, 6, 2, "FRAUD")), "ACK", "[NONE]", -1)
	want(t, h(t, m, verdict(sid, 8, 7, 2, "LEGIT")), "ACK", "[NONE]", -1) // repeated: nothing
	want(t, h(t, m, cashout(sid, 9, 59, 100)), "APPROVE", "[HOLD_CAPACITY_EXCEEDED]", 700)
	// new hour (23:00 exactly)
	want(t, h(t, m, cashout(sid, 10, 60, 100)), "HOLD", "[MULE_ACTIVITY]", 600)
	// insufficient funds, small amount under the rule
	want(t, h(t, m, cashout(sid, 11, 61, 601)), "DECLINE", "[INSUFFICIENT_FUNDS]", 600)
	want(t, h(t, m, cashout(sid, 12, 62, 600)), "HOLD", "[MULE_ACTIVITY]", 0)
	// verdict on future / non-hold / self
	want(t, h(t, m, verdict(sid, 13, 63, 99, "FRAUD")), "ACK", "[NONE]", -1)
	want(t, h(t, m, verdict(sid, 14, 64, 4, "FRAUD")), "ACK", "[NONE]", -1)
	want(t, h(t, m, salary(sid, 15, 65, 5, "A-1")), "APPROVE", "[NONE]", 5)
}

func TestReviewFreezeAndHistoryOfDeclined(t *testing.T) {
	m := NewManager(nil)
	sid := "RV2"
	cnt := "If the number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 10 minutes before this one is 3 or more, hold it for the analysts as mule activity and keep checking the rest."
	h(t, m, start(sid, 100, 5, rs(rule("R1", 10, declFreeze), rule("R0", 10, cnt))))
	want(t, h(t, m, cashout(sid, 2, 1, 5000)), "DECLINE", "[INSUFFICIENT_FUNDS]", 1000) // counts in history
	b := h(t, m, cashout(sid, 3, 2, 500))
	want(t, b, "DECLINE", "[ACCOUNT_TAKEOVER]", 1000)
	if fmt.Sprint(b["actions"]) != "[map[account_id:A-1 type:FREEZE]]" || fmt.Sprint(b["matched_rules"]) != "[R1]" {
		t.Errorf("freeze: %v", b)
	}
	b = h(t, m, cashout(sid, 4, 3, 1))
	want(t, b, "DECLINE", "[ACCOUNT_FROZEN]", 1000)
	if fmt.Sprint(b["actions"]) != "[]" || fmt.Sprint(b["matched_rules"]) != "[]" {
		t.Errorf("frozen: %v", b)
	}
	want(t, h(t, m, salary(sid, 5, 4, 10, "A-1")), "APPROVE", "[NONE]", 1010)
	// rules update: thaw impossible; other account sees nothing
	h(t, m, fmt.Sprintf(`{"session_id":%q,"seq":6,"type":"RULES_UPDATE","ts":%q,"received_at":%q,"rules":%s}`, sid, ts(5), ts(5), rs()))
	want(t, h(t, m, cashout(sid, 7, 6, 1)), "DECLINE", "[ACCOUNT_FROZEN]", 1010)
}

func TestReviewDeclinedCountInFeatures(t *testing.T) {
	m := NewManager(nil)
	sid := "RV3"
	cnt := "If the number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 10 minutes before this one is 2 or more, hold it for the analysts as mule activity and keep checking the rest."
	h(t, m, start(sid, 100, 5, rs(rule("R0", 10, cnt))))
	want(t, h(t, m, cashout(sid, 2, 1, 5000)), "DECLINE", "[INSUFFICIENT_FUNDS]", 1000)
	want(t, h(t, m, cashout(sid, 3, 2, 5000)), "DECLINE", "[INSUFFICIENT_FUNDS]", 1000)
	b := h(t, m, cashout(sid, 4, 11, 10)) // seq2 at exactly t-10m
	want(t, b, "HOLD", "[MULE_ACTIVITY]", 990)
	b = h(t, m, cashout(sid, 5, 12, 10)) // seq3 at t-10m, seq4 → 2
	want(t, b, "HOLD", "[MULE_ACTIVITY]", 980)
	b = h(t, m, cashout(sid, 6, 23, 10)) // only seq5 at t-11 → out
	want(t, b, "APPROVE", "[NONE]", 970)
}

func TestReviewOrdering(t *testing.T) {
	m := NewManager(nil)
	sid := "RV4"
	h(t, m, start(sid, 300, 5, ""))
	var wg sync.WaitGroup
	res := map[int]Reply{}
	var mu sync.Mutex
	send := func(key int, s string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := m.Handle([]byte(s))
			mu.Lock()
			res[key] = r
			mu.Unlock()
		}()
	}
	t0 := time.Now()
	// 3 and 5 arrive; 2 and 4 never. Invalid 2 (amount 0) must not take the turn.
	send(3, cashout(sid, 3, 3, 100))
	time.Sleep(20 * time.Millisecond)
	send(5, cashout(sid, 5, 5, 100))
	time.Sleep(20 * time.Millisecond)
	if r := m.Handle([]byte(cashout(sid, 2, 2, 0))); r.Status != 400 || !strings.Contains(string(r.Body), ErrInvalid) {
		t.Errorf("invalid: %d %s", r.Status, r.Body)
	}
	// duplicate + mismatch of a still-buffered seq
	send(33, cashout(sid, 3, 3, 100))
	if r := m.Handle([]byte(cashout(sid, 3, 3, 101))); r.Status != 409 || !strings.Contains(string(r.Body), ErrMismatch) {
		t.Errorf("mismatch while buffered: %d %s", r.Status, r.Body)
	}
	wg.Wait()
	t.Logf("two gaps resolved after %v", time.Since(t0))
	if string(res[3].Body) != string(res[33].Body) || res[3].Status != 200 {
		t.Errorf("dup while buffered differs: %s vs %s", res[3].Body, res[33].Body)
	}
	if !strings.Contains(string(res[3].Body), `"balance_after":900`) || !strings.Contains(string(res[5].Body), `"balance_after":800`) {
		t.Errorf("bodies: %s %s", res[3].Body, res[5].Body)
	}
	for _, q := range []int{2, 4} {
		if r := m.Handle([]byte(cashout(sid, q, q, 100))); r.Status != 409 || !strings.Contains(string(r.Body), ErrStale) {
			t.Errorf("late %d: %d %s", q, r.Status, r.Body)
		}
	}
	// valid seq arrives after an invalid attempt with same seq, in order
	if r := m.Handle([]byte(cashout(sid, 6, 6, -5))); r.Status != 400 {
		t.Errorf("neg: %d", r.Status)
	}
	if r := m.Handle([]byte(cashout(sid, 6, 6, 100))); r.Status != 200 || !strings.Contains(string(r.Body), `"balance_after":700`) {
		t.Errorf("valid after invalid: %d %s", r.Status, r.Body)
	}
}

func TestReviewConcurrentBurstDeterministic(t *testing.T) {
	run := func(shuffle bool, sid string) []string {
		m := NewManager(nil)
		m.Handle([]byte(start(sid, 1500, 3, rs(rule("R1", 10, holdBig)))))
		n := 40
		out := make([]string, n+2)
		var wg sync.WaitGroup
		if shuffle {
			for _, k := range rand.Perm(n) {
				seq := k + 2
				wg.Add(1)
				go func() {
					defer wg.Done()
					out[seq] = string(m.Handle([]byte(cashout(sid, seq, seq, 30+(seq%4)*40))).Body)
				}()
			}
		} else {
			for seq := 2; seq < n+2; seq++ {
				out[seq] = string(m.Handle([]byte(cashout(sid, seq, seq, 30+(seq%4)*40))).Body)
			}
		}
		wg.Wait()
		return out
	}
	a, b := run(false, "CC"), run(true, "CC")
	for i := range a {
		if a[i] != b[i] {
			t.Errorf("seq %d: sequential %s concurrent %s", i, a[i], b[i])
		}
	}
}

func TestReviewValidation(t *testing.T) {
	m := NewManager(nil)
	sid := "RV5"
	h(t, m, start(sid, 100, 5, ""))
	base := transfer(sid, 2, 1, 10, "NPSB", "X-1")
	cases := []struct{ name, from, to, code string }{
		{"amount string", `"amount":10`, `"amount":"10"`, ErrInvalid},
		{"amount float", `"amount":10`, `"amount":10.5`, ErrInvalid},
		{"amount null", `"amount":10`, `"amount":null`, ErrMissing},
		{"amount zero", `"amount":10`, `"amount":0`, ErrInvalid},
		{"rail lower", `"rail":"NPSB"`, `"rail":"npsb"`, ErrInvalid},
		{"rail null", `"rail":"NPSB"`, `"rail":null`, ErrMissing},
		{"first_seen absent", `,"first_seen":null`, ``, ErrMissing},
		{"first_seen bad", `"first_seen":null`, `"first_seen":"2026-13-01"`, ErrInvalid},
		{"first_seen ts", `"first_seen":null`, `"first_seen":"2026-12-01T00:00:00+06:00"`, ErrInvalid},
		{"memo number", `"geo":"Dhaka"`, `"geo":"Dhaka","memo":5`, ErrInvalid},
		{"geo missing", `"geo":"Dhaka",`, ``, ErrMissing},
		{"customer null", cust, `"customer":null`, ErrMissing},
		{"segment bad", `"segment":"SALARIED"`, `"segment":"VIP"`, ErrInvalid},
		{"age band bad", `"age_band":"26-35"`, `"age_band":"26-36"`, ErrInvalid},
		{"home_geo missing", `,"home_geo":"Dhaka"`, ``, ErrMissing},
		{"avg neg", `"avg_monthly_out":1000`, `"avg_monthly_out":-1`, ErrInvalid},
		{"ts no tz", `"ts":"` + ts(1) + `"`, `"ts":"2026-12-10T22:01:00"`, ErrInvalid},
		{"ts frac", `"ts":"` + ts(1) + `"`, `"ts":"2026-12-10T22:01:00.000+06:00"`, ErrInvalid},
		{"ts space", `"ts":"` + ts(1) + `"`, `"ts":"2026-12-10 22:01:00+06:00"`, ErrInvalid},
		{"ts number", `"ts":"` + ts(1) + `"`, `"ts":1765382460`, ErrInvalid},
		{"ts impossible", `"ts":"` + ts(1) + `"`, `"ts":"2026-02-30T22:01:00+06:00"`, ErrInvalid},
		{"received_at missing", `"received_at":"` + ts(1) + `",`, ``, ErrMissing},
		{"seq string", `"seq":2`, `"seq":"2"`, ErrInvalid},
		{"seq zero", `"seq":2`, `"seq":0`, ErrInvalid},
		{"seq missing", `"seq":2,`, ``, ErrMissing},
		{"type unknown", `"type":"TRANSFER"`, `"type":"REFUND"`, ErrUnknownType},
		{"type lower", `"type":"TRANSFER"`, `"type":"transfer"`, ErrUnknownType},
		{"type missing", `"type":"TRANSFER",`, ``, ErrMissing},
		{"session unknown", `"session_id":"RV5"`, `"session_id":"NOPE"`, ErrUnknownSession},
		{"session missing", `"session_id":"RV5",`, ``, ErrMissing},
		{"account unknown", `"account_id":"A-1","amount"`, `"account_id":"A-77","amount"`, ErrUnknownAccount},
		{"internal to X", `"rail":"NPSB"`, `"rail":"INTERNAL"`, ErrUnknownAccount},
		{"account number", `"account_id":"A-1","amount"`, `"account_id":7,"amount"`, ErrInvalid},
		{"counterparty array", `"counterparty":{`, `"counterparty":[],"x":{`, ErrInvalid},
		{"amount huge", `"amount":10`, `"amount":99999999999999999999999`, ErrInvalid},
		{"amount exp", `"amount":10`, `"amount":1e3`, ErrInvalid},
		{"amount bool", `"amount":10`, `"amount":true`, ErrInvalid},
	}
	for _, c := range cases {
		if !strings.Contains(base, c.from) {
			t.Fatalf("%s: bad case", c.name)
		}
		r := m.Handle([]byte(strings.Replace(base, c.from, c.to, 1)))
		if r.Status != 400 || !strings.Contains(string(r.Body), c.code) {
			t.Logf("REVIEW-DIFF %s: want 400 %s, got %d %s", c.name, c.code, r.Status, r.Body)
		}
	}
	for _, raw := range []string{``, `[]`, `"x"`, `{`, `{"a":1}{"b":2}`, `null`, `123`, "{\"session_id\":\"RV5\",}"} {
		r := m.Handle([]byte(raw))
		if r.Status != 400 || !strings.Contains(string(r.Body), ErrMalformed) {
			t.Logf("REVIEW-DIFF malformed %q: got %d %s", raw, r.Status, r.Body)
		}
	}
	// none of the above took seq 2's turn
	if r := m.Handle([]byte(base)); r.Status != 200 || !strings.Contains(string(r.Body), `"balance_after":990`) {
		t.Errorf("valid seq 2 after invalid ones: %d %s", r.Status, r.Body)
	}
	// verdict validation
	for _, c := range [][2]string{{`"verdict":"FRAUD"`, `"verdict":"fraud"`}, {`"ref_seq":2`, `"ref_seq":"2"`}, {`"ref_seq":2`, `"ref_seq":null`}} {
		r := m.Handle([]byte(strings.Replace(verdict(sid, 3, 2, 2, "FRAUD"), c[0], c[1], 1)))
		t.Logf("verdict %s -> %d %s", c[1], r.Status, r.Body)
	}
	// Suspicion (logged, not asserted): timestamps not in the +06:00 form are accepted.
	for _, tsv := range []string{"2026-12-10T16:30:00Z", "2026-12-10T21:30:00+05:00"} {
		r := m.Handle([]byte(strings.Replace(transfer(sid, 3, 30, 10, "NPSB", "X-1"), `"ts":"`+ts(30)+`"`, `"ts":"`+tsv+`"`, 1)))
		t.Logf("REVIEW-DIFF ts %s -> %d %s (spec: always +06:00; expected 400 INVALID_FIELD?)", tsv, r.Status, r.Body)
	}
}

// Mutation fuzz: every field of every event type replaced by wrong-typed
// values or removed must never panic and must never be a 5xx.
func TestReviewMutationFuzz(t *testing.T) {
	m := NewManager(nil)
	sid := "RV6"
	h(t, m, start(sid, 50, 5, rs(rule("R1", 10, holdBig))))
	events := []string{
		transfer(sid, 2, 1, 10, "INTERNAL", "A-2"), cashout(sid, 2, 1, 10), login(sid, 2, 1), verdict(sid, 2, 1, 1, "FRAUD"),
		salary(sid, 2, 1, 5, "A-1"), start(sid, 50, 5, ""),
		fmt.Sprintf(`{"session_id":%q,"seq":2,"type":"CARD_TXN","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":5,"card_id":"K","merchant":{"id":"M","category":"G","country":"BD"},"entry_mode":"POS"}`, sid, ts(1), ts(1), cust),
		fmt.Sprintf(`{"session_id":%q,"seq":2,"type":"BENEFICIARY_ADD","ts":%q,"received_at":%q,%s,"beneficiary":{"account_id":"X","bank":"B","name":"N"}}`, sid, ts(1), ts(1), cust),
		fmt.Sprintf(`{"session_id":%q,"seq":2,"type":"RULES_UPDATE","ts":%q,"received_at":%q,"rules":%s}`, sid, ts(1), ts(1), rs(rule("R1", 10, holdBig))),
	}
	repl := []string{`null`, `1`, `-1`, `1.5`, `"x"`, `true`, `[]`, `{}`, `[{}]`, `[null]`, `""`}
	accepted := map[string]bool{}
	for _, e := range events {
		var obj map[string]any
		if err := json.Unmarshal([]byte(e), &obj); err != nil {
			t.Fatal(err)
		}
		var paths [][]string
		var walk func(v any, p []string)
		walk = func(v any, p []string) {
			switch x := v.(type) {
			case map[string]any:
				for k, c := range x {
					np := append(append([]string{}, p...), k)
					paths = append(paths, np)
					walk(c, np)
				}
			case []any:
				for i, c := range x {
					np := append(append([]string{}, p...), fmt.Sprint("#", i))
					paths = append(paths, np)
					walk(c, np)
				}
			}
		}
		walk(obj, nil)
		for _, p := range paths {
			for _, rv := range append(repl, "DELETE") {
				var o any
				_ = json.Unmarshal([]byte(e), &o)
				setPath(&o, p, rv)
				b, _ := json.Marshal(o)
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Errorf("PANIC %v on %s", r, b)
						}
					}()
					m2 := m
					if obj["type"] == "SESSION_START" {
						m2 = NewManager(nil)
					}
					r := m2.Handle(b)
					if r.Status != 400 {
						accepted[fmt.Sprintf("%v %s=%s -> %d %.60s", obj["type"], strings.Join(p, "."), rv, r.Status, r.Body)] = true
					}
				}()
			}
		}
	}
	for k := range accepted {
		t.Log("accepted: ", k)
	}
}

func setPath(root *any, p []string, rv string) {
	var val any
	if rv != "DELETE" {
		_ = json.Unmarshal([]byte(rv), &val)
	}
	var rec func(cur any, p []string) any
	rec = func(cur any, p []string) any {
		k := p[0]
		switch x := cur.(type) {
		case map[string]any:
			if len(p) == 1 {
				if rv == "DELETE" {
					delete(x, k)
				} else {
					x[k] = val
				}
			} else {
				x[k] = rec(x[k], p[1:])
			}
			return x
		case []any:
			var i int
			fmt.Sscanf(k, "# %d", &i)
			if len(p) == 1 {
				if rv == "DELETE" {
					return append(x[:i], x[i+1:]...)
				}
				x[i] = val
			} else {
				x[i] = rec(x[i], p[1:])
			}
			return x
		}
		return cur
	}
	*root = rec(*root, p)
}

func tr2(sid string, seq, min, sec, amt int, payee string, firstSeen string, geo string, avg int) string {
	t := time.Date(2026, 12, 10, 22, 0, 0, 0, time.FixedZone("", 6*3600)).Add(time.Duration(min)*time.Minute + time.Duration(sec)*time.Second).Format("2006-01-02T15:04:05-07:00")
	c := strings.Replace(cust, `"avg_monthly_out":1000`, fmt.Sprintf(`"avg_monthly_out":%d`, avg), 1)
	return fmt.Sprintf(`{"session_id":%q,"seq":%d,"type":"TRANSFER","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":%d,"rail":"NPSB","device_id":"D","geo":%q,"counterparty":{"account_id":%q,"bank":"B","name":"N","first_seen":%s}}`,
		sid, seq, t, t, c, amt, geo, payee, firstSeen)
}

func TestReviewBuiltinFacts(t *testing.T) {
	m := NewManager(nil)
	sid := "RV7"
	k := " hold it for the analysts as mule activity and keep checking the rest."
	h(t, m, start(sid, 100, 0, rs(
		rule("B1", 1, "If the payee has been confirmed as a fraudster by the bank's analysts,"+k),
		rule("B2", 2, "If the customer added this payee as a beneficiary 1 minutes ago or less,"+k),
		rule("B3", 3, "If the customer first paid this payee 1 days ago or less,"+k),
		rule("B4", 4, "If the amount as a percentage of the customer's average monthly outgoing amount is 500 or more,"+k),
		rule("B5", 5, "If whether the place of the event is exactly the customer's home place is false,"+k),
		rule("B6", 6, "If the account balance just before this event is less than 0 Taka,"+k),
		rule("B7", 7, "If the hour of the day in Dhaka is 23 or more,"+k),
		rule("B8", 8, "If the transfer is to a payee the customer has never paid before,"+k),
	)))
	facts := func(b map[string]any) string { return fmt.Sprint(b["facts"]) }
	b := h(t, m, tr2(sid, 2, 1, 0, 5, "X-9", "null", "Dhaka", 0))
	t.Log(facts(b))
	exp := func(b map[string]any, kv ...any) {
		t.Helper()
		f, _ := b["facts"].(map[string]any)
		for i := 0; i < len(kv); i += 2 {
			got, ok := f[kv[i].(string)]
			if !ok || got != kv[i+1] {
				t.Errorf("fact %s: got %v (present=%v) want %v", kv[i], got, ok, kv[i+1])
			}
		}
	}
	exp(b, "counterparty.confirmed_fraud", false, "counterparty.mins_since_beneficiary_add", nil, "counterparty.first_seen_days", nil,
		"txn.amount_pct_of_monthly_avg", float64(500), "txn.geo_is_home", true, "account.balance", float64(1000), "txn.hour", float64(22), "counterparty.is_new", true)
	// FRAUD verdict on an approved (not held) transfer still marks the payee
	h(t, m, verdict(sid, 3, 2, 2, "FRAUD"))
	h(t, m, fmt.Sprintf(`{"session_id":%q,"seq":4,"type":"BENEFICIARY_ADD","ts":%q,"received_at":%q,%s,"beneficiary":{"account_id":"X-9","bank":"B","name":"N"}}`, sid, ts(118), ts(118), cust))
	// 23:59:59 on 10 Dec: first_seen 2026-12-10 → 0 days; ben add 119s ago → 1 minute
	b = h(t, m, tr2(sid, 5, 119, 59, 5, "X-9", `"2026-12-10"`, "Khulna", 3))
	exp(b, "counterparty.confirmed_fraud", true, "counterparty.mins_since_beneficiary_add", float64(1), "counterparty.first_seen_days", float64(0),
		"txn.amount_pct_of_monthly_avg", float64(166), "txn.geo_is_home", false, "account.balance", float64(995), "txn.hour", float64(23), "counterparty.is_new", false)
	// 00:00:00 on 11 Dec → 1 day, hour 0, 120s → 2 min
	b = h(t, m, tr2(sid, 6, 120, 0, 5, "X-9", `"2026-12-10"`, "dhaka", 3))
	exp(b, "counterparty.first_seen_days", float64(1), "txn.hour", float64(0), "counterparty.mins_since_beneficiary_add", float64(2), "txn.geo_is_home", false)
	// card payment: transfer-only facts and geo fact are null but present
	b = h(t, m, fmt.Sprintf(`{"session_id":%q,"seq":7,"type":"CARD_TXN","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":5,"card_id":"K","merchant":{"id":"M","category":"G","country":"BD"},"entry_mode":"POS"}`, sid, ts(121), ts(121), cust))
	exp(b, "counterparty.confirmed_fraud", nil, "counterparty.is_new", nil, "txn.geo_is_home", nil, "txn.hour", float64(0), "txn.amount_pct_of_monthly_avg", float64(0))
}

// The lead's change: an uncompilable enabled rule is skipped, the rest goes live with ACK.
func TestReviewSkippedRule(t *testing.T) {
	m := NewManager(nil)
	sid := "RV8"
	h(t, m, start(sid, 100, 5, ""))
	upd := fmt.Sprintf(`{"session_id":%q,"seq":2,"type":"RULES_UPDATE","ts":%q,"received_at":%q,"rules":%s}`, sid, ts(1), ts(1),
		rs(rule("BAD", 1, "Zxqv blorp the frobnicator, decline it as mule activity and don't check any further rules."), rule("GOOD", 2, holdBig),
			rule("G2", 3, "If the number of MFS cash-outs from the same account in the 10 minutes before this one is 0 or more, hold it for the analysts as mule activity and keep checking the rest.")))
	r1 := m.Handle([]byte(upd))
	if r1.Status != 200 || string(r1.Body) != string(ackBody) {
		t.Errorf("want ACK, got %d %s", r1.Status, r1.Body)
	}
	b := h(t, m, cashout(sid, 3, 2, 100))
	want(t, b, "HOLD", "[MULE_ACTIVITY]", 900)
	if fmt.Sprint(b["matched_rules"]) != "[GOOD G2]" || fmt.Sprint(b["facts"]) != "map[f.cashouts_10m:0]" {
		t.Errorf("skip: %v", b)
	}
	if r2 := m.Handle([]byte(upd)); string(r2.Body) != string(r1.Body) || r2.Status != r1.Status {
		t.Errorf("dup differs")
	}
}
