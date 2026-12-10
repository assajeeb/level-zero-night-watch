package rules

import (
	"encoding/json"
	"testing"
)

// Reviewer findings: texts whose compilation differs from what the text means.
// Differences fail the test (REVIEW-DIFF): every case here was fixed;
// turn t.Logf into t.Errorf once fixed. More probe texts: testdata/review/*.txt.
func TestReviewCompileFindings(t *testing.T) {
	const A = `{"fact":"event.amount","op":"lt","value":100}`
	const B = `{"fact":"event.customer.segment","op":"eq","value":"STUDENT"}`
	const C = `{"fact":"event.rail","op":"eq","value":"RTGS"}`
	const a, b, c = "the amount is less than 100 Taka", "the customer is a student", "it was sent by RTGS"
	const out = " hold it for the analysts as mule activity and keep checking the rest."
	const sum30 = "the total amount of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 30 minutes before this one"
	cases := []struct{ group, text, when string }{
		// --- convention-following texts ---
		{"not-over-list", "If it is not the case that all of these are true: " + a + ", " + b + ", and " + c + ", then" + out, `{"not":{"all":[` + A + `,` + B + `,` + C + `]}}`},
		{"not-over-list", "If it is not the case that any one of these is true: " + a + ", " + b + ", or " + c + ", then" + out, `{"not":{"any":[` + A + `,` + B + `,` + C + `]}}`},
		{"not-over-list", "Hold it for the analysts as mule activity when it is not the case that all of these are true: " + a + ", " + b + " and " + c + ". Keep checking the rest.", `{"not":{"all":[` + A + `,` + B + `,` + C + `]}}`},
		{"outcome-connective", "Hold it for the analysts as mule activity when all of these hold: " + a + ", " + b + ", and " + c + ". After that, keep checking the rest.", `{"all":[` + A + `,` + B + `,` + C + `]}`},
		{"outcome-connective", "If " + a + ", hold it for the analysts as mule activity. After that, keep checking the rest.", A},
		{"outcome-connective", "If " + a + ", decline it as mule activity and don't check any further rules after this one.", A},
		{"outcome-connective", "Three things: " + a + ", " + b + ", and " + c + ". When all three hold, hold it for the analysts as mule activity and keep checking the rest.", `{"all":[` + A + `,` + B + `,` + C + `]}`},
		{"plain-enum", "If the transfer was sent internally," + out, `{"fact":"event.rail","op":"eq","value":"INTERNAL"}`},
		{"plain-enum", "If it is an MFS cash-out or a transfer," + out, `{"any":[{"fact":"event.type","op":"eq","value":"MFS_CASHOUT"},{"fact":"event.type","op":"eq","value":"TRANSFER"}]}`},
		// --- reviewer's own wording (hardening) ---
		{"include-current", "If " + sum30 + ", with this one added, is more than 5 Taka," + out, `{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`},
		{"include-current", "If " + sum30 + ", current event included, is more than 5 Taka," + out, `{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`},
		{"include-current", "If " + sum30 + ", this payment as well, is more than 5 Taka," + out, `{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`},
		{"include-current", "If the number of different accounts that sent transfers to the same payee account in the 60 minutes before this one, with this transfer added, is 3 or more," + out, `{"fact":"f.senders_to_cp_60m","op":"gte","value":3}`},
		{"feature-vs-event-field", "If the device the customer most recently changed to is missing or null," + out, `{"fact":"f.new_device","op":"is_missing","value":null}`},
		{"feature-vs-event-field", "If the way the password was last reset is one of \"CALL_CENTER\", \"EMAIL_LINK\"," + out, `{"fact":"f.last_reset_method","op":"in","value":["CALL_CENTER","EMAIL_LINK"]}`},
		{"dropped-negation", "If the customer is not a student," + out, `{"fact":"event.customer.segment","op":"neq","value":"STUDENT"}`},
	}
	for _, cse := range cases {
		got, err := CompileText(cse.text)
		if err != nil {
			t.Errorf("REVIEW-DIFF [%s] ERR (rule would be skipped)\n  text: %s\n  want: %s", cse.group, cse.text, cse.when)
			continue
		}
		g, _ := json.Marshal(got.When)
		if string(g) != cse.when {
			t.Errorf("REVIEW-DIFF [%s]\n  text: %s\n  want: %s\n  got:  %s", cse.group, cse.text, cse.when, g)
		}
	}
}
