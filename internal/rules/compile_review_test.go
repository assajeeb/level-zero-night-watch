package rules

import "testing"

// Reviewer findings (review_test.go), as hard assertions.
func TestCompileReviewFixed(t *testing.T) {
	const A = `{"fact":"event.amount","op":"lt","value":100}`
	const B = `{"fact":"event.customer.segment","op":"eq","value":"STUDENT"}`
	const C = `{"fact":"event.rail","op":"eq","value":"RTGS"}`
	const a, b, c = "the amount is less than 100 Taka", "the customer is a student", "it was sent by RTGS"
	const out = " hold it for the analysts as mule activity and keep checking the rest."
	const sum30 = "the total amount of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 30 minutes before this one"
	const th = `,"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`
	const thD = `,"then":{"decision":"DECLINE","reason":"MULE_ACTIVITY","freeze":false},"stop":true}`
	w := func(s string) string { return `{"when":` + s + th }
	cases := []cxCase{
		{"not all list", "If it is not the case that all of these are true: " + a + ", " + b + ", and " + c + ", then" + out, w(`{"not":{"all":[` + A + `,` + B + `,` + C + `]}}`)},
		{"not any list", "If it is not the case that any one of these is true: " + a + ", " + b + ", or " + c + ", then" + out, w(`{"not":{"any":[` + A + `,` + B + `,` + C + `]}}`)},
		{"not list outcome first", "Hold it for the analysts as mule activity when it is not the case that all of these are true: " + a + ", " + b + " and " + c + ". Keep checking the rest.", w(`{"not":{"all":[` + A + `,` + B + `,` + C + `]}}`)},
		{"not list semicolons", "If it is not the case that all of these are true: " + a + "; " + b + "; and " + c + ", then" + out, w(`{"not":{"all":[` + A + `,` + B + `,` + C + `]}}`)},
		{"list with trailing not", "If all of these are true: " + a + ", " + b + ", and it is not the case that " + c + ", then" + out, w(`{"all":[` + A + `,` + B + `,{"not":` + C + `}]}`)},
		{"not A and B", "If it is not the case that " + a + " and " + b + "," + out, w(`{"all":[{"not":` + A + `},` + B + `]}`)},
		{"after that keep", "Hold it for the analysts as mule activity when all of these hold: " + a + ", " + b + ", and " + c + ". After that, keep checking the rest.", w(`{"all":[` + A + `,` + B + `,` + C + `]}`)},
		{"after that keep 2", "If " + a + ", hold it for the analysts as mule activity. After that, keep checking the rest.", w(A)},
		{"after that stop", "If " + a + ", decline it as mule activity. After that, don't check any further rules.", `{"when":` + A + thD},
		{"stop after that", "If " + a + ", decline it as mule activity. Don't check any further rules after that.", `{"when":` + A + thD},
		{"stop after this one", "If " + a + ", decline it as mule activity and don't check any further rules after this one.", `{"when":` + A + thD},
		{"when all three hold", "Three things: " + a + ", " + b + ", and " + c + ". When all three hold, hold it for the analysts as mule activity and keep checking the rest.", w(`{"all":[` + A + `,` + B + `,` + C + `]}`)},
		{"internally", "If the transfer was sent internally," + out, w(`{"fact":"event.rail","op":"eq","value":"INTERNAL"}`)},
		{"type or", "If it is an MFS cash-out or a transfer," + out, w(`{"any":[{"fact":"event.type","op":"eq","value":"MFS_CASHOUT"},{"fact":"event.type","op":"eq","value":"TRANSFER"}]}`)},
		{"type either or", "If it is either an MFS cash-out or a transfer," + out, w(`{"any":[{"fact":"event.type","op":"eq","value":"MFS_CASHOUT"},{"fact":"event.type","op":"eq","value":"TRANSFER"}]}`)},
		{"incl added", "If " + sum30 + ", with this one added, is more than 5 Taka," + out, w(`{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`)},
		{"incl current event included", "If " + sum30 + ", current event included, is more than 5 Taka," + out, w(`{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`)},
		{"incl as well", "If " + sum30 + ", this payment as well, is more than 5 Taka," + out, w(`{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`)},
		{"incl also counting", "If " + sum30 + ", the current payment also counting, is more than 5 Taka," + out, w(`{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`)},
		{"incl and counting", "If " + sum30 + ", and counting this payment as well, is more than 5 Taka," + out, w(`{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`)},
		{"incl itself", "If " + sum30 + " and this one itself is more than 5 Taka," + out, w(`{"fact":"f.out_sum_30m_inc","op":"gt","value":5}`)},
		{"incl transfer added", "If the number of different accounts that sent transfers to the same payee account in the 60 minutes before this one, with this transfer added, is 3 or more," + out, w(`{"fact":"f.senders_to_cp_60m","op":"gte","value":3}`)},
		{"new device feature", "If the device the customer most recently changed to is missing or null," + out, w(`{"fact":"f.new_device","op":"is_missing","value":null}`)},
		{"reset way feature", "If the way the password was last reset is one of \"CALL_CENTER\", \"EMAIL_LINK\"," + out, w(`{"fact":"f.last_reset_method","op":"in","value":["CALL_CENTER","EMAIL_LINK"]}`)},
		{"not a student", "If the customer is not a student," + out, w(`{"fact":"event.customer.segment","op":"neq","value":"STUDENT"}`)},
		{"sim swap missing", "If the customer's SIM swap is missing or null," + out, w(`{"fact":"f.mins_since_sim_swap","op":"is_missing","value":null}`)},
		{"no first-paid date", "If the total amount of transfers from the same account to payees with no first-paid date in the 90 minutes before this one is 5000 Taka or more," + out, w(`{"fact":"f.out_new_sum_90m","op":"gte","value":5000}`)},
		{"came from one of", `If the remittance came from one of "AE", "SA", "MY",` + out, w(`{"fact":"event.source_country","op":"in","value":["AE","SA","MY"]}`)},
	}
	cxRunCases(t, cases, false)
}

func TestCompileBareNotFails(t *testing.T) {
	for _, s := range []string{
		"If the customer is not elderly customers and not sent by RTGS," + " hold it as mule activity and keep checking the rest.",
		"If it was not sent by RTGS, hold it as mule activity and keep checking the rest.",
	} {
		c, err := CompileText(s)
		if err == nil {
			// acceptable only if the negation was kept as neq/not
			b := cxCondString(c.When)
			if b == `{"fact":"event.rail","op":"eq","value":"RTGS"}` {
				t.Errorf("negation dropped: %s -> %s", s, b)
			}
		}
	}
}

func cxCondString(c Cond) string {
	b, _ := c.MarshalJSON()
	return string(b)
}
