package rules

import "testing"

// Grader-style audit findings (testdata/grader/probe_t*.txt), hard assertions.
func TestCompileGraderAudit(t *testing.T) {
	const out = ", then hold it for the analysts as mule activity and keep checking the rest."
	am := cxL("event.amount", "gte", "5")
	cases := []cxCase{
		// BUG 1: "is (not) equal to" after an account subject
		{"payee account eq", `If the payee's account is equal to "X-1"`, cxL("event.counterparty.account_id", "eq", `"X-1"`)},
		{"payee account neq", `If the payee's account is not equal to "X-1"`, cxL("event.counterparty.account_id", "neq", `"X-1"`)},
		{"own account eq", `If the customer's own account is equal to "A-1"`, cxL("event.account_id", "eq", `"A-1"`)},
		{"customer's account eq", `If the customer's account is equal to "A-1"`, cxL("event.account_id", "eq", `"A-1"`)},
		{"the account eq", `If the account is equal to "A-1"`, cxL("event.account_id", "eq", `"A-1"`)},
		{"this account neq", `If this account is not equal to "A-1"`, cxL("event.account_id", "neq", `"A-1"`)},
		{"sending account eq", `If the sending account is equal to "A-1"`, cxL("event.account_id", "eq", `"A-1"`)},
		{"payee account (no 's) eq", `If the payee account is equal to "X-1"`, cxL("event.counterparty.account_id", "eq", `"X-1"`)},
		{"receiving account eq", `If the receiving account is equal to "X-1"`, cxL("event.counterparty.account_id", "eq", `"X-1"`)},
		{"saved payee's account eq", `If the saved payee's account is equal to "B-1"`, cxL("event.beneficiary.account_id", "eq", `"B-1"`)},
		{"beneficiary's account eq", `If the beneficiary's account is equal to "B-1"`, cxL("event.beneficiary.account_id", "eq", `"B-1"`)},
		{"account age still works", `If the customer's account is 30 days old or less`, cxL("event.customer.account_age_days", "lte", "30")},
		// BUG 2: plain-word enum lists followed by another condition
		{"rail list then and", "If the rail is one of NPSB, BEFTN, and the amount is 5 or more", cxAll(cxL("event.rail", "in", `["NPSB","BEFTN"]`), am)},
		{"rail list no oxford", "If the rail is one of NPSB, BEFTN and the amount is 5 or more", cxAll(cxL("event.rail", "in", `["NPSB","BEFTN"]`), am)},
		{"rail none in intro list", "If all of these are true: the rail is none of these: INTERNAL, RTGS, the amount is 5 or more", cxAll(cxL("event.rail", "not_in", `["INTERNAL","RTGS"]`), am)},
		{"segment list in intro list", "If all of these are true: the customer's segment is one of student, elderly, the amount is 5 or more", cxAll(cxL("event.customer.segment", "in", `["STUDENT","ELDERLY"]`), am)},
		{"customer is one of segments", "If the customer is one of these: a student, an elderly customer, an expat family customer, and the amount is 5 or more", cxAll(cxL("event.customer.segment", "in", `["STUDENT","ELDERLY","EXPAT_FAMILY"]`), am)},
		{"age band list then and", "If the customer's age band is one of 18-25, 60+, and the amount is 5 or more", cxAll(cxL("event.customer.age_band", "in", `["18-25","60+"]`), am)},
		{"age band list in intro", "If all of these are true: the customer's age band is one of 18-25, 26-35, the amount is 5 or more", cxAll(cxL("event.customer.age_band", "in", `["18-25","26-35"]`), am)},
		{"sent by one of these rails", "If it was sent by one of these rails: NPSB, BEFTN, RTGS, and the amount is 5 or more", cxAll(cxL("event.rail", "in", `["NPSB","BEFTN","RTGS"]`), am)},
		{"sent by X or Y", "If it was sent by NPSB or BEFTN and the amount is 5 or more", cxAll(cxL("event.rail", "in", `["NPSB","BEFTN"]`), am)},
		{"numeric list then and", "If the amount is one of 100, 200, and the rail is RTGS", cxAll(cxL("event.amount", "in", "[100,200]"), cxD)},
		{"type list then and", "If the event type is one of transfer, MFS cash-out, and the amount is 5 or more", cxAll(cxL("event.type", "in", `["TRANSFER","MFS_CASHOUT"]`), am)},
		// lower
		{"percent of balance undefined", "If the amount is 80 percent or more of the account's available balance", cxL("undefined:x", "gte", "80")},
		{"age of account in days", "If the age of the customer's account in days is less than 30", cxL("event.customer.account_age_days", "lt", "30")},
		{"first-seen date", "If the payee's first-seen date is missing or null", cxL("event.counterparty.first_seen", "is_missing", "null")},
		{"account money sent to", `If the account the money is sent to is one of "X-1"`, cxL("event.counterparty.account_id", "in", `["X-1"]`)},
		{"account payment made from", `If the account the payment is made from is equal to "A-1"`, cxL("event.account_id", "eq", `"A-1"`)},
		{"account money leaves from", `If the account the money leaves from is one of "A-1"`, cxL("event.account_id", "in", `["A-1"]`)},
		{"free text", `If the free text the customer wrote contains any of these, ignoring case: "gift"`, cxL("event.memo", "contains_any", `["gift"]`)},
		{"password was reset by method", `If the customer's password was reset by a method that is one of "CALL_CENTER"`, cxL("f.last_reset_method", "in", `["CALL_CENTER"]`)},
		{"logins did not work", "If the number of logins by this customer that did not work in the 30 minutes before this one is 3 or more", cxL("f.failed_logins_30m", "gte", "3")},
		{"logins not successful", "If the number of the customer's logins that were not successful in the 60 minutes before this event is 3 or more", cxL("f.failed_logins_60m", "gte", "3")},
		{"success equals false", "If the number of earlier logins of the same customer whose success equals false, in the 25 minutes before this event, is 3 or more", cxL("f.failed_25m", "gte", "3")},
		{"first-seen null sum", "If the sum of the amounts over the earlier transfers of the same account whose payee's first-seen date is missing or null, in the 90 minutes before this event, is 3 or more", cxL("f.out_new_sum_90m", "gte", "3")},
		{"contains empty list said after these", "If the memo contains any of these, ignoring case: an empty list of values, which is never true", cxL("event.memo", "contains_any", "[]")},
	}
	for k := range cases {
		cases[k].text += out
		cases[k].want = `{"when":` + cases[k].want + `,"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`
	}
	cases = append(cases,
		cxCase{"do not freeze", "If the amount is 5 or more, decline it as card testing and keep checking the rest. Do not freeze the account.",
			`{"when":` + am + `,"then":{"decision":"DECLINE","reason":"CARD_TESTING","freeze":false},"stop":false}`},
		cxCase{"always", "Always decline it as card testing and keep checking the rest.",
			`{"when":{"all":[]},"then":{"decision":"DECLINE","reason":"CARD_TESTING","freeze":false},"stop":false}`},
		cxCase{"for every event", "For every event, hold it for the analysts as mule activity and don't check any further rules.",
			`{"when":{"all":[]},"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":true}`},
	)
	cxRunCases(t, cases, false)
}
