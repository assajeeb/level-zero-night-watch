package rules

// English → rule compiler (Rule Language §1.7).
//
// Pipeline: protect quoted values → normalise (lower-case, contractions,
// multi-word tokens whose "and"/"or" must never split) → cut the outcome and
// stop spans → recursive-descent group parser over tokens (with backtracking)
// → leaf parser (operator + value, window, fact by signature).
//
// All identifiers are prefixed with cx to stay clear of the rest of the
// package.

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// CompileText turns one rule's English text into its compiled form.
func CompileText(text string) (Compiled, error) {
	c, err := compileTextOnce(text)
	if err == nil {
		return c, nil
	}
	// Only for texts that failed: retry once with conservative rewrites of
	// conventional phrasings (see compile_rewrite.go). A text that compiles
	// as written is never rewritten.
	if alt, ok := cxRewrite(text); ok {
		if c2, err2 := compileTextOnce(alt); err2 == nil {
			return c2, nil
		}
	}
	return c, err
}

func compileTextOnce(text string) (Compiled, error) {
	norm, quotes := cxPreprocess(text)
	then, stop, cond, err := cxSplitOutcome(norm)
	if err != nil {
		return Compiled{}, err
	}
	toks := cxTokenize(cond)
	if len(toks) == 0 {
		return Compiled{}, errors.New("compile: no condition found")
	}
	for _, allowUndef := range []bool{false, true} {
		p := cxNewParser(toks, quotes, allowUndef)
		if c, ok := p.top(); ok {
			return Compiled{When: c, Then: then, Stop: stop}, nil
		}
	}
	return Compiled{}, fmt.Errorf("compile: cannot understand condition %q", cond)
}

// ---------------------------------------------------------------- preprocess

const cxQuotePrefix = "qv"

// cxProtect replaces every double-quoted span (straight or curly quotes) by a
// placeholder token qvN and returns the exact inner texts.
func cxProtect(s string) (string, []string) {
	var b strings.Builder
	var quotes []string
	rs := []rune(s)
	isQ := func(r rune) bool { return r == '"' || r == '“' || r == '”' || r == '„' || r == '″' }
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if !isQ(r) {
			b.WriteRune(r)
			continue
		}
		// find the closing quote
		end := -1
		for k := i + 1; k < len(rs); k++ {
			if isQ(rs[k]) {
				end = k
				break
			}
		}
		if end < 0 { // unbalanced: drop the stray quote
			continue
		}
		fmt.Fprintf(&b, " %s%d ", cxQuotePrefix, len(quotes))
		quotes = append(quotes, string(rs[i+1:end]))
		i = end
	}
	return b.String(), quotes
}

var cxReplacers = []struct {
	re  *regexp.Regexp
	rep string
}{
	// contractions
	{regexp.MustCompile(`\b(it|that|there|what|this)'s\b`), "$1 is"},
	{regexp.MustCompile(`\bdon't\b|\bdont\b`), "do not"},
	{regexp.MustCompile(`\bdoesn't\b`), "does not"},
	{regexp.MustCompile(`\bdidn't\b`), "did not"},
	{regexp.MustCompile(`\bisn't\b`), "is not"},
	{regexp.MustCompile(`\baren't\b`), "are not"},
	{regexp.MustCompile(`\bwasn't\b`), "was not"},
	{regexp.MustCompile(`\bweren't\b`), "were not"},
	{regexp.MustCompile(`\bhasn't\b`), "has not"},
	{regexp.MustCompile(`\bhaven't\b`), "have not"},
	{regexp.MustCompile(`\bhadn't\b`), "had not"},
	{regexp.MustCompile(`\bwon't\b`), "will not"},
	{regexp.MustCompile(`\bcan't\b|\bcannot\b`), "can not"},
	{regexp.MustCompile(`\bshouldn't\b`), "should not"},
	{regexp.MustCompile(`\b(they|we|you)'ve\b`), "$1 have"},
	{regexp.MustCompile(`\b(they|we|you)'re\b`), "$1 are"},
	{regexp.MustCompile(`\b(they|we|you|it)'d\b`), "$1 had"},
	{regexp.MustCompile(`\bper cent\b|%`), " percent"},
	// age bands said with words
	{regexp.MustCompile(`\b(aged|age band(?: is| of)?|age group(?: is| of)?|age bracket(?: is| of)?)\s+(?:of\s+)?60\s+(?:years\s+)?(?:or|and)\s+(?:more|older|over|above)\b`), "$1 60+"},
	{regexp.MustCompile(`\b(aged|age band(?: is| of)?|age group(?: is| of)?)\s+(18|26|36|46)\s+to\s+(25|35|45|59)\b`), "$1 $2-$3"},
	// "an elderly customer aged 60+": segment and age band in one noun phrase
	{regexp.MustCompile(`\b((?:student|salaried|business|elderly|general|expat[ _]family|farmer|freelancer)\s+customers?)\s+(aged\s+(?:60\+|\d+-\d+))`), "$1 and the customer is $2"},
	// fixed phrases of the keyword table whose "or"/"and" must never split
	{regexp.MustCompile(`\b(?:city|town)\s+or\s+district\b|\bdistrict\s+or\s+city\b`), "city_or_district"},
	{regexp.MustCompile(`\(\s*both\s+ends\s+(?:of\s+the\s+window\s+)?(?:are\s+)?included\s*\)|,?\s*both\s+ends\s+(?:of\s+the\s+window\s+)?(?:are\s+)?included\b`), " "},
	{regexp.MustCompile(`\bup\s+to\s+and\s+including\b`), "including"},
	{regexp.MustCompile(`,?\s+and\s+(counting|including|this\s+(?:one|payment|event|transfer)\s+(?:itself|too|as\s+well|included))\b`), " , $1"},
	{regexp.MustCompile(`\b(?:in|within|from)\s+the\s+(18-25|26-35|36-45|46-59|60\+)\s+(?:age\s+)?(?:band|group|bracket|range)\b`), "aged $1"},
	{regexp.MustCompile(`\b(?:in|within|from)\s+the\s+(?:age\s+)?(?:band|group|bracket|range)\s+(18-25|26-35|36-45|46-59|60\+)`), "aged $1"},
	{regexp.MustCompile(`\b(?:in|within)\s+the\s+60\s+or\s+(?:more|older|over|above)\s+age\s+(?:band|group|bracket)\b`), "aged 60+"},
	{regexp.MustCompile(`\b(aged|age band(?: is| of)?|age group(?: is| of)?)\s+(18|26|36|46)\s+(?:to|through|-)\s+(25|35|45|59)\b`), "$1 $2-$3"},
	{regexp.MustCompile(`\bsuccessful\s+or\s+not\b`), "successful_or_not"},
	{regexp.MustCompile(`\b(?:did|do|does|were|was)\s+not\s+(?:work|succeed|go\s+through)\b|\b(?:were|was)\s+not\s+successful\b`), "failed"},
	{regexp.MustCompile(`\bwhose\s+(?:payee's\s+)?(?:first[\s-]seen|first[\s-]paid)(?:\s+date)?\s+is\s+(?:missing\s+or\s+null|null|missing)\b`), "to payees never paid before"},
	// event-kind words
	{regexp.MustCompile(`\b(?:mfs\s+)?cash[\s-]?outs\b`), "cashouts"},
	{regexp.MustCompile(`\b(?:mfs\s+)?cash[\s-]?out\b`), "cashout"},
	{regexp.MustCompile(`\blog[\s-]ins\b`), "logins"},
	{regexp.MustCompile(`\blog[\s-]in\b`), "login"},
	{regexp.MustCompile(`\bsign[\s-]ins?\b`), "logins"},
	{regexp.MustCompile(`\bsim[\s-]?swaps?\b`), "sim swap"},
	{regexp.MustCompile(`\bpoint[\s-]of[\s-]sale\b`), "point_of_sale"},
	{regexp.MustCompile(`\bexpat[\s_-]famil(?:y|ies)\b`), "expat_family"},
	{regexp.MustCompile(`\bfraud\s+reason\b`), "fraud_reason"},
}

// four kinds of outgoing payment, in any order
var (
	cxKind  = `(?:(?:an?|the)\s+)?(?:transfers?|cashouts?|card\s+payments?|bill\s+payments?)`
	cxKSep  = `(?:\s*,\s*(?:or\s+|and\s+)?|\s+(?:or|and|and/or)\s+)`
	cxRun   = cxKind + cxKSep + cxKind + cxKSep + cxKind + cxKSep + cxKind
	cxOutRe = []*regexp.Regexp{
		regexp.MustCompile(`\boutgoing\s+payments?(?:\s+of\s+any\s+kind)?\s*\(\s*` + cxRun + `\s*\)`),
		regexp.MustCompile(`\boutgoing\s+payments?(?:\s+of\s+any\s+kind)?\s*(?:,|:|\bnamely\b|\bthat\s+is\b)\s*` + cxRun + `(?:\s*,)?`),
		regexp.MustCompile(`\(\s*` + cxRun + `\s*\)`),
		regexp.MustCompile(`\b` + cxRun),
	}
	cxOutWord  = regexp.MustCompile(`\boutgoing\s+payments?\b`)
	cxOutDup   = regexp.MustCompile(`\boutgoingpayments(?:\s+outgoingpayments)+\b`)
	cxKindName = regexp.MustCompile(`transfer|cashout|card|bill`)
)

var cxReplacers2 = []struct {
	re  *regexp.Regexp
	rep string
}{
	{regexp.MustCompile(`\btransfers?\s+(?:or|and|and/or)\s+(?:an?\s+|the\s+)?cashouts?\b`), "transfersorcashouts"},
	{regexp.MustCompile(`\bcashouts?\s+(?:or|and|and/or)\s+(?:an?\s+|the\s+)?transfers?\b`), "cashoutsortransfers"},
	{regexp.MustCompile(`\btransfers?\s+(?:or|and|and/or)\s+(?:an?\s+|the\s+)?logins?\b`), "transfersorlogins"},
	{regexp.MustCompile(`\blogins?\s+(?:or|and|and/or)\s+(?:an?\s+|the\s+)?transfers?\b`), "loginsortransfers"},
	{regexp.MustCompile(`\bor\s+(?:more|greater|higher|above|over|bigger|larger)\b`), "or_more"},
	{regexp.MustCompile(`\bor\s+(?:less|fewer|lower|below|under|smaller)\b`), "or_less"},
	{regexp.MustCompile(`\bmissing\s+or\s+null\b|\bnull\s+or\s+missing\b|\babsent\s+or\s+null\b`), "missing_or_null"},
	// empty groups
	{regexp.MustCompile(`\ball\s+of\s+an\s+empty\s+(?:list|set)\s+of\s+conditions(?:\s+(?:are|is)\s+(?:met|true|satisfied))?(?:\s*,?\s*(?:which|so\s+it|so\s+this|and\s+so|that)\s+(?:is|are)\s+(?:always|never)\s+(?:true|false|met))?`), " emptyall "},
	{regexp.MustCompile(`\b(?:any|one)(?:\s+one)?\s+of\s+an\s+empty\s+(?:list|set)\s+of\s+conditions(?:\s+(?:are|is)\s+(?:met|true|satisfied))?(?:\s*,?\s*(?:which|so\s+it|so\s+this|and\s+so|that)\s+(?:is|are)\s+(?:always|never)\s+(?:true|false|met))?`), " emptyany "},
	// empty lists of values
	{regexp.MustCompile(`\b(one|none|any)\s+of\s+(?:an\s+|the\s+)?empty\s+(?:list|set)(?:\s+of\s+(?:values|strings|words|items|elements|texts|phrases))?(?:\s*,?\s*(?:which|so\s+it|so\s+this|and\s+so|that)\s+(?:is|are|can\s+be)\s+(?:never|always)\s+(?:true|false|met|matched|satisfied))?`), "$1 of emptylist"},
	{regexp.MustCompile(`\ban\s+empty\s+(?:list|set)(?:\s+of\s+(?:values|strings|words|items))?(?:\s*,?\s*(?:which|so\s+it|that)\s+(?:is|are)\s+(?:never|always)\s+(?:true|false|met|matched))?`), " emptylist "},
	// connective fillers
	{regexp.MustCompile(`\bon\s+top\s+of\s+(?:both\s+of\s+|all\s+of\s+|each\s+of\s+|all\s+)?(?:those|that|these|this|them|it|the\s+above)(?:\s+(?:two|three|four|five|conditions|things))?\b(?:\s*,)?`), " "},
	{regexp.MustCompile(`\bin\s+addition(?:\s+to\s+(?:that|those|this|these|all\s+that|both))?\b(?:\s*,)?`), " "},
	{regexp.MustCompile(`\band\s+also\b`), "and"},
	{regexp.MustCompile(`\band\s+additionally\b|\badditionally\b`), "and"},
	{regexp.MustCompile(`\bas\s+well\s+as\b`), "and"},
}

var cxSpaceRe = regexp.MustCompile(`\s+`)

// cxPreprocess returns the normalised lower-case text and the quoted values.
func cxPreprocess(text string) (string, []string) {
	s, quotes := cxProtect(text)
	s = strings.NewReplacer("’", "'", "‘", "'", "ʼ", "'", "`", "'", "—", " , ", "–", "-", " ", " ", "\t", " ", "\n", " ", "\r", " ", "…", " ").Replace(s)
	s = strings.ToLower(s)
	// space out punctuation (keep hyphens, apostrophes, + and _ inside words)
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		switch r {
		case ',', ';', ':', '(', ')', '[', ']', '!', '?':
			b.WriteString(" ")
			b.WriteRune(r)
			b.WriteString(" ")
		case '.':
			// a full stop unless it sits between two digits
			if i > 0 && i+1 < len(rs) && rs[i-1] >= '0' && rs[i-1] <= '9' && rs[i+1] >= '0' && rs[i+1] <= '9' {
				b.WriteRune(r)
			} else {
				b.WriteString(" . ")
			}
		default:
			b.WriteRune(r)
		}
	}
	s = " " + cxSpaceRe.ReplaceAllString(b.String(), " ") + " "
	for _, r := range cxReplacers {
		s = r.re.ReplaceAllString(s, r.rep)
	}
	s = cxNormOutgoing(s)
	for _, r := range cxReplacers2 {
		s = r.re.ReplaceAllString(s, r.rep)
	}
	s = cxSpaceRe.ReplaceAllString(s, " ")
	return s, quotes
}

func cxNormOutgoing(s string) string {
	for _, re := range cxOutRe {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			seen := map[string]bool{}
			for _, k := range cxKindName.FindAllString(m, -1) {
				seen[k] = true
			}
			if len(seen) == 4 {
				return " outgoingpayments "
			}
			return m
		})
	}
	s = cxOutWord.ReplaceAllString(s, "outgoingpayments")
	s = cxOutDup.ReplaceAllString(s, "outgoingpayments")
	return s
}

// ---------------------------------------------------------------- outcome

var (
	cxReasonRe = regexp.MustCompile(`\b(?:as|for|with\s+(?:the\s+)?reason|reason(?:\s+being)?|citing|under)\s*:?\s+(?:an?\s+)?(?:likely\s+|suspected\s+|possible\s+)?(account\s+takeover|mule\s+activity|social\s+engineering\s+scam|card\s+testing|dormant\s+reactivation)\b|\b(?:with|for|giving|citing|and)\s+no\s+fraud_reason\b|\b(?:with|for)\s+(?:the\s+)?reason\s+none\b`)
	cxDecRe    = regexp.MustCompile(`\b(declin(?:e|ed|es|ing)|approv(?:e|ed|es|ing|al)|hold|holds|held|holding)\b`)
	cxFreezeRe = regexp.MustCompile(`\b(?:and\s+)?(?:also\s+)?(?:then\s+)?(?:(?:do\s+not\s+forget|remember|make\s+sure|be\s+sure)\s+to\s+)?freez(?:e|es|ing)\s+(?:the|their|this|its|the\s+customer's|that)\s+account\b|\b(?:and\s+)?(?:the|their|this)\s+account\s+(?:should\s+be\s+|must\s+be\s+|is\s+|gets\s+|will\s+be\s+)?frozen\b|\b(?:and\s+)?freeze\s+it\b`)
	cxStopRe   = regexp.MustCompile(`(?:\b(?:once|if|when|after)\s+(?:that|this|it|the\s+rule|this\s+rule|the\s+condition)\s+(?:matches|fires|applies|hits|has\s+matched|is\s+true|holds|triggers)\s*,?\s*(?:then\s+)?)?\b(?:do\s+not|never|you\s+should\s+not|should\s+not)\s+(?:check|evaluate|look\s+at|consider|run|apply)\s+any\s+(?:further|more|other|later|subsequent|remaining)\s+rules?\b|\bcheck\s+no\s+(?:further|more|other)\s+rules\b|\bno\s+(?:further|more|other)\s+rules\s+(?:are|should\s+be|get)\s+checked\b`)
	cxKeepRe   = regexp.MustCompile(`(?:\b(?:once|if|when|after)\s+(?:that|this|it|the\s+rule|this\s+rule)\s+(?:matches|fires|applies|hits|has\s+matched|is\s+true|triggers)\s*,?\s*(?:then\s+)?)?\b(?:keep|continue|carry\s+on|go\s+on)\s+(?:checking|evaluating|with|to\s+check)\s+(?:the\s+)?(?:rest|remaining\s+rules|other\s+rules|later\s+rules|next\s+rules)(?:\s+of\s+the\s+rules)?\b`)
)

var cxReasonCode = map[string]string{
	"account takeover":        "ACCOUNT_TAKEOVER",
	"mule activity":           "MULE_ACTIVITY",
	"social engineering scam": "SOCIAL_ENGINEERING_SCAM",
	"card testing":            "CARD_TESTING",
	"dormant reactivation":    "DORMANT_REACTIVATION",
}

// cxHoldIsCondition reports whether the "hold" at [a,b) is the verb of a
// condition ("all of these hold:", "both of these hold").
func cxHoldIsCondition(s string, a, b int) bool {
	w := s[a:b]
	if !strings.HasPrefix(w, "hold") {
		return false
	}
	after := strings.TrimSpace(s[b:])
	if strings.HasPrefix(after, ":") || strings.HasPrefix(after, "true") {
		return true
	}
	before := strings.Fields(s[:a])
	if len(before) > 0 {
		switch before[len(before)-1] {
		case "these", "conditions", "things", "following", "all", "both", "which", "that", "they", "those", "each", "every", "one", "two", "three", "four", "five", "also", "together":
			return true
		}
	}
	return false
}

type cxSpan struct{ a, b int }

func cxSplitOutcome(s string) (Then, bool, string, error) {
	var then Then
	var cuts []cxSpan

	// reason
	rm := cxReasonRe.FindAllStringSubmatchIndex(s, -1)
	reasonA, reasonB := -1, -1
	if len(rm) > 0 {
		m := rm[len(rm)-1]
		reasonA, reasonB = m[0], m[1]
		if m[2] >= 0 {
			key := cxSpaceRe.ReplaceAllString(s[m[2]:m[3]], " ")
			then.Reason = cxReasonCode[key]
		} else {
			then.Reason = "NONE"
		}
	} else if m := cxReasonBareRe.FindAllStringSubmatchIndex(s, -1); len(m) > 0 {
		x := m[len(m)-1]
		reasonA, reasonB = x[0], x[1]
		if x[2] >= 0 {
			then.Reason = cxReasonCode[cxSpaceRe.ReplaceAllString(s[x[2]:x[3]], " ")]
		} else {
			then.Reason = "NONE"
		}
	} else {
		then.Reason = "NONE"
	}

	// decision: nearest decision verb before the reason, else after it, else anywhere
	dm := cxDecRe.FindAllStringSubmatchIndex(s, -1)
	decIdx := -1
	if reasonA >= 0 {
		for k := len(dm) - 1; k >= 0; k-- {
			if dm[k][1] <= reasonA && reasonA-dm[k][1] <= 120 && !cxHoldIsCondition(s, dm[k][0], dm[k][1]) {
				decIdx = k
				break
			}
		}
		if decIdx < 0 {
			for k := range dm {
				if dm[k][0] >= reasonB && dm[k][0]-reasonB <= 60 && !cxHoldIsCondition(s, dm[k][0], dm[k][1]) {
					decIdx = k
					break
				}
			}
		}
	}
	if decIdx < 0 {
		for k := len(dm) - 1; k >= 0; k-- {
			if !cxHoldIsCondition(s, dm[k][0], dm[k][1]) {
				decIdx = k
				break
			}
		}
	}
	if decIdx < 0 {
		return then, false, "", errors.New("compile: no decision")
	}
	dA, dB := dm[decIdx][0], dm[decIdx][1]
	switch w := s[dA:dB]; {
	case strings.HasPrefix(w, "declin"):
		then.Decision = Decline
	case strings.HasPrefix(w, "approv"):
		then.Decision = Approve
	default:
		then.Decision = Hold
	}
	// "put it on hold" / "place it on hold"
	if then.Decision == Hold {
		pre := s[:dA]
		if loc := cxPutOnRe.FindStringIndex(pre); loc != nil {
			dA = loc[0]
		}
	}
	oa, ob := dA, dB
	if reasonA >= 0 {
		// one span when only filler sits between decision and reason
		ga, gb := dB, reasonA
		if reasonB <= dA {
			ga, gb = reasonB, dA
		}
		if ga <= gb && cxGapRe.MatchString(s[ga:gb]) {
			if reasonA < oa {
				oa = reasonA
			}
			if reasonB > ob {
				ob = reasonB
			}
		} else {
			cuts = append(cuts, cxSpan{reasonA, reasonB})
		}
	}
	cuts = append(cuts, cxSpan{oa, ob})

	noFreeze := cxNoFreezeRe.FindAllStringIndex(s, -1)
	for _, m := range cxFreezeRe.FindAllStringIndex(s, -1) {
		negated := false
		for _, n := range noFreeze {
			if m[0] < n[1] && n[0] < m[1] {
				negated = true
			}
		}
		if negated {
			continue
		}
		then.Freeze = true
		cuts = append(cuts, cxSpan{m[0], m[1]})
	}

	for _, m := range cxNoFreezeRe.FindAllStringIndex(s, -1) {
		cuts = append(cuts, cxSpan{m[0], m[1]})
	}
	stop := false
	foundStop := false
	if m := cxStopRe.FindAllStringIndex(s, -1); len(m) > 0 {
		stop, foundStop = true, true
		for _, x := range m {
			cuts = append(cuts, cxSpan{x[0], x[1]})
		}
	}
	if m := cxKeepRe.FindAllStringIndex(s, -1); len(m) > 0 {
		if !foundStop {
			stop = false
		}
		foundStop = true
		for _, x := range m {
			cuts = append(cuts, cxSpan{x[0], x[1]})
		}
	}
	if !foundStop {
		return then, false, "", errors.New("compile: no stop phrase")
	}
	if then.Decision != Decline {
		then.Freeze = false
	}

	// cut out the outcome spans
	mark := make([]bool, len(s))
	for _, c := range cuts {
		for k := c.a; k < c.b && k < len(s); k++ {
			mark[k] = true
		}
	}
	var pieces []string
	var cur strings.Builder
	for k := 0; k < len(s); k++ {
		if mark[k] {
			if cur.Len() > 0 {
				pieces = append(pieces, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(s[k])
	}
	if cur.Len() > 0 {
		pieces = append(pieces, cur.String())
	}
	var conds []string
	for _, p := range pieces {
		p = cxCleanPiece(p)
		if p != "" {
			conds = append(conds, p)
		}
	}
	if len(conds) == 1 && cxAlwaysRe.MatchString(conds[0]) {
		return then, stop, "emptyall", nil
	}
	if len(conds) == 0 {
		return then, stop, "", errors.New("compile: no condition")
	}
	if len(conds) > 1 {
		// Conditions are said in one place; tolerate split leftovers by joining.
		return then, stop, strings.Join(conds, " , and "), nil
	}
	return then, stop, conds[0], nil
}

var (
	cxLeadRe  = regexp.MustCompile(`^(?:\s|,|;|\.|:)*(?:(?:and|then|so|but|also|only|just|otherwise|after\s+that|after\s+this|afterwards|the\s+rule\s+is|this\s+rule|(?:once|when|after|if)\s+(?:that|this|it)\s+(?:matches|fires|applies))\b(?:\s|,|;|:)*)*(?:(?:if|when|whenever|where|in\s+case|in\s+the\s+case\s+that|provided(?:\s+that)?|as\s+long\s+as|for\s+(?:any|an|every)\s+event\s+(?:where|in\s+which)|any\s+time|each\s+time|every\s+time)\b)?`)
	cxTrailRe = regexp.MustCompile(`(?:\s|,|;|\.|:|\bafter\s+(?:that|this(?:\s+one)?|it)\b|\bafterwards\b|\b(?:when|if|once|where)\s+(?:all\s+|both\s+|each\s+)?(?:three|two|four|five|both|these|those|all|they|them|of\s+these|of\s+them|all\s+of\s+(?:them|these|those)|this|that|it|the\s+(?:above|conditions|things))(?:\s+(?:things|conditions))?\s+(?:hold|holds|are\s+true|is\s+true|come\s+together|apply|applies|match|matches|are\s+met|is\s+met|happen|occur)\b|\bthen\b|\bso\b|\band\b|\bplease\b|\bfor\s+(?:the\s+)?analysts?(?:\s+to\s+review)?\b|\bfor\s+(?:manual\s+)?review\b|\b(?:it|this(?:\s+one)?|the\s+(?:event|transaction|payment|transfer))\s+(?:should|must|will|is\s+to)\s+be\b|\b(?:you|we)\s+(?:should|must)\b|\bshould\b|\bmust\b|\b(?:put|place)\s+it(?:\s+on)?\b|\bwe\b|\byou\b)+$`)
	cxFillRe  = regexp.MustCompile(`^(?:\s|,|;|\.|:|\b(?:and|then|also|so|it|for|the|analysts?|review|to|be|should|must|is|once|that|this|matches|please|finally|plus|too|as|well|one|on|put|place|we|you|manual|event|after|afterwards|rule|next|in|any|case)\b)*$`)
)

func cxCleanPiece(p string) string {
	if cxFillRe.MatchString(p) {
		return ""
	}
	for {
		q := cxLeadRe.ReplaceAllString(p, "")
		q = cxTrailRe.ReplaceAllString(q, "")
		q = strings.TrimSpace(q)
		if q == p {
			break
		}
		p = q
	}
	if cxFillRe.MatchString(p) {
		return ""
	}
	return p
}

// cxTokenize splits normalised text into tokens.
func cxTokenize(s string) []string {
	f := strings.Fields(s)
	out := f[:0]
	for _, t := range f {
		if t == "[" {
			t = "("
		} else if t == "]" {
			t = ")"
		} else if t == "!" || t == "?" {
			t = "."
		}
		out = append(out, t)
	}
	return out
}

var cxPutOnRe = regexp.MustCompile(`\b(?:put|place|placed|keep|kept)\s+(?:it|this|the\s+\w+|this\s+\w+)?\s*on\s+$`)

var (
	cxReasonBareRe = regexp.MustCompile(`\b(account\s+takeover|mule\s+activity|social\s+engineering\s+scam|card\s+testing|dormant\s+reactivation)\b|\bno\s+fraud_reason\b`)
	cxGapRe        = regexp.MustCompile(`^(?:\s|,|\b(?:it|this|this\s+one|the\s+(?:event|payment|transaction|transfer)|for|the|analysts?|to|review|and|then|be|should|must|is|marked|flagged|as|with|reason|on|so|please)\b)*$`)
)

var (
	cxNoFreezeRe = regexp.MustCompile(`\b(?:but\s+|and\s+)?(?:do\s+not|never|without)\s+freez(?:e|ing)\s+(?:the|their|this|its)\s+account\b`)
	cxAlwaysRe   = regexp.MustCompile(`^(?:always|in\s+(?:all|every)\s+cases?|(?:for|on)\s+(?:every|each|any|all)\s+events?|unconditionally|no\s+matter\s+what)$`)
)
