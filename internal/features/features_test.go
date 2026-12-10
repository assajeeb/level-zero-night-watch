package features

import (
	"testing"
	"time"
)

var base = time.Date(2026, 12, 10, 22, 0, 0, 0, Dhaka).Unix()

type evb struct {
	min int64 // minutes after base
	typ string
	raw map[string]any
}

func mk(seq int64, b evb) *Event {
	raw := map[string]any{"type": b.typ}
	for k, v := range b.raw {
		raw[k] = v
	}
	return &Event{Seq: seq, Type: b.typ, TS: base + b.min*60, Raw: raw}
}

func cust(id string) map[string]any { return map[string]any{"id": id} }

func out(min int64, typ, acct string, amt int64, extra map[string]any) evb {
	raw := map[string]any{"account_id": acct, "amount": amt, "customer": cust("C-" + acct[2:])}
	for k, v := range extra {
		raw[k] = v
	}
	return evb{min, typ, raw}
}

func login(min int64, c, dev string, ok bool) evb {
	return evb{min, LOGIN, map[string]any{"customer": cust(c), "device_id": dev, "success": ok}}
}

func tr(min int64, acct string, amt int64, payee string, firstSeen any, extra map[string]any) evb {
	e := map[string]any{"counterparty": map[string]any{"account_id": payee, "first_seen": firstSeen}, "device_id": "D-1"}
	for k, v := range extra {
		e[k] = v
	}
	return out(min, TRANSFER, acct, amt, e)
}

func run(t *testing.T, name string, hist []evb, cur evb, want any) {
	t.Helper()
	var h []*Event
	for i, b := range hist {
		h = append(h, mk(int64(i+1), b))
	}
	c := mk(int64(len(hist)+1), cur)
	got, ok := Compute(name, h, c)
	if !ok {
		t.Fatalf("%s: unknown feature", name)
	}
	if got != want {
		t.Errorf("%s = %#v, want %#v", name, got, want)
	}
}

func TestFeatures(t *testing.T) {
	i := func(v int64) any { return v }
	cases := []struct {
		name string
		hist []evb
		cur  evb
		want any
	}{
		// out_count windows: both ends included, current excluded, other account ignored
		{"f.out_count_10m", []evb{out(0, BILL, "A-1", 5, nil), out(5, CARD, "A-1", 5, nil), out(6, CARD, "A-2", 5, nil)}, tr(10, "A-1", 9, "X", nil, nil), i(2)},
		{"f.out_count_10m", []evb{out(-1, BILL, "A-1", 5, nil)}, tr(10, "A-1", 9, "X", nil, nil), i(0)},
		{"f.out_count_15m", []evb{out(0, CASHOUT, "A-1", 5, nil), login(1, "C-1", "D", false)}, tr(15, "A-1", 9, "X", nil, nil), i(1)},
		{"f.out_count_20m", nil, tr(15, "A-1", 9, "X", nil, nil), i(0)},
		{"f.out_count_25m", []evb{out(0, TRANSFER, "A-1", 5, nil)}, tr(25, "A-1", 9, "X", nil, nil), i(1)},
		{"f.out_count_30m", []evb{out(0, TRANSFER, "A-1", 5, nil)}, tr(31, "A-1", 9, "X", nil, nil), i(0)},
		{"f.out_cnt_60m", []evb{out(0, TRANSFER, "A-1", 5, nil), out(30, BILL, "A-1", 5, nil)}, tr(60, "A-1", 9, "X", nil, nil), i(2)},
		{"f.out_sum_15m", []evb{out(0, TRANSFER, "A-1", 5, nil), out(10, BILL, "A-1", 7, nil)}, tr(15, "A-1", 9, "X", nil, nil), i(12)},
		{"f.out_sum_30m", []evb{out(0, CARD, "A-1", 5, nil)}, tr(30, "A-1", 9, "X", nil, nil), i(5)},
		{"f.out_sum_60m", nil, tr(30, "A-1", 9, "X", nil, nil), i(0)},
		{"f.out_sum_90m", []evb{out(0, CASHOUT, "A-1", 100, nil)}, tr(90, "A-1", 9, "X", nil, nil), i(100)},
		{"f.out_sum_30m_inc", []evb{out(0, CARD, "A-1", 5, nil)}, tr(30, "A-1", 9, "X", nil, nil), i(14)},
		{"f.out_sum_30m_inc", nil, out(0, BILL, "A-1", 9, nil), i(9)},
		{"f.out_new_sum_90m", []evb{tr(0, "A-1", 50, "X1", nil, nil), tr(1, "A-1", 70, "X2", "2026-01-01", nil)}, tr(10, "A-1", 9, "X", nil, nil), i(50)},
		// failed logins: customer key, success false only
		{"f.failed_logins_45m", []evb{login(0, "C-1", "D", false), login(1, "C-1", "D", true), login(2, "C-2", "D", false), login(45, "C-1", "E", false)}, out(45, BILL, "A-1", 5, nil), i(2)},
		{"f.failed_logins_20m", []evb{login(0, "C-1", "D", false)}, out(21, BILL, "A-1", 5, nil), i(0)},
		{"f.failed_logins_30m", []evb{login(0, "C-1", "D", false)}, out(30, BILL, "A-1", 5, nil), i(1)},
		{"f.failed_logins_60m", []evb{login(0, "C-1", "D", false)}, out(30, BILL, "A-1", 5, nil), i(1)},
		{"f.failed_25m", []evb{login(0, "C-1", "D", false)}, out(25, BILL, "A-1", 5, nil), i(1)},
		// device keyed: card txn has no device_id → missing
		{"f.dev_fail_30m", []evb{login(0, "C-9", "D-1", false), login(1, "C-1", "D-2", false)}, tr(5, "A-1", 9, "X", nil, nil), i(1)},
		{"f.dev_fail_30m", nil, out(5, CARD, "A-1", 5, nil), nil},
		{"f.dev_people_60m", []evb{login(0, "C-9", "D-1", true), login(1, "C-8", "D-1", false), login(2, "C-9", "D-1", true), tr(3, "A-1", 5, "X", nil, nil)}, tr(5, "A-1", 9, "X", nil, nil), i(3)},
		{"f.devices_60m", []evb{login(0, "C-1", "D-1", true), login(1, "C-1", "D-2", false), login(2, "C-1", "D-1", true)}, tr(5, "A-1", 9, "X", nil, nil), i(2)},
		{"f.dev_big_60m", []evb{tr(0, "A-2", 10000, "X", nil, nil), tr(1, "A-1", 9999, "X", nil, nil), out(2, CASHOUT, "A-1", 20000, map[string]any{"device_id": "D-1"})}, tr(5, "A-1", 9, "X", nil, nil), i(2)},
		// card features
		{"f.card_cnt_5m", []evb{out(0, CARD, "A-1", 5, map[string]any{"card_id": "K"}), out(1, CARD, "A-1", 5, map[string]any{"card_id": "K2"})}, out(5, CARD, "A-1", 5, map[string]any{"card_id": "K"}), i(1)},
		{"f.card_count_10m", []evb{out(0, CARD, "A-1", 5, map[string]any{"card_id": "K"})}, out(11, CARD, "A-1", 5, map[string]any{"card_id": "K"}), i(0)},
		{"f.card_txn_15m", []evb{out(0, CARD, "A-1", 5, map[string]any{"card_id": "K"})}, out(15, CARD, "A-1", 5, map[string]any{"card_id": "K"}), i(1)},
		{"f.card_30m", []evb{out(0, CARD, "A-1", 5, map[string]any{"card_id": "K"})}, tr(5, "A-1", 9, "X", nil, nil), nil},
		{"f.small_card_10m", []evb{out(0, CARD, "A-1", 100, map[string]any{"card_id": "K"}), out(1, CARD, "A-1", 101, map[string]any{"card_id": "K"})}, out(5, CARD, "A-1", 5, map[string]any{"card_id": "K"}), i(1)},
		{"f.card_max_30m", nil, out(5, CARD, "A-1", 5, map[string]any{"card_id": "K"}), nil},
		{"f.card_max_30m", []evb{out(0, CARD, "A-1", 70, map[string]any{"card_id": "K"}), out(1, CARD, "A-1", 30, map[string]any{"card_id": "K"})}, out(5, CARD, "A-1", 500, map[string]any{"card_id": "K"}), i(70)},
		{"f.card_max_120m", []evb{out(0, CARD, "A-1", 70, map[string]any{"card_id": "K"})}, out(5, CARD, "A-1", 500, map[string]any{"card_id": "K"}), i(500)},
		{"f.card_max_120m", nil, out(5, CARD, "A-1", 5, map[string]any{"card_id": "K"}), i(5)},
		// cash-outs
		{"f.cash_count_60m", []evb{out(0, CASHOUT, "A-1", 5, nil), out(1, CASHOUT, "A-2", 5, nil)}, out(5, CASHOUT, "A-1", 5, nil), i(1)},
		{"f.cashouts_10m", []evb{out(0, CASHOUT, "A-1", 5, nil)}, out(10, CASHOUT, "A-1", 5, nil), i(1)},
		{"f.cash_max_45m", []evb{out(0, CASHOUT, "A-1", 5, nil), out(1, CASHOUT, "A-1", 9, nil)}, tr(5, "A-1", 1, "X", nil, nil), i(9)},
		{"f.cash_max_45m", nil, tr(5, "A-1", 1, "X", nil, nil), nil},
		{"f.agents_90m", []evb{out(0, CASHOUT, "A-1", 5, map[string]any{"agent_id": "G1"}), out(1, CASHOUT, "A-1", 5, map[string]any{"agent_id": "G2"})}, out(5, CASHOUT, "A-1", 5, map[string]any{"agent_id": "G3"}), i(3)},
		{"f.agents_90m", []evb{out(0, CASHOUT, "A-1", 5, map[string]any{"agent_id": "G1"})}, tr(5, "A-1", 5, "X", nil, nil), i(1)},
		{"f.agents_90m", nil, tr(5, "A-1", 5, "X", nil, nil), i(0)},
		{"f.bills_20m", []evb{out(0, BILL, "A-1", 5, nil)}, out(20, BILL, "A-1", 5, nil), i(1)},
		// payee features
		{"f.payers_60m", []evb{tr(0, "A-2", 5, "P", nil, nil), tr(1, "A-3", 5, "P", nil, nil), tr(2, "A-2", 5, "P", nil, nil)}, tr(5, "A-1", 5, "P", nil, nil), i(2)},
		{"f.senders_to_cp_60m", []evb{tr(0, "A-2", 5, "P", nil, nil)}, tr(5, "A-1", 5, "P", nil, nil), i(2)},
		{"f.senders_to_cp_60m", []evb{tr(0, "A-1", 5, "P", nil, nil)}, tr(5, "A-1", 5, "P", nil, nil), i(1)},
		{"f.senders_15m", []evb{tr(0, "A-2", 5, "P", nil, nil)}, tr(16, "A-1", 5, "P", nil, nil), i(1)},
		{"f.cp_senders_30m", []evb{tr(0, "A-2", 5, "P", nil, nil), tr(1, "A-3", 5, "Q", nil, nil)}, tr(30, "A-1", 5, "P", nil, nil), i(2)},
		{"f.cp_senders_30m", nil, out(30, BILL, "A-1", 5, nil), nil},
		{"f.tr_max_60m", []evb{tr(0, "A-1", 50, "P", nil, nil), tr(1, "A-1", 80, "Q", nil, nil)}, tr(5, "A-1", 500, "P", nil, nil), i(80)},
		{"f.tr_max_60m", nil, tr(5, "A-1", 500, "P", nil, nil), nil},
		{"f.cust_amt_60m", []evb{tr(0, "A-1", 50, "P", nil, nil), login(1, "C-1", "D", true), out(2, BILL, "A-1", 7, nil)}, tr(5, "A-1", 500, "P", nil, nil), i(50)},
		// latest-value features
		{"f.last_memo", []evb{tr(0, "A-1", 5, "P", nil, map[string]any{"memo": "old"}), tr(1, "A-1", 5, "P", nil, map[string]any{"memo": "gift"}), out(2, CASHOUT, "A-1", 5, map[string]any{"memo": "cash"})}, tr(5, "A-1", 5, "P", nil, nil), "gift"},
		{"f.last_memo", []evb{tr(0, "A-1", 5, "P", nil, map[string]any{"memo": "old"}), tr(1, "A-1", 5, "P", nil, nil)}, tr(5, "A-1", 5, "P", nil, nil), nil},
		{"f.last_out_memo", []evb{tr(1, "A-1", 5, "P", nil, map[string]any{"memo": "gift"}), out(2, CASHOUT, "A-1", 5, map[string]any{"memo": "cash"})}, tr(5, "A-1", 5, "P", nil, nil), "cash"},
		{"f.last_reset_method", []evb{{0, PWRESET, map[string]any{"customer": cust("C-1"), "method": "SMS_OTP"}}, {1, PWRESET, map[string]any{"customer": cust("C-1"), "method": "CALL_CENTER"}}}, tr(5, "A-1", 5, "P", nil, nil), "CALL_CENTER"},
		{"f.new_device", []evb{{0, DEVCHANGE, map[string]any{"customer": cust("C-1"), "new_device_id": "D-9"}}}, tr(5, "A-1", 5, "P", nil, nil), "D-9"},
		{"f.new_device", nil, tr(5, "A-1", 5, "P", nil, nil), nil},
		// minutes since (floor, no window)
		{"f.mins_since_sim_swap", []evb{{0, SIMSWAP, map[string]any{"customer": cust("C-1")}}}, tr(15, "A-1", 5, "P", nil, nil), i(15)},
		{"f.mins_since_sim_swap", []evb{{0, SIMSWAP, map[string]any{"customer": cust("C-2")}}}, tr(15, "A-1", 5, "P", nil, nil), nil},
		{"f.mins_since_device_change", []evb{{0, DEVCHANGE, map[string]any{"customer": cust("C-1")}}}, tr(500, "A-1", 5, "P", nil, nil), i(500)},
		{"f.mins_since_fail", []evb{login(0, "C-1", "D", false), login(3, "C-1", "D", true)}, tr(10, "A-1", 5, "P", nil, nil), i(10)},
		{"f.mins_since_login", []evb{login(0, "C-1", "D", false), login(3, "C-1", "D", true)}, tr(10, "A-1", 5, "P", nil, nil), i(7)},
		{"f.mins_since_out", []evb{out(0, BILL, "A-1", 5, nil)}, tr(10, "A-1", 5, "P", nil, nil), i(10)},
		{"f.mins_since_reset", []evb{{0, PWRESET, map[string]any{"customer": cust("C-1"), "method": "X"}}}, tr(2, "A-1", 5, "P", nil, nil), i(2)},
	}
	for _, c := range cases {
		run(t, c.name, c.hist, c.cur, c.want)
	}
}

func TestMinsSinceFloorsSeconds(t *testing.T) {
	h := []*Event{{Seq: 1, Type: SIMSWAP, TS: base, Raw: map[string]any{"customer": cust("C-1")}}}
	c := &Event{Seq: 2, Type: TRANSFER, TS: base + 119, Raw: map[string]any{"customer": cust("C-1")}}
	if v, _ := Compute("f.mins_since_sim_swap", h, c); v != int64(1) {
		t.Fatalf("got %v", v)
	}
}

func TestTableComplete(t *testing.T) {
	if len(Table) != 49 {
		t.Fatalf("table has %d features, want 49", len(Table))
	}
}
