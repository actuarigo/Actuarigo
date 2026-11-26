package runner

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// Intercompany deals (VB01_4c, decision D12). A deal file with
// intercompany: {assumed_by: [lines]} is ceded between two entities of the
// model: its ceding lines carry the ceded flows and the reserve credit, and
// the assumed lines, in another entity, model the assumed business as
// ordinary lines. Consolidation (ConsolidationStreams, levels.go) removes
// the assumed lines and keeps the ceding lines' gross business once; the
// two sides are compared month by month (intercompany_reconciliation.csv)
// and never adjusted. Nothing here projects: it reads the lines' results.
//
// The ceded premiums are the treaty's premiums plus its YRT premiums (a
// YRT deal pays only the latter). The reserve credit compared is
// coinsurance's only: under a modco deal the ceding side carries no
// reserve credit (the cedant keeps the assets and the gross reserve) and
// no modco adjustment is added, so reserves_difference is the full
// assumed reserve.

// IntercompanyDeal is a deal ceded between two entities of the model.
type IntercompanyDeal struct {
	// Name is the deal file's stem (deal7 for deal7.yaml), Deal its deal:
	// label and File its path.
	Name, Deal, File string
	// Treaties are the deal file's treaties' names, in the order the
	// ceding lines first name them.
	Treaties []string
	// Ceding are the lines ceding under the deal, in the run's line order;
	// Assumed the lines assuming it (assumed_by), as the file lists them.
	Ceding, Assumed []string
}

// intercompanyDeals lists the deal files with intercompany: that the lines
// name, in the order the lines first name them.
func intercompanyDeals(lines []projection.Line, treaties map[string]*reinsurance.Treaties) []*IntercompanyDeal {
	var out []*IntercompanyDeal
	for _, l := range lines {
		ts := treaties[l.Name]
		if ts == nil {
			continue
		}
		for _, t := range ts.Treaties {
			if t.Intercompany == nil {
				continue
			}
			i := slices.IndexFunc(out, func(d *IntercompanyDeal) bool { return d.File == t.File })
			if i < 0 {
				out = append(out, &IntercompanyDeal{Name: fileStem(t.File), Deal: t.Deal, File: t.File,
					Assumed: slices.Clone(t.Intercompany.AssumedBy)})
				i = len(out) - 1
			}
			d := out[i]
			if !slices.Contains(d.Treaties, t.Name) {
				d.Treaties = append(d.Treaties, t.Name)
			}
			if !slices.Contains(d.Ceding, l.Name) {
				d.Ceding = append(d.Ceding, l.Name)
			}
		}
	}
	return out
}

// checkIntercompany refuses an intercompany deal the structure cannot
// carry: a model with fewer than two entities, an assumed line that is not
// a line of the model, an assumed line in the entity of a line ceding
// under the deal, a line assumed under two deals (it would be removed
// twice), and a ceding or assumed line in no entity (ST1a: the unassigned
// block). A line in no block is the partition checks' to report.
func checkIntercompany(lines []projection.Line, st *projection.Structure, deals []*IntercompanyDeal) error {
	if len(deals) == 0 {
		return nil
	}
	var msgs []string
	entities := 0
	if st != nil {
		entities = len(st.Entities)
	}
	if entities < 2 {
		for _, d := range deals {
			msgs = append(msgs, fmt.Sprintf("deal %s has intercompany: but the model has one entity: an intercompany deal crosses entities, so it needs two or more", d.Name))
		}
		return fmt.Errorf("intercompany: %s", strings.Join(msgs, "; "))
	}
	entityOf := func(line string) string {
		if b := st.BlockOf(line); b != nil {
			return b.Entity
		}
		return ""
	}
	assumedIn := map[string]string{} // assumed line → deal
	for _, d := range deals {
		for _, l := range append(slices.Clone(d.Ceding), d.Assumed...) {
			if st.BlockOf(l).InNoEntity() {
				msgs = append(msgs, fmt.Sprintf("deal %s: line %s is in no entity, and an intercompany deal is between two entities of the model: put %s in an entity", d.Name, l, l))
			}
		}
		for _, a := range d.Assumed {
			if !slices.ContainsFunc(lines, func(l projection.Line) bool { return l.Name == a }) {
				msgs = append(msgs, fmt.Sprintf("deal %s: intercompany assumed_by names %s, which is not a line of this model", d.Name, a))
				continue
			}
			if other, ok := assumedIn[a]; ok {
				msgs = append(msgs, fmt.Sprintf("line %s is assumed under deals %s and %s: a line assumes one intercompany deal", a, other, d.Name))
				continue
			}
			assumedIn[a] = d.Name
			ea := entityOf(a)
			if ea == "" {
				continue
			}
			for _, c := range d.Ceding {
				if entityOf(c) == ea {
					msgs = append(msgs, fmt.Sprintf("%s is ceded and assumed inside entity %s: an intercompany deal crosses entities", d.Name, ea))
					break
				}
			}
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("intercompany: %s", strings.Join(slices.Compact(msgs), "; "))
}

// intercompanyColumns are intercompany_reconciliation.csv's money columns:
// the ceding side (the deal's treaties over its ceding lines), the assumed
// side (its assumed lines' gross results) and the differences, assumed
// less ceded.
var intercompanyColumns = []string{"ceded_premiums", "ceded_benefits", "allowances", "reserve_credit",
	"assumed_premiums", "assumed_benefits", "assumed_expenses", "assumed_reserves",
	"premiums_difference", "benefits_difference", "expenses_difference", "reserves_difference"}

// intercompanySides are a deal's two sides by month: the ceding side's
// premiums, benefits, allowances and reserve credit, and the assumed side's
// premiums, benefits, expenses and reserves; and at the valuation date the
// reserve credit and the assumed reserve.
type intercompanySides struct {
	ceded                         [4][]float64 // premiums, benefits, allowances, reserve credit
	assumed                       [4][]float64 // premiums, benefits, expenses, reserves
	openingCredit, openingAssumed float64
	// modco says the deal has a modco treaty on a ceding line; modcoAdj is
	// the modco adjustments of its modco treaties by month (VB01_12e, Q63),
	// modcoInterest the modco interest credit on the ceded reserve
	// (ReserveBOM × the modco rate, the part of the ceded reserve's change
	// the adjustment leaves out: ReserveEOM − ReserveBOM − ModcoAdjustment,
	// projection/reinsurance.go) by month (OT2d).
	modco         bool
	modcoAdj      []float64
	modcoInterest []float64
}

// modcoColumns are intercompany_reconciliation.csv's last columns when a
// deal has a modco treaty (VB01_12e, Q63; OT2d): the two sides, the
// assumer's reserve change and the ceding side's modco adjustment with
// its modco interest credit, and the difference, the reserve change less
// the adjustment and the interest credit, last.
var modcoColumns = []string{"assumed_reserve_change", "modco_adjustment", "modco_interest_credit", modcoColumn}

// modcoColumn is intercompany_reconciliation.csv's last column when a deal
// has a modco treaty.
const modcoColumn = "modco_adjustment_difference"

// reserveChange is month m's assumer's reserve change: its reserves at the
// month's end less at its start (the opening reserve for the first month).
func (s *intercompanySides) reserveChange(m int) float64 {
	start := s.openingAssumed
	if m > 0 {
		start = s.assumed[3][m-1]
	}
	return s.assumed[3][m] - start
}

// modcoDifference is month m's assumer's reserve change less the ceding
// side's modco adjustment and modco interest credit, which together are
// the ceded reserve's change: like with like, so agreeing sides show 0.
func (s *intercompanySides) modcoDifference(m int) float64 {
	return s.reserveChange(m) - s.modcoAdj[m] - s.modcoInterest[m]
}

// sidesOf is deal d's two sides from the company results' line totals
// (company.Groups[line]). The ceding side sums the deal's treaties on its
// ceding lines (premiums with the YRT premiums; ReserveEOM of a coinsurance treaty as the reserve credit:
// the part of the ceded reserve the balance sheet deducts); the assumed
// side sums the assumed lines: premiums, benefits (death benefits,
// surrenders, annuity payments, annuitization benefits and living rider
// claims, as the ceded benefits count them), expenses (expenses and
// commissions net of chargebacks, set against the allowances) and reserves.
func sidesOf(d *IntercompanyDeal, company projection.RunResult, order []string, months int) *intercompanySides {
	s := &intercompanySides{modcoAdj: make([]float64, months), modcoInterest: make([]float64, months)}
	for i := range s.ceded {
		s.ceded[i] = make([]float64, months)
		s.assumed[i] = make([]float64, months)
	}
	for _, l := range inOrder(order, d.Ceding) {
		g := company.Groups[l]
		if g == nil {
			continue
		}
		for _, name := range d.Treaties {
			ta := treatyIn(g, name)
			if ta == nil {
				continue
			}
			coins := ta.Form == reinsurance.Coinsurance
			for m := 0; m < months && m < len(ta.Premiums); m++ {
				s.ceded[0][m] += ta.Premiums[m]
				if m < len(ta.YRTPremiums) {
					s.ceded[0][m] += ta.YRTPremiums[m]
				}
				s.ceded[1][m] += ta.CededBenefits(m)
				s.ceded[2][m] += ta.Allowances[m]
				if coins {
					s.ceded[3][m] += ta.ReserveEOM[m]
				}
				if ta.Form == reinsurance.Modco && m < len(ta.ModcoAdjustment) {
					s.modcoAdj[m] += ta.ModcoAdjustment[m]
					s.modcoInterest[m] += ta.ReserveEOM[m] - ta.ReserveBOM[m] - ta.ModcoAdjustment[m]
				}
			}
			if ta.Form == reinsurance.Modco {
				s.modco = true
			}
			if coins {
				s.openingCredit += ta.OpeningCededReserve
			}
		}
	}
	if a, err := sumStreams(company.Groups, inOrder(order, d.Assumed)); err == nil {
		for m := 0; m < months && m < a.Len(); m++ {
			s.assumed[0][m] = a.Premiums[m]
			s.assumed[1][m] = a.DeathBenefits[m] + a.Surrenders[m] + a.AnnuityPayments[m] + a.AnnuitizationAV[m] + a.RiderClaims(m)
			s.assumed[2][m] = a.Expenses[m] + a.NetCommissions(m)
			s.assumed[3][m] = a.Reserves[m]
		}
		s.openingAssumed = a.OpeningReserve
	}
	return s
}

// writeIntercompanyReconciliation writes intercompany_reconciliation.csv in
// the company folder dir when the model has an intercompany deal: per deal
// and month, the ceding side, the assumed side and the differences
// (assumed less ceded; never a plug, neither side is adjusted). It prints
// one run log line per deal, largest valuation-date reserve difference
// first. When a deal has a modco treaty the file ends with modcoColumns
// (the two sides and modco_adjustment_difference, modcoDifference), blank
// on the rows of a deal without one; YRT premiums count as ceded premiums
// (sidesOf).
func writeIntercompanyReconciliation(dir string, company projection.RunResult, lines []projection.Line, deals []*IntercompanyDeal, months int,
	s projection.Settings, log io.Writer) error {
	if len(deals) == 0 {
		return nil
	}
	order := make([]string, len(lines))
	for i, l := range lines {
		order[i] = l.Name
	}
	sides := make([]*intercompanySides, len(deals))
	for i, d := range deals {
		sides[i] = sidesOf(d, company, order, months)
	}
	head := append([]string{"deal", "deal_name", "ceding_lines", "assumed_lines", "month", "period_start"}, intercompanyColumns...)
	modco := slices.ContainsFunc(sides, func(sd *intercompanySides) bool { return sd.modco })
	if modco {
		head = append(head, modcoColumns...)
	}
	err := writeCSV(filepath.Join(dir, "intercompany_reconciliation.csv"), head, func(w *csv.Writer) error {
		for i, d := range deals {
			sd := sides[i]
			ceding, assumed := strings.Join(inOrder(order, d.Ceding), ";"), strings.Join(d.Assumed, ";")
			for m := 0; m < months; m++ {
				row := []string{d.Name, d.Deal, ceding, assumed, strconv.Itoa(m + 1),
					projection.AddMonths(s.ValuationDate.AddDate(0, 0, 1), m).Format(yamlx.DateLayout)}
				for k := range sd.ceded {
					row = append(row, ff6(sd.ceded[k][m]))
				}
				for k := range sd.assumed {
					row = append(row, ff6(sd.assumed[k][m]))
				}
				for k := range sd.assumed {
					row = append(row, ff6(sd.assumed[k][m]-sd.ceded[k][m]))
				}
				if modco {
					v := make([]string, len(modcoColumns))
					if sd.modco {
						v = []string{ff6(sd.reserveChange(m)), ff6(sd.modcoAdj[m]), ff6(sd.modcoInterest[m]), ff6(sd.modcoDifference(m))}
					}
					row = append(row, v...)
				}
				w.Write(row)
			}
		}
		return nil
	})
	if err != nil || log == nil {
		return err
	}
	idx := make([]int, len(deals))
	for i := range idx {
		idx[i] = i
	}
	diff := func(i int) float64 { return sides[i].openingAssumed - sides[i].openingCredit }
	sort.SliceStable(idx, func(a, b int) bool { return math.Abs(diff(idx[a])) > math.Abs(diff(idx[b])) })
	for _, i := range idx {
		fmt.Fprintf(log, "intercompany deal %s: reserve at the valuation date assumed %.2f, reserve credit ceded %.2f, difference %.2f (intercompany_reconciliation.csv; never adjusted)\n",
			deals[i].Name, sides[i].openingAssumed, sides[i].openingCredit, diff(i))
	}
	return nil
}
