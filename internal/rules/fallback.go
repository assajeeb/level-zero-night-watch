package rules

import (
	"errors"
	"fmt"
	"strings"
)

// Fallback, when set (once, at startup), is asked to compile an enabled rule
// text that the deterministic compiler rejected. Whatever it returns is
// checked by Validate before use; on any failure the rule is skipped exactly
// as without a fallback. Rules the deterministic compiler accepts never reach
// it, so their meaning cannot change.
var Fallback func(text string) (Compiled, bool)

var (
	validDecisions = map[string]bool{Approve: true, Hold: true, Decline: true}
	validReasons   = map[string]bool{
		"NONE": true, "ACCOUNT_TAKEOVER": true, "MULE_ACTIVITY": true,
		"SOCIAL_ENGINEERING_SCAM": true, "CARD_TESTING": true, "DORMANT_REACTIVATION": true,
	}
	validOps = map[string]bool{
		"eq": true, "neq": true, "gt": true, "gte": true, "lt": true, "lte": true,
		"in": true, "not_in": true, "contains_any": true, "is_missing": true,
	}
	eventField = func() map[string]bool {
		m := map[string]bool{}
		for _, f := range EventFields {
			m[f] = true
		}
		return m
	}()
)

// Validate checks that c is a well-formed rule over the keyword table only:
// known decision and reason, known operators with correctly typed values,
// and facts that are table keywords, event fields, or undefined: names.
func Validate(c Compiled) error {
	if !validDecisions[c.Then.Decision] {
		return fmt.Errorf("bad decision %q", c.Then.Decision)
	}
	if !validReasons[c.Then.Reason] {
		return fmt.Errorf("bad reason %q", c.Then.Reason)
	}
	if c.Then.Freeze && c.Then.Decision != Decline {
		return errors.New("freeze without DECLINE")
	}
	n := 0
	return validateCond(c.When, 0, &n)
}

func validateCond(c Cond, depth int, n *int) error {
	*n++
	if depth > 12 || *n > 300 {
		return errors.New("condition too large")
	}
	switch c.Kind {
	case KindAll, KindAny:
		for _, k := range c.Kids {
			if err := validateCond(k, depth+1, n); err != nil {
				return err
			}
		}
		return nil
	case KindNot:
		if len(c.Kids) != 1 {
			return errors.New("not needs one child")
		}
		return validateCond(c.Kids[0], depth+1, n)
	case KindLeaf:
	default:
		return errors.New("bad condition kind")
	}
	f := c.Fact
	if len(f) > 200 {
		return errors.New("fact name too long")
	}
	if !(IsGradedFact(f) || eventField[f] || (strings.HasPrefix(f, UndefinedFact) && len(f) > len(UndefinedFact))) {
		return fmt.Errorf("unknown fact %q", f)
	}
	if !validOps[c.Op] {
		return fmt.Errorf("bad op %q", c.Op)
	}
	switch c.Op {
	case "is_missing":
		if c.Value != nil {
			return errors.New("is_missing takes null")
		}
	case "gt", "gte", "lt", "lte":
		if !isNum(c.Value) {
			return fmt.Errorf("%s needs a number", c.Op)
		}
	case "in", "not_in", "contains_any":
		arr, ok := c.Value.([]any)
		if !ok {
			return fmt.Errorf("%s needs a list", c.Op)
		}
		if len(arr) > 200 {
			return fmt.Errorf("%s: list too long", c.Op)
		}
		for _, e := range arr {
			if !isScalar(e) || (c.Op == "contains_any" && !isString(e)) || looksLikeFact(e) {
				return fmt.Errorf("%s: bad list element", c.Op)
			}
		}
	case "eq", "neq":
		if !isScalar(c.Value) || c.Value == nil {
			return fmt.Errorf("%s needs a scalar", c.Op)
		}
		if looksLikeFact(c.Value) {
			// The language compares a fact with a value, never with another
			// fact; a fact name as a value means the text was misread.
			return fmt.Errorf("%s: value is a fact name", c.Op)
		}
	}
	return nil
}

// looksLikeFact reports whether v is a string that names a fact, or is too
// long to be a published value.
func looksLikeFact(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if len(s) > 500 {
		return true
	}
	for _, p := range []string{"event.", "f.", "account.", "txn.", "counterparty.", UndefinedFact} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func isNum(v any) bool {
	switch v.(type) {
	case int64, float64:
		return true
	}
	return false
}

func isString(v any) bool { _, ok := v.(string); return ok }

func isScalar(v any) bool {
	switch v.(type) {
	case int64, float64, string, bool, nil:
		return true
	}
	return false
}
