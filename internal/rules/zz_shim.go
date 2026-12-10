//go:build shim

package rules

import (
	"encoding/json"
	"errors"
	"strings"
)

// Test-only stand-in for CompileText: knows the Night 0 texts (Rule Language §1.7).
func CompileText(text string) (Compiled, error) {
	var js string
	switch {
	case strings.Contains(text, "SIM was swapped 60 minutes ago or less, and it's a transfer"),
		strings.HasPrefix(text, "Decline it as an account takeover and freeze"):
		js = `{"when":{"all":[{"fact":"f.mins_since_sim_swap","op":"lte","value":60},{"fact":"counterparty.is_new","op":"eq","value":true},{"any":[{"fact":"event.amount","op":"gte","value":50000},{"fact":"f.out_count_10m","op":"gte","value":1}]}]},"then":{"decision":"DECLINE","reason":"ACCOUNT_TAKEOVER","freeze":true},"stop":true}`
	case strings.Contains(text, "failed to log in 2 or more times in the 45 minutes"):
		js = `{"when":{"all":[{"fact":"f.failed_logins_45m","op":"gte","value":2},{"fact":"f.mins_since_sim_swap","op":"lte","value":60}]},"then":{"decision":"HOLD","reason":"ACCOUNT_TAKEOVER"},"stop":false}`
	default:
		return Compiled{}, errors.New("shim: unknown text")
	}
	var c Compiled
	err := json.Unmarshal([]byte(js), &c)
	return c, err
}
