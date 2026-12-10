package rules

import (
	"regexp"
	"strings"
)

// Group parser: a backtracking recursive descent over tokens. Plain (unmarked)
// and/or lists are allowed only at the top level or right after a marked
// intro ("all of these:", "three things come together:"); every list item and
// every both/either/not operand must be a leaf or a marked group (§1.7
// "Never a bare A and B or C").

type cxParser struct {
	toks       []string
	quotes     []string
	allowUndef bool
	memoG      map[[3]int]cxRes
	memoL      map[[4]int]cxListRes
	memoLeaf   map[[2]int]cxRes
	budget     int
}

type cxRes struct {
	c  Cond
	ok bool
}

type cxListRes struct {
	cs []Cond
	ok bool
}

const (
	cxKAll     = 0
	cxKAny     = 1
	cxKNeutral = 2
)

func cxNewParser(toks, quotes []string, allowUndef bool) *cxParser {
	return &cxParser{
		toks: toks, quotes: quotes, allowUndef: allowUndef,
		memoG:    map[[3]int]cxRes{},
		memoL:    map[[4]int]cxListRes{},
		memoLeaf: map[[2]int]cxRes{},
		budget:   200000,
	}
}

func (p *cxParser) top() (Cond, bool) {
	return p.g(0, len(p.toks), true)
}

func cxIsPunct(t string) bool {
	return t == "," || t == ";" || t == "." || t == ":"
}

// trim strips separators/fillers at the span edges and enclosing parentheses.
func (p *cxParser) trim(i, j int) (int, int) {
	for {
		changed := false
		for i < j && (cxIsPunct(p.toks[i]) && p.toks[i] != ":" || p.toks[i] == "that" || p.toks[i] == "also" || p.toks[i] == "whether" && false) {
			i++
			changed = true
		}
		for i < j && (cxIsPunct(p.toks[j-1]) || p.toks[j-1] == "and" && false) {
			j--
			changed = true
		}

		if !changed {
			return i, j
		}
	}
}

func (p *cxParser) matchParen(i int) int {
	d := 0
	for k := i; k < len(p.toks); k++ {
		switch p.toks[k] {
		case "(":
			d++
		case ")":
			d--
			if d == 0 {
				return k
			}
		}
	}
	return -1
}

// g parses span [i,j) as one condition.
func (p *cxParser) g(i, j int, plain bool) (Cond, bool) {
	i, j = p.trim(i, j)
	if i >= j {
		return Cond{}, false
	}
	pl := 0
	if plain {
		pl = 1
	}
	key := [3]int{i, j, pl}
	if r, ok := p.memoG[key]; ok {
		return r.c, r.ok
	}
	p.memoG[key] = cxRes{} // guard against cycles
	var c Cond
	var ok bool
	if p.toks[i] == "(" && p.toks[j-1] == ")" && p.matchParen(i) == j-1 {
		// an explicitly bracketed group may hold a plain list
		c, ok = p.g(i+1, j-1, true)
	} else {
		c, ok = p.g2(i, j, plain)
	}
	p.memoG[key] = cxRes{c, ok}
	return c, ok
}

var cxNotPrefixes = [][]string{
	{"it", "is", "not", "the", "case", "that"},
	{"it", "is", "not", "true", "that"},
	{"it", "is", "false", "that"},
	{"not", "the", "case", "that"},
	{"it", "was", "not", "the", "case", "that"},
	{"it", "is", "not", "so", "that"},
}

func (p *cxParser) hasAt(i, j int, ph []string) bool {
	if i+len(ph) > j {
		return false
	}
	for k, w := range ph {
		if p.toks[i+k] != w {
			return false
		}
	}
	return true
}

func (p *cxParser) g2(i, j int, plain bool) (Cond, bool) {
	p.budget--
	if p.budget < 0 {
		return Cond{}, false
	}
	if j-i == 1 {
		switch p.toks[i] {
		case "emptyall":
			return All(), true
		case "emptyany":
			return Any(), true
		}
	}
	// a leaf
	if c, ok := p.leaf(i, j); ok {
		return c, true
	}
	// marked intro list at the start of the span takes the rest of the span
	if c, ok := p.introList(i, j); ok {
		return c, true
	}
	// "it is not the case that <intro>: …" covers the whole intro list
	for _, ph := range cxNotPrefixes {
		if p.hasAt(i, j, ph) {
			k := i + len(ph)
			if c, ok := p.introList(k, j); ok {
				return Not(c), true
			}
		}
	}
	// unmarked list
	if plain {
		if cs, ok := p.items(i, j, cxKAll, -1, true); ok && len(cs) >= 2 {
			return All(cs...), true
		}
		if cs, ok := p.items(i, j, cxKAny, -1, true); ok && len(cs) >= 2 {
			return Any(cs...), true
		}
	}
	// not
	for _, ph := range cxNotPrefixes {
		if p.hasAt(i, j, ph) {
			if c, ok := p.g(i+len(ph), j, false); ok {
				return Not(c), true
			}
		}
	}
	// both / either
	switch p.toks[i] {
	case "both":
		if cs, ok := p.items(i+1, j, cxKAll, 2, false); ok && len(cs) == 2 {
			return All(cs...), true
		}
		if cs, ok := p.items(i+1, j, cxKAll, -1, false); ok && len(cs) >= 2 {
			return All(cs...), true
		}
	case "either":
		if cs, ok := p.items(i+1, j, cxKAny, -1, false); ok && len(cs) >= 2 {
			return Any(cs...), true
		}
	case "neither":
		if cs, ok := p.itemsNor(i+1, j); ok {
			return Not(Any(cs...)), true
		}
	}
	// last resort for a bare "A and B, or C": commas bind weakest
	if plain {
		for _, kind := range []int{cxKAny, cxKAll} {
			if c, ok := p.commaList(i, j, kind); ok {
				return c, true
			}
		}
	}
	return Cond{}, false
}

func (p *cxParser) itemsNor(i, j int) ([]Cond, bool) {
	for k := i + 1; k < j-1; k++ {
		if p.toks[k] == "nor" {
			a, ok1 := p.g(i, k, false)
			if !ok1 {
				continue
			}
			b, ok2 := p.g(k+1, j, false)
			if ok2 {
				return []Cond{a, b}, true
			}
		}
	}
	return nil, false
}

var cxNumWords = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"1": 1, "2": 2, "3": 3, "4": 4, "5": 5, "6": 6, "7": 7, "8": 8, "9": 9, "10": 10, "both": 2,
}

var (
	cxIntroOK  = regexp.MustCompile(`\b(?:these|following|things|conditions|checks|points|parts|of\s+them|criteria|facts|both|all|any|either|together|below)\b`)
	cxIntroAny = regexp.MustCompile(`\b(?:any|either|at\s+least\s+one|one\s+or\s+more|one\s+of|some)\b`)
	cxIntroAll = regexp.MustCompile(`\b(?:all|both|every|each|together|at\s+once|same\s+time)\b`)
	cxIntroBad = regexp.MustCompile(`\b(?:contains?|ignoring|case|is\s+one\s+of|is\s+none\s+of|none)\b|qv\d`)
)

// introList parses "<intro>: item, item, … and/or item" where the intro is a
// marked group phrase.
func (p *cxParser) introList(i, j int) (Cond, bool) {
	colon := -1
	for k := i; k < j && k < i+14; k++ {
		if p.toks[k] == ":" {
			colon = k
			break
		}
	}
	if colon < 0 || colon == j-1 {
		return Cond{}, false
	}
	intro := strings.Join(p.toks[i:colon], " ")
	if !cxIntroOK.MatchString(intro) || cxIntroBad.MatchString(intro) {
		return Cond{}, false
	}
	for _, w := range p.toks[i:colon] {
		if !cxIntroWords[w] {
			if _, isNum := cxNumWords[w]; !isNum {
				return Cond{}, false
			}
		}
	}
	n := -1
	for _, w := range p.toks[i:colon] {
		if v, ok := cxNumWords[w]; ok && w != "one" && w != "1" {
			n = v
		}
	}
	if strings.Contains(intro, "both") {
		n = 2
	}
	kinds := []int{cxKAll, cxKAny}
	if cxIntroAny.MatchString(intro) && !strings.Contains(intro, "both") {
		kinds = []int{cxKAny}
	} else if cxIntroAll.MatchString(intro) {
		kinds = []int{cxKAll}
	}
	for _, k := range kinds {
		cs, ok := p.items(colon+1, j, k, n, false)
		if !ok {
			continue
		}
		if n < 0 && len(cs) < 2 {
			continue
		}
		if k == cxKAll {
			return All(cs...), true
		}
		return Any(cs...), true
	}
	return Cond{}, false
}

// sepKind classifies a separator run [a,b).
func (p *cxParser) sepKind(a, b int) int {
	k := cxKNeutral
	for x := a; x < b; x++ {
		switch p.toks[x] {
		case "and":
			if k == cxKAny {
				return -1
			}
			k = cxKAll
		case "or":
			if k == cxKAll {
				return -1
			}
			k = cxKAny
		}
	}
	return k
}

func cxIsSepTok(t string) bool {
	return t == "," || t == ";" || t == "and" || t == "or" || t == "."
}

// items parses [i,j) as a list of ≥1 items of the given kind. need is the
// exact number of items wanted (-1: any). plain lists need ≥1 typed separator.
func (p *cxParser) items(i, j, kind, need int, plain bool) ([]Cond, bool) {
	i, j = p.trim(i, j)
	if i >= j {
		return nil, false
	}
	pl := 0
	if plain {
		pl = 1
	}
	key := [4]int{i, j, kind*10 + pl, need}
	if r, ok := p.memoL[key]; ok {
		return r.cs, r.ok
	}
	p.memoL[key] = cxListRes{}
	cs, ok := p.items2(i, j, kind, need, plain)
	p.memoL[key] = cxListRes{cs, ok}
	return cs, ok
}

func (p *cxParser) items2(i, j, kind, need int, plain bool) ([]Cond, bool) {
	if need == 0 {
		return nil, false
	}
	type sep struct{ a, b, sk int }
	var seps []sep
	depth := 0
	for a := i; a < j; a++ {
		t := p.toks[a]
		if t == "(" {
			depth++
			continue
		}
		if t == ")" {
			depth--
			continue
		}
		if depth != 0 || !cxIsSepTok(t) || a == i {
			continue
		}
		if a > i && cxIsSepTok(p.toks[a-1]) {
			continue // not the start of a run
		}
		b := a
		for b < j && cxIsSepTok(p.toks[b]) {
			b++
		}
		if b >= j {
			break
		}
		sk := p.sepKind(a, b)
		if sk < 0 || (sk != cxKNeutral && sk != kind) {
			continue
		}
		if p.openIntro(i, a) {
			continue // a colon list runs to the end of its span
		}
		seps = append(seps, sep{a, b, sk})
	}
	nn := need
	if nn > 0 {
		nn--
	}
	try := func(s sep, left Cond) ([]Cond, bool) {
		// plain lists: the separator that makes it typed must appear somewhere
		restPlain := plain && s.sk == cxKNeutral
		rest, ok := p.items(s.b, j, kind, nn, restPlain)
		if !ok {
			return nil, false
		}
		return append([]Cond{left}, rest...), true
	}
	for x, s := range seps {
		left, ok := p.g(i, s.a, false)
		if !ok {
			continue
		}
		// a value list absorbs every following element it can ("one of
		// NPSB, BEFTN, and …"): try the longest same-fact list leaf first
		if lst, isList := cxListLeaf(left); isList {
			for y := len(seps) - 1; y > x; y-- {
				l2, ok2 := p.g(i, seps[y].a, false)
				if !ok2 {
					continue
				}
				if lst2, ok3 := cxListLeaf(l2); ok3 && l2.Fact == left.Fact && l2.Op == left.Op && len(lst2) > len(lst) {
					if r, ok4 := try(seps[y], l2); ok4 {
						return r, true
					}
				}
			}
		}
		if r, ok := try(s, left); ok {
			return r, true
		}
	}
	if need == -1 || need == 1 {
		if plain {
			return nil, false // a plain list needs a typed separator
		}
		c, ok := p.g(i, j, false)
		if ok {
			return []Cond{c}, true
		}
	}
	return nil, false
}

var cxIntroWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`when if where whenever all any one of these those the following things conditions checks
		points parts criteria facts both either together below are is hold holds true met apply applies come comes
		at least or more every each once same time listed here them it that this happen happens satisfied matched
		match occur occurs condition out , must should be following`) {
		m[w] = true
	}
	return m
}()

// openIntro reports whether [i,a) holds an uncounted intro colon at depth 0
// (its list would be cut short by a split at a).
func (p *cxParser) openIntro(i, a int) bool {
	depth := 0
	for k := i; k < a; k++ {
		switch p.toks[k] {
		case "(":
			depth++
		case ")":
			depth--
		case ":":
			if depth != 0 {
				continue
			}
			counted := false
			valueList := false
			for x := k - 1; x >= i && x >= k-8; x-- {
				switch p.toks[x] {
				case "contains", "contain", "containing", "includes", "include", "case", "none":
					valueList = true
				case "one":
					if x > 0 && (p.toks[x-1] == "is" || p.toks[x-1] == "are" || p.toks[x-1] == "was" || p.toks[x-1] == "equals") {
						valueList = true
					}
				}
			}
			if valueList {
				continue
			}
			for x := k - 1; x >= i && x >= k-6; x-- {
				if _, ok := cxNumWords[p.toks[x]]; ok && p.toks[x] != "one" && p.toks[x] != "1" {
					counted = true
				}
			}
			if !counted {
				return true
			}
		}
	}
	return false
}

// commaList splits [i,j) at every depth-0 separator run that holds a comma
// and the kind's connective; each part may itself be a plain list.
func (p *cxParser) commaList(i, j, kind int) (Cond, bool) {
	var parts [][2]int
	start, depth := i, 0
	for a := i; a < j; a++ {
		switch p.toks[a] {
		case "(":
			depth++
			continue
		case ")":
			depth--
			continue
		}
		if depth != 0 || !cxIsSepTok(p.toks[a]) || (a > i && cxIsSepTok(p.toks[a-1])) {
			continue
		}
		b := a
		comma := false
		for b < j && cxIsSepTok(p.toks[b]) {
			if p.toks[b] == "," || p.toks[b] == ";" {
				comma = true
			}
			b++
		}
		if !comma || p.sepKind(a, b) != kind {
			continue
		}
		parts = append(parts, [2]int{start, a})
		start = b
	}
	if len(parts) == 0 {
		return Cond{}, false
	}
	parts = append(parts, [2]int{start, j})
	var cs []Cond
	for _, pt := range parts {
		if pt[0] >= pt[1] || (pt[0] == i && pt[1] == j) {
			return Cond{}, false
		}
		c, ok := p.g(pt[0], pt[1], true)
		if !ok {
			return Cond{}, false
		}
		cs = append(cs, c)
	}
	if kind == cxKAll {
		return All(cs...), true
	}
	return Any(cs...), true
}

func cxListLeaf(c Cond) ([]any, bool) {
	if c.Kind != KindLeaf || (c.Op != "in" && c.Op != "not_in" && c.Op != "contains_any") {
		return nil, false
	}
	l, ok := c.Value.([]any)
	return l, ok
}
