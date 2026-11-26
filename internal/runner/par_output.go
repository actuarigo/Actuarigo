package runner

// Participating whole life output columns (projection/dividends.go). Every
// line's aggregate and policy summary files carry them, 0 (or blank) for a
// line without a dividends block; the monthly detail file carries them only
// for a participating policy.
//
// On reversionary bonuses (dividends.method reversionary_bonus) the columns
// hold the bonuses and are named for them (bonusNames): in a line's files,
// and in the company files when every participating line is on bonuses.

import (
	"github.com/actuarigo/actuarigo/projection"
)

// bonusNames are the participating columns' names on reversionary bonuses;
// the scale's other columns (accumulations, premium reductions) keep their
// names, and are 0.
var bonusNames = map[string]string{
	"dividends":                     "bonus_declared",
	"dividends_cash":                "bonus_paid_in_cash",
	"dividends_to_pua":              "bonus_attached",
	"pua_purchased":                 "attached_bonus_added",
	"pua_face_bom":                  "attached_bonus_bom",
	"pua_death_benefits":            "attached_bonus_death_benefits",
	"pua_cash_value_per_policy_eom": "attached_bonus_cash_value_per_policy_eom",
	"pua_surrenders":                "attached_bonus_surrenders",
	"terminal_dividends":            "terminal_bonuses",
	"post_mortem_dividends":         "interim_bonuses",
	"dividend_option":               "bonus_option",
	"opening_pua_face":              "opening_attached_bonus",
}

// bonusHeader renames a header for reversionary bonuses when bonus is set.
func bonusHeader(h []string, bonus bool) []string {
	if !bonus {
		return h
	}
	out := make([]string, len(h))
	for i, x := range h {
		out[i] = x
		if b, ok := bonusNames[x]; ok {
			out[i] = b
		}
	}
	return out
}

// bonusOnly reports whether an aggregate's participating policies are all on
// reversionary bonuses (and there are some).
func bonusOnly(g *projection.Aggregate) bool {
	return g != nil && g.Par != nil && g.Par.Bonus && !g.Par.Scale
}

// interestAdjusted reports whether an aggregate holds policies with an
// interest-adjusted scale (dividends.interest_adjustment), whose files
// carry dividend_interest_adjustment.
func interestAdjusted(g *projection.Aggregate) bool {
	return g != nil && g.Par != nil && g.Par.InterestAdjusted
}

// parCashFlowCols are the columns aggregate_cashflows.csv has for every
// group and month: named for bonuses when the total group's participating
// policies are all on them, with dividend_interest_adjustment when the
// total group has an interest-adjusted scale.
func parCashFlowCols(res projection.RunResult, months int) func(int) []string {
	total := res.Groups[projection.TotalGroup]
	withIA := interestAdjusted(total)
	names := bonusHeader([]string{"dividends", "dividends_cash", "dividends_to_pua", "dividends_to_accumulation", "premium_reductions",
		"pua_face_bom", "pua_purchased", "pua_death_benefits", "pua_surrenders", "accumulations_eom", "accumulation_payouts", "terminal_dividends",
		"post_mortem_dividends"}, bonusOnly(total))
	if withIA {
		names = append(names, "dividend_interest_adjustment")
	}
	return perMonth(res, months, names, func(g *projection.Aggregate, t int) []string {
		p := g.Par
		if p == nil {
			return zeros(len(names), ff6(0))
		}
		row := []string{ff6(p.Dividends[t]), ff6(p.DividendsCash[t]), ff6(p.DividendsToPUA[t]), ff6(p.DividendsToAccumulation[t]), ff6(p.PremiumReductions[t]),
			ff6(p.PUAFace[t]), ff6(p.PUAPurchased[t]), ff6(p.PUADeathBenefits[t]), ff6(p.PUASurrenders[t]),
			ff6(p.Accumulations[t]), ff6(p.AccumulationPayouts[t]), ff6(p.TerminalDividends[t]), ff6(p.PostMortemDividends[t])}
		if withIA {
			row = append(row, ff6(p.InterestAdjustment[t]))
		}
		return row
	})
}

// pvDividendsPaid is aggregate_summary.csv's pv_dividends_paid for a
// group: the PV of dividends paid (cash, premium reductions, accumulation
// payouts and post-mortem dividends; on bonuses, the bonuses paid in cash).
func pvDividendsPaid(g *projection.Aggregate) string {
	pv := 0.0
	if g.Par != nil {
		pv = g.Par.PVDividendsPaid
	}
	return ff6(pv)
}

// bonusSummaryCols are the columns aggregate_summary.csv appends after
// pv_dividends_paid in a run with a reversionary bonus line (nil
// otherwise): the PVs of the bonuses declared (a memo) and of the terminal
// bonuses.
func bonusSummaryCols(res projection.RunResult) func(int) []string {
	total := res.Groups[projection.TotalGroup]
	if total == nil || total.Par == nil || !total.Par.Bonus {
		return nil
	}
	return perGroup(res, []string{"pv_bonuses_declared", "pv_terminal_bonuses"}, func(_ string, g *projection.Aggregate) []string {
		if g == nil || g.Par == nil {
			return []string{ff6(0), ff6(0)}
		}
		return []string{ff6(g.Par.PVBonusesDeclared), ff6(g.Par.PVTerminalBonuses)}
	})
}

// parPolicyCols are the columns policy_summary.csv has for every policy:
// dividend_option is the option the projection used (pua for a blank one),
// blank on a line without dividends. On a reversionary bonus line (bonus)
// the columns are named for bonuses, and bonus_option is attach or cash.
func parPolicyCols(bonus bool, cur **projection.Summary) func(int) []string {
	return policyCols(true, cur, bonusHeader([]string{"dividend_option", "opening_pua_face", "opening_accumulations", "pv_dividends_paid"}, bonus),
		func(s *projection.Summary) []string {
			p := s.ModelPoint.Participating
			option := string(p.DividendOption)
			if bonus && p.DividendOption == projection.DividendPUA {
				option = "attach"
			}
			return []string{option, ff6(p.PUAFace), ff6(p.DividendAccumulations), ff6(s.PVDividendsPaid)}
		})
}

// parDetailCols are the columns a participating policy's monthly detail
// file has: every dividend column, and dividend_interest_adjustment for an
// interest-adjusted scale. nil for any other policy.
func parDetailCols(c *projection.CashFlows) func(int) []string {
	p := c.Par
	if p == nil {
		return nil
	}
	names := bonusHeader([]string{"dividends", "dividends_cash", "dividends_to_pua", "dividends_to_accumulation", "premium_reductions",
		"pua_purchased", "pua_face_bom", "pua_death_benefits", "pua_cash_value_per_policy_eom", "pua_surrenders",
		"accumulations_eom", "accumulation_interest", "accumulation_payouts", "terminal_dividends", "post_mortem_dividends"}, p.Bonus)
	if p.InterestAdjusted {
		names = append(names, "dividend_interest_adjustment")
	}
	return detail(p, names, func(p *projection.ParFlows, t int) []string {
		row := []string{ff10(p.Dividends[t]), ff10(p.DividendsCash[t]), ff10(p.DividendsToPUA[t]), ff10(p.DividendsToAccumulation[t]), ff10(p.PremiumReductions[t]),
			ff10(p.PUAPurchased[t]), ff10(p.PUAFace[t]), ff10(p.PUADeathBenefits[t]), ff10(p.PUACashValue[t]), ff10(p.PUASurrenders[t]),
			ff10(p.Accumulations[t]), ff10(p.AccumulationInterest[t]), ff10(p.AccumulationPayouts[t]), ff10(p.TerminalDividends[t]),
			ff10(p.PostMortemDividends[t])}
		if p.InterestAdjusted {
			row = append(row, ff10(p.InterestAdjustment[t]))
		}
		return row
	})
}
