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

// Team report (10 Dec, 21:08): conventional phrasings the parser rejected.
func TestCompileRewriteOnFailure(t *testing.T) {
	for text, want := range map[string]string{
		"If the customer is either a student or an expat family customer, hold it for the analysts as mule activity and keep checking the rest.":       `{"any":[{"fact":"event.customer.segment","op":"eq","value":"STUDENT"},{"fact":"event.customer.segment","op":"eq","value":"EXPAT_FAMILY"}]}`,
		"If the customer had not been active for 3 days or more before tonight, hold it for the analysts as mule activity and keep checking the rest.": `{"fact":"event.customer.last_active_days","op":"gte","value":3}`,
		"If the customer hasn't been active for 30 days or more, hold it for the analysts as mule activity and keep checking the rest.":                `{"fact":"event.customer.last_active_days","op":"gte","value":30}`,
	} {
		c, err := CompileText(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if b, _ := json.Marshal(c.When); string(b) != want {
			t.Errorf("%s:\n got %s\nwant %s", text, b, want)
		}
	}
}

// Final review (10 Dec, 21:35): segment and age band in one noun phrase.
func TestCompileSegmentWithAge(t *testing.T) {
	for text, want := range map[string]string{
		"If the customer is a salaried customer aged 26 to 35, hold it for the analysts as mule activity and keep checking the rest.":   `{"all":[{"fact":"event.customer.segment","op":"eq","value":"SALARIED"},{"fact":"event.customer.age_band","op":"eq","value":"26-35"}]}`,
		"If the customer is an elderly customer aged 60 or more, hold it for the analysts as mule activity and keep checking the rest.": `{"all":[{"fact":"event.customer.segment","op":"eq","value":"ELDERLY"},{"fact":"event.customer.age_band","op":"eq","value":"60+"}]}`,
	} {
		c, err := CompileText(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if b, _ := json.Marshal(c.When); string(b) != want {
			t.Errorf("%s:\n got %s\nwant %s", text, b, want)
		}
	}
}
