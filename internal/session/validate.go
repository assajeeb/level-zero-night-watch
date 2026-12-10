package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/assajeeb/nightwatch/internal/rules"
)

// Error codes (Problem Statement §8.4).
const (
	ErrMalformed      = "MALFORMED_JSON"
	ErrMissing        = "MISSING_FIELD"
	ErrInvalid        = "INVALID_FIELD"
	ErrUnknownType    = "UNKNOWN_TYPE"
	ErrUnknownSession = "UNKNOWN_SESSION"
	ErrUnknownAccount = "UNKNOWN_ACCOUNT"
	ErrMismatch       = "PAYLOAD_MISMATCH"
	ErrStale          = "STALE_SEQ"
	ErrCompile        = "COMPILATION_FAILED"
)

// Event types.
const (
	TAnalystVerdict = "ANALYST_VERDICT"
	TBeneficiaryAdd = "BENEFICIARY_ADD"
	TBillPay        = "BILL_PAY"
	TCardTxn        = "CARD_TXN"
	TDeviceChange   = "DEVICE_CHANGE"
	TLogin          = "LOGIN"
	TMfsCashout     = "MFS_CASHOUT"
	TPasswordReset  = "PASSWORD_RESET"
	TRemittanceIn   = "REMITTANCE_IN"
	TRulesUpdate    = "RULES_UPDATE"
	TSalaryCredit   = "SALARY_CREDIT"
	TSessionEnd     = "SESSION_END"
	TSessionStart   = "SESSION_START"
	TSimSwap        = "SIM_SWAP"
	TTransfer       = "TRANSFER"
)

func IsMoneyIn(t string) bool { return t == TSalaryCredit || t == TRemittanceIn }
func IsMoneyOut(t string) bool {
	return t == TTransfer || t == TMfsCashout || t == TCardTxn || t == TBillPay
}
func IsMoney(t string) bool { return IsMoneyIn(t) || IsMoneyOut(t) }

type fieldKind int

const (
	fStr fieldKind = iota
	fPosInt
	fNonNegInt
	fInt
	fBool
	fTS
	fObj
	fArr
	fCustomer
	fRail
	fEntryMode
	fVerdict
	fCounterparty
	fMerchant
	fBeneficiary
	fConfig
	fRules
	fOptStr // may be absent or null (memo)
)

type field struct {
	name string
	kind fieldKind
}

var typeFields = map[string][]field{
	TAnalystVerdict: {{"ref_seq", fPosInt}, {"verdict", fVerdict}},
	TBeneficiaryAdd: {{"customer", fCustomer}, {"beneficiary", fBeneficiary}},
	TBillPay:        {{"customer", fCustomer}, {"account_id", fStr}, {"amount", fPosInt}, {"biller_category", fStr}},
	TCardTxn: {{"customer", fCustomer}, {"account_id", fStr}, {"amount", fPosInt}, {"card_id", fStr},
		{"merchant", fMerchant}, {"entry_mode", fEntryMode}},
	TDeviceChange:  {{"customer", fCustomer}, {"old_device_id", fStr}, {"new_device_id", fStr}},
	TLogin:         {{"customer", fCustomer}, {"device_id", fStr}, {"geo", fStr}, {"success", fBool}},
	TMfsCashout:    {{"customer", fCustomer}, {"account_id", fStr}, {"amount", fPosInt}, {"agent_id", fStr}, {"geo", fStr}, {"memo", fOptStr}},
	TPasswordReset: {{"customer", fCustomer}, {"device_id", fStr}, {"method", fStr}},
	TRemittanceIn:  {{"customer", fCustomer}, {"account_id", fStr}, {"amount", fPosInt}, {"source_country", fStr}},
	TRulesUpdate:   {{"rules", fRules}},
	TSalaryCredit:  {{"customer", fCustomer}, {"account_id", fStr}, {"amount", fPosInt}, {"source", fStr}},
	TSessionEnd:    {},
	TSessionStart:  {{"config", fConfig}},
	TSimSwap:       {{"customer", fCustomer}},
	TTransfer: {{"customer", fCustomer}, {"account_id", fStr}, {"amount", fPosInt}, {"rail", fRail},
		{"device_id", fStr}, {"geo", fStr}, {"counterparty", fCounterparty}, {"memo", fOptStr}},
}

var (
	segments  = set("STUDENT", "SALARIED", "BUSINESS", "ELDERLY", "EXPAT_FAMILY", "GENERAL")
	ageBands  = set("18-25", "26-35", "36-45", "46-59", "60+")
	railsSet  = set("NPSB", "BEFTN", "RTGS", "INTERNAL")
	entryMode = set("ONLINE", "POS")
	verdicts  = set("FRAUD", "LEGIT")
	tsRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\+06:00$`) // §7.2: always +06:00, whole seconds
	dateRe    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func set(v ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range v {
		m[s] = true
	}
	return m
}

// Parsed is a structurally valid event.
type Parsed struct {
	SessionID string
	Seq       int64
	Type      string
	TS        time.Time
	Raw       map[string]any // normalised (json.Number → int64)
	RawBytes  json.RawMessage
	Hash      string // canonical payload hash without received_at
}

// Parse decodes and validates the request body. Returns an error code on failure.
func Parse(body []byte) (*Parsed, string) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var top any
	if err := dec.Decode(&top); err != nil {
		return nil, ErrMalformed
	}
	if dec.More() {
		return nil, ErrMalformed
	}
	// trailing garbage after the object
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, ErrMalformed
	}
	obj, ok := top.(map[string]any)
	if !ok {
		return nil, ErrMalformed
	}
	p := &Parsed{RawBytes: append(json.RawMessage(nil), body...)}

	// Envelope.
	if code := checkField(obj, field{"session_id", fStr}); code != "" {
		return nil, code
	}
	if code := checkField(obj, field{"seq", fPosInt}); code != "" {
		return nil, code
	}
	tv, present := obj["type"]
	if !present || tv == nil {
		return nil, ErrMissing
	}
	ts, isStr := tv.(string)
	if !isStr {
		return nil, ErrInvalid
	}
	if code := checkField(obj, field{"ts", fTS}); code != "" {
		return nil, code
	}
	if code := checkField(obj, field{"received_at", fTS}); code != "" {
		return nil, code
	}
	fields, known := typeFields[ts]
	if !known {
		return nil, ErrUnknownType
	}
	for _, f := range fields {
		if code := checkField(obj, f); code != "" {
			return nil, code
		}
	}

	p.SessionID = obj["session_id"].(string)
	p.Seq, _ = obj["seq"].(json.Number).Int64()
	p.Type = ts
	p.TS, _ = parseTS(obj["ts"].(string))
	p.Raw = sanitize(rules.NormalizeJSON(obj).(map[string]any), fields)
	p.Hash = canonicalHash(p.Raw)
	return p, ""
}

func canonicalHash(raw map[string]any) string {
	c := make(map[string]any, len(raw))
	for k, v := range raw {
		if k != "received_at" {
			c[k] = v
		}
	}
	b, _ := json.Marshal(c) // map keys are sorted → canonical
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func parseTS(s string) (time.Time, bool) {
	if !tsRe.MatchString(s) {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func isInt(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	s := n.String()
	if strings.ContainsAny(s, ".eE") {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil {
		return 0, false
	}
	return i, true
}

func checkField(obj map[string]any, f field) string {
	v, present := obj[f.name]
	if f.kind == fOptStr {
		if !present || v == nil {
			return ""
		}
		if _, ok := v.(string); !ok {
			return ErrInvalid
		}
		return ""
	}
	if !present || v == nil {
		return ErrMissing
	}
	switch f.kind {
	case fStr:
		if _, ok := v.(string); !ok {
			return ErrInvalid
		}
	case fPosInt, fNonNegInt, fInt:
		i, ok := isInt(v)
		if !ok {
			return ErrInvalid
		}
		if f.kind == fPosInt && i <= 0 || f.kind == fNonNegInt && i < 0 {
			return ErrInvalid
		}
	case fBool:
		if _, ok := v.(bool); !ok {
			return ErrInvalid
		}
	case fTS:
		s, ok := v.(string)
		if !ok {
			return ErrInvalid
		}
		if _, ok := parseTS(s); !ok {
			return ErrInvalid
		}
	case fObj, fRules:
		if _, ok := v.(map[string]any); !ok {
			return ErrInvalid
		}
	case fArr:
		if _, ok := v.([]any); !ok {
			return ErrInvalid
		}
	case fRail:
		return enumCheck(v, railsSet)
	case fEntryMode:
		return enumCheck(v, entryMode)
	case fVerdict:
		return enumCheck(v, verdicts)
	case fCustomer:
		return checkObj(v, []field{{"id", fStr}, {"segment", fStr}, {"age_band", fStr},
			{"account_age_days", fNonNegInt}, {"last_active_days", fNonNegInt},
			{"avg_monthly_out", fNonNegInt}, {"home_geo", fStr}}, func(m map[string]any) string {
			if c := enumCheck(m["segment"], segments); c != "" {
				return c
			}
			return enumCheck(m["age_band"], ageBands)
		})
	case fCounterparty:
		m, ok := v.(map[string]any)
		if !ok {
			return ErrInvalid
		}
		if c := checkObj(m, []field{{"account_id", fStr}, {"bank", fStr}, {"name", fStr}}, nil); c != "" {
			return c
		}
		fs, present := m["first_seen"]
		if !present {
			return ErrMissing
		}
		if fs != nil {
			s, ok := fs.(string)
			if !ok || !dateRe.MatchString(s) {
				return ErrInvalid
			}
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return ErrInvalid
			}
		}
	case fMerchant:
		return checkObj(v, []field{{"id", fStr}, {"category", fStr}, {"country", fStr}}, nil)
	case fBeneficiary:
		return checkObj(v, []field{{"account_id", fStr}, {"bank", fStr}, {"name", fStr}}, nil)
	case fConfig:
		return checkObj(v, []field{{"night_start", fTS}, {"night_end", fTS},
			{"hold_capacity_per_hour", fNonNegInt}, {"gap_timeout_ms", fNonNegInt},
			{"accounts", fArr}, {"rules", fRules}}, func(m map[string]any) string {
			for _, a := range m["accounts"].([]any) {
				if c := checkObj(a, []field{{"account_id", fStr}, {"customer_id", fStr}, {"balance", fInt}}, nil); c != "" {
					return c
				}
			}
			return ""
		})
	}
	return ""
}

func checkObj(v any, fields []field, extra func(map[string]any) string) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ErrInvalid
	}
	for _, f := range fields {
		if c := checkField(m, f); c != "" {
			return c
		}
	}
	if extra != nil {
		return extra(m)
	}
	return ""
}

func enumCheck(v any, allowed map[string]bool) string {
	s, ok := v.(string)
	if !ok || !allowed[s] {
		return ErrInvalid
	}
	return ""
}

var subFields = map[fieldKind][]string{
	fCustomer:     {"id", "segment", "age_band", "account_age_days", "last_active_days", "avg_monthly_out", "home_geo"},
	fCounterparty: {"account_id", "bank", "name", "first_seen"},
	fMerchant:     {"id", "category", "country"},
	fBeneficiary:  {"account_id", "bank", "name"},
}

// sanitize keeps only the fields this document lists for the event's type
// ("Fields that are not listed ... may appear on any event. Ignore them.").
func sanitize(raw map[string]any, fields []field) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"session_id", "seq", "type", "ts", "received_at"} {
		out[k] = raw[k]
	}
	for _, f := range fields {
		v, ok := raw[f.name]
		if !ok {
			continue
		}
		if sub, isBlock := subFields[f.kind]; isBlock {
			if m, ok := v.(map[string]any); ok {
				c := map[string]any{}
				for _, k := range sub {
					if x, ok := m[k]; ok {
						c[k] = x
					}
				}
				v = c
			}
		}
		out[f.name] = v
	}
	return out
}
