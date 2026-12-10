package rules

import (
	"regexp"
	"strconv"
	"strings"
)

// Leaf parser: operator + value, then window and inclusion, then the fact by
// signature (compile_facts.go).

// cxEnum is an unquoted enum word said in plain words, mapped once the fact
// is known.
type cxEnum struct{ cat, val string }

type cxFilter struct {
	op  string
	val int64
}

type cxCand struct {
	op     string
	val    any
	desc   []string
	filter *cxFilter
}

var cxNumRe = regexp.MustCompile(`^-?\d+$`)

var cxUnitWords = map[string]bool{
	"taka": true, "tk": true, "bdt": true, "minutes": true, "minute": true, "mins": true, "min": true,
	"times": true, "time": true, "days": true, "day": true, "ago": true, "percent": true, "old": true, "years": true,
}

var cxKindWords = map[string]bool{
	"transfers": true, "transfer": true, "cashouts": true, "cashout": true, "outgoingpayments": true,
	"logins": true, "login": true, "payments": true, "payment": true, "failed": true, "different": true,
	"distinct": true, "card": true, "bill": true, "bills": true, "transfersorcashouts": true, "transfersorlogins": true,
	"cashoutsortransfers": true, "loginsortransfers": true, "accounts": true, "agents": true, "devices": true, "customers": true, "people": true, "senders": true, "payers": true,
	"successful": true, "unsuccessful": true, "logged": true, "made": true, "sent": true, "worth": true, "in": true,
	"of": true, "outgoing": true, "more": true, "attempts": true,
}

// enum vocabulary: token sequence → category/value
type cxEnumDef struct {
	words []string
	cat   string
	val   string
}

var cxEnumDefs = func() []cxEnumDef {
	var d []cxEnumDef
	add := func(cat, val string, phrases ...string) {
		for _, ph := range phrases {
			d = append(d, cxEnumDef{strings.Fields(ph), cat, val})
		}
	}
	add("rail", "NPSB", "npsb")
	add("rail", "BEFTN", "beftn")
	add("rail", "RTGS", "rtgs")
	add("rail", "INTERNAL", "internal")
	add("segment", "STUDENT", "student", "students")
	add("segment", "SALARIED", "salaried")
	add("segment", "BUSINESS", "businesses", "business owners")
	add("segment", "ELDERLY", "elderly people", "elders")
	add("segment", "SALARIED", "salaried")
	add("segment", "BUSINESS", "business")
	add("segment", "ELDERLY", "elderly")
	add("segment", "EXPAT_FAMILY", "expat_family")
	add("segment", "GENERAL", "general")
	for _, b := range []string{"18-25", "26-35", "36-45", "46-59", "60+"} {
		add("age", b, b)
	}
	add("entry", "ONLINE", "online")
	add("entry", "POS", "point_of_sale", "pos")
	add("verdict", "FRAUD", "fraud")
	add("verdict", "LEGIT", "legit", "legitimate")
	add("etype", "LOGIN", "login", "logins")
	add("etype", "TRANSFER", "transfers")
	add("etype", "MFS_CASHOUT", "cashouts")
	add("etype", "CARD_TXN", "card payments")
	add("etype", "BILL_PAY", "bill payments")
	add("etype", "DEVICE_CHANGE", "device change")
	add("etype", "SIM_SWAP", "sim swap")
	add("etype", "PASSWORD_RESET", "password reset")
	add("etype", "BENEFICIARY_ADD", "beneficiary add", "beneficiary addition")
	add("etype", "TRANSFER", "transfer")
	add("etype", "MFS_CASHOUT", "cashout")
	add("etype", "CARD_TXN", "card payment")
	add("etype", "BILL_PAY", "bill payment")
	add("etype", "SALARY_CREDIT", "salary credit")
	add("etype", "REMITTANCE_IN", "incoming remittance")
	add("etype", "ANALYST_VERDICT", "analyst verdict")
	// longest first
	for a := 0; a < len(d); a++ {
		for b := a + 1; b < len(d); b++ {
			if len(d[b].words) > len(d[a].words) {
				d[a], d[b] = d[b], d[a]
			}
		}
	}
	return d
}()

var cxEnumFact = map[string]string{
	"rail": "event.rail", "segment": "event.customer.segment", "age": "event.customer.age_band",
	"entry": "event.entry_mode", "verdict": "event.verdict", "etype": "event.type",
}

func cxHas(t []string, k int, ph ...string) bool {
	if k < 0 || k+len(ph) > len(t) {
		return false
	}
	for x, w := range ph {
		if t[k+x] != w {
			return false
		}
	}
	return true
}

// parseValue parses one value at t[m:]. Returns the value, the index after
// it, and the unit words that followed a number.
func (p *cxParser) parseValue(t []string, m int, allowEnum bool) (any, int, []string, bool) {
	if m >= len(t) {
		return nil, m, nil, false
	}
	if cxHas(t, m, "the", "number") && m+2 < len(t) && cxNumRe.MatchString(t[m+2]) {
		v, err := strconv.ParseInt(t[m+2], 10, 64)
		if err != nil {
			return nil, m, nil, false
		}
		e, units := cxUnits(t, m+3)
		return v, e, units, true
	}
	if (cxHas(t, m, "the", "string") || cxHas(t, m, "the", "text")) && m+2 < len(t) {
		if s, ok := p.quoteVal(t[m+2]); ok {
			return s, m + 3, nil, true
		}
	}
	if s, ok := p.quoteVal(t[m]); ok {
		return s, m + 1, nil, true
	}
	if cxNumRe.MatchString(t[m]) {
		v, err := strconv.ParseInt(t[m], 10, 64)
		if err != nil {
			return nil, m, nil, false
		}
		e, units := cxUnits(t, m+1)
		return v, e, units, true
	}
	switch t[m] {
	case "true":
		return true, m + 1, nil, true
	case "false":
		return false, m + 1, nil, true
	case "null":
		return nil, m + 1, nil, true
	}
	if allowEnum {
		k := m
		if t[k] == "a" || t[k] == "an" || t[k] == "the" {
			k++
		}
		for _, d := range cxEnumDefs {
			if cxHas(t, k, d.words...) {
				e := k + len(d.words)
				if d.cat == "segment" && e < len(t) && (t[e] == "customers" || t[e] == "customer" || t[e] == "segment" || t[e] == "people") {
					e++
				}
				if d.cat == "age" && e+1 < len(t) && t[e] == "age" && (t[e+1] == "band" || t[e+1] == "group") {
					e += 2
				}
				return cxEnum{d.cat, d.val}, e, nil, true
			}
		}
	}
	return nil, m, nil, false
}

func cxUnits(t []string, m int) (int, []string) {
	var u []string
	for m < len(t) && cxUnitWords[t[m]] && len(u) < 2 {
		u = append(u, t[m])
		m++
	}
	return m, u
}

func (p *cxParser) quoteVal(tok string) (string, bool) {
	if !strings.HasPrefix(tok, cxQuotePrefix) {
		return "", false
	}
	n, err := strconv.Atoi(tok[len(cxQuotePrefix):])
	if err != nil || n < 0 || n >= len(p.quotes) {
		return "", false
	}
	return p.quotes[n], true
}

// parseList parses "v1, v2, … or/and vn" (or the emptylist token).
func (p *cxParser) parseList(t []string, m int) ([]any, int, bool) {
	if m < len(t) && t[m] == "emptylist" {
		return []any{}, m + 1, true
	}
	out := []any{}
	v, e, _, ok := p.parseListElem(t, m)
	if !ok {
		return nil, m, false
	}
	out = append(out, v...)
	for {
		k := e
		sawSep := false
		for k < len(t) && (t[k] == "," || t[k] == "or" || t[k] == "and" || t[k] == ";") {
			k++
			sawSep = true
		}
		if !sawSep {
			break
		}
		v2, e2, _, ok2 := p.parseListElem(t, k)
		if !ok2 {
			break
		}
		out = append(out, v2...)
		e = e2
	}
	return out, e, true
}

var cxComboTypes = map[string][]string{
	"outgoingpayments":    {"TRANSFER", "MFS_CASHOUT", "CARD_TXN", "BILL_PAY"},
	"transfersorcashouts": {"TRANSFER", "MFS_CASHOUT"},
	"transfersorlogins":   {"TRANSFER", "LOGIN"},
	"cashoutsortransfers": {"MFS_CASHOUT", "TRANSFER"},
	"loginsortransfers":   {"LOGIN", "TRANSFER"},
}

// parseListElem parses one list element; a collapsed kind phrase expands to
// its event types.
func (p *cxParser) parseListElem(t []string, m int) ([]any, int, []string, bool) {
	k := m
	if k < len(t) && (t[k] == "a" || t[k] == "an") {
		k++
	}
	if k < len(t) {
		if ts, ok := cxComboTypes[t[k]]; ok {
			var out []any
			for _, x := range ts {
				out = append(out, cxEnum{"etype", x})
			}
			return out, k + 1, nil, true
		}
	}
	v, e, u, ok := p.parseValue(t, m, true)
	if !ok {
		return nil, m, nil, false
	}
	return []any{v}, e, u, true
}

// cxOnlyTail reports whether the tokens after a value list are filler.
func cxOnlyTail(t []string) bool {
	for _, w := range t {
		switch w {
		case ",", "ignoring", "case", ")":
		default:
			return false
		}
	}
	return true
}

func cxCut(t []string, a, b int, ins ...string) []string {
	out := make([]string, 0, len(t))
	out = append(out, t[:a]...)
	out = append(out, ins...)
	out = append(out, t[b:]...)
	return out
}

// ---------------------------------------------------------------- extractors

func (p *cxParser) exMissing(t []string) []cxCand {
	for k, w := range t {
		if w == "missing_or_null" || (w == "missing" && k > 0 && (t[k-1] == "is" || t[k-1] == "are" || t[k-1] == "was")) {
			a := k
			if k > 0 && (t[k-1] == "is" || t[k-1] == "are" || t[k-1] == "was" || t[k-1] == "be") {
				a = k - 1
			}
			return []cxCand{{op: "is_missing", val: nil, desc: cxCut(t, a, k+1)}}
		}
	}
	return nil
}

var cxContainsSkip = map[string]bool{
	"any": true, "of": true, "these": true, "the": true, "following": true, "words": true, "values": true,
	"strings": true, "phrases": true, "terms": true, "texts": true, ",": true, ":": true, "ignoring": true,
	"case": true, "(": true, ")": true, "word": true, "text": true, "pieces": true, "substrings": true,
	"regardless": true, "upper": true, "lower": true, "or": false,
}

func (p *cxParser) exContains(t []string) []cxCand {
	var out []cxCand
	for k, w := range t {
		if w != "contains" && w != "contain" && w != "containing" && w != "includes" && w != "include" {
			continue
		}
		m := k + 1
		sawAny := false
		for m < len(t) && cxContainsSkip[t[m]] {
			if t[m] == "any" {
				sawAny = true
			}
			m++
		}
		if !sawAny {
			continue
		}
		lst, e, ok := p.parseList(t, m)
		if !ok {
			continue
		}
		for _, v := range lst {
			if _, isS := v.(string); !isS {
				ok = false
			}
		}
		if !ok {
			continue
		}
		// trailing ", ignoring case"
		for e < len(t) && (t[e] == "ignoring" || t[e] == "case" || (t[e] == "," && e+1 < len(t) && t[e+1] == "ignoring")) {
			e++
		}
		a := k
		if a > 0 && (t[a-1] == "it" && false) {
			a--
		}
		desc := cxCut(t, a, e)
		// strip a leading "ignoring case ," that came before contains
		desc = cxDropPhrase(desc, "ignoring", "case")
		out = append(out, cxCand{op: "contains_any", val: lst, desc: desc})
	}
	return out
}

func cxDropPhrase(t []string, ph ...string) []string {
	for k := 0; k+len(ph) <= len(t); k++ {
		if cxHas(t, k, ph...) {
			e := k + len(ph)
			if e < len(t) && t[e] == "," {
				e++
			}
			a := k
			if a > 0 && t[a-1] == "," {
				a--
			}
			return cxCut(t, a, e)
		}
	}
	return t
}

var cxInSkip = map[string]bool{"rails": true, "segments": true, "bands": true, "types": true, "modes": true, "kinds": true, "categories": true, "countries": true, "methods": true, "words": true, "these": true, "the": true, "following": true, "values": true, ":": true, ",": true, "listed": true, "this": true, "list": true, "value": true}

func (p *cxParser) exIn(t []string) []cxCand {
	var out []cxCand
	for k := 0; k+1 < len(t); k++ {
		var op string
		switch {
		case t[k] == "one" && t[k+1] == "of":
			op = "in"
		case t[k] == "none" && t[k+1] == "of":
			op = "not_in"
		case t[k] == "any" && t[k+1] == "of" && k > 0 && (t[k-1] == "is" || t[k-1] == "equals"):
			op = "in"
		default:
			continue
		}
		a := k
		if k > 0 && (t[k-1] == "is" || t[k-1] == "are" || t[k-1] == "was" || t[k-1] == "equals") {
			a = k - 1
		} else if !(k > 1 && t[k-1] == "not" && t[k-2] == "is") {
			if op == "in" && !(k > 0 && (t[k-1] == "be" || t[k-1] == "from" || t[k-1] == "via" || t[k-1] == "over" || t[k-1] == "through" || t[k-1] == "in" || t[k-1] == "by" || t[k-1] == "to" || t[k-1] == "at")) {
				continue
			}
		}
		if op == "in" && k > 1 && t[k-1] == "not" && t[k-2] == "is" {
			op, a = "not_in", k-2
		}
		m := k + 2
		for m < len(t) && cxInSkip[t[m]] {
			m++
		}
		lst, e, ok := p.parseList(t, m)
		if !ok || !cxOnlyTail(t[e:]) {
			continue
		}
		out = append(out, cxCand{op: op, val: lst, desc: cxCut(t, a, e)})
	}
	return out
}

var cxNeqPh = [][]string{
	{"is", "not", "equal", "to"}, {"was", "not", "equal", "to"}, {"is", "something", "other", "than"},
	{"is", "anything", "other", "than"}, {"is", "other", "than"}, {"does", "not", "equal"},
	{"is", "different", "from"}, {"is", "different", "to"}, {"not", "equal", "to"}, {"is", "unequal", "to"},
	{"is", "some", "value", "other", "than"}, {"is", "a", "value", "other", "than"},
	{"is", "not"}, {"was", "not"}, {"are", "not"},
}

var cxEqPh = [][]string{
	{"is", "equal", "to"}, {"was", "equal", "to"}, {"are", "equal", "to"}, {"is", "exactly"}, {"is", "set", "to"},
	{"equals"}, {"equal", "to"}, {"is"}, {"was"}, {"are"}, {"were"}, {"be"}, {"reads"}, {"=="}, {"="},
}

func (p *cxParser) exPh(t []string, phs [][]string, op string, allowEnum bool) []cxCand {
	var out []cxCand
	for k := len(t) - 1; k >= 0; k-- {
		for _, ph := range phs {
			if !cxHas(t, k, ph...) {
				continue
			}
			v, e, units, ok := p.parseValue(t, k+len(ph), allowEnum)
			if !ok {
				continue
			}
			if _, isEnum := v.(cxEnum); isEnum != allowEnum && allowEnum {
				continue
			}
			ins := []string{"VAL"}
			ins = append(ins, units...)
			a := k
			for a > 0 && (t[a-1] == "is" || t[a-1] == "was" || t[a-1] == "are" || t[a-1] == "does") && ph[0] != "is" && ph[0] != "was" && ph[0] != "are" {
				a--
			}
			out = append(out, cxCand{op: op, val: v, desc: cxCut(t, a, e, ins...)})
			break
		}
	}
	return out
}

type cxCmp struct {
	op     string
	val    int64
	a, b   int
	units  []string
	filter bool
}

var cxPreCmp = []struct {
	ph []string
	op string
}{
	{[]string{"no", "less", "than"}, "gte"}, {[]string{"no", "fewer", "than"}, "gte"}, {[]string{"not", "less", "than"}, "gte"},
	{[]string{"not", "fewer", "than"}, "gte"}, {[]string{"at", "least"}, "gte"}, {[]string{"a", "minimum", "of"}, "gte"},
	{[]string{"no", "more", "than"}, "lte"}, {[]string{"not", "more", "than"}, "lte"}, {[]string{"at", "most"}, "lte"},
	{[]string{"a", "maximum", "of"}, "lte"}, {[]string{"no", "greater", "than"}, "lte"}, {[]string{"no", "higher", "than"}, "lte"},
	{[]string{"more", "than"}, "gt"}, {[]string{"greater", "than"}, "gt"}, {[]string{"higher", "than"}, "gt"},
	{[]string{"larger", "than"}, "gt"}, {[]string{"bigger", "than"}, "gt"},
	{[]string{"less", "than"}, "lt"}, {[]string{"fewer", "than"}, "lt"}, {[]string{"lower", "than"}, "lt"},
	{[]string{"smaller", "than"}, "lt"},
}

var cxFilterCtx = map[string]bool{
	"of": true, "each": true, "worth": true, "whose": true, "amount": true, "amounts": true, "for": true,
	"valued": true, "with": true, "sized": true, "big": true, "where": true, "that": true,
}

func cxFindCmps(t []string) []cxCmp {
	var out []cxCmp
	for k, w := range t {
		if !cxNumRe.MatchString(w) {
			continue
		}
		v, err := strconv.ParseInt(w, 10, 64)
		if err != nil {
			continue
		}
		var c *cxCmp
		kk := k
		if k >= 2 && t[k-2] == "the" && t[k-1] == "number" {
			kk = k - 2
		}
		for _, pc := range cxPreCmp {
			n := len(pc.ph)
			if kk-n >= 0 && cxHas(t, kk-n, pc.ph...) {
				e, units := cxUnits(t, k+1)
				c = &cxCmp{op: pc.op, val: v, a: kk - n, b: e, units: units}
				break
			}
		}
		if c == nil {
			// N [units/kind words] or_more|or_less
			for x := k + 1; x < len(t) && x <= k+4; x++ {
				if t[x] == "or_more" || t[x] == "or_less" {
					op := "gte"
					if t[x] == "or_less" {
						op = "lte"
					}
					var units []string
					units = append(units, t[k+1:x]...)
					c = &cxCmp{op: op, val: v, a: k, b: x + 1, units: units}
					break
				}
				if !(cxUnitWords[t[x]] || cxKindWords[t[x]]) {
					break
				}
			}
		}
		if c == nil {
			continue
		}
		// filter context: "transfers of at least 10000", "each for 100 or less"
		for x := c.a - 1; x >= 0 && x >= c.a-3; x-- {
			if t[x] == "is" || t[x] == "was" || t[x] == "are" || t[x] == "has" || t[x] == "have" || t[x] == "had" || t[x] == "been" || t[x] == "made" || t[x] == "sent" {
				break
			}
			if cxFilterCtx[t[x]] {
				c.filter = true
				break
			}
		}
		out = append(out, *c)
	}
	return out
}

func (p *cxParser) exCmp(t []string) []cxCand {
	cs := cxFindCmps(t)
	if len(cs) == 0 {
		return nil
	}
	var out []cxCand
	// prefer a non-filter comparator as the value; the other becomes the filter
	order := []int{}
	for x, c := range cs {
		if !c.filter {
			order = append(order, x)
		}
	}
	for x, c := range cs {
		if c.filter {
			order = append(order, x)
		}
	}
	for _, x := range order {
		c := cs[x]
		desc := append([]string{}, t...)
		var f *cxFilter
		// apply the other comparator (if one) as a filter first (later index first)
		others := []cxCmp{}
		for y, o := range cs {
			if y != x {
				others = append(others, o)
			}
		}
		if len(others) > 1 {
			continue
		}
		type rng struct {
			a, b int
			ins  []string
		}
		rs := []rng{{c.a, c.b, append([]string{"VAL"}, c.units...)}}
		if len(others) == 1 {
			o := others[0]
			f = &cxFilter{o.op, o.val}
			rs = append(rs, rng{o.a, o.b, append([]string{"FILTER"}, o.units...)})
			if rs[1].a > rs[0].a {
				rs[0], rs[1] = rs[1], rs[0]
			}
			if rs[0].a < rs[1].b { // overlap
				continue
			}
		}
		for _, r := range rs {
			desc = cxCut(desc, r.a, r.b, r.ins...)
		}
		out = append(out, cxCand{op: c.op, val: c.val, desc: desc, filter: f})
	}
	return out
}

// ---------------------------------------------------------------- leaf

func (p *cxParser) leaf(i, j int) (Cond, bool) {
	key := [2]int{i, j}
	if r, ok := p.memoLeaf[key]; ok {
		return r.c, r.ok
	}
	c, ok := p.leaf2(p.toks[i:j])
	p.memoLeaf[key] = cxRes{c, ok}
	return c, ok
}

func (p *cxParser) leaf2(t []string) (Cond, bool) {
	if len(t) == 0 || len(t) > 80 {
		return Cond{}, false
	}
	if c, ok := p.typeAlternatives(t); ok {
		return c, true
	}
	if c, ok := p.railAlternatives(t); ok {
		return c, true
	}
	// quick structural rejects
	for _, w := range t {
		if w == "either" || w == "neither" || w == "nor" || w == ";" || w == "emptyall" || w == "emptyany" || w == "." {
			return Cond{}, false
		}
	}
	if t[0] == "both" {
		return Cond{}, false
	}
	for _, ph := range cxNotPrefixes {
		for k := range t {
			if cxHas(t, k, ph...) {
				return Cond{}, false
			}
		}
	}
	var groups [][]cxCand
	groups = append(groups, p.exMissing(t))
	groups = append(groups, p.exContains(t))
	groups = append(groups, p.exIn(t))
	groups = append(groups, p.exPh(t, cxNeqPh, "neq", false))
	groups = append(groups, p.exPh(t, cxNeqPh, "neq", true))
	groups = append(groups, p.exCmp(t))
	groups = append(groups, p.exPh(t, cxEqPh, "eq", false))
	for _, g := range groups {
		for _, c := range g {
			if r, ok := p.finish(c); ok {
				return r, true
			}
		}
	}
	// implicit facts (no explicit operator)
	if c, ok := p.implicit(t); ok {
		return c, true
	}
	for _, c := range p.exPh(t, cxEqPh, "eq", true) {
		if r, ok := p.finish(c); ok {
			return r, true
		}
	}
	if c, ok := p.implicitEnum(t); ok {
		return c, true
	}
	// a trailing quoted value with no verb: "paid by "ACME"", "made in "Dhaka""
	if n := len(t); n >= 2 {
		if _, ok := p.quoteVal(t[n-1]); ok {
			a := n - 1
			if n >= 3 && t[n-3] == "the" && (t[n-2] == "string" || t[n-2] == "text") {
				a = n - 3
			}
			v, _, _, _ := p.parseValue(t, a, false)
			if r, ok := p.finish(cxCand{op: "eq", val: v, desc: cxCut(t, a, n, "VAL")}); ok {
				return r, true
			}
		}
	}
	return Cond{}, false
}

// cxDescOK checks the leftover description for structure words that mean
// the span is not one leaf.
func cxDescOK(d []string) bool {
	depth := 0
	for k, w := range d {
		switch w {
		case "(":
			depth++
		case ")":
			depth--
			if depth < 0 {
				return false
			}
		case ":", ";", ".", "either", "both", "neither", "nor", "emptylist", "or_more", "or_less", "missing_or_null":
			return false
		case "and", "or":
			// tolerated only between kind words ("logged in or made transfers")
			prevK := k > 0 && cxKindWords[d[k-1]]
			nextK := (k+1 < len(d) && (cxKindWords[d[k+1]] || d[k+1] == "made")) || (k+2 < len(d) && cxKindWords[d[k+2]])
			if !(prevK && nextK) {
				return false
			}
		}
		if strings.HasPrefix(w, cxQuotePrefix) && len(w) > 2 && w[2] >= '0' && w[2] <= '9' {
			return false
		}
		if cxNumRe.MatchString(w) {
			return false // a number nobody consumed
		}
	}
	return depth == 0
}

func (p *cxParser) finish(c cxCand) (Cond, bool) {
	desc, w := cxWindow(c.desc)
	if !cxDescOK(desc) || cxHasBareNot(desc) {
		return Cond{}, false
	}
	nonFill := 0
	for _, x := range desc {
		if x != "VAL" && x != "the" && x != "," && x != "it" && x != "whether" {
			nonFill++
		}
	}
	// enum value: the enum decides the fact
	if fact, ok := cxEnumValFact(c.val); ok {
		v := cxMapEnum(c.val)
		return Leaf(fact, c.op, v), true
	}
	if nonFill == 0 {
		return Cond{}, false
	}
	fact := cxFact(desc, w, c.filter, c.val, c.op)
	if fact == "event.customer.age_band" && c.op == "gte" && c.val == int64(60) {
		return Leaf(fact, "eq", "60+"), true
	}
	if fact == "" {
		if !p.allowUndef {
			return Cond{}, false
		}
		fact = UndefinedFact + cxShortDesc(desc, w)
	}
	return Leaf(fact, c.op, cxNormVal(c.val)), true
}

func cxEnumValFact(v any) (string, bool) {
	switch x := v.(type) {
	case cxEnum:
		return cxEnumFact[x.cat], true
	case []any:
		cat := ""
		for _, e := range x {
			en, ok := e.(cxEnum)
			if !ok {
				return "", false
			}
			if cat != "" && cat != en.cat {
				return "", false
			}
			cat = en.cat
		}
		if cat == "" {
			return "", false
		}
		return cxEnumFact[cat], true
	}
	return "", false
}

func cxMapEnum(v any) any {
	switch x := v.(type) {
	case cxEnum:
		return x.val
	case []any:
		out := make([]any, len(x))
		for k, e := range x {
			out[k] = cxMapEnum(e)
		}
		return out
	}
	return v
}

// cxNormVal makes sure lists hold only normalised values (enums that slipped
// into a mixed list become their value strings).
func cxNormVal(v any) any {
	switch x := v.(type) {
	case cxEnum:
		return x.val
	case []any:
		out := make([]any, len(x))
		for k, e := range x {
			out[k] = cxNormVal(e)
		}
		return out
	}
	return v
}

func cxShortDesc(d []string, w int) string {
	var keep []string
	for _, x := range d {
		switch x {
		case "VAL", "FILTER", "the", "a", "an", ",", "(", ")", "is", "was", "are", "whether", "this", "that":
			continue
		}
		keep = append(keep, x)
	}
	s := strings.Join(keep, " ")
	if w >= 0 {
		s += " " + strconv.Itoa(w) + "m"
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return strings.TrimSpace(s)
}

// cxWindow extracts "in the N minutes before this one"-style windows.
func cxWindow(d []string) ([]string, int) {
	for k, x := range d {
		if !cxNumRe.MatchString(x) || k+1 >= len(d) {
			continue
		}
		if d[k+1] != "minutes" && d[k+1] != "minute" && d[k+1] != "mins" && d[k+1] != "-minute" {
			continue
		}
		if k+2 < len(d) && d[k+2] == "ago" {
			continue
		}
		n, err := strconv.Atoi(x)
		if err != nil {
			continue
		}
		a := k
		for a > 0 {
			switch d[a-1] {
			case "the", "last", "past", "previous", "preceding", "prior", "in", "within", "during", "over", "for", "across", "of", "inside":
				a--
				continue
			}
			break
		}
		b := k + 2
		for b < len(d) {
			switch d[b] {
			case "before", "prior", "to", "leading", "up", "preceding", "this", "it", "one", "event", "transfer", "payment",
				"transaction", "cashout", "login", "card", "the", "current", "window", "period", "attempt", "now":
				b++
				continue
			}
			break
		}
		return cxCut(d, a, b, "WINDOW"), n
	}
	return d, -1
}

// ---------------------------------------------------------------- implicit

var (
	cxImpNew      = regexp.MustCompile(`\bnever\s+(?:been\s+)?(?:paid|sent\s+(?:money\s+)?to|transferred\s+(?:money\s+)?to|used)\b|\bnew\s+payee\b|\bpayee\s+(?:is|was)\s+new\b|\bfirst\s+time\s+(?:paying|sending|they|this)|\bnot\s+(?:yet\s+)?(?:paid|sent\s+(?:money\s+)?to)\s+(?:this|the)\s+payee\s+before\b|\bhave\s+not\s+paid\s+before|\bhas\s+not\s+paid\b.*\bbefore\b|\bhad\s+not\s+paid\b.*\bbefore\b`)
	cxImpOld      = regexp.MustCompile(`\b(?:has|have|had)\s+(?:already\s+)?paid\s+(?:this|the|that)?\s*(?:payee\s+)?before\b|\b(?:already|previously)\s+paid\b|\bknown\s+payee\b|\bexisting\s+payee\b|\bpaid\s+before\b`)
	cxImpFraud    = regexp.MustCompile(`\bconfirmed\b.*\bfraud|\bfraudster\b`)
	cxNegWord     = regexp.MustCompile(`\bnot\b|\bnever\b|\bno\b`)
	cxImpLogin    = regexp.MustCompile(`\blogin\b|\blogged\b`)
	cxImpLoginOK  = regexp.MustCompile(`\bworked\b|\bsucceeded\b|\bsuccessful(?:ly)?\b|\bwas\s+a\s+success\b|\bwent\s+through\b`)
	cxImpLoginBad = regexp.MustCompile(`\bfailed\b|\bunsuccessful\b|\bdid\s+not\s+work\b|\bwas\s+not\s+successful\b|\bdid\s+not\s+succeed\b|\bfailure\b`)
	cxImpHome     = regexp.MustCompile(`\bhome\b|\busual\s+(?:city|district|place|area|location)`)
	cxImpAway     = regexp.MustCompile(`\boutside\b|\baway\s+from\b|\bnot\b|\bother\s+than\b|\belsewhere\b|\bnot\s+in\b|\bdifferent\b`)
)

func (p *cxParser) implicit(t []string) (Cond, bool) {
	desc, w := cxWindow(t)
	if w >= 0 || !cxDescOK(desc) {
		return Cond{}, false
	}
	s := " " + strings.Join(desc, " ") + " "
	switch {
	case cxImpNew.MatchString(s):
		return Leaf("counterparty.is_new", "eq", true), true
	case cxImpOld.MatchString(s) && strings.Contains(s, "payee"):
		return Leaf("counterparty.is_new", "eq", false), true
	case cxImpFraud.MatchString(s):
		return Leaf("counterparty.confirmed_fraud", "eq", !cxNegWord.MatchString(s)), true
	case cxImpLogin.MatchString(s) && cxImpLoginBad.MatchString(s) && !strings.Contains(s, "minutes"):
		return Leaf("event.success", "eq", false), true
	case cxImpLogin.MatchString(s) && cxImpLoginOK.MatchString(s) && !strings.Contains(s, "minutes"):
		return Leaf("event.success", "eq", !cxNegWord.MatchString(s)), true
	case cxImpHome.MatchString(s) && !strings.Contains(s, "qv"):
		return Leaf("txn.geo_is_home", "eq", !cxImpAway.MatchString(s)), true
	}
	return Cond{}, false
}

var (
	cxImpRail  = regexp.MustCompile(`\b(?:sent|made|paid|transferred|goes|went|going|routed)\s+(?:by|over|via|through|on|using)\s+(?:the\s+)?(npsb|beftn|rtgs|internal)\b|\b(npsb|beftn|rtgs)\b|\bby\s+(internal)\s+(?:rail|transfer)`)
	cxImpSeg   = regexp.MustCompile(`\b(students?|salaried|business|elderly|expat_family|general)\b`)
	cxImpAge   = regexp.MustCompile(`(?:^|\s)(18-25|26-35|36-45|46-59|60\+)(?:\s|$)`)
	cxImpEntry = regexp.MustCompile(`\b(online|point_of_sale|pos)\b`)
	cxImpVerd  = regexp.MustCompile(`\b(fraud|legit|legitimate)\b`)
	cxImpType  = regexp.MustCompile(`^\s*(?:it|this|the\s+event|this\s+event|the\s+current\s+event|the\s+event\s+type|this\s+one)\s+(?:is|was)\s+(?:an?\s+)?(login|device change|sim swap|password reset|beneficiary add|transfer|cashout|card payment|bill payment|salary credit|incoming remittance|analyst verdict)\s*$`)
)

func (p *cxParser) implicitEnum(t []string) (Cond, bool) {
	desc, w := cxWindow(t)
	if w >= 0 || !cxDescOK(desc) || cxHasBareNot(desc) || cxOnlyEnumWords(desc) {
		return Cond{}, false
	}
	s := " " + strings.Join(desc, " ") + " "
	if m := cxImpType.FindStringSubmatch(s); m != nil {
		for _, d := range cxEnumDefs {
			if d.cat == "etype" && strings.Join(d.words, " ") == m[1] {
				return Leaf("event.type", "eq", d.val), true
			}
		}
	}
	if strings.Contains(s, " internally ") {
		return Leaf("event.rail", "eq", "INTERNAL"), true
	}
	if m := cxImpRail.FindStringSubmatch(s); m != nil {
		v := m[1] + m[2] + m[3]
		return Leaf("event.rail", "eq", strings.ToUpper(v)), true
	}
	if m := cxImpAge.FindStringSubmatch(s); m != nil {
		return Leaf("event.customer.age_band", "eq", m[1]), true
	}
	if m := cxImpSeg.FindStringSubmatch(s); m != nil && (strings.Contains(s, "customer") || strings.Contains(s, "segment") || strings.Contains(s, "they")) {
		v := strings.ToUpper(strings.TrimSuffix(m[1], "s"))
		if m[1] == "business" {
			v = "BUSINESS"
		}
		return Leaf("event.customer.segment", "eq", v), true
	}
	if m := cxImpEntry.FindStringSubmatch(s); m != nil {
		v := "ONLINE"
		if m[1] != "online" {
			v = "POS"
		}
		return Leaf("event.entry_mode", "eq", v), true
	}
	if m := cxImpVerd.FindStringSubmatch(s); m != nil && strings.Contains(s, "verdict") {
		v := "FRAUD"
		if m[1] != "fraud" {
			v = "LEGIT"
		}
		return Leaf("event.verdict", "eq", v), true
	}
	return Cond{}, false
}

var cxTypeAltRe = regexp.MustCompile(`^(?:it|this|this\s+event|this\s+one|the\s+event|the\s+current\s+event)\s+(?:is|was)\s+(?:either\s+)?(.+)$`)
var cxTypeAltSep = regexp.MustCompile(`\s*(?:,\s*or|,|\bor\b)\s*`)

// typeAlternatives parses "it is (either) an MFS cash-out or a transfer".
func (p *cxParser) typeAlternatives(t []string) (Cond, bool) {
	m := cxTypeAltRe.FindStringSubmatch(strings.Join(t, " "))
	if m == nil {
		return Cond{}, false
	}
	parts := cxTypeAltSep.Split(m[1], -1)
	if len(parts) < 2 && cxComboTypes[strings.TrimPrefix(strings.TrimPrefix(m[1], "an "), "a ")] == nil {
		return Cond{}, false
	}
	var cs []Cond
	for _, pt := range parts {
		w := strings.Fields(pt)
		if len(w) > 0 && (w[0] == "a" || w[0] == "an") {
			w = w[1:]
		}
		ph := strings.Join(w, " ")
		if ts, ok := cxComboTypes[ph]; ok {
			for _, x := range ts {
				cs = append(cs, Leaf("event.type", "eq", x))
			}
			continue
		}
		found := false
		for _, d := range cxEnumDefs {
			if d.cat == "etype" && strings.Join(d.words, " ") == ph {
				cs = append(cs, Leaf("event.type", "eq", d.val))
				found = true
				break
			}
		}
		if !found {
			return Cond{}, false
		}
	}
	return Any(cs...), true
}

// cxHasBareNot reports a negation we did not turn into an operator.
func cxHasBareNot(d []string) bool {
	for k, w := range d {
		if w == "not" || w == "neither" {
			if k+1 < len(d) && (d[k+1] == "counting" || d[k+1] == "including" || d[k+1] == "count" || d[k+1] == "counted" || d[k+1] == "included") {
				continue
			}
			return true
		}
	}
	return false
}

// cxOnlyEnumWords reports a span that is just an enum value ("BEFTN",
// "an elderly customer", "60+"): a list element, never a condition.
func cxOnlyEnumWords(d []string) bool {
	for k := 0; k < len(d); {
		switch d[k] {
		case "a", "an", "the", "customer", "customers", "people", "segment", "age", "band", "group", ",":
			k++
			continue
		}
		hit := false
		for _, e := range cxEnumDefs {
			if cxHas(d, k, e.words...) {
				k += len(e.words)
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

var cxRailAltRe = regexp.MustCompile(`^(.*\b(?:sent|made|paid|transferred|routed|goes|went|going|moved)\s+(?:by|over|via|through|on|using)\s+(?:the\s+)?)((?:npsb|beftn|rtgs|internal)(?:(?:\s*,\s*or\s+|\s*,\s*|\s+or\s+)(?:npsb|beftn|rtgs|internal))+)(?:\s+rails?)?$`)
var cxRailWordRe = regexp.MustCompile(`npsb|beftn|rtgs|internal`)

// railAlternatives parses "it was sent by NPSB or BEFTN".
func (p *cxParser) railAlternatives(t []string) (Cond, bool) {
	m := cxRailAltRe.FindStringSubmatch(strings.Join(t, " "))
	if m == nil {
		return Cond{}, false
	}
	var vals []any
	for _, w := range cxRailWordRe.FindAllString(m[2], -1) {
		vals = append(vals, strings.ToUpper(w))
	}
	return Leaf("event.rail", "in", vals), true
}
