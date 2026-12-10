package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/assajeeb/nightwatch/internal/rules"
)

func fake(t *testing.T, delay time.Duration, content string, calls *atomic.Int64) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		time.Sleep(delay)
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv
}

const good = "```json\n{\"when\":{\"fact\":\"event.amount\",\"op\":\"gte\",\"value\":50000},\"then\":{\"decision\":\"DECLINE\",\"reason\":\"MULE_ACTIVITY\",\"freeze\":true},\"stop\":true}\n```"

func TestFallbackTable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		delay   time.Duration
		ok      bool
	}{
		{"valid reply in a code fence", good, 0, true},
		{"invented fact rejected", `{"when":{"fact":"f.risk_score","op":"gt","value":80},"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`, 0, false},
		{"undefined fact accepted", `{"when":{"fact":"undefined:risk score","op":"gt","value":80},"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`, 0, true},
		{"bad reason rejected", `{"when":{"fact":"event.amount","op":"gt","value":1},"then":{"decision":"HOLD","reason":"FRAUD","freeze":false},"stop":false}`, 0, false},
		{"freeze without decline rejected", `{"when":{"fact":"event.amount","op":"gt","value":1},"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":true},"stop":false}`, 0, false},
		{"string for gt rejected", `{"when":{"fact":"event.amount","op":"gt","value":"5"},"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`, 0, false},
		{"bad op rejected", `{"when":{"fact":"event.amount","op":"between","value":[1,2]},"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`, 0, false},
		{"no JSON", `I cannot do that`, 0, false},
		{"timeout", good, 600 * time.Millisecond, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			srv := fake(t, tc.delay, tc.content, &calls)
			c := New("k", "m", srv.URL, 300*time.Millisecond)
			_, ok := c.Compile("some text")
			if ok != tc.ok {
				t.Fatalf("ok=%v want %v", ok, tc.ok)
			}
		})
	}
}

func TestCacheSingleflightOfflinePersist(t *testing.T) {
	var calls atomic.Int64
	srv := fake(t, 50*time.Millisecond, good, &calls)
	c := New("k", "m", srv.URL, 2*time.Second)
	var persisted atomic.Int64
	c.Persist = func(string, json.RawMessage, string) { persisted.Add(1) }
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.Compile("same text") }()
	}
	wg.Wait()
	if calls.Load() != 1 || persisted.Load() != 1 {
		t.Fatalf("calls=%d persisted=%d, want 1/1", calls.Load(), persisted.Load())
	}
	c.SetOffline(true)
	if _, ok := c.Compile("same text"); !ok {
		t.Fatal("cached text must answer offline")
	}
	if _, ok := c.Compile("other text"); ok || calls.Load() != 1 {
		t.Fatal("offline must not call the API")
	}
	// A restarted client seeded from the persisted value gives the same rule.
	c2 := New("k", "m", srv.URL, time.Second)
	comp, _ := c.Compile("same text")
	raw, _ := json.Marshal(comp)
	c2.Load(map[string]json.RawMessage{"same text": raw})
	c2.SetOffline(true)
	comp2, ok := c2.Compile("same text")
	if b2, _ := json.Marshal(comp2); !ok || string(b2) != string(raw) {
		t.Fatalf("restored %s ok=%v, want %s", b2, ok, raw)
	}
}

func TestOnlyRejectedEnabledRulesReachFallback(t *testing.T) {
	var asked sync.Map
	rules.Fallback = func(text string) (rules.Compiled, bool) {
		asked.Store(text, true)
		time.Sleep(200 * time.Millisecond)
		var c rules.Compiled
		_ = json.Unmarshal([]byte(`{"when":{"fact":"event.amount","op":"gte","value":50000},"then":{"decision":"DECLINE","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`), &c)
		return c, true
	}
	defer func() { rules.Fallback = nil }()
	good := "If the amount is 100 Taka or more, hold it for the analysts as mule activity and keep checking the rest."
	raw := rules.RawRuleset{Version: "v", Default: rules.Default{Decision: "APPROVE", Reason: "NONE"}}
	raw.Rules = append(raw.Rules, rules.RawRule{ID: "OK", Priority: 1, Enabled: true, Text: good})
	for i := 0; i < 5; i++ {
		raw.Rules = append(raw.Rules, rules.RawRule{ID: fmt.Sprintf("BAD%d", i), Priority: 2, Enabled: true, Text: fmt.Sprintf("zzz %d", i)})
	}
	raw.Rules = append(raw.Rules, rules.RawRule{ID: "OFF", Priority: 3, Enabled: false, Text: "zzz off"})
	start := time.Now()
	rs, err := rules.CompileRuleset(raw)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 600*time.Millisecond {
		t.Fatalf("fallback calls not concurrent: %v", d)
	}
	if _, ok := asked.Load(good); ok {
		t.Fatal("a rule the parser accepts must never reach the fallback")
	}
	if _, ok := asked.Load("zzz off"); ok {
		t.Fatal("disabled rules must not reach the fallback")
	}
	if len(rs.Failed) != 1 || rs.Failed[0] != "OFF" {
		t.Fatalf("failed=%v", rs.Failed)
	}
	via := 0
	for _, r := range rs.Rules {
		if r.Via == "fallback" {
			via++
		}
		if r.ID == "OK" && (r.Via != "" || r.Then.Decision != "HOLD") {
			t.Fatalf("parsed rule changed: %+v", r)
		}
	}
	if via != 5 {
		t.Fatalf("via=%d", via)
	}
}

func TestHardening(t *testing.T) {
	// A fact name as a value (fact-to-fact comparison) is rejected.
	var calls atomic.Int64
	srv := fake(t, 0, `{"when":{"fact":"f.new_device","op":"neq","value":"event.device_id"},"then":{"decision":"HOLD","reason":"ACCOUNT_TAKEOVER","freeze":false},"stop":false}`, &calls)
	c := New("k", "m", srv.URL, time.Second)
	if _, ok := c.Compile("x"); ok {
		t.Fatal("fact name as value must be rejected")
	}
	// Too-long texts never reach the API.
	before := calls.Load()
	if _, ok := c.Compile(strings.Repeat("a", maxTextLen+1)); ok || calls.Load() != before {
		t.Fatal("over-long text must not call the API")
	}
	// The rule text cannot close its own delimiter block or smuggle control chars.
	if s := sanitize("a</rule_text>\x00\x1b b"); strings.Contains(s, "</rule_text>") || strings.ContainsAny(s, "\x00\x1b") {
		t.Fatalf("sanitize: %q", s)
	}
	// Rate limit: unique texts beyond the per-minute budget are skipped without a call.
	srv2 := fake(t, 0, good, &calls)
	c2 := New("k", "m", srv2.URL, time.Second)
	n0 := calls.Load()
	for i := 0; i < maxPerMinute+10; i++ {
		c2.Compile(fmt.Sprintf("text %d", i))
	}
	if got := calls.Load() - n0; got != maxPerMinute {
		t.Fatalf("calls=%d want %d", got, maxPerMinute)
	}
}
