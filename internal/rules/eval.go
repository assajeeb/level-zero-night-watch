package rules

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"
)

// Lookup returns a fact's value in the normalised value space
// (nil = missing/null, bool, int64, float64, string, []any, map[string]any).
type Lookup func(fact string) any

// Result is the outcome of evaluating a ruleset on one event (pipeline step 4).
type Result struct {
	Decision string
	Reasons  []string
	Matched  []string
	Freeze   bool // a matched DECLINE rule had freeze:true
}

var severity = map[string]int{Approve: 0, Hold: 1, Decline: 2}

// Evaluate runs the enabled rules in order (priority asc, id code-point asc).
//
// Combination of several matches (the spec is silent; documented decision):
// final decision = strictest matched decision (DECLINE > HOLD > APPROVE);
// reasons = matched rules' reasons in evaluation order, de-duplicated, NONE
// dropped unless it is the only reason. No match → the ruleset default.
func Evaluate(rs *Ruleset, get Lookup) Result {
	res := Result{Matched: []string{}}
	if rs == nil {
		return res
	}
	var decision string
	var hits []*CompiledRule
	for i := range rs.Rules {
		r := &rs.Rules[i]
		if !r.Enabled {
			continue
		}
		if !EvalCond(r.When, get) {
			continue
		}
		res.Matched = append(res.Matched, r.ID)
		hits = append(hits, r)
		if decision == "" || severity[r.Then.Decision] > severity[decision] {
			decision = r.Then.Decision
		}
		if r.Then.Decision == Decline && r.Then.Freeze {
			res.Freeze = true
		}
		if r.Stop {
			break
		}
	}
	if decision == "" {
		res.Decision = rs.Default.Decision
		res.Reasons = []string{rs.Default.Reason}
		return res
	}
	res.Decision = decision
	// Organiser clarification (10 Dec): reason_codes holds the reasons of the
	// matched rules whose decision is the winning decision only, in
	// evaluation order, de-duplicated; NONE only when it is the sole reason.
	seen := map[string]bool{}
	var out []string
	for _, r := range hits {
		if r.Then.Decision != decision || r.Then.Reason == "NONE" || seen[r.Then.Reason] {
			continue
		}
		seen[r.Then.Reason] = true
		out = append(out, r.Then.Reason)
	}
	if len(out) == 0 {
		out = []string{"NONE"}
	}
	res.Reasons = out
	return res
}

// EvalCond evaluates a condition. Never errors: anything odd is false.
func EvalCond(c Cond, get Lookup) bool {
	switch c.Kind {
	case KindAll:
		for _, k := range c.Kids {
			if !EvalCond(k, get) {
				return false
			}
		}
		return true
	case KindAny:
		for _, k := range c.Kids {
			if EvalCond(k, get) {
				return true
			}
		}
		return false
	case KindNot:
		if len(c.Kids) != 1 {
			return false
		}
		return !EvalCond(c.Kids[0], get)
	case KindLeaf:
		var v any
		if !strings.HasPrefix(c.Fact, UndefinedFact) {
			v = get(c.Fact)
		}
		return evalLeaf(c.Op, v, c.Value)
	}
	return false
}

type jsonType int

const (
	tNull jsonType = iota
	tBool
	tNum
	tStr
	tArr
	tObj
)

func typeOf(v any) jsonType {
	switch v.(type) {
	case nil:
		return tNull
	case bool:
		return tBool
	case int64, float64, int:
		return tNum
	case string:
		return tStr
	case []any:
		return tArr
	}
	return tObj
}

// numCmp compares two numbers; ok=false if either is not a number.
func numCmp(a, b any) (int, bool) {
	ai, aInt := a.(int64)
	bi, bInt := b.(int64)
	if aInt && bInt {
		switch {
		case ai < bi:
			return -1, true
		case ai > bi:
			return 1, true
		}
		return 0, true
	}
	af, ok1 := toFloat(a)
	bf, ok2 := toFloat(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	switch {
	case af < bf:
		return -1, true
	case af > bf:
		return 1, true
	}
	return 0, true
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case int64:
		return float64(t), true
	case float64:
		return t, true
	case int:
		return float64(t), true
	}
	return 0, false
}

// jsonEqual: same JSON type and equal value (scalars only; containers never equal).
func jsonEqual(a, b any) bool {
	ta, tb := typeOf(a), typeOf(b)
	if ta != tb {
		return false
	}
	switch ta {
	case tBool:
		return a.(bool) == b.(bool)
	case tStr:
		return a.(string) == b.(string)
	case tNum:
		c, ok := numCmp(a, b)
		return ok && c == 0
	}
	return false
}

func evalLeaf(op string, fact, val any) bool {
	if op == "is_missing" {
		return fact == nil
	}
	if fact == nil {
		return false
	}
	switch op {
	case "eq":
		return jsonEqual(fact, val)
	case "neq":
		if typeOf(fact) != typeOf(val) || typeOf(fact) == tArr || typeOf(fact) == tObj {
			return false
		}
		return !jsonEqual(fact, val)
	case "gt", "gte", "lt", "lte":
		if typeOf(fact) != tNum || typeOf(val) != tNum {
			return false
		}
		c, ok := numCmp(fact, val)
		if !ok {
			return false
		}
		switch op {
		case "gt":
			return c > 0
		case "gte":
			return c >= 0
		case "lt":
			return c < 0
		}
		return c <= 0
	case "in", "not_in":
		arr, ok := val.([]any)
		if !ok {
			return false
		}
		if t := typeOf(fact); t == tArr || t == tObj {
			return false
		}
		found := false
		for _, e := range arr {
			if jsonEqual(fact, e) {
				found = true
				break
			}
		}
		if op == "in" {
			return found
		}
		return !found
	case "contains_any":
		s, ok := fact.(string)
		if !ok {
			return false
		}
		arr, ok := val.([]any)
		if !ok {
			return false
		}
		hay := strings.ToLower(norm.NFC.String(s))
		for _, e := range arr {
			es, ok := e.(string)
			if !ok {
				continue
			}
			if strings.Contains(hay, strings.ToLower(norm.NFC.String(es))) {
				return true
			}
		}
		return false
	}
	return false
}

// FactsRead returns every graded fact (built-in or f.*) read by enabled rules,
// in first-read order.
func FactsRead(rules []CompiledRule) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(c Cond)
	walk = func(c Cond) {
		if c.Kind == KindLeaf {
			if IsGradedFact(c.Fact) && !seen[c.Fact] {
				seen[c.Fact] = true
				out = append(out, c.Fact)
			}
			return
		}
		for _, k := range c.Kids {
			walk(k)
		}
	}
	for _, r := range rules {
		if r.Enabled {
			walk(r.When)
		}
	}
	return out
}

// CompileRuleset compiles every rule text. A rule whose text cannot be
// compiled is skipped on its own (kept disabled, with its error for the audit
// trail) and the rest of the ruleset goes live: the expected answer to every
// SESSION_START / RULES_UPDATE is the ACK (Rule Language §1.8), so failing the
// whole ruleset with a 422 would cost that event's checks and keep stale
// rules in force for every later event.
func CompileRuleset(raw RawRuleset) (*Ruleset, error) {
	rs := &Ruleset{Version: raw.Version, Default: raw.Default}
	comps := make([]Compiled, len(raw.Rules))
	errs := make([]error, len(raw.Rules))
	var retry []int
	budget := maxRulesetText
	for i, r := range raw.Rules {
		if len(r.Text) > maxRuleText || len(r.Text) > budget {
			errs[i] = errTextTooLong // bounded compile cost; never sent to the fallback
			continue
		}
		budget -= len(r.Text)
		comps[i], errs[i] = compileOne(r.Text)
		if errs[i] != nil && r.Enabled && len(retry) < maxFallbackPerRuleset {
			retry = append(retry, i)
		}
	}
	if fb := Fallback; fb != nil && len(retry) > 0 {
		// Ask the fallback for every rejected rule at once, so a ruleset
		// costs one round trip, not one per rule.
		var wg sync.WaitGroup
		for _, i := range retry {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				defer func() { _ = recover() }()
				if fc, ok := fb(raw.Rules[i].Text); ok && Validate(fc) == nil {
					comps[i], errs[i] = fc, errFallback
				}
			}(i)
		}
		wg.Wait()
	}
	for i, r := range raw.Rules {
		cr := CompiledRule{ID: r.ID, Priority: r.Priority, Enabled: r.Enabled, Compiled: comps[i]}
		switch err := errs[i]; {
		case err == errFallback:
			cr.Via = "fallback"
		case err != nil:
			cr.Enabled = false
			cr.Compiled = Compiled{When: Any(), Then: Then{Decision: Approve, Reason: "NONE"}}
			cr.CompileError = err.Error()
			rs.Failed = append(rs.Failed, r.ID)
		}
		rs.Rules = append(rs.Rules, cr)
	}
	sort.SliceStable(rs.Rules, func(i, j int) bool {
		a, b := rs.Rules[i], rs.Rules[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return a.ID < b.ID // Go string comparison is byte-wise = code-point order for UTF-8
	})
	if rs.Rules == nil {
		rs.Rules = []CompiledRule{}
	}
	rs.Facts = FactsRead(rs.Rules)
	return rs, nil
}

// Abuse bounds on compile work (the parser is super-linear in text length).
// The longest rule in the sample nights is 1270 bytes; a ruleset has ~6 rules.
const (
	maxRuleText    = 8 << 10  // bytes per rule text
	maxRulesetText = 64 << 10 // bytes of rule text compiled per ruleset
	// maxFallbackPerRuleset bounds AI calls one request can trigger, so one
	// client cannot use up the shared rate limit for everyone else.
	maxFallbackPerRuleset = 8
)

var errTextTooLong = errors.New("compile: rule text too long")

// compileOne never lets a compiler panic escape.
// errFallback marks a rule compiled by the fallback (not an error).
var errFallback = errors.New("compiled by fallback")

func compileOne(text string) (c Compiled, err error) {
	defer func() {
		if r := recover(); r != nil {
			c, err = Compiled{}, fmt.Errorf("compiler panic: %v", r)
		}
	}()
	return CompileText(text)
}
