package session

import (
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/assajeeb/nightwatch/internal/features"
)

// factCtx resolves facts for one money-out event that reached the rule
// engine. Values are memoised so a fact read by several rules is computed once.
type factCtx struct {
	s       *Session
	ev      *features.Event
	balance int64
	memo    map[string]any
}

func (s *Session) factLookup(ev *features.Event, balance int64) *factCtx {
	return &factCtx{s: s, ev: ev, balance: balance, memo: map[string]any{}}
}

func (c *factCtx) get(name string) any {
	if v, ok := c.memo[name]; ok {
		return v
	}
	v := c.compute(name)
	c.memo[name] = v
	return v
}

func (c *factCtx) compute(name string) any {
	ev := c.ev
	if strings.HasPrefix(name, "event.") {
		return ev.Path(strings.TrimPrefix(name, "event."))
	}
	if strings.HasPrefix(name, "f.") {
		v, _ := features.Compute(name, c.s.history, ev)
		return v
	}
	isTransfer := ev.Type == TTransfer
	switch name {
	case "account.balance":
		return c.balance
	case "txn.hour":
		return int64(time.Unix(ev.TS, 0).In(features.Dhaka).Hour())
	case "txn.geo_is_home":
		geo, ok := ev.Path("geo").(string)
		if !ok {
			return nil
		}
		home, ok := ev.Path("customer.home_geo").(string)
		if !ok {
			return nil
		}
		return geo == home
	case "txn.amount_pct_of_monthly_avg":
		amt, ok1 := ev.Path("amount").(int64)
		avg, ok2 := ev.Path("customer.avg_monthly_out").(int64)
		if !ok1 || !ok2 {
			return nil
		}
		if avg < 1 {
			avg = 1
		}
		return mulDivFloor(amt, 100, avg)
	case "counterparty.is_new":
		if !isTransfer {
			return nil
		}
		return ev.Path("counterparty.first_seen") == nil
	case "counterparty.first_seen_days":
		if !isTransfer {
			return nil
		}
		fs, ok := ev.Path("counterparty.first_seen").(string)
		if !ok {
			return nil
		}
		d, err := time.ParseInLocation("2006-01-02", fs, features.Dhaka)
		if err != nil {
			return nil
		}
		t := time.Unix(ev.TS, 0).In(features.Dhaka)
		today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, features.Dhaka)
		return int64(today.Sub(d).Hours()) / 24
	case "counterparty.confirmed_fraud":
		if !isTransfer {
			return nil
		}
		payee, ok := ev.Path("counterparty.account_id").(string)
		if !ok {
			return nil
		}
		return c.s.fraudPayees[payee]
	case "counterparty.mins_since_beneficiary_add":
		if !isTransfer {
			return nil
		}
		payee := ev.Path("counterparty.account_id")
		cust := ev.Path("customer.id")
		if payee == nil || cust == nil {
			return nil
		}
		h := c.s.history
		for i := len(h) - 1; i >= 0; i-- {
			e := h[i]
			if e.Type != TBeneficiaryAdd {
				continue
			}
			if sameScalar(e.Path("customer.id"), cust) && sameScalar(e.Path("beneficiary.account_id"), payee) {
				d := ev.TS - e.TS
				if d < 0 {
					d = 0
				}
				return d / 60
			}
		}
		return nil
	}
	return nil // undefined name → missing
}

func sameScalar(a, b any) bool {
	as, ok1 := a.(string)
	bs, ok2 := b.(string)
	return ok1 && ok2 && as == bs
}

// mulDivFloor computes floor(a*b/c) for non-negative a, b and positive c
// without int64 overflow.
func mulDivFloor(a, b, c int64) int64 {
	r := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	r.Quo(r, big.NewInt(c))
	if !r.IsInt64() {
		return math.MaxInt64
	}
	return r.Int64()
}
