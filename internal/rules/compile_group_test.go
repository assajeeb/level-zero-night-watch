package rules

import "testing"

const (
	cxA = `{"fact":"event.amount","op":"gte","value":50000}`
	cxB = `{"fact":"counterparty.is_new","op":"eq","value":true}`
	cxC = `{"fact":"f.mins_since_sim_swap","op":"lte","value":60}`
	cxD = `{"fact":"event.rail","op":"eq","value":"RTGS"}`
	cxE = `{"fact":"txn.hour","op":"lt","value":5}`
)

const (
	cxSA = "the amount is 50000 Taka or more"
	cxSB = "it's a transfer to a payee they have never paid before"
	cxSC = "the customer's SIM was swapped 60 minutes ago or less"
	cxSD = "it is sent by RTGS"
	cxSE = "the hour in Dhaka is less than 5"
)

func cxAll(k ...string) string { return `{"all":[` + cxJoin(k) + `]}` }
func cxAny(k ...string) string { return `{"any":[` + cxJoin(k) + `]}` }
func cxNot(k string) string    { return `{"not":` + k + `}` }
func cxJoin(k []string) string {
	s := ""
	for i, x := range k {
		if i > 0 {
			s += ","
		}
		s += x
	}
	return s
}

var cxGroupCases = []cxCase{
	{"and2", "If " + cxSA + " and " + cxSB, cxAll(cxA, cxB)},
	{"or2", "If " + cxSA + " or " + cxSB, cxAny(cxA, cxB)},
	{"and3 commas", "If " + cxSA + ", " + cxSB + ", and " + cxSC, cxAll(cxA, cxB, cxC)},
	{"or3 commas", "If " + cxSA + ", " + cxSB + " or " + cxSC, cxAny(cxA, cxB, cxC)},
	{"both", "If both " + cxSA + " and " + cxSB, cxAll(cxA, cxB)},
	{"either", "If either " + cxSA + " or " + cxSB, cxAny(cxA, cxB)},
	{"all of these", "If all of these hold: " + cxSA + ", " + cxSB + ", " + cxSC, cxAll(cxA, cxB, cxC)},
	{"any one of these", "If any one of these is true: " + cxSA + ", " + cxSB + ", or " + cxSC, cxAny(cxA, cxB, cxC)},
	{"three things", "When three things come together: " + cxSA + ", " + cxSB + ", and " + cxSC, cxAll(cxA, cxB, cxC)},
	{"and + either", "If " + cxSA + ", and either " + cxSB + " or " + cxSC, cxAll(cxA, cxAny(cxB, cxC))},
	{"either + and", "If either " + cxSA + " or " + cxSB + ", and " + cxSC, cxAll(cxAny(cxA, cxB), cxC)},
	{"or + both", "If " + cxSA + ", or both " + cxSB + " and " + cxSC, cxAny(cxA, cxAll(cxB, cxC))},
	{"either with both", "If either " + cxSA + " or both " + cxSB + " and " + cxSC, cxAny(cxA, cxAll(cxB, cxC))},
	{"on top of that", "If " + cxSA + " and " + cxSB + ", and on top of both of those either " + cxSC + " or " + cxSD, cxAll(cxA, cxB, cxAny(cxC, cxD))},
	{"not leaf", "If it is not the case that " + cxSA, cxNot(cxA)},
	{"not both", "If it is not the case that both " + cxSA + " and " + cxSB, cxNot(cxAll(cxA, cxB))},
	{"not either and", "If it is not the case that either " + cxSA + " or " + cxSB + ", and " + cxSC, cxAll(cxNot(cxAny(cxA, cxB)), cxC)},
	{"and not", "If " + cxSC + ", and it is not the case that " + cxSD, cxAll(cxC, cxNot(cxD))},
	{"nested any in all list", "If all of these hold: " + cxSA + ", either " + cxSB + " or " + cxSC + ", and " + cxSD, cxAll(cxA, cxAny(cxB, cxC), cxD)},
	{"nested 3 levels", "If " + cxSE + ", and either " + cxSA + " or both " + cxSB + " and either " + cxSC + " or " + cxSD, cxAll(cxE, cxAny(cxA, cxAll(cxB, cxAny(cxC, cxD))))},
	{"four things any", "If any of these four things is true: " + cxSA + ", " + cxSB + ", " + cxSC + ", or " + cxSD, cxAny(cxA, cxB, cxC, cxD)},
	{"empty all", "If all of an empty list of conditions are met, which is always true", `{"all":[]}`},
	{"empty any", "If any of an empty list of conditions is met, which is never true", `{"any":[]}`},
	{"empty in", "If the rail is one of an empty list of values, which is never true", cxL("event.rail", "in", "[]")},
	{"empty not_in", "If the memo is none of an empty list of values, which is always true", cxL("event.memo", "not_in", "[]")},
	{"empty contains", "If the memo contains any of an empty list of values, which is never true", cxL("event.memo", "contains_any", "[]")},
	{"in list and leaf", `If the merchant's country is one of "BD", "IN" and "NP", and ` + cxSA, cxAll(cxL("event.merchant.country", "in", `["BD","IN","NP"]`), cxA)},
	{"in list or", `If the merchant's country is one of "BD", "IN" or "NP", or ` + cxSA, cxAny(cxL("event.merchant.country", "in", `["BD","IN","NP"]`), cxA)},
	{"quote with and/or", `If the memo contains any of these, ignoring case: "salt and pepper", "either, or" and ` + cxSA, cxAll(cxL("event.memo", "contains_any", `["salt and pepper","either, or"]`), cxA)},
	{"curly quotes", "If the memo is “Don’t, Stop”", cxL("event.memo", "eq", `"Don’t, Stop"`)},
	{"empty string", `If the memo is ""`, cxL("event.memo", "eq", `""`)},
	{"memo with keywords", `If the memo is "decline it as an account takeover and don't check any further rules"`, cxL("event.memo", "eq", `"decline it as an account takeover and don't check any further rules"`)},
	{"null value", "If the payee's name is null", cxL("event.counterparty.name", "eq", "null")},
	{"neq number", "If the hour in Dhaka is not equal to 3", cxL("txn.hour", "neq", "3")},
	{"lt fewer", "If the account made fewer than 2 outgoing payments (transfers, MFS cash-outs, card payments or bill payments) in the 30 minutes before this one", cxL("f.out_count_30m", "lt", "2")},
	{"lte no more", "If the amount is no more than 100", cxL("event.amount", "lte", "100")},
	{"bool explicit", "If whether the login worked is true", cxL("event.success", "eq", "true")},
	{"type mismatch bool num", "If whether the payee has been confirmed as a fraudster equals the number 0", cxL("counterparty.confirmed_fraud", "eq", "0")},
	{"elderly + rtgs", "If the customer is elderly and it is sent by RTGS", cxAll(cxL("event.customer.segment", "eq", `"ELDERLY"`), cxD)},
	{"aged 60 and amount", "If the customer is aged 60 or more and " + cxSA, cxAll(cxL("event.customer.age_band", "eq", `"60+"`), cxA)},
	{"online", "If the card payment was made online and the merchant's country is none of these: \"BD\"", cxAll(cxL("event.entry_mode", "eq", `"ONLINE"`), cxL("event.merchant.country", "not_in", `["BD"]`))},
	{"is_missing and", "If the memo is missing or null or " + cxSA, cxAny(cxL("event.memo", "is_missing", "null"), cxA)},
}

func TestCompileGroups(t *testing.T) { cxRunCases(t, cxGroupCases, true) }

const cxOut = `{"all":[` + cxA + `,` + cxB + `]}`

var cxOutcomeCases = []cxCase{
	{"decline stop", "If " + cxSA + " and " + cxSB + ", then decline it as mule activity and don't check any further rules.",
		`{"when":` + cxOut + `,"then":{"decision":"DECLINE","reason":"MULE_ACTIVITY","freeze":false},"stop":true}`},
	{"outcome first", "Approve it with no fraud reason when " + cxSA + " and " + cxSB + ", and keep checking the rest.",
		`{"when":` + cxOut + `,"then":{"decision":"APPROVE","reason":"NONE","freeze":false},"stop":false}`},
	{"two sentences", "Hold it for the analysts as a social engineering scam if " + cxSA + " and " + cxSB + ". Do not check any further rules.",
		`{"when":` + cxOut + `,"then":{"decision":"HOLD","reason":"SOCIAL_ENGINEERING_SCAM","freeze":false},"stop":true}`},
	{"should be declined", "If " + cxSA + " and " + cxSB + ", it should be declined as a dormant reactivation, the account frozen, and don't check any further rules.",
		`{"when":` + cxOut + `,"then":{"decision":"DECLINE","reason":"DORMANT_REACTIVATION","freeze":true},"stop":true}`},
	{"put on hold", "If " + cxSA + " and " + cxSB + ", put it on hold as card testing and keep checking the rest.",
		`{"when":` + cxOut + `,"then":{"decision":"HOLD","reason":"CARD_TESTING","freeze":false},"stop":false}`},
	{"freeze first", "Decline it as an account takeover and freeze the account if " + cxSA + " and " + cxSB + "; don't check any further rules.",
		`{"when":` + cxOut + `,"then":{"decision":"DECLINE","reason":"ACCOUNT_TAKEOVER","freeze":true},"stop":true}`},
	{"hold condition word", "Hold it for the analysts as mule activity when all of these hold: " + cxSA + ", " + cxSB + ". Keep checking the rest.",
		`{"when":` + cxOut + `,"then":{"decision":"HOLD","reason":"MULE_ACTIVITY","freeze":false},"stop":false}`},
	{"stop first", "Don't check any further rules once this matches: if " + cxSA + " and " + cxSB + ", decline it as card testing.",
		`{"when":` + cxOut + `,"then":{"decision":"DECLINE","reason":"CARD_TESTING","freeze":false},"stop":true}`},
}

func TestCompileOutcomes(t *testing.T) { cxRunCases(t, cxOutcomeCases, false) }

func TestCompileErrors(t *testing.T) {
	for _, s := range []string{
		"",
		"If the amount is 5 or more, keep checking the rest.",
		"If the amount is 5 or more, decline it as card testing.",
		"Decline it as card testing and keep checking the rest.",
	} {
		if _, err := CompileText(s); err == nil {
			t.Errorf("expected error for %q", s)
		}
	}
}

func BenchmarkCompileText(b *testing.B) {
	txt := "Decline it as an account takeover and freeze the account when three things come together: the customer's latest SIM swap was 60 minutes ago or less, it's a transfer to a payee this customer has never paid before, and either the amount is at least 50000 Taka or this account already made at least 1 outgoing payment (a transfer, MFS cash-out, card payment or bill payment) in the 10 minutes before this one. Once that matches, don't check any further rules."
	for i := 0; i < b.N; i++ {
		if _, err := CompileText(txt); err != nil {
			b.Fatal(err)
		}
	}
}
