package rules

import "regexp"

// Rewrites tried only after a text failed to compile as written. Each turns
// a conventional phrasing into an equivalent one the parser reads.
var cxRewrites = []struct {
	re  *regexp.Regexp
	rep string
}{
	// "the customer had not been active for 3 days or more (before tonight)"
	// → "the customer was last active 3 days ago or more"
	{regexp.MustCompile(`(?i)\b(?:had|has)\s+(?:not|n't)\s+been\s+active\s+for\s+(\d+)\s+days?\s+or\s+(more|less)(?:\s+before\s+tonight)?`), `was last active $1 days ago or $2`},
	{regexp.MustCompile(`(?i)\b(?:had|has)n't\s+been\s+active\s+for\s+(\d+)\s+days?\s+or\s+(more|less)(?:\s+before\s+tonight)?`), `was last active $1 days ago or $2`},
	{regexp.MustCompile(`(?i)\b(?:had|has)\s+been\s+inactive\s+for\s+(\d+)\s+days?\s+or\s+(more|less)(?:\s+before\s+tonight)?`), `was last active $1 days ago or $2`},
	// "the customer is either a student or an expat family customer"
	// → "either the customer is a student or the customer is an expat family customer"
	{regexp.MustCompile(`(?i)\b((?:the|this|their)\s+[a-z' ]{1,40}?)\s+(is|was)\s+either\s+((?:a|an)\s+[a-z\- ]{1,40}?)\s+or\s+((?:a|an)\s+[a-z\- ]{1,40}?)(\s*[,;.]|\s+and\b|$)`), `either $1 $2 $3 or $1 $2 $4$5`},
}

func cxRewrite(text string) (string, bool) {
	out := text
	for _, r := range cxRewrites {
		out = r.re.ReplaceAllString(out, r.rep)
	}
	return out, out != text
}
