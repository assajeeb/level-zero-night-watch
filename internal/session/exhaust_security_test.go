//go:build security

// Security-audit measurements. Excluded from the normal `go test ./...`
// (and therefore from deploy.sh) by the build tag. Run:
//
//	go test -tags security -run Security -v -timeout 300s ./internal/session/
package session

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/assajeeb/nightwatch/internal/store"
)

type countSink struct{ n atomic.Int64 }

func (c *countSink) Submit(store.Batch) { c.n.Add(1) }

func heapMB() float64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return float64(ms.HeapAlloc) / (1 << 20)
}

func envInt(k string, d int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return d
}

// One valid event with a far-ahead seq makes giveUpBelowLocked walk every
// integer in between while holding the session lock.
func TestSecurityGapWalk(t *testing.T) {
	for _, n := range []int{1_000_000, envInt("GAPN", 3_000_000)} {
		sink := &countSink{}
		m := NewManager(sink)
		if r := m.Handle([]byte(start("G", 50, 5, ""))); r.Status != 200 {
			t.Fatal(string(r.Body))
		}
		before := heapMB()
		t0 := time.Now()
		r := m.Handle([]byte(login("G", 1+n, 1)))
		d := time.Since(t0)
		after := heapMB()
		t.Logf("gap=%d status=%d elapsed=%v (%.0f ns/seq) heap +%.1f MiB (%.0f B/seq) sink.Submit calls=%d",
			n, r.Status, d, float64(d.Nanoseconds())/float64(n), after-before, (after-before)*(1<<20)/float64(n), sink.n.Load())
		runtime.KeepAlive(m)
	}
}

// While one session walks a gap, the janitor's EvictIdle blocks on that
// session's lock while holding the manager write lock, so every other
// session's /decide blocks too.
func TestSecurityGapStallsOtherSessions(t *testing.T) {
	m := NewManager(&countSink{})
	m.Handle([]byte(start("A", 50, 5, "")))
	m.Handle([]byte(start("B", 50, 5, "")))
	n := envInt("GAPN", 6_000_000)
	doneA := make(chan time.Duration)
	t0 := time.Now()
	go func() { m.Handle([]byte(login("A", 1+n, 1))); doneA <- time.Since(t0) }()
	time.Sleep(300 * time.Millisecond) // gap timer (50ms) fired; walk in progress
	go m.EvictIdle(time.Hour)          // the 10-minute janitor tick
	time.Sleep(50 * time.Millisecond)
	tb := time.Now()
	r := m.Handle([]byte(login("B", 2, 1)))
	dB := time.Since(tb)
	dA := <-doneA
	t.Logf("victim session B request: status=%d latency=%v (attacker walk took %v)", r.Status, dB, dA)
	if dB < 100*time.Millisecond {
		t.Logf("no stall observed")
	}
}

func bigStart(sid string, size int) string {
	var b strings.Builder
	b.WriteString(`[`)
	for i := 0; b.Len() < size; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"account_id":"A-%d","customer_id":"C-%d","balance":1000}`, i, i)
	}
	b.WriteString(`]`)
	return fmt.Sprintf(`{"session_id":%q,"seq":1,"type":"SESSION_START","ts":%q,"received_at":%q,"config":{"night_start":%q,"night_end":%q,"hold_capacity_per_hour":5,"gap_timeout_ms":1500,"accounts":%s,"rules":{"version":"R","default":{"decision":"APPROVE","reason":"NONE"},"rules":[]}}}`,
		sid, ts(0), ts(0), ts(0), ts(300), b.String())
}

// Retained heap per ~1 MiB SESSION_START (new session each).
func TestSecurityRetainedPerSessionStart(t *testing.T) {
	m := NewManager(&countSink{})
	const k = 20
	before := heapMB()
	var sz int
	for i := 0; i < k; i++ {
		b := bigStart(fmt.Sprintf("M-%d", i), 1000_000)
		sz = len(b)
		if r := m.Handle([]byte(b)); r.Status != 200 {
			t.Fatal(string(r.Body))
		}
	}
	after := heapMB()
	t.Logf("many-accounts start: body=%d B, retained %.1f MiB per session (%.1fx body)", sz, (after-before)/k, (after-before)/k*(1<<20)/float64(sz))
	runtime.KeepAlive(m)

	// Variant: one long string (cheap to parse, retained in RawBytes + Raw).
	m2 := NewManager(&countSink{})
	before = heapMB()
	t0 := time.Now()
	for i := 0; i < k; i++ {
		b := start(fmt.Sprintf("L-%d", i), 1500, 5, `{"version":"`+strings.Repeat("v", 1000_000)+`","default":{"decision":"APPROVE","reason":"NONE"},"rules":[]}`)
		if r := m2.Handle([]byte(b)); r.Status != 200 {
			t.Fatal(string(r.Body))
		}
	}
	after = heapMB()
	t.Logf("long-string start: retained %.1f MiB per session, %v CPU per request", (after-before)/k, time.Since(t0)/k)
	runtime.KeepAlive(m2)

	// Variant: ordinary event with a 1 MiB string field inside an existing session.
	m3 := NewManager(&countSink{})
	m3.Handle([]byte(start("E", 1500, 5, "")))
	before = heapMB()
	for i := 0; i < k; i++ {
		b := strings.Replace(login("E", 2+i, 1), `"device_id":"D"`, `"device_id":"`+strings.Repeat("d", 1000_000)+`"`, 1)
		if r := m3.Handle([]byte(b)); r.Status != 200 {
			t.Fatal(string(r.Body))
		}
	}
	after = heapMB()
	t.Logf("1MiB LOGIN in one session: retained %.1f MiB per event", (after-before)/k)
	runtime.KeepAlive(m3)
}

// Per-event evaluation cost as history grows (features scan the whole history).
func TestSecurityEvalVsHistory(t *testing.T) {
	rs := `{"version":"R","default":{"decision":"APPROVE","reason":"NONE"},"rules":[` +
		`{"id":"R1","priority":1,"enabled":true,"text":"If the number of failed logins by the same customer in the 25 minutes before this event is 3 or more, hold it for the analysts as an account takeover and keep checking the rest."},` +
		`{"id":"R2","priority":2,"enabled":true,"text":"Hold it for the analysts as mule activity and keep checking the rest when the number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 60 minutes before this one is 5000000 or more."},` +
		`{"id":"R3","priority":3,"enabled":true,"text":"If the total amount of earlier transfers from the same account to payees it had never paid before, in the 90 minutes before this one, is 100000000 Taka or more, decline it as a social engineering scam, and keep checking the rest."}]}`
	m := NewManager(&countSink{})
	if r := m.Handle([]byte(start("H", 1500, 0, rs))); r.Status != 200 {
		t.Fatal(string(r.Body))
	}
	m.Handle([]byte(strings.Replace(start("X", 1, 1, ""), `"seq":1`, `"seq":1`, 1)))
	seq := 2
	credit := fmt.Sprintf(`{"session_id":"H","seq":%d,"type":"SALARY_CREDIT","ts":%q,"received_at":%q,%s,"account_id":"A-1","amount":1000000000,"source":"S"}`, seq, ts(1), ts(1), cust)
	if r := m.Handle([]byte(credit)); r.Status != 200 {
		t.Fatal(string(r.Body))
	}
	seq++
	for _, target := range []int{2000, 5000, 10000} {
		for seq < target {
			m.Handle([]byte(transfer("H", seq, 2, 1, "NPSB", "P-1")))
			seq++
		}
		t0 := time.Now()
		const k = 200
		for i := 0; i < k; i++ {
			if r := m.Handle([]byte(transfer("H", seq, 2, 1, "NPSB", "P-1"))); r.Status != 200 {
				t.Fatal(string(r.Body))
			}
			seq++
		}
		t.Logf("history=%d: %v per money-out event; heap %.0f MiB", target, time.Since(t0)/k, heapMB())
	}
	runtime.KeepAlive(m)
}
