package features

import "testing"

// Independent reviewer checks of the keyword table (Rule Language §2, §1.6).

func ev(seq int64, typ string, ts int64, raw map[string]any) *Event {
	return &Event{Seq: seq, Type: typ, TS: ts, Raw: raw}
}

func m(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func TestReviewFeatureSemantics(t *testing.T) {
	const T = int64(1_800_000_000)
	cust := func(id string) map[string]any { return m("id", id) }
	cp := func(id string, fs any) map[string]any { return m("account_id", id, "first_seen", fs) }
	h := []*Event{
		// exactly t-90m, t-60m-1s, t-60m, t-30m, t-10m, t-59s
		ev(1, CASHOUT, T-90*60, m("customer", cust("C1"), "account_id", "A1", "amount", int64(700), "agent_id", "AG1", "memo", "old")),
		ev(2, TRANSFER, T-60*60-1, m("customer", cust("C1"), "account_id", "A1", "amount", int64(11000), "device_id", "D1", "counterparty", cp("X1", nil), "memo", "first")),
		ev(3, TRANSFER, T-60*60, m("customer", cust("C1"), "account_id", "A1", "amount", int64(5000), "device_id", "D1", "counterparty", cp("X1", "2026-01-01"))),
		ev(4, LOGIN, T-45*60, m("customer", cust("C1"), "device_id", "D2", "success", false)),
		ev(5, LOGIN, T-45*60-1, m("customer", cust("C2"), "device_id", "D1", "success", false)),
		ev(6, CARD, T-30*60, m("customer", cust("C1"), "account_id", "A1", "amount", int64(100), "card_id", "K1")),
		ev(7, CARD, T-10*60, m("customer", cust("C1"), "account_id", "A1", "amount", int64(101), "card_id", "K1")),
		ev(8, TRANSFER, T-20*60, m("customer", cust("C9"), "account_id", "A9", "amount", int64(10000), "device_id", "D1", "counterparty", cp("X1", nil), "memo", nil)),
		ev(10, BILL, T-20*60, m("customer", cust("C1"), "account_id", "A1", "amount", int64(50))),
		ev(9, CASHOUT, T-59, m("customer", cust("C1"), "account_id", "A1", "amount", int64(900), "agent_id", "AG2")),
		ev(11, SIMSWAP, T-119, m("customer", cust("C1"))),
		ev(12, DEVCHANGE, T-60, m("customer", cust("C1"), "old_device_id", "D1", "new_device_id", "D7")),
		ev(13, PWRESET, T-3600, m("customer", cust("C1"), "device_id", "D1", "method", "SMS_OTP")),
	}
	curT := ev(20, TRANSFER, T, m("customer", cust("C1"), "account_id", "A1", "amount", int64(2000), "device_id", "D1", "counterparty", cp("X1", nil), "memo", "now"))
	curC := ev(20, CASHOUT, T, m("customer", cust("C1"), "account_id", "A1", "amount", int64(2000), "agent_id", "AG3"))
	curK := ev(20, CARD, T, m("customer", cust("C1"), "account_id", "A1", "amount", int64(9000), "card_id", "K1"))
	curB := ev(20, BILL, T, m("customer", cust("C1"), "account_id", "A1", "amount", int64(10)))

	type tc struct {
		name string
		cur  *Event
		want any
	}
	i := func(n int64) any { return n }
	cases := []tc{
		// f.agents_90m: AG1 (exactly t-90m), AG2, + current AG3 on a cash-out
		{"f.agents_90m", curC, i(3)},
		{"f.agents_90m", curT, i(2)}, // current transfer does not qualify
		{"f.bills_20m", curB, i(1)},
		{"f.card_30m", curK, i(2)},
		{"f.card_cnt_5m", curK, i(0)},
		{"f.card_count_10m", curK, i(1)},
		{"f.card_txn_15m", curK, i(1)},
		{"f.card_max_120m", curK, i(9000)}, // current counts
		{"f.card_max_30m", curK, i(101)},
		{"f.card_max_30m", curT, nil}, // no card_id on a transfer → missing
		{"f.card_30m", curT, nil},
		{"f.cash_count_60m", curT, i(1)},
		{"f.cash_max_45m", curT, i(900)},
		{"f.cashouts_10m", curC, i(1)},
		{"f.cp_senders_30m", curT, i(2)}, // A9 (t-20m) + current A1
		{"f.senders_15m", curT, i(1)},
		{"f.senders_to_cp_60m", curT, i(2)}, // A1 (t-60m exactly, and current), A9; seq 2 is out
		{"f.payers_60m", curT, i(2)},
		{"f.cp_senders_30m", curC, nil},
		{"f.cust_amt_60m", curT, i(5000)}, // transfer at t-60m; login has no amount
		{"f.dev_big_60m", curT, i(1)},     // only seq 8 (10000 at least); seq 2 outside window
		{"f.dev_big_60m", curC, nil},      // cash-out has no device_id
		{"f.dev_fail_30m", curT, i(0)},
		{"f.dev_people_60m", curT, i(3)}, // C1 (seq3), C9 (seq8), C2 (login)
		{"f.devices_60m", curT, i(1)},
		{"f.failed_25m", curT, i(0)},
		{"f.failed_logins_45m", curT, i(1)},
		{"f.failed_logins_30m", curT, i(0)},
		{"f.failed_logins_60m", curT, i(1)},
		{"f.failed_logins_15m", curT, nil},
		{"f.last_memo", curT, nil},     // latest earlier transfer of A1 is seq 3 (no memo) → missing, no fallback
		{"f.last_out_memo", curT, nil}, // latest is cash-out seq 9, no memo
		{"f.last_reset_method", curT, "SMS_OTP"},
		{"f.mins_since_device_change", curT, i(1)},
		{"f.mins_since_fail", curT, i(45)},
		{"f.mins_since_login", curT, nil},
		{"f.mins_since_out", curT, i(0)}, // 59s
		{"f.mins_since_reset", curT, i(60)},
		{"f.mins_since_sim_swap", curT, i(1)}, // 119s
		{"f.new_device", curT, "D7"},
		{"f.out_cnt_60m", curT, i(5)},   // seq 3,6,7,9,10
		{"f.out_count_10m", curT, i(2)}, // 7, 9
		{"f.out_count_20m", curT, i(3)},
		{"f.out_count_30m", curT, i(4)},
		{"f.out_count_45m", curT, nil},
		{"f.out_new_sum_90m", curT, i(11000)},
		{"f.out_sum_30m", curT, i(100 + 101 + 900 + 50)},
		{"f.out_sum_30m_inc", curT, i(100 + 101 + 900 + 50 + 2000)},
		{"f.out_sum_60m", curT, i(5000 + 100 + 101 + 900 + 50)},
		{"f.out_sum_90m", curT, i(700 + 11000 + 5000 + 100 + 101 + 900 + 50)},
		{"f.out_sum_15m", curT, i(101 + 900)},
		{"f.small_card_10m", curK, i(0)},
		{"f.tr_max_60m", curT, i(5000)},
		{"f.tr_max_60m", curB, i(5000)},
	}
	for _, c := range cases {
		got, _ := Compute(c.name, h, c.cur)
		if got != c.want {
			t.Errorf("%s on %s: got %v want %v", c.name, c.cur.Type, got, c.want)
		}
	}
}
