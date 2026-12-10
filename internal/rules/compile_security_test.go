//go:build security

// Security-audit measurements (excluded from normal `go test ./...`). Run:
//
//	go test -tags security -run Security -v -timeout 300s ./internal/rules/
package rules

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func secTime(t *testing.T, name, text string) {
	t0 := time.Now()
	c, err := CompileText(text)
	d := time.Since(t0)
	st := "ok"
	if err != nil {
		st = "err"
	}
	var mj time.Duration
	if err == nil {
		t1 := time.Now()
		b, e := json.Marshal(c)
		mj = time.Since(t1)
		_ = b
		if e != nil {
			st += " marshalErr:" + e.Error()[:40]
		}
	}
	t.Logf("%-34s len=%8d compile=%10v %s marshal=%v", name, len(text), d, st, mj)
}

const secTail = ", hold it for the analysts as mule activity and keep checking the rest."

func TestSecurityCompileCost(t *testing.T) {
	leaf := "the amount is 5 or more"
	for _, n := range []int{100, 1000, 5000} {
		secTime(t, "and-chain x"+strconv.Itoa(n), "If "+strings.Repeat(leaf+" and ", n)+leaf+secTail)
		secTime(t, "and/or mix x"+strconv.Itoa(n), "If "+strings.Repeat(leaf+" and "+leaf+" or ", n)+leaf+secTail)
		secTime(t, "comma mix x"+strconv.Itoa(n), "If "+strings.Repeat(leaf+", "+leaf+" or "+leaf+", and ", n)+leaf+secTail)
		secTime(t, "either/both x"+strconv.Itoa(n), "If "+strings.Repeat("either both ", n)+leaf+secTail)
		secTime(t, "garbage words x"+strconv.Itoa(n), "If "+strings.Repeat("the amount of the number and or not ", n)+secTail)
		secTime(t, "quotes x"+strconv.Itoa(n), "If the geo is one of "+strings.Repeat(`"x", `, n)+`"y"`+secTail)
		secTime(t, "unbalanced quotes x"+strconv.Itoa(n*20), "If "+strings.Repeat(`" a `, n*20)+secTail)
		secTime(t, "no outcome x"+strconv.Itoa(n), strings.Repeat("if the amount is 5 and ", n))
	}
}

func TestSecurityCompileNesting(t *testing.T) {
	leaf := "the amount is 5 or more"
	d := 2000
	if v, err := strconv.Atoi(os.Getenv("DEPTH")); err == nil {
		d = v
	}
	for _, n := range []int{200, d} {
		secTime(t, "parens depth "+strconv.Itoa(n), "If "+strings.Repeat("(", n)+leaf+strings.Repeat(")", n)+secTail)
		secTime(t, "open parens only "+strconv.Itoa(n), "If "+strings.Repeat("( ", n)+leaf+secTail)
		secTime(t, "not-chain "+strconv.Itoa(n), "If "+strings.Repeat("it is not the case that ", n)+leaf+secTail)
		secTime(t, "nested (a and ( x"+strconv.Itoa(n), "If "+strings.Repeat("("+leaf+" and ", n)+leaf+strings.Repeat(")", n)+secTail)
	}
}

// A whole 1 MiB RULES_UPDATE made of many small rules.
func TestSecurityRulesetCost(t *testing.T) {
	leaf := "the amount is 5 or more"
	text := "If " + strings.Repeat(leaf+" and "+leaf+" or ", 12) + leaf + secTail
	for _, n := range []int{100, 1000} {
		raw := RawRuleset{Version: "R"}
		for i := 0; i < n; i++ {
			raw.Rules = append(raw.Rules, RawRule{ID: "R" + strconv.Itoa(i), Priority: int64(i), Enabled: true, Text: text})
		}
		t0 := time.Now()
		rs, err := CompileRuleset(raw)
		d := time.Since(t0)
		b, _ := json.Marshal(rs)
		t.Logf("%d rules x %d B text: compile=%v err=%v failed=%d compiledJSON=%d B", n, len(text), d, err, len(rs.Failed), len(b))
	}
}
