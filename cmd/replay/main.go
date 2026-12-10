// Command replay sends Night Watch night files to a running service (or an
// in-process handler with -inproc) and compares every response with the
// expected status and body.
//
//	go run ./cmd/replay -url http://localhost:8080 [-v] testdata/nights/*.json
//	go run ./cmd/replay -inproc testdata/nights/*.json
//
// Night file format: {night, waves, deliveries:[{event, wave, block?, status, body}]}
// plus these replay extensions on a delivery:
//
//	sleep_before_ms   wait this long before sending (late copies of dropped events)
//	raw_body          string sent verbatim instead of event (MALFORMED_JSON tests)
//	drop              true: documented but never sent (a lost event)
//	concurrent_group  consecutive deliveries with the same value are sent at once
//	forbid_facts      fact names that must NOT appear in the response facts
//	_note, _compiled  documentation only
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"
)

// inprocHandler is set by inproc.go when the service packages are built in.
var inprocHandler func() http.Handler

type delivery struct {
	Event           json.RawMessage `json:"event"`
	Wave            string          `json:"wave"`
	Block           *int            `json:"block"`
	Status          int             `json:"status"`
	Body            json.RawMessage `json:"body"`
	SleepBeforeMS   int             `json:"sleep_before_ms"`
	RawBody         *string         `json:"raw_body"`
	Drop            bool            `json:"drop"`
	ConcurrentGroup json.RawMessage `json:"concurrent_group"`
	ForbidFacts     []string        `json:"forbid_facts"`
	Note            string          `json:"_note"`
}

type night struct {
	Night      string     `json:"night"`
	Comment    string     `json:"_comment"`
	Deliveries []delivery `json:"deliveries"`
}

type result struct {
	status  int
	body    []byte
	err     error
	elapsed time.Duration
}

type runner struct {
	client  *http.Client
	baseURL string
	verbose bool
}

var moneyTypes = map[string]bool{
	"TRANSFER": true, "MFS_CASHOUT": true, "CARD_TXN": true, "BILL_PAY": true,
	"SALARY_CREDIT": true, "REMITTANCE_IN": true,
}

func main() {
	url := flag.String("url", "http://localhost:8080", "base URL of the service")
	inproc := flag.Bool("inproc", false, "run the handler in-process via httptest")
	verbose := flag.Bool("v", false, "verbose: print every delivery")
	flag.Parse()
	files := flag.Args()
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "usage: replay [-url URL | -inproc] [-v] night.json ...")
		os.Exit(2)
	}
	sort.Strings(files)

	r := &runner{client: &http.Client{Timeout: 8500 * time.Millisecond}, baseURL: strings.TrimRight(*url, "/"), verbose: *verbose}
	if *inproc {
		if inprocHandler == nil {
			fmt.Fprintln(os.Stderr, "-inproc not available: build without the service packages (see inproc.go build tag)")
			os.Exit(2)
		}
		base, closeFn := startInproc(inprocHandler())
		defer closeFn()
		r.baseURL = base
	}

	type nightRes struct {
		name             string
		checks, failures int
		warnings         int
		lines            []string
	}
	results := make([]nightRes, len(files))
	var wg sync.WaitGroup
	// Nights run in parallel, as the grader does.
	for i, f := range files {
		wg.Add(1)
		go func(i int, f string) {
			defer wg.Done()
			c, fl, w, lines := r.runNight(f)
			results[i] = nightRes{filepath.Base(f), c, fl, w, lines}
		}(i, f)
	}
	wg.Wait()

	anyFail := false
	for _, res := range results {
		for _, l := range res.lines {
			fmt.Println(l)
		}
	}
	fmt.Println("==================== SUMMARY ====================")
	for _, res := range results {
		st := "PASS"
		if res.failures > 0 {
			st = "FAIL"
			anyFail = true
		}
		fmt.Printf("%-4s %-45s checks=%-4d failed=%-3d warnings=%d\n", st, res.name, res.checks, res.failures, res.warnings)
	}
	if anyFail {
		os.Exit(1)
	}
}

func randSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// rewrite sets session_id to session_id + "-" + suffix (if present and a string).
func rewrite(raw json.RawMessage, suffix string) ([]byte, string, string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, "", "", err
	}
	if s, ok := m["session_id"].(string); ok {
		m["session_id"] = s + "-" + suffix
	}
	typ, _ := m["type"].(string)
	seq := fmt.Sprint(m["seq"])
	b, err := json.Marshal(m)
	return b, typ, seq, err
}

func (r *runner) post(body []byte) result {
	start := time.Now()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, r.baseURL+"/decide", bytes.NewReader(body))
	if err != nil {
		return result{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return result{err: err, elapsed: time.Since(start)}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return result{status: resp.StatusCode, body: b, err: err, elapsed: time.Since(start)}
}

type prepared struct {
	idx   int
	d     delivery
	body  []byte
	typ   string
	seq   string
	label string
}

func (r *runner) runNight(file string) (checks, failures, warnings int, lines []string) {
	logf := func(format string, a ...any) { lines = append(lines, fmt.Sprintf(format, a...)) }
	data, err := os.ReadFile(file)
	if err != nil {
		logf("FAIL %s: %v", file, err)
		return 1, 1, 0, lines
	}
	var n night
	if err := json.Unmarshal(data, &n); err != nil {
		logf("FAIL %s: bad night file: %v", file, err)
		return 1, 1, 0, lines
	}
	suffix := randSuffix()
	logf("---- %s (%s) suffix=%s", filepath.Base(file), n.Night, suffix)
	if n.Comment != "" && r.verbose {
		logf("     %s", n.Comment)
	}

	preps := make([]prepared, 0, len(n.Deliveries))
	for i, d := range n.Deliveries {
		p := prepared{idx: i, d: d}
		if d.RawBody != nil {
			p.body = []byte(*d.RawBody)
			p.typ, p.seq = "RAW", "?"
		} else {
			b, typ, seq, err := rewrite(d.Event, suffix)
			if err != nil {
				logf("FAIL delivery #%d: cannot parse event: %v", i, err)
				return 1, 1, 0, lines
			}
			p.body, p.typ, p.seq = b, typ, seq
		}
		p.label = fmt.Sprintf("#%d seq=%s %s", i, p.seq, p.typ)
		preps = append(preps, p)
	}

	check := func(p prepared, res result) {
		c, f, w, ls := compare(p, res)
		checks += c
		failures += f
		warnings += w
		if f > 0 || w > 0 || r.verbose {
			st := "ok  "
			if f > 0 {
				st = "FAIL"
			} else if w > 0 {
				st = "warn"
			}
			logf("  %s %s -> %d (%dms)", st, p.label, res.status, res.elapsed.Milliseconds())
			if p.d.Note != "" && f > 0 {
				logf("        note: %s", p.d.Note)
			}
			for _, l := range ls {
				logf("        %s", l)
			}
			if f > 0 || r.verbose {
				logf("        actual: %s", strings.TrimSpace(string(res.body)))
			}
		}
	}

	i := 0
	for i < len(preps) {
		p := preps[i]
		if p.d.Drop {
			if r.verbose {
				logf("  drop %s (not sent)", p.label)
			}
			i++
			continue
		}
		// Collect a concurrent group: ooo deliveries with the same block, or
		// deliveries sharing concurrent_group.
		j := i + 1
		mode := ""
		if len(p.d.ConcurrentGroup) > 0 && string(p.d.ConcurrentGroup) != "null" {
			mode = "burst"
			for j < len(preps) && string(preps[j].d.ConcurrentGroup) == string(p.d.ConcurrentGroup) {
				j++
			}
		} else if p.d.Wave == "ooo" {
			mode = "ooo"
			for j < len(preps) && preps[j].d.Wave == "ooo" && sameBlock(preps[j].d.Block, p.d.Block) && len(preps[j].d.ConcurrentGroup) == 0 {
				j++
			}
		}
		group := preps[i:j]
		if p.d.SleepBeforeMS > 0 {
			time.Sleep(time.Duration(p.d.SleepBeforeMS) * time.Millisecond)
		}
		if mode == "" {
			check(p, r.post(p.body))
			i = j
			continue
		}
		results := make([]result, len(group))
		var wg sync.WaitGroup
		for k, g := range group {
			if g.d.Drop {
				continue
			}
			if k > 0 && mode == "ooo" {
				time.Sleep(20 * time.Millisecond)
			}
			if k > 0 && g.d.SleepBeforeMS > 0 {
				time.Sleep(time.Duration(g.d.SleepBeforeMS) * time.Millisecond)
			}
			wg.Add(1)
			go func(k int, g prepared) {
				defer wg.Done()
				results[k] = r.post(g.body)
			}(k, g)
		}
		wg.Wait()
		for k, g := range group {
			if g.d.Drop {
				if r.verbose {
					logf("  drop %s (not sent)", g.label)
				}
				continue
			}
			check(g, results[k])
		}
		i = j
	}
	return checks, failures, warnings, lines
}

func sameBlock(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// ---------------------------------------------------------------- compare

func decodeAny(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

func compare(p prepared, res result) (checks, failures, warnings int, lines []string) {
	fail := func(format string, a ...any) {
		failures++
		lines = append(lines, "DIFF "+fmt.Sprintf(format, a...))
	}
	warn := func(format string, a ...any) {
		warnings++
		lines = append(lines, "warn "+fmt.Sprintf(format, a...))
	}
	checks++
	if res.err != nil {
		var ne interface{ Timeout() bool }
		if errors.As(res.err, &ne) && ne.Timeout() {
			fail("TIMEOUT after %dms (limit 8000ms)", res.elapsed.Milliseconds())
		} else {
			fail("transport error: %v", res.err)
		}
		return
	}
	if res.elapsed > 8*time.Second {
		fail("answered in %dms, over the 8s limit", res.elapsed.Milliseconds())
	}
	if res.status != p.d.Status {
		if res.status == 422 {
			fail("status 422 (ruleset failed to compile), want %d", p.d.Status)
		} else {
			fail("status %d, want %d", res.status, p.d.Status)
		}
		return
	}
	expV, err := decodeAny(p.d.Body)
	if err != nil {
		fail("bad expected body: %v", err)
		return
	}
	exp, _ := expV.(map[string]any)
	actV, err := decodeAny(res.body)
	if err != nil {
		fail("response body is not JSON: %v", err)
		return
	}
	act, ok := actV.(map[string]any)
	if !ok {
		fail("response body is not a JSON object")
		return
	}
	if p.d.Status != 200 {
		checks++
		if !jsonEq(act["error"], exp["error"]) {
			fail("error = %s, want %s", show(act["error"]), show(exp["error"]))
		}
		return
	}
	for _, k := range []string{"decision", "reason_codes", "matched_rules", "actions"} {
		checks++
		if !jsonEq(act[k], exp[k]) {
			fail("%s = %s, want %s", k, show(act[k]), show(exp[k]))
		}
	}
	checks++
	if !jsonEq(act["balance_after"], exp["balance_after"]) { // absent == null
		fail("balance_after = %s, want %s", show(act["balance_after"]), show(exp["balance_after"]))
	}
	if ef, ok := exp["facts"].(map[string]any); ok {
		af, aok := act["facts"].(map[string]any)
		if !aok && act["facts"] != nil {
			fail("facts is not an object: %s", show(act["facts"]))
		}
		keys := make([]string, 0, len(ef))
		for k := range ef {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			checks++
			av, present := af[k]
			if !present {
				fail("facts[%s] absent, want %s", k, show(ef[k]))
				continue
			}
			if !jsonEq(av, ef[k]) {
				fail("facts[%s] = %s, want %s", k, show(av), show(ef[k]))
			}
		}
		extra := []string{}
		for k := range af {
			if _, ok := ef[k]; !ok {
				extra = append(extra, k)
			}
		}
		sort.Strings(extra)
		for _, k := range extra {
			if strings.HasPrefix(k, "event.") {
				checks++
				fail("facts echoes event field %s (spec: do not echo event.* fields)", k)
			} else {
				warn("extra fact %s = %s", k, show(af[k]))
			}
		}
	}
	if af, ok := act["facts"].(map[string]any); ok {
		for _, k := range p.d.ForbidFacts {
			checks++
			if _, present := af[k]; present {
				fail("facts contains forbidden key %s = %s", k, show(af[k]))
			}
		}
	}
	if moneyTypes[p.typ] {
		checks++
		if s, ok := act["explanation"].(string); !ok || strings.TrimSpace(s) == "" {
			fail("explanation missing or empty on a money event")
		}
	}
	return
}

func show(v any) string {
	if v == nil {
		return "null/absent"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// jsonEq compares decoded JSON values; numbers compare as integers when both
// are integers, booleans are never numbers.
func jsonEq(a, b any) bool {
	switch av := a.(type) {
	case nil:
		return b == nil
	case json.Number:
		bv, ok := b.(json.Number)
		if !ok {
			return false
		}
		ai, aerr := bigInt(av)
		bi, berr := bigInt(bv)
		if aerr == nil && berr == nil {
			return ai.Cmp(bi) == 0
		}
		return av.String() == bv.String()
	case string, bool:
		return a == b
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonEq(av[i], bv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, x := range av {
			y, ok := bv[k]
			if !ok || !jsonEq(x, y) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func bigInt(n json.Number) (*big.Int, error) {
	s := n.String()
	if i, ok := new(big.Int).SetString(s, 10); ok {
		return i, nil
	}
	// accept 15000.0 style integers
	f, ok := new(big.Float).SetString(s)
	if !ok {
		return nil, fmt.Errorf("not a number")
	}
	if !f.IsInt() {
		return nil, fmt.Errorf("not an integer")
	}
	i, _ := f.Int(nil)
	return i, nil
}

func startInproc(h http.Handler) (string, func()) {
	srv := httptest.NewServer(h)
	return srv.URL, srv.Close
}
