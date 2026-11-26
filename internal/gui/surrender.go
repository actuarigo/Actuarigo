package gui

// What a surrender pays (SPEC_V7): an FDA's or FIA's surrender charge, free
// amount, MVA and minimum cash value, ending in one
// read-back for the block (describeSurrender). The block's values are read
// through the contract loader (assumptions.ReadContractTerms) and the words
// built from what it builds. The engine pays (projection.MarketValueAdjusted,
// MVAOnChargeable, under a GreatestOf with the GuaranteedMinimum):
//
//	surrender value = free amount + (account value − free amount) × (1 + MVA − surrender charge)
//
// with the free amount free × account value (0 on a full surrender with
// free_withdrawal_on_full_surrender: false), never less than the minimum
// cash value. The widgets and the formula block are web/surrender.js.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// contractOf is the contract block prefix ("account_value.contract.") and
// block key ("account_value") of a surrender block key, by its prefix.
func contractOf(key string) (prefix, block string) {
	if strings.HasPrefix(key, fdaContract) {
		return fdaContract, "account_value"
	}
	return fiaContract, "fixed_indexed_annuity"
}

// describeSurrender puts What a surrender pays in words: value is the
// block's values by key (the block's read-back), or one key's value (the
// minimum cash value's sentence).
func describeSurrender(_ assumptionField, _ string, value any, key string) described {
	out := described{Errors: []describeError{}}
	c, _ := contractOf(key)
	vals, ok := value.(map[string]any)
	if !ok {
		vals = map[string]any{key: value}
	}
	t, errs := surrenderTerms(c, vals)
	if t != nil {
		if _, whole := value.(map[string]any); whole {
			out.Text = surrenderWords(t)
		} else {
			out.Text = minimumWords(&t.MinimumCashValue, true)
		}
	}
	out.Errors = errs
	return out
}

// surrenderTerms reads the contract block c's surrender keys in vals
// through the contract loader: the terms, or nil and the loader's errors
// on the fields they name.
func surrenderTerms(c string, vals map[string]any) (*assumptions.ContractTerms, []describeError) {
	_, block := contractOf(c)
	var yml strings.Builder
	var msgs []string
	mcv := c + "minimum_cash_value."
	var mins []string
	for _, k := range surrenderBlockKeys(c) {
		v := vals[k]
		if v == nil {
			continue
		}
		f, _ := fieldByKey(k)
		ind := ""
		if strings.HasPrefix(k, mcv) { // written under minimum_cash_value:
			ind = "  "
		}
		text, err := emitField(f, v, "", ind)
		if errors.Is(err, errOmit) {
			continue
		}
		if err != nil {
			msgs = append(msgs, k+": "+uiErr(err))
			continue
		}
		if strings.HasPrefix(k, mcv) {
			mins = append(mins, "  "+strings.TrimPrefix(k, mcv)+":"+text)
			continue
		}
		fmt.Fprintf(&yml, "%s:%s\n", strings.TrimPrefix(k, c), text)
	}
	if vals[c+"surrender_charge_by_policy_year"] == nil {
		yml.WriteString("surrender_charge_by_policy_year: []\n")
	}
	if len(mins) > 0 {
		fmt.Fprintf(&yml, "minimum_cash_value:\n%s\n", strings.Join(mins, "\n"))
	}
	var terms *assumptions.ContractTerms
	if len(msgs) == 0 {
		t, err := assumptions.ReadContractTerms([]byte(yml.String()), block)
		if err != nil {
			msgs = splitErr(err)
		} else {
			terms = t
		}
	}
	return terms, surrenderErrors(c, msgs)
}

// surrenderErrors are the block's loader errors, each on the field it
// names (its full key: the page puts it under that field), the longest
// key matching; "" for the block as a whole.
func surrenderErrors(c string, msgs []string) []describeError {
	out := make([]describeError, len(msgs))
	for i, m := range msgs {
		out[i] = describeError{Message: m}
		for _, k := range surrenderBlockKeys(c) {
			if strings.Contains(m, k) && len(k) > len(out[i].Key) {
				out[i].Key = k
			}
		}
	}
	return out
}

// surrenderWords is a contract's surrender terms in words: "A surrender
// pays the account value less a charge of 7% in year 1 down to 1% in year
// 7, then none, with 10% of the account value free of the charge, adjusted
// by the MVA, and never less than 87.5% of premiums, less withdrawals,
// growing at 1% per year.", then the MVA's terms. With no charge the free
// amount is not mentioned: "A surrender pays the account value".
func surrenderWords(t *assumptions.ContractTerms) string {
	w := "A surrender pays the account value"
	charged := true
	switch scs := t.SurrenderCharge.Values(); {
	case !t.SurrenderCharge.IsFlat():
		w += " less a surrender charge that varies by policy"
	case len(scs) == 0 || allZero(scs[0]):
		w += " with no surrender charge"
		charged = false
	default:
		w += " less a charge of " + chargeWords(scs[0])
	}
	// The free amount matters only where a charge applies to it.
	if charged {
		frees := t.FreeWithdrawal.Values()
		switch {
		case !t.FreeWithdrawal.IsFlat():
			w += ", with a free amount that varies by policy"
		case len(frees) == 0 || frees[0] == 0:
		case t.FreeWithdrawalPartialOnly:
			w += ", charged on the whole account value (" + shareWord(frees[0]) + " of it is free of the charge as a withdrawal only)"
		default:
			w += ", with " + shareWord(frees[0]) + " of the account value free of the charge"
		}
	}
	mvas := t.MVA.Values()
	on := len(mvas) > 0 && mvas[0] != nil
	if on {
		w += ", adjusted by the MVA"
	}
	if m := minimumWords(&t.MinimumCashValue, false); m != "" {
		w += ", and " + m
	}
	w += "."
	if on {
		if !t.MVA.IsFlat() {
			return w + " The MVA varies by policy."
		}
		w += " " + mvaWords(mvas[0])
	}
	return w
}

// chargeWords is a surrender charge by policy year (0 after the last) in
// words: "0.07 in year 1 down to 0.01 in year 7, then none" for a charge
// grading down every year, else the years as yearsWords gives them.
func chargeWords(sc []float64) string {
	down := len(sc) >= 3
	for i := 1; i < len(sc) && down; i++ {
		down = sc[i] < sc[i-1]
	}
	if down && sc[len(sc)-1] > 0 {
		return fmt.Sprintf("%s in year 1 down to %s in year %d, then none", shareWord(sc[0]), shareWord(sc[len(sc)-1]), len(sc))
	}
	words := yearsWords(append(append([]float64{}, sc...), 0), shareWord, false)
	return strings.TrimSuffix(words, ", then "+shareWord(0)) + ", then none"
}

// minimumWords is the minimum cash value in words, "never less than 0.875
// of premiums, less withdrawals, growing at 0.01 per year, less $30 per
// year"; "" for none (premium_pct 0). A number that varies by policy reads
// "a share that varies by policy", "a rate that varies by policy", "a fee
// that varies by policy". lead: as a sentence of its own.
func minimumWords(m *assumptions.MinimumCashValueTerms, lead bool) string {
	pct, pctOne := oneNumber(m.PremiumPct)
	if pctOne && pct == 0 {
		if lead {
			return "No minimum cash value."
		}
		return ""
	}
	share := "a share that varies by policy"
	if pctOne {
		share = shareWord(pct)
	}
	rate := "a rate that varies by policy"
	if r, ok := oneNumber(m.Rate); ok {
		rate = shareWord(r)
	}
	w := "never less than " + share + " of premiums, less withdrawals, growing at " + rate + " per year"
	switch fee, ok := oneNumber(m.AnnualFee); {
	case !ok:
		w += ", less a fee that varies by policy"
	case fee > 0:
		w += ", less $" + strconv.FormatFloat(fee, 'f', -1, 64) + " per year"
	}
	if lead {
		return "A surrender pays " + w + "."
	}
	return w
}

// oneNumber is a number assumption's one value and true when it is the
// same for every policy (the zero Varying: 0); false when it varies by
// policy or reads the in-force file.
func oneNumber(v assumptions.Varying[float64]) (float64, bool) {
	if !v.IsSet() {
		return 0, true
	}
	if !v.IsFlat() {
		return 0, false
	}
	return v.Values()[0], true
}

// mvaWords is an MVA's terms in words: "The MVA is standard, over the
// guarantee period of 5 years, against the 5y scenario rate plus 0.005,
// between −0.1 and 0.1, never more than the year's surrender charge; a new
// period starts after each."
func mvaWords(m *assumptions.AVMarketValueAdjustment) string {
	w := "The MVA is " + string(m.Formula) + ", over the guarantee period of " + monthsWords(m.PeriodMonths) + ", against " + marketWords(m.Market)
	switch {
	case m.Floor != nil && m.Cap != nil:
		w += ", between " + shareWord(*m.Floor) + " and " + shareWord(*m.Cap)
	case m.Floor != nil:
		w += ", at least " + shareWord(*m.Floor)
	case m.Cap != nil:
		w += ", at most " + shareWord(*m.Cap)
	}
	if m.LimitToSurrenderCharge {
		w += ", never more than the year's surrender charge"
	}
	if m.Renews {
		return w + "; a new period starts after each."
	}
	return w + "; none after the period."
}

// monthsWords is a period in years when whole ("5 years"), else months.
func monthsWords(n int) string {
	switch {
	case n == 12:
		return "1 year"
	case n > 0 && n%12 == 0:
		return strconv.Itoa(n/12) + " years"
	case n == 1:
		return "1 month"
	}
	return strconv.Itoa(n) + " months"
}

// marketWords is the MVA's market rate: "the 5y scenario rate plus 0.005",
// "a fixed 0.04".
func marketWords(s scenarios.RateSource) string {
	if s.Tenor == "" && !s.Portfolio {
		return "a fixed " + shareWord(s.Rate)
	}
	w := "the " + s.Tenor + " scenario rate"
	if s.Portfolio {
		w = "the portfolio's earned rate"
	}
	if s.Scalar != 0 && s.Scalar != 1 {
		w = timesWord(s.Scalar) + " × " + w
	}
	switch {
	case s.Spread > 0:
		w += " plus " + shareWord(s.Spread)
	case s.Spread < 0:
		w += " less " + shareWord(-s.Spread)
	}
	return w
}
