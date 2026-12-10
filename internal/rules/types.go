// Package rules holds the rule language: the compiled representation,
// the evaluator and the English→rule compiler (Rule Language §1).
package rules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Decisions.
const (
	Approve = "APPROVE"
	Hold    = "HOLD"
	Decline = "DECLINE"
)

// Condition kinds.
const (
	KindLeaf = "leaf"
	KindAll  = "all"
	KindAny  = "any"
	KindNot  = "not"
)

// Cond is one condition node (Rule Language §1.1/§1.3).
//
// Leaf values are normalised to: nil, bool, int64, string, []any (elements of
// the same normalised types). Floats never appear in a ruleset.
type Cond struct {
	Kind  string // leaf | all | any | not
	Fact  string // leaf only: keyword (e.g. "f.out_count_10m", "event.amount")
	Op    string // leaf only
	Value any    // leaf only
	Kids  []Cond // all / any: children (may be empty); not: exactly one
}

func Leaf(fact, op string, v any) Cond { return Cond{Kind: KindLeaf, Fact: fact, Op: op, Value: v} }
func All(c ...Cond) Cond               { return Cond{Kind: KindAll, Kids: nonNil(c)} }
func Any(c ...Cond) Cond               { return Cond{Kind: KindAny, Kids: nonNil(c)} }
func Not(c Cond) Cond                  { return Cond{Kind: KindNot, Kids: []Cond{c}} }

func nonNil(c []Cond) []Cond {
	if c == nil {
		return []Cond{}
	}
	return c
}

// MarshalJSON renders the exact §1.1 shape.
func (c Cond) MarshalJSON() ([]byte, error) {
	switch c.Kind {
	case KindLeaf:
		return json.Marshal(struct {
			Fact  string `json:"fact"`
			Op    string `json:"op"`
			Value any    `json:"value"`
		}{c.Fact, c.Op, c.Value})
	case KindAll:
		return json.Marshal(map[string][]Cond{"all": nonNil(c.Kids)})
	case KindAny:
		return json.Marshal(map[string][]Cond{"any": nonNil(c.Kids)})
	case KindNot:
		if len(c.Kids) != 1 {
			return nil, errors.New("not needs exactly one child")
		}
		return json.Marshal(map[string]Cond{"not": c.Kids[0]})
	}
	return nil, fmt.Errorf("unknown cond kind %q", c.Kind)
}

// UnmarshalJSON accepts the §1.1 shape (used by tests and DB restore).
func (c *Cond) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&m); err != nil {
		return err
	}
	switch {
	case m["all"] != nil:
		c.Kind = KindAll
		c.Kids = []Cond{}
		return json.Unmarshal(m["all"], &c.Kids)
	case m["any"] != nil:
		c.Kind = KindAny
		c.Kids = []Cond{}
		return json.Unmarshal(m["any"], &c.Kids)
	case m["not"] != nil:
		var k Cond
		if err := json.Unmarshal(m["not"], &k); err != nil {
			return err
		}
		c.Kind, c.Kids = KindNot, []Cond{k}
		return nil
	case m["fact"] != nil:
		c.Kind = KindLeaf
		if err := json.Unmarshal(m["fact"], &c.Fact); err != nil {
			return err
		}
		if err := json.Unmarshal(m["op"], &c.Op); err != nil {
			return err
		}
		var v any
		if raw, ok := m["value"]; ok {
			vd := json.NewDecoder(bytes.NewReader(raw))
			vd.UseNumber()
			if err := vd.Decode(&v); err != nil {
				return err
			}
		}
		c.Value = NormalizeJSON(v)
		return nil
	}
	return errors.New("bad condition")
}

// Then is a rule's outcome.
type Then struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Freeze   bool   `json:"freeze"`
}

// Compiled is the meaning of one rule text (without id).
type Compiled struct {
	When Cond `json:"when"`
	Then Then `json:"then"`
	Stop bool `json:"stop"`
}

// CompiledRule is a rule ready for evaluation.
type CompiledRule struct {
	ID       string `json:"id"`
	Priority int64  `json:"priority"`
	Enabled  bool   `json:"enabled"`
	Compiled
	// CompileError is set when the text could not be compiled; the rule is
	// then skipped (Enabled=false).
	CompileError string `json:"compile_error,omitempty"`
	// Via is "fallback" when the rule was compiled by the AI fallback.
	Via string `json:"via,omitempty"`
}

// RawRule / RawRuleset are what the grader sends (Rule Language §1.1).
type RawRule struct {
	ID       string `json:"id"`
	Priority int64  `json:"priority"`
	Enabled  bool   `json:"enabled"`
	Text     string `json:"text"`
}

type Default struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type RawRuleset struct {
	Version string    `json:"version"`
	Default Default   `json:"default"`
	Rules   []RawRule `json:"rules"`
}

// Ruleset is a compiled ruleset. Rules are sorted in evaluation order.
type Ruleset struct {
	Version string         `json:"version"`
	Default Default        `json:"default"`
	Rules   []CompiledRule `json:"rules"`
	// Facts lists every fact keyword read by an enabled rule, in first-read
	// order (event.* and undefined names excluded).
	Facts []string `json:"facts"`
	// Failed lists the ids of rules whose text could not be compiled.
	Failed []string `json:"failed,omitempty"`
}

// NormalizeJSON converts a value decoded with UseNumber into the normalised
// value space: json.Number → int64 (or float64 if not integral), recursively.
func NormalizeJSON(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = NormalizeJSON(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = NormalizeJSON(e)
		}
		return out
	}
	return v
}
