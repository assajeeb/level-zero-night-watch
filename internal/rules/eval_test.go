package rules

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"reflect"
	"testing"
)

func facts(m map[string]any) Lookup { return func(f string) any { return m[f] } }

func TestLeafOperators(t *testing.T) {
	f := facts(map[string]any{
		"n": int64(5), "s": "Hello Wörld", "b": true, "nil": nil,
		"big": int64(9007199254740993),
	})
	arr := func(v ...any) []any { return v }
	cases := []struct {
		fact, op string
		val      any
		want     bool
	}{
		{"n", "eq", int64(5), true},
		{"n", "eq", "5", false},
		{"b", "eq", int64(1), false}, // booleans are not numbers
		{"b", "eq", true, true},
		{"n", "neq", int64(4), true},
		{"n", "neq", "x", false}, // type mismatch → false, even for neq
		{"missing", "neq", int64(4), false},
		{"nil", "neq", int64(4), false},
		{"n", "gt", int64(4), true}, {"n", "gte", int64(5), true}, {"n", "lt", int64(5), false}, {"n", "lte", int64(5), true},
		{"s", "gt", int64(1), false},
		{"b", "gte", int64(0), false},
		{"big", "gt", int64(9007199254740992), true},
		{"n", "in", arr(int64(1), int64(5)), true},
		{"n", "in", arr("5"), false},
		{"n", "in", arr(), false},
		{"n", "not_in", arr(), true},
		{"n", "not_in", arr("5"), true},
		{"missing", "not_in", arr(int64(1)), false},
		{"s", "contains_any", arr("WÖR"), true},
		{"s", "contains_any", arr(""), true},
		{"s", "contains_any", arr(), false},
		{"n", "contains_any", arr("5"), false},
		{"missing", "is_missing", nil, true},
		{"nil", "is_missing", nil, true},
		{"n", "is_missing", nil, false},
		{"s", "eq", "hello wörld", false}, // case-sensitive
	}
	for _, c := range cases {
		if got := EvalCond(Leaf(c.fact, c.op, c.val), f); got != c.want {
			t.Errorf("%s %s %v = %v, want %v", c.fact, c.op, c.val, got, c.want)
		}
	}
	// contains_any applies NFC: decomposed "é" matches composed.
	if !EvalCond(Leaf("x", "contains_any", arr("café")), facts(map[string]any{"x": "CAFÉ"})) {
		t.Error("NFC normalisation")
	}
	if !EvalCond(Not(Leaf("missing", "eq", int64(1))), f) {
		t.Error("not of a missing leaf is true")
	}
	if !EvalCond(All(), f) || EvalCond(Any(), f) {
		t.Error("empty all/any")
	}
	if EvalCond(Leaf(UndefinedFact+"risk", "is_missing", nil), facts(map[string]any{UndefinedFact + "risk": int64(1)})) != true {
		t.Error("undefined facts are always missing")
	}
}

func rule(id string, prio int64, when Cond, dec, reason string, freeze, stop bool) CompiledRule {
	return CompiledRule{ID: id, Priority: prio, Enabled: true, Compiled: Compiled{When: when, Then: Then{dec, reason, freeze}, Stop: stop}}
}

func TestEvaluateOrderAndCombine(t *testing.T) {
	yes := All()
	rs := &Ruleset{Default: Default{"APPROVE", "NONE"}, Rules: []CompiledRule{
		rule("b", 10, yes, "HOLD", "MULE_ACTIVITY", false, false),
		rule("a", 10, yes, "APPROVE", "NONE", false, false),
		rule("c", 5, Leaf("x", "eq", int64(1)), "DECLINE", "CARD_TESTING", true, true),
		rule("d", 20, yes, "DECLINE", "ACCOUNT_TAKEOVER", true, true),
		rule("e", 30, yes, "HOLD", "MULE_ACTIVITY", false, false),
	}}
	// sort like CompileRuleset does
	raw := rs.Rules
	rs.Rules = nil
	for _, id := range []string{"c", "a", "b", "d", "e"} {
		for _, r := range raw {
			if r.ID == id {
				rs.Rules = append(rs.Rules, r)
			}
		}
	}
	res := Evaluate(rs, facts(nil))
	// Organiser clarification: only the winning decision's rules give reasons (b is HOLD).
	want := Result{Decision: "DECLINE", Reasons: []string{"ACCOUNT_TAKEOVER"}, Matched: []string{"a", "b", "d"}, Freeze: true}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("got %+v", res)
	}
	res = Evaluate(&Ruleset{Default: Default{"HOLD", "DORMANT_REACTIVATION"}}, facts(nil))
	if res.Decision != "HOLD" || !reflect.DeepEqual(res.Reasons, []string{"DORMANT_REACTIVATION"}) || len(res.Matched) != 0 {
		t.Fatalf("default: %+v", res)
	}
}

func TestCondJSONRoundTrip(t *testing.T) {
	src := `{"all":[{"fact":"f.mins_since_sim_swap","op":"lte","value":60},{"not":{"any":[]}},{"fact":"event.memo","op":"contains_any","value":["a","b"]}]}`
	var c Cond
	if err := json.Unmarshal([]byte(src), &c); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(c)
	var a, b any
	json.Unmarshal([]byte(src), &a)
	json.Unmarshal(out, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("%s", out)
	}
	if c.Kids[0].Value != int64(60) {
		t.Fatalf("value type %T", c.Kids[0].Value)
	}
}

func TestUncompilableRuleIsSkippedNotFatal(t *testing.T) {
	raw := RawRuleset{Version: "V", Default: Default{"APPROVE", "NONE"}, Rules: []RawRule{
		{ID: "BAD", Priority: 1, Enabled: true, Text: "zzz qqq"},
		{ID: "OK", Priority: 2, Enabled: true, Text: "If the amount is 100 or more, hold it as mule activity and keep checking the rest."},
	}}
	rs, err := CompileRuleset(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.Failed) != 1 || rs.Failed[0] != "BAD" {
		t.Fatalf("failed=%v", rs.Failed)
	}
	res := Evaluate(rs, facts(map[string]any{"event.amount": int64(150)}))
	if res.Decision != "HOLD" || len(res.Matched) != 1 || res.Matched[0] != "OK" {
		t.Fatalf("%+v", res)
	}
}

func TestCompileRulesetBoundsHugeText(t *testing.T) {
	huge := "If " + strings.Repeat("the amount is 5 or more and ", 30000) + "the amount is 5 or more, hold it for the analysts as mule activity and keep checking the rest."
	raw := RawRuleset{Version: "V", Default: Default{"APPROVE", "NONE"}}
	for i := 0; i < 4; i++ {
		raw.Rules = append(raw.Rules, RawRule{ID: fmt.Sprintf("H%d", i), Priority: 1, Enabled: true, Text: huge})
	}
	raw.Rules = append(raw.Rules, RawRule{ID: "OK", Priority: 2, Enabled: true, Text: "If the amount is 100 or more, hold it as mule activity and keep checking the rest."})
	start := time.Now()
	rs, err := CompileRuleset(raw)
	if err != nil || len(rs.Failed) != 4 {
		t.Fatalf("err=%v failed=%v", err, rs.Failed)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v", d)
	}
}

// Organiser clarifications (10 Dec): strictest decision wins; reason_codes only
// from matched rules with the winning decision; NONE dropped when other
// reasons are present, kept when it is the only one.
func TestOrganiserReasonCodes(t *testing.T) {
	yes := All()
	for _, tc := range []struct {
		name  string
		rules []CompiledRule
		dec   string
		want  []string
	}{
		{"NONE dropped beside other reasons", []CompiledRule{
			rule("a", 1, yes, "HOLD", "NONE", false, false),
			rule("b", 2, yes, "HOLD", "MULE_ACTIVITY", false, false)}, "HOLD", []string{"MULE_ACTIVITY"}},
		{"NONE alone kept", []CompiledRule{
			rule("a", 1, yes, "APPROVE", "NONE", false, false),
			rule("b", 2, yes, "APPROVE", "NONE", false, false)}, "APPROVE", []string{"NONE"}},
		{"losing decisions give no reasons", []CompiledRule{
			rule("a", 1, yes, "HOLD", "CARD_TESTING", false, false),
			rule("b", 2, yes, "DECLINE", "NONE", false, false)}, "DECLINE", []string{"NONE"}},
		{"winning reasons in order, de-duplicated", []CompiledRule{
			rule("a", 1, yes, "DECLINE", "MULE_ACTIVITY", false, false),
			rule("b", 2, yes, "HOLD", "CARD_TESTING", false, false),
			rule("c", 3, yes, "DECLINE", "ACCOUNT_TAKEOVER", false, false),
			rule("d", 4, yes, "DECLINE", "MULE_ACTIVITY", false, false)}, "DECLINE", []string{"MULE_ACTIVITY", "ACCOUNT_TAKEOVER"}},
	} {
		res := Evaluate(&Ruleset{Default: Default{"APPROVE", "NONE"}, Rules: tc.rules}, facts(nil))
		if res.Decision != tc.dec || !reflect.DeepEqual(res.Reasons, tc.want) {
			t.Errorf("%s: got %s %v, want %s %v", tc.name, res.Decision, res.Reasons, tc.dec, tc.want)
		}
	}
}
