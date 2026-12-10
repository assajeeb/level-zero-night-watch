// Package features computes every f.* keyword of the Rule Language §2 table
// from a night's history. The table is data: one Spec per keyword, evaluated
// by one generic function.
package features

import (
	"strconv"
	"strings"
	"time"
)

// Event is one processed event of a night.
type Event struct {
	Seq  int64
	Type string
	TS   int64          // unix seconds
	Raw  map[string]any // normalised JSON (rules.NormalizeJSON)
}

// Path reads a dotted path ("customer.id"); nil if absent/null/not addressable.
func (e *Event) Path(p string) any {
	var cur any = e.Raw
	for _, part := range strings.Split(p, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[part]
		if !ok {
			return nil
		}
	}
	return cur
}

// Dhaka is the fixed Bangladesh zone (UTC+06:00, no DST).
var Dhaka = time.FixedZone("BST", 6*3600)

type aggKind int

const (
	aggCount aggKind = iota
	aggSum
	aggMax
	aggDistinct
	aggLatestField
	aggMinsSince
)

// Spec is one row of the keyword table.
type Spec struct {
	Types          []string
	Key            string            // dotted path shared with the current event
	Filter         func(*Event) bool // nil = none
	WindowMin      int64             // window in minutes (count/sum/max/distinct)
	Agg            aggKind
	Field          string // amount / agent_id / memo …
	IncludeCurrent bool
}

const (
	TRANSFER  = "TRANSFER"
	CASHOUT   = "MFS_CASHOUT"
	CARD      = "CARD_TXN"
	BILL      = "BILL_PAY"
	LOGIN     = "LOGIN"
	DEVCHANGE = "DEVICE_CHANGE"
	SIMSWAP   = "SIM_SWAP"
	PWRESET   = "PASSWORD_RESET"
)

var outKinds = []string{TRANSFER, CASHOUT, CARD, BILL}

const (
	kAccount  = "account_id"
	kCustomer = "customer.id"
	kCard     = "card_id"
	kDevice   = "device_id"
	kPayee    = "counterparty.account_id"
)

func boolIs(field string, want bool) func(*Event) bool {
	return func(e *Event) bool { b, ok := e.Path(field).(bool); return ok && b == want }
}

func amountCmp(gte bool, limit int64) func(*Event) bool {
	return func(e *Event) bool {
		a, ok := e.Path("amount").(int64)
		if !ok {
			return false
		}
		if gte {
			return a >= limit
		}
		return a <= limit
	}
}

func firstSeenNull(e *Event) bool { return e.Path("counterparty.first_seen") == nil }

// Table is the full feature table.
var Table = func() map[string]Spec {
	t := map[string]Spec{
		"f.agents_90m":               {Types: []string{CASHOUT}, Key: kAccount, WindowMin: 90, Agg: aggDistinct, Field: "agent_id", IncludeCurrent: true},
		"f.bills_20m":                {Types: []string{BILL}, Key: kAccount, WindowMin: 20, Agg: aggCount},
		"f.card_30m":                 {Types: []string{CARD}, Key: kCard, WindowMin: 30, Agg: aggCount},
		"f.card_cnt_5m":              {Types: []string{CARD}, Key: kCard, WindowMin: 5, Agg: aggCount},
		"f.card_count_10m":           {Types: []string{CARD}, Key: kCard, WindowMin: 10, Agg: aggCount},
		"f.card_max_120m":            {Types: []string{CARD}, Key: kCard, WindowMin: 120, Agg: aggMax, Field: "amount", IncludeCurrent: true},
		"f.card_max_30m":             {Types: []string{CARD}, Key: kCard, WindowMin: 30, Agg: aggMax, Field: "amount"},
		"f.card_txn_15m":             {Types: []string{CARD}, Key: kCard, WindowMin: 15, Agg: aggCount},
		"f.cash_count_60m":           {Types: []string{CASHOUT}, Key: kCustomer, WindowMin: 60, Agg: aggCount},
		"f.cash_max_45m":             {Types: []string{CASHOUT}, Key: kAccount, WindowMin: 45, Agg: aggMax, Field: "amount"},
		"f.cashouts_10m":             {Types: []string{CASHOUT}, Key: kAccount, WindowMin: 10, Agg: aggCount},
		"f.cp_senders_30m":           {Types: []string{TRANSFER}, Key: kPayee, WindowMin: 30, Agg: aggDistinct, Field: "account_id", IncludeCurrent: true},
		"f.cust_amt_60m":             {Types: []string{TRANSFER, LOGIN}, Key: kCustomer, WindowMin: 60, Agg: aggSum, Field: "amount"},
		"f.dev_big_60m":              {Types: []string{TRANSFER, CASHOUT}, Key: kDevice, Filter: amountCmp(true, 10000), WindowMin: 60, Agg: aggCount},
		"f.dev_fail_30m":             {Types: []string{LOGIN}, Key: kDevice, Filter: boolIs("success", false), WindowMin: 30, Agg: aggCount},
		"f.dev_people_60m":           {Types: []string{LOGIN, TRANSFER}, Key: kDevice, WindowMin: 60, Agg: aggDistinct, Field: "customer.id"},
		"f.devices_60m":              {Types: []string{LOGIN}, Key: kCustomer, WindowMin: 60, Agg: aggDistinct, Field: "device_id"},
		"f.failed_25m":               {Types: []string{LOGIN}, Key: kCustomer, Filter: boolIs("success", false), WindowMin: 25, Agg: aggCount},
		"f.last_memo":                {Types: []string{TRANSFER}, Key: kAccount, Agg: aggLatestField, Field: "memo"},
		"f.last_out_memo":            {Types: []string{TRANSFER, CASHOUT}, Key: kAccount, Agg: aggLatestField, Field: "memo"},
		"f.last_reset_method":        {Types: []string{PWRESET}, Key: kCustomer, Agg: aggLatestField, Field: "method"},
		"f.mins_since_device_change": {Types: []string{DEVCHANGE}, Key: kCustomer, Agg: aggMinsSince},
		"f.mins_since_fail":          {Types: []string{LOGIN}, Key: kCustomer, Filter: boolIs("success", false), Agg: aggMinsSince},
		"f.mins_since_login":         {Types: []string{LOGIN}, Key: kCustomer, Filter: boolIs("success", true), Agg: aggMinsSince},
		"f.mins_since_out":           {Types: outKinds, Key: kAccount, Agg: aggMinsSince},
		"f.mins_since_reset":         {Types: []string{PWRESET}, Key: kCustomer, Agg: aggMinsSince},
		"f.mins_since_sim_swap":      {Types: []string{SIMSWAP}, Key: kCustomer, Agg: aggMinsSince},
		"f.new_device":               {Types: []string{DEVCHANGE}, Key: kCustomer, Agg: aggLatestField, Field: "new_device_id"},
		"f.out_cnt_60m":              {Types: outKinds, Key: kAccount, WindowMin: 60, Agg: aggCount},
		"f.out_new_sum_90m":          {Types: []string{TRANSFER}, Key: kAccount, Filter: firstSeenNull, WindowMin: 90, Agg: aggSum, Field: "amount"},
		"f.out_sum_30m_inc":          {Types: outKinds, Key: kAccount, WindowMin: 30, Agg: aggSum, Field: "amount", IncludeCurrent: true},
		"f.payers_60m":               {Types: []string{TRANSFER}, Key: kPayee, WindowMin: 60, Agg: aggDistinct, Field: "account_id"},
		"f.senders_15m":              {Types: []string{TRANSFER}, Key: kPayee, WindowMin: 15, Agg: aggDistinct, Field: "account_id", IncludeCurrent: true},
		"f.senders_to_cp_60m":        {Types: []string{TRANSFER}, Key: kPayee, WindowMin: 60, Agg: aggDistinct, Field: "account_id", IncludeCurrent: true},
		"f.small_card_10m":           {Types: []string{CARD}, Key: kCard, Filter: amountCmp(false, 100), WindowMin: 10, Agg: aggCount},
		"f.tr_max_60m":               {Types: []string{TRANSFER}, Key: kAccount, WindowMin: 60, Agg: aggMax, Field: "amount"},
	}
	for _, n := range []int64{20, 30, 45, 60} {
		t["f.failed_logins_"+strconv.FormatInt(n, 10)+"m"] = Spec{Types: []string{LOGIN}, Key: kCustomer, Filter: boolIs("success", false), WindowMin: n, Agg: aggCount}
	}
	for _, n := range []int64{10, 15, 20, 25, 30} {
		t["f.out_count_"+strconv.FormatInt(n, 10)+"m"] = Spec{Types: outKinds, Key: kAccount, WindowMin: n, Agg: aggCount}
	}
	for _, n := range []int64{15, 30, 60, 90} {
		t["f.out_sum_"+strconv.FormatInt(n, 10)+"m"] = Spec{Types: outKinds, Key: kAccount, WindowMin: n, Agg: aggSum, Field: "amount"}
	}
	return t
}()

func hasType(types []string, t string) bool {
	for _, x := range types {
		if x == t {
			return true
		}
	}
	return false
}

// canon gives a type-tagged identity for distinct counting ("values of different types differ").
func canon(v any) string {
	switch t := v.(type) {
	case string:
		return "s:" + t
	case int64:
		return "n:" + strconv.FormatInt(t, 10)
	case float64:
		return "n:" + strconv.FormatFloat(t, 'g', -1, 64)
	case bool:
		return "b:" + strconv.FormatBool(t)
	}
	return ""
}

func scalarEqual(a, b any) bool {
	ca := canon(a)
	return ca != "" && ca == canon(b)
}

// Compute evaluates feature name for cur over history (earlier processed
// events in seq order, cur excluded). Returns nil when missing.
// ok=false if name is not a feature of the table.
func Compute(name string, history []*Event, cur *Event) (any, bool) {
	s, ok := Table[name]
	if !ok {
		return nil, false
	}
	return s.compute(history, cur), true
}

func (s Spec) qualifies(e *Event) bool {
	return hasType(s.Types, e.Type) && (s.Filter == nil || s.Filter(e))
}

func (s Spec) compute(history []*Event, cur *Event) any {
	key := cur.Path(s.Key)
	if key == nil || canon(key) == "" {
		return nil
	}
	sameKey := func(e *Event) bool { return scalarEqual(e.Path(s.Key), key) }

	switch s.Agg {
	case aggLatestField, aggMinsSince:
		for i := len(history) - 1; i >= 0; i-- {
			e := history[i]
			if !s.qualifies(e) || !sameKey(e) {
				continue
			}
			if s.Agg == aggMinsSince {
				d := cur.TS - e.TS
				if d < 0 {
					d = 0
				}
				return d / 60
			}
			return e.Path(s.Field)
		}
		return nil
	}

	lo := cur.TS - s.WindowMin*60
	var set []*Event
	for _, e := range history {
		if e.TS >= lo && e.TS <= cur.TS && s.qualifies(e) && sameKey(e) {
			set = append(set, e)
		}
	}
	if s.IncludeCurrent && s.qualifies(cur) {
		set = append(set, cur)
	}

	switch s.Agg {
	case aggCount:
		return int64(len(set))
	case aggSum:
		var sum int64
		for _, e := range set {
			if a, ok := e.Path(s.Field).(int64); ok {
				sum += a
			}
		}
		return sum
	case aggMax:
		var best any
		for _, e := range set {
			a, ok := e.Path(s.Field).(int64)
			if !ok {
				continue
			}
			if best == nil || a > best.(int64) {
				best = a
			}
		}
		return best
	case aggDistinct:
		seen := map[string]bool{}
		for _, e := range set {
			if c := canon(e.Path(s.Field)); c != "" {
				seen[c] = true
			}
		}
		return int64(len(seen))
	}
	return nil
}
