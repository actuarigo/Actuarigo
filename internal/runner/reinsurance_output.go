package runner

import (
	"encoding/csv"
	"path/filepath"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// writeReinsurance writes reinsurance_cashflows.csv: one block per treaty
// on the line (ts), with every ceded column by group and for ALL. A deal
// column follows treaty when one of the line's files is a deal, and a
// reinsurer column follows form when one of its treaties names one.
func writeReinsurance(dir string, res projection.RunResult, s projection.Settings, ts *reinsurance.Treaties) error {
	total := res.Groups[projection.TotalGroup]
	cols := cededColumnsOf([]*projection.Aggregate{total})
	deal, reinsurer := false, false
	for _, t := range ts.Treaties {
		deal, reinsurer = deal || t.Deal != "", reinsurer || t.Reinsurer != ""
	}
	head := []string{"treaty"}
	if deal {
		head = append(head, "deal")
	}
	head = append(head, "form")
	if reinsurer {
		head = append(head, "reinsurer")
	}
	head = append(append(head, "group", "month", "period_start"), cols.head()...)
	return writeCSV(filepath.Join(dir, reinsuranceCashFlowsFile), head, func(w *csv.Writer) error {
		for _, tr := range total.ByTreaty {
			var dealOf, reinsurerOf string
			if t := ts.Treaty(tr.Name); t != nil {
				dealOf, reinsurerOf = t.Deal, t.Reinsurer
			}
			for _, k := range res.GroupKeys() {
				ta := treatyIn(res.Groups[k], tr.Name)
				if ta == nil {
					continue
				}
				for m := range ta.Premiums {
					row := []string{ta.Name}
					if deal {
						row = append(row, dealOf)
					}
					row = append(row, string(ta.Form))
					if reinsurer {
						row = append(row, reinsurerOf)
					}
					row = append(row, projection.GroupLabel(k), strconv.Itoa(m+1), projection.AddMonths(s.ValuationDate.AddDate(0, 0, 1), m).Format(yamlx.DateLayout))
					w.Write(append(row, cols.values(ta, m)...))
				}
			}
		}
		return nil
	})
}

// treatyIn is a group's aggregate of a treaty, or nil.
func treatyIn(g *projection.Aggregate, name string) *projection.TreatyAggregate {
	var ta *projection.TreatyAggregate
	for _, x := range g.ByTreaty {
		if x.Name == name {
			ta = x
		}
	}
	return ta
}

// cededColumns are the optional ceded columns of reinsurance_cashflows.csv
// and reinsurance_deals.csv: with riders, the living rider claims ceded
// (after ceded_annuitizations); with treaty settlements, after net_effect
// (which holds them), the recapture payments, then the initial premiums and
// ceding commissions.
type cededColumns struct{ riders, recaptures, inception, legacyYRT bool }

// cededColumnsOf are the optional columns any of the totals needs.
func cededColumnsOf(totals []*projection.Aggregate) cededColumns {
	var c cededColumns
	for _, total := range totals {
		c.riders = c.riders || total.Riders != nil
		for _, tr := range total.ByTreaty {
			c.legacyYRT = c.legacyYRT || tr.LegacyYRTValued
			c.recaptures, c.inception = c.recaptures || tr.SettlesRecapture, c.inception || tr.Inception
		}
	}
	return c
}

// head is the ceded columns' names.
func (c cededColumns) head() []string {
	head := []string{"ceded_premiums", "allowances", "ceded_death_benefits",
		"ceded_surrenders", "ceded_partial_withdrawals", "ceded_maturities", "ceded_annuity_payments", "ceded_annuitizations"}
	if c.riders {
		head = append(head, "ceded_rider_claims")
	}
	head = append(head, "ceded_nar_bom", "yrt_premiums", "ceded_reserve_bom", "ceded_reserve_eom", "modco_adjustment", "net_effect")
	if c.legacyYRT {
		head = append(head, "legacy_yrt_reserve_credit_eom")
	}
	if c.recaptures {
		head = append(head, "recapture_payment")
	}
	if c.inception {
		head = append(head, "initial_premium", "ceding_commission")
	}
	return head
}

// values are a treaty's ceded columns in month t.
func (c cededColumns) values(ta *projection.TreatyAggregate, t int) []string {
	ff := ff6
	row := []string{ff(ta.Premiums[t]), ff(ta.Allowances[t]), ff(ta.DeathBenefits[t]), ff(ta.Surrenders[t]), ff(ta.PartialWithdrawals[t]),
		ff(ta.Maturities[t]), ff(ta.AnnuityPayments[t]), ff(ta.Annuitizations[t])}
	if c.riders {
		row = append(row, ff(ta.RiderClaims[t]))
	}
	row = append(row, ff(ta.NAR[t]), ff(ta.YRTPremiums[t]), ff(ta.ReserveBOM[t]), ff(ta.ReserveEOM[t]),
		ff(ta.ModcoAdjustment[t]), ff(ta.NetEffect(t)))
	if c.legacyYRT {
		row = append(row, ff(ta.YRTReserveCreditEOM[t]))
	}
	if c.recaptures {
		row = append(row, ff(ta.RecapturePayment[t]))
	}
	if c.inception {
		row = append(row, ff(ta.InitialPremium[t]), ff(ta.CedingCommission[t]))
	}
	return row
}
