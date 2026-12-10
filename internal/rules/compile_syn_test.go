package rules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	cxDorm = `{"when":{"all":[{"fact":"event.customer.last_active_days","op":"gte","value":180},{"not":{"fact":"txn.geo_is_home","op":"eq","value":true}}]},"then":{"decision":"DECLINE","reason":"DORMANT_REACTIVATION","freeze":true},"stop":true}`
	cxSesB = `{"fact":"event.customer.age_band","op":"eq","value":"60+"}`
	cxSesM = `{"fact":"event.memo","op":"contains_any","value":["prize","lottery","পুরস্কার"]}`
	cxSesX = `{"any":[{"fact":"counterparty.is_new","op":"eq","value":true},{"fact":"f.mins_since_device_change","op":"lte","value":120}]}`
	cxSesT = `,"then":{"decision":"HOLD","reason":"SOCIAL_ENGINEERING_SCAM","freeze":false},"stop":false}`
)

// Rephrased rules of testdata/nights/syn_09_rephrased_rules.json.
var cxSyn09Cases = []cxCase{
	{"syn09 dorm 1", `If the customer's last activity before tonight was 180 days ago or more, and it is not the case that the place this payment was made from is exactly the customer's home city or district, decline it as a dormant reactivation, freeze the account, and don't check any further rules.`, cxDorm},
	{"syn09 ses 1", `If the customer is aged 60 or more, and either the payment goes to a payee this customer has never paid before or the customer's latest device change was 120 minutes ago or less, and the memo contains any of these, ignoring case: "prize", "lottery", "পুরস্কার", then hold it for the analysts as a social engineering scam, and keep checking the rest.`,
		`{"when":{"all":[` + cxSesB + `,` + cxSesX + `,` + cxSesM + `]}` + cxSesT},
	{"syn09 ses 2", `Hold it for the analysts as a social engineering scam when all of these are true: the customer's age band is 60+; the memo the customer wrote contains any of these, ignoring case: "prize", "lottery", "পুরস্কার"; and any one of these: the payee is someone this customer has never paid before, or the customer's most recent device change happened 120 minutes ago or less. Keep checking the rest.`,
		`{"when":{"all":[` + cxSesB + `,` + cxSesM + `,` + cxSesX + `]}` + cxSesT},
	{"syn09 dorm 2", `Decline it as a dormant reactivation and freeze the account when both of these hold: the customer had been inactive for 180 or more days before tonight, and it is not the case that this payment was made in the customer's home city or district. Don't check any further rules.`, cxDorm},
	{"syn09 dorm 3", `When the customer's last activity before tonight was at least 180 days ago and it is not the case that the payment's place is exactly their home city or district, decline it as a dormant reactivation, freeze the account and don't check any further rules.`, cxDorm},
	{"syn09 ses 3", `Hold it for the analysts as a social engineering scam, and keep checking the rest, when three things come together: the customer is in the 60+ age band, the customer's memo contains any of these, ignoring case: "prize", "lottery", "পুরস্কার", and either this customer has never paid the payee before or their latest device change was 120 minutes ago or less.`,
		`{"when":{"all":[` + cxSesB + `,` + cxSesM + `,` + cxSesX + `]}` + cxSesT},
	{"segment plain list", "If the customer's segment is one of these: elderly customers, students, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.customer.segment", "in", `["ELDERLY","STUDENT"]`) + cxH},
	{"age band forms", "If the customer is in the 46-59 age band or the customer is aged 18 to 25, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxAny(cxL("event.customer.age_band", "eq", `"46-59"`), cxL("event.customer.age_band", "eq", `"18-25"`)) + cxH},
	{"age band list", "If the customer's age band is one of 18-25, 60+, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.customer.age_band", "in", `["18-25","60+"]`) + cxH},
	{"type list combo", "If the event type is one of transfer or MFS cash-out, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.type", "in", `["TRANSFER","MFS_CASHOUT"]`) + cxH},
	{"type list five", "If the event type is one of login, transfer, MFS cash-out, card payment or bill payment, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.type", "in", `["LOGIN","TRANSFER","MFS_CASHOUT","CARD_TXN","BILL_PAY"]`) + cxH},
	{"total number is a count", "If the total number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 30 minutes before this one is 3 or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("f.out_count_30m", "gte", "3") + cxH},
	{"amount of this card payment", "If the amount of this card payment is 100 Taka or less, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.amount", "lte", "100") + cxH},
	{"average transfer amount undefined", "If the average transfer amount is 100 or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("undefined:x", "gte", "100") + cxH},
	{"hour of last login undefined", "If the hour of the last login is 3 or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("undefined:x", "gte", "3") + cxH},
	{"device failed logins", "If the number of failed logins on the device used in the 30 minutes before this one is 3 or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("f.dev_fail_30m", "gte", "3") + cxH},
	{"split outcome", "Hold it if the amount is 5 or more, as mule activity, and keep checking the rest.",
		`{"when":` + cxL("event.amount", "gte", "5") + cxH},
	{"inactive for", "If the customer has been inactive for 90 days or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.customer.last_active_days", "gte", "90") + cxH},
	{"monthly spending", "If the customer's average monthly spending is less than 1000, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.customer.avg_monthly_out", "lt", "1000") + cxH},
	{"usual city or district", `If the customer's usual city or district is "Dhaka", hold it as mule activity and keep checking the rest.`,
		`{"when":` + cxL("event.customer.home_geo", "eq", `"Dhaka"`) + cxH},
	{"both ends included", "If the number of card payments on the same card in the 10 minutes before this one (both ends of the window included) is 3 or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("f.card_count_10m", "gte", "3") + cxH},
	{"in the 60 or more age band", "If the customer's age band is 60 or more, hold it as mule activity and keep checking the rest.",
		`{"when":` + cxL("event.customer.age_band", "eq", `"60+"`) + cxH},
}

func TestCompileSyn09(t *testing.T) { cxRunCases(t, cxSyn09Cases, false) }

// Every rule text in the night files must compile.
func TestCompileAllNightTexts(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/nights/*.json")
	n := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var night struct {
			Deliveries []struct {
				Event struct {
					Config struct {
						Rules *RawRuleset `json:"rules"`
					} `json:"config"`
					Rules *RawRuleset `json:"rules"`
				} `json:"event"`
			} `json:"deliveries"`
		}
		if err := json.Unmarshal(b, &night); err != nil {
			continue
		}
		for _, d := range night.Deliveries {
			for _, rs := range []*RawRuleset{d.Event.Config.Rules, d.Event.Rules} {
				if rs == nil {
					continue
				}
				for _, r := range rs.Rules {
					n++
					c, err := CompileText(r.Text)
					if err != nil {
						t.Errorf("%s %s: %v\n%s", filepath.Base(f), r.ID, err, r.Text)
						continue
					}
					cxCheckTypes(t, c.When)
					js, _ := json.Marshal(c.When)
					if strings.Contains(string(js), UndefinedFact) && !strings.Contains(f, "undefined") {
						t.Logf("note: %s %s has undefined fact: %s", filepath.Base(f), r.ID, js)
					}
				}
			}
		}
	}
	t.Logf("%d night texts compiled", n)
}
