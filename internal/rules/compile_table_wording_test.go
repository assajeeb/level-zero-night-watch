package rules

import (
	"encoding/json"
	"testing"
)

// The keyword table's own wording (Rule Language §2) must map to its keyword
// for every operator form (team fuzz report, 10 Dec).
func TestCompileExactTableWording(t *testing.T) {
	ops := []string{`is "X"`, `is equal to "X"`, `is not equal to "X"`, `is one of "X", "Y"`, `is none of "X", "Y"`,
		`is something other than "X"`, `is missing or null`, `equals "X"`}
	for subj, want := range map[string]string{
		"where this event was made":           "event.geo",
		"the place where this event was made": "event.geo",
		"the bank the money is sent to":       "event.counterparty.bank",
		"how the password was reset":          "event.method",
		"the way the password was last reset": "f.last_reset_method",
	} {
		for _, o := range ops {
			text := "If " + subj + " " + o + ", hold it for the analysts as mule activity and keep checking the rest."
			c, err := CompileText(text)
			if err != nil {
				t.Errorf("%s: %v", text, err)
				continue
			}
			if c.When.Fact != want {
				b, _ := json.Marshal(c.When)
				t.Errorf("%s:\n got %s\nwant fact %s", text, b, want)
			}
		}
	}
}
