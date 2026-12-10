package rules

import (
	"regexp"
	"strings"
)

// Fact linking by signature (Rule Language §2). Every stated component of a
// feature (event kinds, key, window, filter, aggregation, inclusion) must fit
// exactly one keyword; anything else is undefined ("" here).

const (
	cxTR = 1 << iota
	cxCO
	cxCARD
	cxBILL
	cxLOGIN
	cxOUT = cxTR | cxCO | cxCARD | cxBILL
)

func cxRe(s string) *regexp.Regexp { return regexp.MustCompile(s) }

var (
	cxRxOut   = cxRe(`\boutgoingpayments?\b`)
	cxRxTC    = cxRe(`\btransfersorcashouts\b|\bcashoutsortransfers\b`)
	cxRxTL    = cxRe(`\btransfersorlogins\b|\bloginsortransfers\b`)
	cxRxTR    = cxRe(`\btransfers?\b|\btransferred\b`)
	cxRxCO    = cxRe(`\bcashouts?\b|\bcashed\s+out\b`)
	cxRxCARD  = cxRe(`\bcard\s+(?:payments?|transactions?|purchases?|txns?|spends?|uses?)\b|\b(?:payments?|purchases?|transactions?|spends?)\s+(?:made\s+)?(?:with|on|using|by|from)\s+(?:the\s+same\s+|this\s+|that\s+|the\s+|their\s+)?card\b|\bpaid\s+(?:with|by)\s+(?:the\s+same\s+|this\s+|the\s+)?card\b|\bused\s+(?:the\s+same\s+|this\s+|the\s+)?card\b|\bcard\s+(?:was|has\s+been)\s+used\b`)
	cxRxBILL  = cxRe(`\bbill\s+payments?\b|\bbills?\b`)
	cxRxLOGIN = cxRe(`\blogins?\b|\blogged\b`)
	cxRxFAIL  = cxRe(`\bsuccess\s+(?:equals|is|was|=)\s+false\b|\bfail(?:ed|ing|ure|ures|s)?\b|\bunsuccessful\b|\bdid\s+not\s+work\b|\bwrong\s+password\b`)
	cxRxSUCC  = cxRe(`\bsuccessful(?:ly)?\b|\bsucceeded\b|\bworked\b|\bsuccess\b`)
	cxRxDEVCH = cxRe(`\bdevice\s+changes?\b|\bchanged\s+(?:their\s+|the\s+|its\s+|his\s+|her\s+)?(?:\w+\s+)?devices?\b|\bchange\s+of\s+devices?\b|\bswitched\s+(?:to\s+a\s+new\s+)?devices?\b|\bmoved\s+(?:the\s+)?(?:account\s+)?to\s+a\s+new\s+device\b|\bdevice\s+was\s+changed\b`)
	cxRxSIM   = cxRe(`\bsim\b`)
	cxRxRESET = cxRe(`\bpassword\b|\breset\b`)
	cxRxBEN   = cxRe(`\bbeneficiary\b|\b(?:added|saved)\s+(?:this|the|that)\s+payee\b`)
	cxRxNEWP  = cxRe(`\bno\s+first\b|\bfirst[\s_-]paid\s+date\b|\bnever\s+been\s+paid\b|\bnever\s+(?:been\s+)?(?:paid|sent)\b|\bnew\s+payees?\b|\bfirst[\s_]seen\b|\bnot\s+(?:yet\s+)?paid\b|\bfirst\s+time\b|\bpayees?\s+(?:that\s+|who\s+)?(?:are|were|is|was)\s+new\b|\bunknown\s+payees?\b|\bnever\s+paid\b`)

	cxRxMINS   = cxRe(`\bminutes?\s+ago\b|\bminutes?\s+(?:have\s+|had\s+|has\s+)?(?:passed|elapsed|gone\s+by)\b|\bminutes?\s+since\b|\bsince\s+(?:the|their|its|this|his|her|a)\b|\bminutes?\s+(?:after|from)\s+(?:the|their)\b|\bhow\s+long\s+ago\b|\bhow\s+many\s+minutes\b|\bwhole\s+minutes\b|\bago\b`)
	cxRxMAX    = cxRe(`\b(?:largest|biggest|highest|maximum|max|greatest|most\s+expensive|single\s+largest)\b`)
	cxRxSUM    = cxRe(`\b(?:total|totals|totalled|totaled|sum|summed|added\s+up|add\s+up|adds\s+up|altogether|combined|in\s+all|worth)\b`)
	cxRxDIST   = cxRe(`\b(?:different|distinct|separate|unique)\b`)
	cxRxCOUNT  = cxRe(`\bnumber\s+of\b|\bhow\s+many\b|\btimes\b|\bcount\b|\bVAL\s+(?:\w+\s+)?(?:outgoingpayments?|transfers?|cashouts?|card|bill|bills|logins?|payments?|failed|transfersorcashouts|transfersorlogins|cashoutsortransfers|loginsortransfers|attempts?)\b`)
	cxRxTAKA   = cxRe(`\bVAL\s+(?:taka|tk|bdt)\b`)
	cxRxRECENT = cxRe(`\b(?:last|latest|previous|most\s+recent(?:ly)?|recently|prior|earlier|preceding|before)\b`)
	cxRxMEMO   = cxRe(`\bmemos?\b|\bnotes?\b`)
	cxRxMETH   = cxRe(`\bmethod\b|\bway\b|\bmeans\b|\bhow\b.*\breset\b|\breset\b.*\b(?:by|via|through|using|with)\b`)
	cxRxNEWD   = cxRe(`\bnew\s+device\b|\bdevice\s+(?:that\s+)?(?:they|the\s+customer|it|he|she)\s+(?:\w+\s+){0,2}(?:moved|changed|switched)\s+(?:over\s+)?to\b|\bdevice\s+after\b`)

	cxRxIncl = cxRe(`\bthis\s+(?:one|payment|event|transfer)\s+itself\b|\b(?:this|current)\s+(?:one|event|transfer|payment|transaction|cashout)\s+(?:\w+\s+)?(?:added|included|as\s+well|too|also|counted|counting|counts?)\b|\bwith\s+(?:this|the\s+current)\s+(?:one|event|transfer|payment|transaction|cashout)\s+(?:added|included|counted)\b|\b(?:including|counting|plus|together\s+with|along\s+with|as\s+well\s+as|inclusive\s+of)\s+(?:this|the\s+current|the\s+present)\b|\b(?:this|the\s+current)\s+(?:one|event|transfer|payment|transaction|cashout)\s+(?:itself\s+)?(?:also\s+|too\s+)?(?:counts?|included|is\s+counted|is\s+included|being\s+counted|counted)\b|\b(?:and|with)\s+this\s+one\s+(?:included|too|as\s+well)\b|\bcounting\s+it\b|\bincluding\s+it\b`)
	cxRxExcl = cxRe(`\b(?:not\s+counting|excluding|not\s+including|without(?:\s+counting)?|other\s+than|apart\s+from|besides|but\s+not|leaving\s+out)\s+(?:this|the\s+current|the\s+present|it)\b|\b(?:this|the\s+current)\s+(?:one|event|transfer|payment|transaction|cashout)\s+(?:itself\s+)?(?:does\s+not|is\s+not|did\s+not|not|never)\s+(?:count|counted|included|being\s+counted)\b`)

	cxRxKeySame = cxRe(`\b(?:same|this|that|the\s+same)\s+(payee(?:'s)?\s+account|payee|recipient|beneficiary|counterparty|receiving\s+account|account|customer|card|device|person|user)\b`)
)

const (
	cxKeyAccount = "account"
	cxKeyCust    = "customer"
	cxKeyCard    = "card"
	cxKeyDevice  = "device"
	cxKeyPayee   = "payee"
)

func cxExplicitKeys(s string) map[string]bool {
	keys := map[string]bool{}
	for _, m := range cxRxKeySame.FindAllStringSubmatch(s, -1) {
		k := m[1]
		switch {
		case strings.HasPrefix(k, "payee"), k == "recipient", k == "beneficiary", k == "counterparty", k == "receiving account":
			keys[cxKeyPayee] = true
		case k == "account":
			keys[cxKeyAccount] = true
		case k == "customer", k == "person", k == "user":
			keys[cxKeyCust] = true
		case k == "card":
			keys[cxKeyCard] = true
		case k == "device":
			keys[cxKeyDevice] = true
		}
	}
	return keys
}

func cxKinds(s string) int {
	k := 0
	if cxRxOut.MatchString(s) {
		k |= cxOUT
	}
	if cxRxTC.MatchString(s) {
		k |= cxTR | cxCO
	}
	if cxRxTL.MatchString(s) {
		k |= cxTR | cxLOGIN
	}
	if cxRxTR.MatchString(s) {
		k |= cxTR
	}
	if cxRxCO.MatchString(s) {
		k |= cxCO
	}
	if cxRxCARD.MatchString(s) {
		k |= cxCARD
	}
	if cxRxBILL.MatchString(s) {
		k |= cxBILL
	}
	if cxRxLOGIN.MatchString(s) {
		k |= cxLOGIN
	}
	return k
}

// cxFeat is the signature of one feature.
type cxFeat struct {
	name   string
	kinds  int
	key    string
	agg    string // count sum max distinct
	window int
	incl   bool
	filter string // "", "big", "small", "fail", "new"
	dist   string // distinct target: agent account customer device
}

var cxFeats = []cxFeat{
	{"f.agents_90m", cxCO, cxKeyAccount, "distinct", 90, true, "", "agent"},
	{"f.bills_20m", cxBILL, cxKeyAccount, "count", 20, false, "", ""},
	{"f.card_30m", cxCARD, cxKeyCard, "count", 30, false, "", ""},
	{"f.card_cnt_5m", cxCARD, cxKeyCard, "count", 5, false, "", ""},
	{"f.card_count_10m", cxCARD, cxKeyCard, "count", 10, false, "", ""},
	{"f.card_txn_15m", cxCARD, cxKeyCard, "count", 15, false, "", ""},
	{"f.card_max_120m", cxCARD, cxKeyCard, "max", 120, true, "", ""},
	{"f.card_max_30m", cxCARD, cxKeyCard, "max", 30, false, "", ""},
	{"f.cash_count_60m", cxCO, cxKeyCust, "count", 60, false, "", ""},
	{"f.cash_max_45m", cxCO, cxKeyAccount, "max", 45, false, "", ""},
	{"f.cashouts_10m", cxCO, cxKeyAccount, "count", 10, false, "", ""},
	{"f.cp_senders_30m", cxTR, cxKeyPayee, "distinct", 30, true, "", "account"},
	{"f.cust_amt_60m", cxTR | cxLOGIN, cxKeyCust, "sum", 60, false, "", ""},
	{"f.dev_big_60m", cxTR | cxCO, cxKeyDevice, "count", 60, false, "big", ""},
	{"f.dev_fail_30m", cxLOGIN, cxKeyDevice, "count", 30, false, "fail", ""},
	{"f.dev_people_60m", cxLOGIN | cxTR, cxKeyDevice, "distinct", 60, false, "", "customer"},
	{"f.devices_60m", cxLOGIN, cxKeyCust, "distinct", 60, false, "", "device"},
	{"f.failed_25m", cxLOGIN, cxKeyCust, "count", 25, false, "fail", ""},
	{"f.failed_logins_20m", cxLOGIN, cxKeyCust, "count", 20, false, "fail", ""},
	{"f.failed_logins_30m", cxLOGIN, cxKeyCust, "count", 30, false, "fail", ""},
	{"f.failed_logins_45m", cxLOGIN, cxKeyCust, "count", 45, false, "fail", ""},
	{"f.failed_logins_60m", cxLOGIN, cxKeyCust, "count", 60, false, "fail", ""},
	{"f.out_cnt_60m", cxOUT, cxKeyAccount, "count", 60, false, "", ""},
	{"f.out_count_10m", cxOUT, cxKeyAccount, "count", 10, false, "", ""},
	{"f.out_count_15m", cxOUT, cxKeyAccount, "count", 15, false, "", ""},
	{"f.out_count_20m", cxOUT, cxKeyAccount, "count", 20, false, "", ""},
	{"f.out_count_25m", cxOUT, cxKeyAccount, "count", 25, false, "", ""},
	{"f.out_count_30m", cxOUT, cxKeyAccount, "count", 30, false, "", ""},
	{"f.out_new_sum_90m", cxTR, cxKeyAccount, "sum", 90, false, "new", ""},
	{"f.out_sum_30m_inc", cxOUT, cxKeyAccount, "sum", 30, true, "", ""},
	{"f.out_sum_15m", cxOUT, cxKeyAccount, "sum", 15, false, "", ""},
	{"f.out_sum_30m", cxOUT, cxKeyAccount, "sum", 30, false, "", ""},
	{"f.out_sum_60m", cxOUT, cxKeyAccount, "sum", 60, false, "", ""},
	{"f.out_sum_90m", cxOUT, cxKeyAccount, "sum", 90, false, "", ""},
	{"f.payers_60m", cxTR, cxKeyPayee, "distinct", 60, false, "", "account"},
	{"f.senders_15m", cxTR, cxKeyPayee, "distinct", 15, true, "", "account"},
	{"f.senders_to_cp_60m", cxTR, cxKeyPayee, "distinct", 60, true, "", "account"},
	{"f.small_card_10m", cxCARD, cxKeyCard, "count", 10, false, "small", ""},
	{"f.tr_max_60m", cxTR, cxKeyAccount, "max", 60, false, "", ""},
}

var (
	cxRxDistAgent = cxRe(`\bagents?\b`)
	cxRxDistDev   = cxRe(`\bdevices?\b`)
	cxRxDistCust  = cxRe(`\bcustomers\b|\bpeople\b|\bpersons\b|\busers\b|\bcustomer\s+ids\b`)
	cxRxDistAcct  = cxRe(`\baccounts\b|\bsenders\b|\bpayers\b|\bsending\s+accounts\b`)
	cxRxPayee     = cxRe(`\bpayee\b|\brecipient\b|\bcounterparty\b|\breceiving\s+account\b`)
)

// cxFeature identifies a windowed/aggregated feature. ok=false means the text
// is not a feature at all; ok=true with "" means a feature nobody defined.
func cxFeature(s string, w int, filter *cxFilter) (string, bool) {
	keys := cxExplicitKeys(s)
	kinds := cxKinds(s)
	incl := 0
	if cxRxExcl.MatchString(s) {
		incl = -1
	} else if cxRxIncl.MatchString(s) {
		incl = 1
	}
	if kinds == cxLOGIN && cxRxFAIL.MatchString(s) && cxRxDistDev.MatchString(s) && !cxRxDIST.MatchString(s) {
		keys[cxKeyDevice] = true // "failed logins on the device used"
	}
	keyOK := func(k string) bool { return len(keys) == 0 || keys[k] }
	recent := cxRxRECENT.MatchString(s)

	// minutes since …
	if cxRxMINS.MatchString(s) && !cxRxDIST.MatchString(s) && !cxRxSUM.MatchString(s) && !cxRxMAX.MatchString(s) {
		if w >= 0 {
			return "", true
		}
		switch {
		case cxRxBEN.MatchString(s):
			return "counterparty.mins_since_beneficiary_add", true
		case cxRxSIM.MatchString(s):
			return cxKeyCheck("f.mins_since_sim_swap", cxKeyCust, keyOK)
		case cxRxDEVCH.MatchString(s):
			return cxKeyCheck("f.mins_since_device_change", cxKeyCust, keyOK)
		case cxRxRESET.MatchString(s):
			return cxKeyCheck("f.mins_since_reset", cxKeyCust, keyOK)
		case kinds == cxLOGIN && cxRxFAIL.MatchString(s):
			return cxKeyCheck("f.mins_since_fail", cxKeyCust, keyOK)
		case kinds == cxLOGIN:
			return cxKeyCheck("f.mins_since_login", cxKeyCust, keyOK)
		case kinds == cxOUT:
			return cxKeyCheck("f.mins_since_out", cxKeyAccount, keyOK)
		}
		if strings.Contains(s, "day") {
			return "", false // days ago: not a feature
		}
		return "", true
	}
	// latest value of an earlier event
	// "the customer's password was reset by a method …": an earlier reset
	if w < 0 && cxRxWasReset.MatchString(s) && cxRxMETH.MatchString(s) {
		return cxKeyCheck("f.last_reset_method", cxKeyCust, keyOK)
	}
	if recent && w < 0 && !cxRxCOUNT.MatchString(s) && !cxRxSUM.MatchString(s) && !cxRxMAX.MatchString(s) {
		switch {
		case cxRxMEMO.MatchString(s):
			k := kinds &^ cxLOGIN
			if k == cxTR|cxCO {
				return cxKeyCheck("f.last_out_memo", cxKeyAccount, keyOK)
			}
			if k == cxTR {
				return cxKeyCheck("f.last_memo", cxKeyAccount, keyOK)
			}
			if k != 0 {
				return "", true
			}
		case cxRxMETH.MatchString(s) && cxRxRESET.MatchString(s):
			return cxKeyCheck("f.last_reset_method", cxKeyCust, keyOK)
		case cxRxNEWD.MatchString(s) && (cxRxDEVCH.MatchString(s) || strings.Contains(s, "change")):
			return cxKeyCheck("f.new_device", cxKeyCust, keyOK)
		}
	}

	// aggregation
	agg := ""
	switch {
	case cxRxMAX.MatchString(s):
		agg = "max"
	case cxRxDIST.MatchString(s):
		agg = "distinct"
	case cxRxCOUNT.MatchString(s) && !cxRxAmtWord.MatchString(s):
		agg = "count"
	case cxRxSUM.MatchString(s):
		agg = "sum"
	case cxRxCOUNT.MatchString(s):
		agg = "count"
	case cxRxTAKA.MatchString(s) && kinds != 0 && w >= 0:
		agg = "sum"
	}
	// "how many accounts sent to this payee" is a distinct count
	if agg == "count" && cxRxPayee.MatchString(s) && cxRxDistAcct.MatchString(s) {
		agg = "distinct"
	}
	if agg == "count" && cxRxDistAgent.MatchString(s) && kinds&cxCO != 0 {
		agg = "distinct"
	}
	if agg == "" && w < 0 {
		return "", false
	}
	if agg == "" {
		agg = "count"
		if cxRxTAKA.MatchString(s) {
			agg = "sum"
		}
	}
	if agg == "sum" && cxRxTAKA.MatchString(s) == false && cxRxCOUNT.MatchString(s) && !cxRxSUM.MatchString(s) {
		agg = "count"
	}

	// filter
	filt := ""
	fail := cxRxFAIL.MatchString(s)
	if fail {
		filt = "fail"
	}
	if cxRxNEWP.MatchString(s) {
		filt = "new"
	}
	if filter != nil {
		switch {
		case filter.op == "gte" && filter.val == 10000:
			filt = "big"
		case filter.op == "lte" && filter.val == 100:
			filt = "small"
		default:
			return "", true
		}
	}

	// distinct target
	dist := ""
	if agg == "distinct" {
		switch {
		case cxRxDistAgent.MatchString(s):
			dist = "agent"
		case cxRxDistCust.MatchString(s):
			dist = "customer"
		case cxRxDistAcct.MatchString(s):
			dist = "account"
		case cxRxDistDev.MatchString(s):
			dist = "device"
		}
		// payee distinct senders: the kind may be implicit
		if dist == "account" && kinds == 0 {
			kinds = cxTR
		}
		if dist == "agent" && kinds == 0 {
			kinds = cxCO
		}
	}
	// key inference for implicit failed-login keys
	var cands []cxFeat
	for _, f := range cxFeats {
		if f.agg != agg || f.kinds != kinds || f.filter != filt || f.dist != dist {
			continue
		}
		if !keyOK(f.key) {
			continue
		}
		cands = append(cands, f)
	}
	// window
	var byW []cxFeat
	for _, f := range cands {
		if f.window == w {
			byW = append(byW, f)
		}
	}
	if len(byW) == 0 {
		return "", true
	}
	// key preference when no key was said: failed logins default to customer
	if len(byW) > 1 && len(keys) == 0 {
		var pref []cxFeat
		for _, f := range byW {
			if f.key == cxKeyCust || f.key == cxKeyAccount || f.key == cxKeyPayee || f.key == cxKeyCard {
				pref = append(pref, f)
			}
		}
		if len(pref) > 0 {
			byW = pref
		}
	}
	// inclusion
	if len(byW) > 1 {
		var pick []cxFeat
		for _, f := range byW {
			if (incl == 1) == f.incl {
				pick = append(pick, f)
			}
		}
		byW = pick
	} else if len(byW) == 1 && incl != 0 && (incl == 1) != byW[0].incl {
		return "", true
	}
	if len(byW) != 1 {
		return "", true
	}
	return byW[0].name, true
}

func cxKeyCheck(name, key string, keyOK func(string) bool) (string, bool) {
	if !keyOK(key) {
		return "", true
	}
	return name, true
}

// non-feature facts, first match wins
var cxPlainFacts = []struct {
	re   *regexp.Regexp
	fact string
}{
	{cxRe(`\bconfirmed\b|\bfraudster\b`), "counterparty.confirmed_fraud"},
	{cxRe(`\bfirst\b.*\bdays?\b|\bdays?\b.*\bfirst\b`), "counterparty.first_seen_days"},
	{cxRe(`\bfirst[\s_-]seen\b|\bdate\b.*\bfirst\b|\bfirst\s+(?:paid|sent|payment)\b`), "event.counterparty.first_seen"},
	{cxRe(`\bnever\s+paid\b|\bnew\s+payee\b|\bpayee\s+(?:is|was)\s+new\b|\bpayee\s+being\s+new\b|\bis\s+new\b`), "counterparty.is_new"},
	{cxRe(`\bpercent\b.*\bbalance\b|\bbalance\b.*\bpercent\b`), "UNDEF"},
	{cxRe(`\bbalance\b|\bstill\s+spend\b|\bavailable\s+to\s+spend\b|\bspendable\b|\bcould\s+spend\b`), "account.balance"},
	{cxRe(`\bhour\b|\bo'clock\b|\bclock\b`), "txn.hour"},
	{cxRe(`\bpercent\b|\bpercentage\b`), "txn.amount_pct_of_monthly_avg"},
	{cxRe(`\baverage\s+monthly\b|\bmonthly\s+average\b|\bmonthly\s+outgoing\b|\bavg\s+monthly\b|\baverage\b.*\b(?:per|a|each)\s+month\b|\btypical\s+monthly\b|\busual\s+monthly\b|\bmonthly\s+(?:spend|spending|outflow)\b`), "event.customer.avg_monthly_out"},
	{cxRe(`\baverage\b|\bmedian\b|\bmean\b|\btypical\b`), "UNDEF"},
	{cxRe(`\bamount\b`), "AMOUNT"},
	{cxRe(`\baccount\s+(?:was\s+|has\s+been\s+)?opened\b|\baccount\s+age\b|\bage\s+of\s+(?:the|their|this)\s+account\b|\bdays\s+old\b|\bopened\b|\baccount\s+is\s+VAL\s+days?\b|\bage\s+of\s+(?:the\s+)?(?:customer's\s+|their\s+|this\s+)?account\b|\baccount's\s+age\b`), "event.customer.account_age_days"},
	{cxRe(`\blast\s+active\b|\binactive\b|\bactive\b|\bactivity\b|\bdormant\b|\bidle\b|\bbefore\s+tonight\b|\blast\s+(?:used|seen|banked)\b`), "event.customer.last_active_days"},
	{cxRe(`\bage\s+band\b|\baged\b|\bage\s+group\b|\bage\s+bracket\b|\bage\b`), "event.customer.age_band"},
	{cxRe(`\bsegment\b`), "event.customer.segment"},
	{cxRe(`\bverdict\b.*\b(?:seq|sequence|ref|refers|about)\b|\bref_seq\b|\bseq\b|\bsequence\s+number\b`), "event.ref_seq"},
	{cxRe(`\bverdict\b`), "event.verdict"},
	{cxRe(`\bhome\b|\busual\s+(?:city|district|place|area|location)`), "HOME"},
	{cxRe(`\baccount\s+(?:that\s+)?(?:the\s+)?(?:money|payment|transfer|funds|it)\s+(?:is|was|are|were|gets?)\s+(?:being\s+)?(?:sent|going|paid|transferred|credited)\s+(?:in)?to\b|\breceiving\s+account\b|\bdestination\s+account\b|\bpayee\s+account\b|\baccount\s+(?:being\s+)?paid\b`), "event.counterparty.account_id"},
	{cxRe(`\baccount\s+(?:that\s+)?(?:the\s+)?(?:money|payment|transfer|funds|it)\s+(?:is|was|are|were)\s+(?:being\s+)?(?:made|sent|paid|taken|debited|leaving|coming)\s+from\b|\baccount\s+(?:that\s+)?(?:the\s+)?(?:money|payment|transfer|funds|it)\s+(?:leaves|left|comes|came)\s+(?:from)?|\bsending\s+account\b|\bsource\s+account\b|\bcustomer's\s+own\s+account\b|\bpaying\s+account\b`), "event.account_id"},
	{cxRe(`\bfree\s+text\b|\btext\s+(?:that\s+)?the\s+customer\s+(?:wrote|typed|entered)\b`), "event.memo"},
	{cxRe(`\bmemo\b|\bnote\b|\breference\s+text\b`), "event.memo"},
	{cxRe(`\brail\b`), "event.rail"},
	{cxRe(`\b(?:beneficiary|saved\s+payee|payee\s+(?:being\s+)?(?:saved|added)|new\s+payee\s+saved)\b.*\bbank\b|\bbank\b.*\b(?:beneficiary|saved\s+payee)\b`), "event.beneficiary.bank"},
	{cxRe(`\b(?:beneficiary|saved\s+payee|payee\s+(?:being\s+)?(?:saved|added))\b.*\bname\b|\bname\b.*\b(?:beneficiary|saved\s+payee)\b`), "event.beneficiary.name"},
	{cxRe(`\bbeneficiary\b|\bsaved\s+payee\b|\baccount\s+(?:being\s+)?saved\b|\bsaved\s+as\s+a\s+payee\b`), "event.beneficiary.account_id"},
	{cxRe(`\b(?:payee|recipient|counterparty)\b.*\bbank\b|\bbank\b.*\b(?:payee|recipient|counterparty)\b`), "event.counterparty.bank"},
	{cxRe(`\b(?:payee|recipient|counterparty)\b.*\b(?:name|named|called)\b|\b(?:name|named|called)\b.*\b(?:payee|recipient|counterparty)\b`), "event.counterparty.name"},
	{cxRe(`\b(?:payee|recipient|counterparty)\b`), "event.counterparty.account_id"},
	{cxRe(`\bagent\b`), "event.agent_id"},
	{cxRe(`\bmerchant\b.*\b(?:categor(?:y|ies)|sells|kind|type)\b|\b(?:categor(?:y|ies)|sells)\b.*\bmerchant\b`), "event.merchant.category"},
	{cxRe(`\bmerchant\b.*\bcountry\b|\bcountry\b.*\bmerchant\b`), "event.merchant.country"},
	{cxRe(`\bmerchant\b`), "event.merchant.id"},
	{cxRe(`\bentry\s+mode\b|\bhow\s+the\s+card\s+was\s+used\b|\bentry\b`), "event.entry_mode"},
	{cxRe(`\bbiller\b|\b(?:kind|type|category)\s+of\s+(?:the\s+)?bill\b|\bbill\s+(?:category|type|kind)\b|\bbill\b`), "event.biller_category"},
	{cxRe(`\bremittance\b|\bsource\s+country\b|\bcountry\b.*\b(?:came|sent)\s+from\b|\bcame\s+from\b|\bfrom\s+abroad\b`), "event.source_country"},
	{cxRe(`\bsalary\b|\bsource\b|\bemployer\b|\bwho\s+paid\b`), "event.source"},
	{cxRe(`\bold\s+device\b|\bprevious\s+device\b|\bdevice\s+before\b|\bformer\s+device\b`), "event.old_device_id"},
	{cxRe(`\bnew\s+device\b|\bdevice\s+after\b`), "event.new_device_id"},
	{cxRe(`\bcard\b`), "event.card_id"},
	{cxRe(`\bdevice\b`), "event.device_id"},
	{cxRe(`\bmethod\b|\bpassword\s+was\s+reset\b|\breset\b`), "event.method"},
	{cxRe(`\bsuccess\b|\bworked\b|\bsucceeded\b|\bsuccessful\b`), "event.success"},
	{cxRe(`\bevent\s+type\b|\btype\s+of\s+(?:the\s+)?event\b|\bkind\s+of\s+event\b|\btype\b`), "event.type"},
	{cxRe(`\bamount\b|\btaka\b|\bfor\s+VAL\b|\bsize\b|\bvalue\b`), "event.amount"},
	{cxRe(`\bwhere\b|\bplace\b|\blocation\b|\bgeo\b|\bcity\b|\bdistrict\b|\bmade\s+in\b|\bmade\s+from\b|\bhappened\s+in\b|\bfrom\b`), "event.geo"},
	{cxRe(`\baccount\b`), "event.account_id"},
	{cxRe(`\bcustomer\b`), "event.customer.id"},
}

// cxFact links a leaf description to its keyword; "" if undefined.
func cxFact(desc []string, w int, filter *cxFilter, val any, op string) string {
	s := " " + strings.Join(desc, " ") + " "
	if cxRxUndef.MatchString(s) {
		return ""
	}
	if w < 0 && filter == nil {
		for _, ex := range cxExactTable {
			if ex.re.MatchString(s) && !cxRxEarlierRef.MatchString(s) {
				return ex.fact
			}
		}
	}
	if op == "is_missing" && w < 0 && filter == nil {
		switch {
		case cxRxSIM.MatchString(s):
			return "f.mins_since_sim_swap"
		case cxRxDEVCH.MatchString(s) && !cxRxNEWD.MatchString(s):
			return "f.mins_since_device_change"
		}
	}
	if f, ok := cxFeature(s, w, filter); ok {
		return f
	}
	if cxRxRecentKind.MatchString(s) && !cxRxLastActive.MatchString(s) {
		return "" // a value of some earlier event the table does not define
	}
	if w >= 0 || filter != nil {
		return ""
	}
	for _, pf := range cxPlainFacts {
		if !pf.re.MatchString(s) {
			continue
		}
		switch pf.fact {
		case "event.customer.id", "event.account_id", "event.geo":
			if !cxStringish(val, op) {
				return ""
			}
		}
		if pf.fact == "UNDEF" {
			return ""
		}
		if pf.fact == "AMOUNT" {
			if cxRxRecentKind.MatchString(s) {
				return "" // "the amount of the last transfer": not a keyword
			}
			return "event.amount"
		}
		if pf.fact == "HOME" {
			if _, isB := val.(bool); isB {
				return "txn.geo_is_home"
			}
			return "event.customer.home_geo"
		}
		return pf.fact
	}
	return ""
}

var cxRxUndef = cxRe(`\b(?:risk|score|rating|velocity|probability|model|trust|credit|loyalty)\b`)

func cxStringish(v any, op string) bool {
	switch x := v.(type) {
	case string:
		return true
	case []any:
		return true
	case nil:
		return op == "is_missing" || true
	default:
		_ = x
	}
	return false
}

var (
	cxRxAmtWord    = cxRe(`\bamounts?\b|\btaka\b|\bmoney\b|\bvalue\b|\bsum\s+of\b`)
	cxRxRecentKind = cxRe(`\b(?:last|latest|previous|most\s+recent|prior|earlier|preceding)\s+(?:\w+\s+)?(?:transfers?|cashouts?|logins?|card\s+payments?|bill\s+payments?|outgoingpayments|payments?|events?|transactions?)\b`)
	cxRxLastActive = cxRe(`\blast\s+active\b|\bactivity\b|\bverdict\b`)
)

var cxRxWasReset = cxRe(`\bpassword\s+(?:was|has\s+been|had\s+been)\s+(?:last\s+)?reset\b`)

// cxExactTable: the keyword table's own definitions (Rule Language §2), and
// their closest paraphrases, checked before any heuristic so the table's
// exact wording always maps to its keyword.
var cxExactTable = []struct {
	re   *regexp.Regexp
	fact string
}{
	{cxRe(`\bwhere\s+(?:this|the)\s+(?:event|payment|transfer|transaction|cash-?out|login)\s+(?:was|is)\s+(?:made|done|carried\s+out)\b|^\s*(?:the\s+)?(?:place\s+|city\s+|district\s+|location\s+)?(?:where\s+)?this\s+(?:event|payment|transfer|transaction|cash-?out|login)\s+(?:was|is)\s+(?:made|done|carried\s+out)\b`), "event.geo"},
	{cxRe(`\bbank\s+(?:that\s+)?(?:the\s+)?(?:money|payment|transfer|funds)\s+(?:is|was|are|were)\s+(?:being\s+)?(?:sent|going|paid|transferred)\s+to\b|\b(?:receiving|destination)\s+bank\b`), "event.counterparty.bank"},
	{cxRe(`\bhow\s+(?:the|their|this)\s+(?:customer's\s+)?password\s+(?:was|is|is\s+being)\s+reset\b`), "event.method"},
}

// cxRxEarlierRef: wording about an earlier event ("the latest reset"), which
// belongs to the feature table, not to the current event's fields.
var cxRxEarlierRef = cxRe(`\b(?:last|latest|most\s+recent(?:ly)?|earlier|previous|prior|before\s+this)\b`)
