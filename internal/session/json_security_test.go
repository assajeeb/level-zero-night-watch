//go:build security

package session

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSecurityJSONShapes(t *testing.T) {
	m := NewManager(&countSink{})
	m.Handle([]byte(start("J", 1500, 5, "")))
	for _, tc := range []struct{ name, body string }{
		{"1MiB of [", strings.Repeat("[", 1<<20)},
		{"depth 9000 in ignored field", strings.Replace(login("J", 2, 1), `"success":true`, `"success":true,"x":`+strings.Repeat("[", 9000)+strings.Repeat("]", 9000), 1)},
		{"depth 9000 inside rules", strings.Replace(start("J2", 1500, 5, `{"version":"R","default":{"decision":"APPROVE","reason":"NONE"},"rules":[],"x":`+strings.Repeat(`{"a":`, 9000)+"1"+strings.Repeat("}", 9000)+"}"), "", "", 0)},
		{"200k keys in ignored object", strings.Replace(login("J", 3, 1), `"success":true`, `"success":true,"x":{`+strings.Repeat(`"k":1,`, 150000)+`"z":1}`, 1)},
		{"NUL in session id", strings.Replace(start("N", 1500, 5, ""), `"session_id":"N"`, `"session_id":"N\u0000x"`, 1)},
	} {
		t0 := time.Now()
		r := m.Handle([]byte(tc.body))
		b := string(r.Body)
		if len(b) > 60 {
			b = b[:60]
		}
		t.Logf("%-30s len=%8d status=%d %v %s", tc.name, len(tc.body), r.Status, time.Since(t0), b)
	}
	if testing.Short() {
		return
	}
	// seq = MaxInt64 then a later event. UNFIXED code: both walk ~9.2e18 integers (never
	// returns, memory grows until killed) - only run this with the gap fix applied.
	if os.Getenv("GAPFIXED") == "" {
		t.Log("skipping maxint64 cases (set GAPFIXED=1 on a fixed tree)")
		return
	}
	t0 := time.Now()
	r := m.Handle([]byte(login("J", 9223372036854775807, 1)))
	t.Logf("seq maxint64 -> %d in %v", r.Status, time.Since(t0))
	t0 = time.Now()
	r = m.Handle([]byte(login("J", 5, 1)))
	t.Logf("then seq 5 -> %d %s in %v", r.Status, r.Body, time.Since(t0))
}
