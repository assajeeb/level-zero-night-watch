package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/assajeeb/nightwatch/internal/api"
	"github.com/assajeeb/nightwatch/internal/session"
	"github.com/assajeeb/nightwatch/internal/store"
)

// Load test: 10 nights in parallel, each with bursts of 30 concurrent,
// shuffled (out-of-order) requests on 3 accounts. The ruleset is empty
// (default APPROVE), so the expected answer of every money event follows
// from plain arithmetic applied in seq order.

const (
	loadNights     = 10
	loadBursts     = 3
	loadBurstSize  = 30
	loadDupsPerBur = 6
)

type loadAcct struct {
	id, cust string
	bal      int64
}

type loadReply struct {
	status  int
	body    map[string]any
	raw     []byte
	elapsed time.Duration
	err     error
}

type loadExp struct {
	decision string
	reason   string
	bal      *int64 // nil for non-money events
}

func loadTS(base time.Time, seq int) string {
	return base.Add(time.Duration(seq) * 7 * time.Second).Format("2006-01-02T15:04:05-07:00")
}

func customer(id string) map[string]any {
	return map[string]any{"id": id, "segment": "SALARIED", "age_band": "26-35", "account_age_days": 1000,
		"last_active_days": 1, "avg_monthly_out": 30000, "home_geo": "Dhaka"}
}

// postJSON posts one event. A transport error (on macOS ~300 simultaneous
// dials overflow the loopback listen backlog and get "connection reset") is
// retried: resending is safe because a repeat of the same payload must get
// the identical stored answer. elapsed covers all attempts.
func postJSON(client *http.Client, url string, ev map[string]any) loadReply {
	b, _ := json.Marshal(ev)
	start := time.Now()
	var resp *http.Response
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		resp, err = client.Post(url+"/decide", "application/json", bytes.NewReader(b))
		if err == nil {
			break
		}
		time.Sleep(time.Duration(5+attempt*10) * time.Millisecond)
	}
	if err != nil {
		return loadReply{err: err, elapsed: time.Since(start)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	r := loadReply{status: resp.StatusCode, raw: raw, elapsed: time.Since(start), err: err}
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		r.err = dec.Decode(&r.body)
	}
	return r
}

func TestLoadParallelNights(t *testing.T) {
	srv := httptest.NewServer(api.NewHandler(session.NewManager(store.NopSink{})))
	defer srv.Close()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 400, MaxConnsPerHost: 0}}

	var wg sync.WaitGroup
	for n := 0; n < loadNights; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			runLoadNight(t, client, srv.URL, n)
		}(n)
	}
	wg.Wait()
}

func runLoadNight(t *testing.T, client *http.Client, url string, n int) {
	rng := rand.New(rand.NewSource(int64(1000 + n)))
	sid := fmt.Sprintf("LOAD-%02d-%d", n, time.Now().UnixNano())
	base := time.Date(2026, 12, 10, 22, 0, 0, 0, time.FixedZone("BDT", 6*3600))
	accts := []*loadAcct{{"A-1", "C-1", 40000}, {"A-2", "C-2", 25000}, {"A-3", "C-3", 10000}}
	byID := map[string]*loadAcct{}
	cfgAccts := []any{}
	for _, a := range accts {
		byID[a.id] = a
		cfgAccts = append(cfgAccts, map[string]any{"account_id": a.id, "customer_id": a.cust, "balance": a.bal})
	}
	errorf := func(format string, args ...any) { t.Errorf("night %d: "+format, append([]any{n}, args...)...) }

	start := map[string]any{"session_id": sid, "seq": 1, "type": "SESSION_START", "ts": loadTS(base, 1), "received_at": loadTS(base, 1),
		"config": map[string]any{"night_start": loadTS(base, 0), "night_end": loadTS(base, 5000), "hold_capacity_per_hour": 5,
			"gap_timeout_ms": 1500, "accounts": cfgAccts,
			"rules": map[string]any{"version": "R-load", "default": map[string]any{"decision": "APPROVE", "reason": "NONE"}, "rules": []any{}}}}
	if r := postJSON(client, url, start); r.err != nil || r.status != 200 {
		errorf("SESSION_START: status %d err %v body %s", r.status, r.err, r.raw)
		return
	}

	seq := 1
	mkEvent := func() (map[string]any, loadExp) {
		seq++
		a := accts[rng.Intn(len(accts))]
		ev := map[string]any{"session_id": sid, "seq": seq, "ts": loadTS(base, seq), "received_at": loadTS(base, seq+1),
			"customer": customer(a.cust)}
		amount := int64(100 + rng.Intn(80)*100)
		out := func() loadExp {
			if a.bal < amount {
				b := a.bal
				return loadExp{"DECLINE", "INSUFFICIENT_FUNDS", &b}
			}
			a.bal -= amount
			b := a.bal
			return loadExp{"APPROVE", "NONE", &b}
		}
		switch k := rng.Intn(10); k {
		case 0:
			ev["type"] = "LOGIN"
			ev["device_id"], ev["geo"], ev["success"] = "D-1", "Dhaka", rng.Intn(2) == 0
			return ev, loadExp{"ACK", "NONE", nil}
		case 1, 2:
			ev["type"] = map[bool]string{true: "SALARY_CREDIT", false: "REMITTANCE_IN"}[k == 1]
			ev["account_id"], ev["amount"] = a.id, amount
			if k == 1 {
				ev["source"] = "Acme"
			} else {
				ev["source_country"] = "AE"
			}
			a.bal += amount
			b := a.bal
			return ev, loadExp{"APPROVE", "NONE", &b}
		case 3, 4:
			// INTERNAL transfer to another account of the night
			to := accts[(indexOf(accts, a)+1+rng.Intn(len(accts)-1))%len(accts)]
			ev["type"], ev["account_id"], ev["amount"], ev["rail"] = "TRANSFER", a.id, amount, "INTERNAL"
			ev["device_id"], ev["geo"] = "D-1", "Dhaka"
			ev["counterparty"] = map[string]any{"account_id": to.id, "bank": "Byte City Bank", "name": "x", "first_seen": nil}
			e := out()
			if e.decision == "APPROVE" {
				to.bal += amount
			}
			return ev, e
		case 5:
			ev["type"], ev["account_id"], ev["amount"], ev["rail"] = "TRANSFER", a.id, amount, "NPSB"
			ev["device_id"], ev["geo"] = "D-1", "Dhaka"
			ev["counterparty"] = map[string]any{"account_id": "X-9", "bank": "Other", "name": "y", "first_seen": "2026-01-01"}
			return ev, out()
		case 6, 7:
			ev["type"], ev["account_id"], ev["amount"], ev["agent_id"], ev["geo"] = "MFS_CASHOUT", a.id, amount, "AG-1", "Dhaka"
			return ev, out()
		case 8:
			ev["type"], ev["account_id"], ev["amount"], ev["card_id"], ev["entry_mode"] = "CARD_TXN", a.id, amount, "K-"+a.id, "POS"
			ev["merchant"] = map[string]any{"id": "M-1", "category": "GROCERY", "country": "BD"}
			return ev, out()
		default:
			ev["type"], ev["account_id"], ev["amount"], ev["biller_category"] = "BILL_PAY", a.id, amount, "GAS"
			return ev, out()
		}
	}

	check := func(label string, ev map[string]any, e loadExp, r loadReply) {
		if r.err != nil {
			errorf("%s seq %v: transport/decode error %v (%dms)", label, ev["seq"], r.err, r.elapsed.Milliseconds())
			return
		}
		if r.elapsed >= 8*time.Second {
			errorf("%s seq %v: answered in %v (>= 8s)", label, ev["seq"], r.elapsed)
		}
		if r.status != 200 {
			errorf("%s seq %v (%v): status %d body %s (a 409 here means the gap timer fired during a burst)", label, ev["seq"], ev["type"], r.status, r.raw)
			return
		}
		if r.body["decision"] != e.decision {
			errorf("%s seq %v (%v): decision %v want %v; body %s", label, ev["seq"], ev["type"], r.body["decision"], e.decision, r.raw)
		}
		if rc, _ := r.body["reason_codes"].([]any); len(rc) != 1 || rc[0] != e.reason {
			errorf("%s seq %v: reason_codes %v want [%s]", label, ev["seq"], r.body["reason_codes"], e.reason)
		}
		if e.bal != nil {
			num, ok := r.body["balance_after"].(json.Number)
			got, err := num.Int64()
			if !ok || err != nil {
				errorf("%s seq %v: balance_after %v not an integer", label, ev["seq"], r.body["balance_after"])
			} else {
				if got < 0 {
					errorf("%s seq %v: NEGATIVE balance_after %d", label, ev["seq"], got)
				}
				if got != *e.bal {
					errorf("%s seq %v (%v %v): balance_after %d want %d", label, ev["seq"], ev["type"], ev["account_id"], got, *e.bal)
				}
			}
		}
	}

	for b := 0; b < loadBursts; b++ {
		evs := make([]map[string]any, loadBurstSize)
		exps := make([]loadExp, loadBurstSize)
		for i := range evs {
			evs[i], exps[i] = mkEvent()
		}
		order := rng.Perm(loadBurstSize)
		replies := make([]loadReply, loadBurstSize)
		gate := make(chan struct{})
		var wg sync.WaitGroup
		for _, i := range order {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-gate
				replies[i] = postJSON(client, url, evs[i])
			}(i)
		}
		close(gate)
		wg.Wait()
		for i := range evs {
			check(fmt.Sprintf("burst %d", b), evs[i], exps[i], replies[i])
		}

		// Duplicates, sent concurrently: identical bodies to the first answers.
		dups := rng.Perm(loadBurstSize)[:loadDupsPerBur]
		dupReplies := make([]loadReply, len(dups))
		gate = make(chan struct{})
		for k, i := range dups {
			wg.Add(1)
			go func(k, i int) {
				defer wg.Done()
				<-gate
				ev := map[string]any{}
				for key, v := range evs[i] {
					ev[key] = v
				}
				ev["received_at"] = loadTS(base, 9000) // received_at differs: still the same payload
				dupReplies[k] = postJSON(client, url, ev)
			}(k, i)
		}
		close(gate)
		wg.Wait()
		for k, i := range dups {
			r := dupReplies[k]
			if r.err != nil || r.status != replies[i].status || !reflect.DeepEqual(r.body, replies[i].body) {
				errorf("burst %d duplicate of seq %v: got %d %s, first answer %d %s (err %v)", b, evs[i]["seq"], r.status, r.raw, replies[i].status, replies[i].raw, r.err)
			}
			if r.elapsed >= 8*time.Second {
				errorf("duplicate seq %v answered in %v", evs[i]["seq"], r.elapsed)
			}
		}
	}

	// Final balances: credit 1 Taka to each account, balance_after - 1 is the final balance.
	for _, a := range accts {
		seq++
		ev := map[string]any{"session_id": sid, "seq": seq, "type": "REMITTANCE_IN", "ts": loadTS(base, seq), "received_at": loadTS(base, seq),
			"customer": customer(a.cust), "account_id": a.id, "amount": 1, "source_country": "MY"}
		a.bal++
		bal := a.bal
		check("final", ev, loadExp{"APPROVE", "NONE", &bal}, postJSON(client, url, ev))
	}
	seq++
	end := map[string]any{"session_id": sid, "seq": seq, "type": "SESSION_END", "ts": loadTS(base, seq), "received_at": loadTS(base, seq)}
	check("end", end, loadExp{"ACK", "NONE", nil}, postJSON(client, url, end))
}

func indexOf(as []*loadAcct, a *loadAcct) int {
	for i, x := range as {
		if x == a {
			return i
		}
	}
	return -1
}
