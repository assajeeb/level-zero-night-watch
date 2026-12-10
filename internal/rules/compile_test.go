package rules

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// cxCanon re-marshals a Compiled via Cond's own JSON so object key order
// does not matter.
func cxCanon(t *testing.T, js string) string {
	t.Helper()
	var c Compiled
	if err := json.Unmarshal([]byte(js), &c); err != nil {
		t.Fatalf("bad expected JSON %s: %v", js, err)
	}
	b, _ := json.Marshal(c)
	return string(b)
}

// cxCheckTypes asserts leaf values only use the normalised value space.
func cxCheckTypes(t *testing.T, c Cond) {
	t.Helper()
	var chk func(v any) bool
	chk = func(v any) bool {
		switch x := v.(type) {
		case nil, bool, int64, string:
			return true
		case []any:
			for _, e := range x {
				if !chk(e) {
					return false
				}
			}
			return x != nil
		}
		return false
	}
	switch c.Kind {
	case KindLeaf:
		if !chk(c.Value) {
			t.Errorf("leaf %s has value of type %T", c.Fact, c.Value)
		}
	default:
		if c.Kids == nil {
			t.Errorf("nil kids in %s", c.Kind)
		}
		for _, k := range c.Kids {
			cxCheckTypes(t, k)
		}
	}
}

func cxCollectFacts(c Cond, out map[string]bool) {
	if c.Kind == KindLeaf {
		out[c.Fact] = true
	}
	for _, k := range c.Kids {
		cxCollectFacts(k, out)
	}
}

type cxCase struct {
	name string
	text string
	want string // full Compiled JSON, or just a condition JSON when tail is used
}

// Standard outcome appended to condition-only cases.
const cxTail = ", hold it for the analysts as card testing, and keep checking the rest."
const cxTailThen = `,"then":{"decision":"HOLD","reason":"CARD_TESTING","freeze":false},"stop":false}`

func cxL(fact, op, val string) string {
	return `{"fact":"` + fact + `","op":"` + op + `","value":` + val + `}`
}

func cxNight0(t *testing.T) []cxCase {
	b, err := os.ReadFile("../../testdata/nights/night0_P-03.json")
	if err != nil {
		t.Fatalf("read night0: %v", err)
	}
	var night struct {
		Deliveries []struct {
			Event struct {
				Config struct {
					Rules RawRuleset `json:"rules"`
				} `json:"config"`
				Rules RawRuleset `json:"rules"`
			} `json:"event"`
		} `json:"deliveries"`
	}
	if err := json.Unmarshal(b, &night); err != nil {
		t.Fatal(err)
	}
	ato02 := `{"when":{"all":[{"fact":"f.mins_since_sim_swap","op":"lte","value":60},{"fact":"counterparty.is_new","op":"eq","value":true},{"any":[{"fact":"event.amount","op":"gte","value":50000},{"fact":"f.out_count_10m","op":"gte","value":1}]}]},"then":{"decision":"DECLINE","reason":"ACCOUNT_TAKEOVER","freeze":true},"stop":true}`
	ato03 := `{"when":{"all":[{"fact":"f.failed_logins_45m","op":"gte","value":2},{"fact":"f.mins_since_sim_swap","op":"lte","value":60}]},"then":{"decision":"HOLD","reason":"ACCOUNT_TAKEOVER"},"stop":false}`
	want := map[string]string{"R-ATO-02": ato02, "R-ATO-03": ato03}
	var out []cxCase
	for _, d := range night.Deliveries {
		for _, rs := range []RawRuleset{d.Event.Config.Rules, d.Event.Rules} {
			for _, r := range rs.Rules {
				out = append(out, cxCase{"night0 " + rs.Version + " " + r.ID, r.Text, want[r.ID]})
			}
		}
	}
	if len(out) != 3 {
		t.Fatalf("expected 3 night-0 texts, got %d", len(out))
	}
	return out
}

func TestCompileNight0(t *testing.T) {
	for _, c := range cxNight0(t) {
		got, err := CompileText(c.text)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		b, _ := json.Marshal(got)
		if string(b) != cxCanon(t, c.want) {
			t.Errorf("%s:\n got %s\nwant %s", c.name, b, cxCanon(t, c.want))
		}
	}
}

func cxRunCases(t *testing.T, cases []cxCase, condOnly bool) map[string]bool {
	seen := map[string]bool{}
	for _, c := range cases {
		text, want := c.text, c.want
		if condOnly {
			text = c.text + cxTail
			want = `{"when":` + c.want + cxTailThen
		}
		got, err := CompileText(text)
		if err != nil {
			t.Errorf("%s: error %v\n text: %s", c.name, err, text)
			continue
		}
		cxCheckTypes(t, got.When)
		cxCollectFacts(got.When, seen)
		b, _ := json.Marshal(got)
		gs, ws := cxUndefRe.ReplaceAllString(string(b), `"undefined:"`), cxUndefRe.ReplaceAllString(cxCanon(t, want), `"undefined:"`)
		if gs != ws {
			t.Errorf("%s:\n text %s\n  got %s\n want %s", c.name, text, b, cxCanon(t, want))
		}
	}
	return seen
}

var cxFeatureCases = []cxCase{
	{"agents_90m", "If the number of different MFS agents who paid out MFS cash-outs from the same account in the 90 minutes before this event, including this one, is 3 or more", cxL("f.agents_90m", "gte", "3")},
	{"bills_20m", "If the account made 4 or more bill payments in the 20 minutes before this one", cxL("f.bills_20m", "gte", "4")},
	{"card_30m", "If the number of card payments on the same card in the 30 minutes before this one is more than 6", cxL("f.card_30m", "gt", "6")},
	{"card_cnt_5m", "If the same card was used for at least 3 card payments in the 5 minutes before this one", cxL("f.card_cnt_5m", "gte", "3")},
	{"card_count_10m", "If the number of card payments made with this card in the 10 minutes before this event is 5 or more", cxL("f.card_count_10m", "gte", "5")},
	{"card_txn_15m", "If there were at least 8 card payments with the same card in the 15 minutes before this one", cxL("f.card_txn_15m", "gte", "8")},
	{"card_max_120m", "If the largest amount among card payments on the same card in the 120 minutes before this one, including this one, is 20000 Taka or more", cxL("f.card_max_120m", "gte", "20000")},
	{"card_max_30m", "If the largest card payment on this card in the 30 minutes before this one is less than 500", cxL("f.card_max_30m", "lt", "500")},
	{"cash_count_60m", "If the customer made 3 or more MFS cash-outs in the 60 minutes before this one", cxL("f.cash_count_60m", "gte", "3")},
	{"cash_max_45m", "If the largest MFS cash-out from the same account in the 45 minutes before this one is at least 30000 Taka", cxL("f.cash_max_45m", "gte", "30000")},
	{"cashouts_10m", "If the account made 2 or more MFS cash-outs in the 10 minutes before this one", cxL("f.cashouts_10m", "gte", "2")},
	{"cp_senders_30m", "If the number of different accounts that sent transfers to the same payee account in the 30 minutes before this one, counting this one, is 4 or more", cxL("f.cp_senders_30m", "gte", "4")},
	{"cust_amt_60m", "If the total amount of the customer's transfers or logins in the 60 minutes before this one is more than 100000 Taka", cxL("f.cust_amt_60m", "gt", "100000")},
	{"dev_big_60m", "If the number of transfers or MFS cash-outs of at least 10000 Taka made from the same device in the 60 minutes before this one is 2 or more", cxL("f.dev_big_60m", "gte", "2")},
	{"dev_fail_30m", "If the number of failed logins on the same device in the 30 minutes before this one is 5 or more", cxL("f.dev_fail_30m", "gte", "5")},
	{"dev_people_60m", "If the number of different customers who logged in or made transfers on the same device in the 60 minutes before this one is 3 or more", cxL("f.dev_people_60m", "gte", "3")},
	{"devices_60m", "If the customer logged in from 3 or more different devices in the 60 minutes before this one", cxL("f.devices_60m", "gte", "3")},
	{"failed_25m", "If the customer has failed to log in at least 3 times in the 25 minutes before this event", cxL("f.failed_25m", "gte", "3")},
	{"failed_logins_20m", "If the customer has failed to log in 2 or more times in the 20 minutes before this event", cxL("f.failed_logins_20m", "gte", "2")},
	{"failed_logins_30m", "If the number of failed logins by the same customer in the 30 minutes before this one is 4 or more", cxL("f.failed_logins_30m", "gte", "4")},
	{"failed_logins_60m", "If the customer had more than 5 failed logins in the 60 minutes before this one", cxL("f.failed_logins_60m", "gt", "5")},
	{"last_memo", `If the memo of the account's previous transfer contains any of these, ignoring case: "gift", "লটারি"`, cxL("f.last_memo", "contains_any", `["gift","লটারি"]`)},
	{"last_out_memo", `If the memo on the latest earlier transfer or MFS cash-out from the same account is "Cash"`, cxL("f.last_out_memo", "eq", `"Cash"`)},
	{"last_reset_method", `If the method of the customer's last password reset is "CALL_CENTER"`, cxL("f.last_reset_method", "eq", `"CALL_CENTER"`)},
	{"mins_since_device_change", "If the customer's last device change was 30 minutes ago or less", cxL("f.mins_since_device_change", "lte", "30")},
	{"mins_since_fail", "If the customer's latest failed login was less than 5 minutes ago", cxL("f.mins_since_fail", "lt", "5")},
	{"mins_since_login", "If the customer's last successful login was 120 minutes ago or more", cxL("f.mins_since_login", "gte", "120")},
	{"mins_since_out", "If the account's latest outgoing payment (a transfer, MFS cash-out, card payment or bill payment) was no more than 2 minutes ago", cxL("f.mins_since_out", "lte", "2")},
	{"mins_since_reset", "If the customer's password was reset 15 minutes ago or less", cxL("f.mins_since_reset", "lte", "15")},
	{"new_device", `If the new device of the customer's latest device change is "D-77"`, cxL("f.new_device", "eq", `"D-77"`)},
	{"out_cnt_60m", "If the account made 10 or more outgoing payments (transfers, MFS cash-outs, card payments or bill payments) in the 60 minutes before this one", cxL("f.out_cnt_60m", "gte", "10")},
	{"out_count_15m", "If the number of outgoing payments (bill payments, card payments, transfers or MFS cash-outs) from the same account in the 15 minutes before this one is at least 3", cxL("f.out_count_15m", "gte", "3")},
	{"out_count_20m", "If the account made more than 4 outgoing payments (transfers, MFS cash-outs, card payments and bill payments) in the 20 minutes before this one", cxL("f.out_count_20m", "gt", "4")},
	{"out_count_25m", "If the account made at least 5 outgoing payments, transfers, MFS cash-outs, card payments or bill payments, in the 25 minutes before this one", cxL("f.out_count_25m", "gte", "5")},
	{"out_count_30m", "If the number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from this account in the 30 minutes before this one is 6 or more", cxL("f.out_count_30m", "gte", "6")},
	{"out_new_sum_90m", "If the total amount of transfers from the same account to payees it had never paid before, in the 90 minutes before this one, is 80000 Taka or more", cxL("f.out_new_sum_90m", "gte", "80000")},
	{"out_sum_30m_inc", "If the total amount of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 30 minutes before this one, including this one, is 100000 Taka or more", cxL("f.out_sum_30m_inc", "gte", "100000")},
	{"out_sum_30m", "If the total amount of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 30 minutes before this one, not counting this one, is 100000 Taka or more", cxL("f.out_sum_30m", "gte", "100000")},
	{"out_sum_15m", "If the account sent 50000 Taka or more in outgoing payments (transfers, MFS cash-outs, card payments or bill payments) in the 15 minutes before this one", cxL("f.out_sum_15m", "gte", "50000")},
	{"out_sum_60m", "If the sum of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 60 minutes before this one is more than 200000", cxL("f.out_sum_60m", "gt", "200000")},
	{"out_sum_90m", "If the total of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 90 minutes before this one is at least 300000 Taka", cxL("f.out_sum_90m", "gte", "300000")},
	{"payers_60m", "If the number of different accounts that sent transfers to the same payee account in the 60 minutes before this one, not counting this one, is 5 or more", cxL("f.payers_60m", "gte", "5")},
	{"senders_15m", "If the number of different accounts that sent transfers to the same payee account in the 15 minutes before this one, including this one, is 3 or more", cxL("f.senders_15m", "gte", "3")},
	{"senders_to_cp_60m", "If the number of different accounts that sent transfers to the same payee account in the 60 minutes before this one, including this one, is 5 or more", cxL("f.senders_to_cp_60m", "gte", "5")},
	{"small_card_10m", "If the number of card payments of 100 Taka or less on the same card in the 10 minutes before this one is 3 or more", cxL("f.small_card_10m", "gte", "3")},
	{"tr_max_60m", "If the largest transfer from the same account in the 60 minutes before this one is more than 40000 Taka", cxL("f.tr_max_60m", "gt", "40000")},
	{"mins_since_sim_swap", "If the customer's latest SIM swap was 60 minutes ago or less", cxL("f.mins_since_sim_swap", "lte", "60")},
	{"failed_logins_45m", "If the customer has failed to log in 2 or more times in the 45 minutes before this event", cxL("f.failed_logins_45m", "gte", "2")},
	{"out_count_10m", "If this account already made at least 1 outgoing payment (a transfer, MFS cash-out, card payment or bill payment) in the 10 minutes before this one", cxL("f.out_count_10m", "gte", "1")},
}

var cxBuiltinCases = []cxCase{
	{"balance", "If the account balance is less than 1000 Taka", cxL("account.balance", "lt", "1000")},
	{"balance2", "If what the customer could still spend from the account is 500 or less", cxL("account.balance", "lte", "500")},
	{"hour", "If the hour on a clock in Dhaka is 2 or less", cxL("txn.hour", "lte", "2")},
	{"hour list", "If the hour in Dhaka is one of 0, 1, 2 or 3", cxL("txn.hour", "in", "[0,1,2,3]")},
	{"geo_is_home implicit", "If it is made in the customer's home city", cxL("txn.geo_is_home", "eq", "true")},
	{"geo_is_home false", "If it was made outside the customer's home city", cxL("txn.geo_is_home", "eq", "false")},
	{"geo_is_home explicit", "If whether it was made in the customer's home city is false", cxL("txn.geo_is_home", "eq", "false")},
	{"pct", "If the amount as a percentage of the customer's average monthly outgoing amount is 300 or more", cxL("txn.amount_pct_of_monthly_avg", "gte", "300")},
	{"pct2", "If the amount is more than 500 percent of the customer's monthly average", cxL("txn.amount_pct_of_monthly_avg", "gt", "500")},
	{"is_new", "If it's a transfer to a payee they have never paid before", cxL("counterparty.is_new", "eq", "true")},
	{"is_new number", "If whether the payee is new equals the number 1", cxL("counterparty.is_new", "eq", "1")},
	{"is_new false", "If the payee is new is false", cxL("counterparty.is_new", "eq", "false")},
	{"first_seen_days", "If the customer first paid this payee 3 days ago or less", cxL("counterparty.first_seen_days", "lte", "3")},
	{"confirmed_fraud", "If the payee has been confirmed as a fraudster", cxL("counterparty.confirmed_fraud", "eq", "true")},
	{"confirmed_fraud explicit", "If whether the bank's analysts have confirmed this payee as a fraudster is true", cxL("counterparty.confirmed_fraud", "eq", "true")},
	{"mins_since_ben", "If the customer added this payee as a beneficiary 10 minutes ago or less", cxL("counterparty.mins_since_beneficiary_add", "lte", "10")},
	{"mins_since_ben2", "If the minutes since this customer last saved this payee as a beneficiary are fewer than 30", cxL("counterparty.mins_since_beneficiary_add", "lt", "30")},
}

var cxEventCases = []cxCase{
	{"type", "If the event is a card payment", cxL("event.type", "eq", `"CARD_TXN"`)},
	{"type list", "If the event type is one of transfer, MFS cash-out or bill payment", cxL("event.type", "in", `["TRANSFER","MFS_CASHOUT","BILL_PAY"]`)},
	{"amount", "If the amount is 50000 Taka or more", cxL("event.amount", "gte", "50000")},
	{"amount neg", "If the amount is more than -5", cxL("event.amount", "gt", "-5")},
	{"amount big", "If the amount is at least 9007199254740993", cxL("event.amount", "gte", "9007199254740993")},
	{"amount string", `If the amount is equal to the string "7000"`, cxL("event.amount", "eq", `"7000"`)},
	{"account_id", `If the customer's own account is "A-113"`, cxL("event.account_id", "eq", `"A-113"`)},
	{"customer.id", `If the customer is "C-113"`, cxL("event.customer.id", "eq", `"C-113"`)},
	{"segment", "If the customer is elderly", cxL("event.customer.segment", "eq", `"ELDERLY"`)},
	{"segment list", "If the customer's segment is none of these: student", cxL("event.customer.segment", "not_in", `["STUDENT"]`)},
	{"age_band", "If the customer is aged 60 or more", cxL("event.customer.age_band", "eq", `"60+"`)},
	{"age_band list", "If the customer's age band is one of 18-25 or 26-35", cxL("event.customer.age_band", "in", `["18-25","26-35"]`)},
	{"account_age_days", "If the customer's account was opened 30 days ago or less", cxL("event.customer.account_age_days", "lte", "30")},
	{"last_active_days", "If the customer was last active 180 days ago or more", cxL("event.customer.last_active_days", "gte", "180")},
	{"avg_monthly_out", "If the customer's average monthly outgoing amount is less than 5000 Taka", cxL("event.customer.avg_monthly_out", "lt", "5000")},
	{"home_geo", `If the customer's home city is "Dhaka"`, cxL("event.customer.home_geo", "eq", `"Dhaka"`)},
	{"geo", `If the place where this event was made is "Chattogram"`, cxL("event.geo", "eq", `"Chattogram"`)},
	{"device_id", `If the device used is "D-ff02"`, cxL("event.device_id", "eq", `"D-ff02"`)},
	{"rail", "If it is sent by RTGS", cxL("event.rail", "eq", `"RTGS"`)},
	{"rail neq", "If the rail is something other than NPSB", cxL("event.rail", "neq", `"NPSB"`)},
	{"memo", `If the memo contains any of these, ignoring case: "lottery", "prize", "Bonus"`, cxL("event.memo", "contains_any", `["lottery","prize","Bonus"]`)},
	{"memo missing", "If the memo is missing or null", cxL("event.memo", "is_missing", "null")},
	{"cp account", `If the payee's account is "X-771"`, cxL("event.counterparty.account_id", "eq", `"X-771"`)},
	{"cp bank", `If the payee's bank is not equal to "Eastern Bank"`, cxL("event.counterparty.bank", "neq", `"Eastern Bank"`)},
	{"cp name", `If the payee's name is "Rakib Traders"`, cxL("event.counterparty.name", "eq", `"Rakib Traders"`)},
	{"cp first_seen", "If the date this customer first paid this payee is missing or null", cxL("event.counterparty.first_seen", "is_missing", "null")},
	{"agent", `If the MFS agent who paid the cash out is "AG-9"`, cxL("event.agent_id", "eq", `"AG-9"`)},
	{"card_id", `If the card used is "K-1"`, cxL("event.card_id", "eq", `"K-1"`)},
	{"merchant id", `If the merchant is "M-55"`, cxL("event.merchant.id", "eq", `"M-55"`)},
	{"merchant category", `If what the merchant sells is one of "JEWELRY", "ELECTRONICS"`, cxL("event.merchant.category", "in", `["JEWELRY","ELECTRONICS"]`)},
	{"merchant country", `If the merchant's country is none of these: "BD"`, cxL("event.merchant.country", "not_in", `["BD"]`)},
	{"entry online", "If the card was used online", cxL("event.entry_mode", "eq", `"ONLINE"`)},
	{"entry pos", "If the entry mode is point of sale", cxL("event.entry_mode", "eq", `"POS"`)},
	{"biller", `If the kind of bill is "ELECTRICITY"`, cxL("event.biller_category", "eq", `"ELECTRICITY"`)},
	{"source", `If the salary was paid by "ACME Ltd"`, cxL("event.source", "eq", `"ACME Ltd"`)},
	{"source_country", `If the country the remittance came from is "AE"`, cxL("event.source_country", "eq", `"AE"`)},
	{"success false", "If the login failed", cxL("event.success", "eq", "false")},
	{"success true", "If the login worked", cxL("event.success", "eq", "true")},
	{"old device", `If the old device is "D-1"`, cxL("event.old_device_id", "eq", `"D-1"`)},
	{"new device", `If the new device is "D-2"`, cxL("event.new_device_id", "eq", `"D-2"`)},
	{"method", `If the method used for this password reset is "SMS_OTP"`, cxL("event.method", "eq", `"SMS_OTP"`)},
	{"ben account", `If the account saved as a payee is "B-9"`, cxL("event.beneficiary.account_id", "eq", `"B-9"`)},
	{"ben bank", `If the saved payee's bank is "City Bank"`, cxL("event.beneficiary.bank", "eq", `"City Bank"`)},
	{"ben name", `If the saved payee's name is "Karim"`, cxL("event.beneficiary.name", "eq", `"Karim"`)},
	{"ref_seq", "If the seq of the earlier event the verdict is about is 12", cxL("event.ref_seq", "eq", "12")},
	{"verdict", "If the analysts' verdict is FRAUD", cxL("event.verdict", "eq", `"FRAUD"`)},
}

var cxUndefCases = []cxCase{
	{"risk score", "If the customer's risk score is 80 or more", cxL("undefined:customer's risk score", "gte", "80")},
	{"failed 50", "If the customer has failed to log in 3 or more times in the 50 minutes before this event", cxL("undefined:customer has failed to login VAL times WINDOW", "gte", "3")},
	{"out_count 45", "If the account made 3 or more outgoing payments (transfers, MFS cash-outs, card payments or bill payments) in the 45 minutes before this one", ""},
	{"transfers only 10", "If the account made 3 or more transfers in the 10 minutes before this one", ""},
	{"card max 60", "If the largest card payment on this card in the 60 minutes before this one is 5000 or more", ""},
	{"dev big 5000", "If the number of transfers or MFS cash-outs of at least 5000 Taka from the same device in the 60 minutes before this one is 2 or more", ""},
}

func TestCompileFeatures(t *testing.T) {
	seen := cxRunCases(t, cxFeatureCases, true)
	for _, f := range FeatureFacts {
		if !seen[f] {
			t.Errorf("feature %s not covered", f)
		}
	}
}

func TestCompileBuiltins(t *testing.T) {
	seen := cxRunCases(t, cxBuiltinCases, true)
	for _, f := range BuiltinFacts {
		if !seen[f] {
			t.Errorf("builtin %s not covered", f)
		}
	}
}

func TestCompileEventFields(t *testing.T) {
	seen := cxRunCases(t, cxEventCases, true)
	for _, f := range EventFields {
		if !seen[f] {
			t.Errorf("event field %s not covered", f)
		}
	}
}

func TestCompileUndefined(t *testing.T) {
	for _, c := range cxUndefCases {
		got, err := CompileText(c.text + cxTail)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got.When.Kind != KindLeaf || !strings.HasPrefix(got.When.Fact, UndefinedFact) {
			b, _ := json.Marshal(got.When)
			t.Errorf("%s: want undefined leaf, got %s", c.name, b)
		}
	}
}

var cxUndefRe = regexp.MustCompile(`"undefined:[^"]*"`)
