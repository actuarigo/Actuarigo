package gui

// IFRS 17's Methodology, Liabilities, Risk adjustment and Scenarios and
// rates (IP2d): what the basis's rows add to the kinds any basis uses
// (valuation_members.go, the frame's choice, rate, curve and scenario file
// rows). The program's choice for a product type (the basis's products
// table), the finance income choice read only for a product with an
// account value, the quiet line on products that share a cohort and chose
// differently (P4), a row for each treaty of the valuation's products, the
// two sections' quiet lines and the correlations file's check. Every word
// is our own; no text of the Standard.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// The basis's lines and quiet lines on these pages.
const (
	textIFRS17AccountValue = "A product with an account value takes Profit or loss: the other comprehensive income option is not available for it in this version."
	textIFRS17Commissions  = "Heaped commissions count as acquisition cash flows and renewal commissions as expenses, as each commission's Heaped or renewal says (Default: heaped in policy year 1, renewal after); a chargeback reduces the acquisition cash flows in policy year 1 and the expenses after. Commissions and premium tax count in full: no share touches them. " +
		"Onerous test load: the risk adjustment as a share of outflows when a contract is first tested. Blank: the product's ratio at the prior close."
	textIFRS17SharedCohort = "%s and %s share a cohort, which keeps %s's choice: %s."
	textIFRS17NoShock      = "%s risk adjustment is 0 until a shock is given."
	textIFRS17NoCurve      = "Nothing is measured until a current discount curve is given."
	textIFRS17Calibrate    = "The program does not find the confidence level the shocks correspond to: calibrate them to the level you disclose."
	textIFRS17Treaty       = "%s · reinsurer's non-performance"
	textIFRS17RAMethod     = "Stressed present value: the present value of the stressed less the base net cash flows (outflows less premiums) at the current curve. The supplied columns are read only under Supplied; give one of them."
)

// The IFRS 17 choices in words.
var (
	ifrs17CoverageUnitOptions = []choiceItem{{Value: "death_benefit", Label: "Death benefit"}, {Value: "annuity_payment", Label: "Annuity payment"},
		{Value: "account_value", Label: "Account value"}, {Value: "policies", Label: "Policies"}, {Value: "premium", Label: "Premium"}}
	ifrs17InvestmentOptions = []choiceItem{{Value: "cash_value", Label: "Cash value"}, {Value: "account_value", Label: "Account value"}, {Value: "none", Label: "None"}}
	ifrs17FinanceOptions    = []choiceItem{{Value: reporting.IFRS17FinanceIncomeBlank, Label: "Profit or loss"}, {Value: "oci", Label: "Split with OCI"}}
	ifrs17RAMethodOptions   = []choiceItem{{Value: "stressed_pv", Label: "Stressed present value"}, {Value: "cost_of_capital", Label: "Cost of capital"}, {Value: "supplied", Label: "Supplied"}}
	// ifrs17Shocks are the stresses' shock settings, in the plan's order.
	ifrs17Shocks = []string{"ra_mortality_shock", "ra_longevity_shock", "ra_lapse_up_shock", "ra_lapse_down_shock", "ra_expense_shock"}
)

// lineProduct is a product's product type ("" for no such product).
func lineProduct(vc *valuationCtx, line string) string {
	for _, l := range vc.set.Lines {
		if l.Name == line {
			return string(l.Product)
		}
	}
	return ""
}

// ifrs17ProductChoice is a column whose blank is the program's choice for
// the product type (the basis's products table, column coverage_units or
// investment_component): each member's blank runs as its product type's
// choice, shown by its label.
func ifrs17ProductChoice(column string) func(p *plainReader, h valuationHome, r *valuationRow) {
	return func(p *plainReader, h valuationHome, r *valuationRow) {
		if p.vc.plan == nil {
			return
		}
		table, err := compile.LoadIFRS17Products(filepath.Join(p.vc.plan.Dir, compile.IFRS17ProductsFile))
		if err != nil {
			return
		}
		for i, m := range r.Members {
			row, ok := table[lineProduct(p.vc, m.Name)]
			if !ok {
				continue
			}
			v := row.CoverageUnits
			if column == "investment_component" {
				v = row.InvestmentComponent
			}
			r.Members[i].Default = v
			r.Members[i].Blank = valuationValueWords(cellHome(h), v)
		}
	}
}

// ifrs17FinanceIncome is the finance income column's: a product with an
// account value Profit or loss, read only, with the basis's line beneath
// the table; and, beneath it, the quiet line on products that share a
// cohort and chose differently (P4: the first in the model's order keeps
// its choice).
func ifrs17FinanceIncome(p *plainReader, h valuationHome, r *valuationRow) {
	av := false
	for i, m := range r.Members {
		if projection.ProductTakesAccountValue(lineProduct(p.vc, m.Name)) {
			r.Members[i].Fixed = valuationValueWords(cellHome(h), reporting.IFRS17FinanceIncomeBlank)
			av = true
		}
	}
	if av {
		r.Note = textIFRS17AccountValue
	}
	r.Foot = ifrs17SharedCohorts(p.vc, r.Members, h)
}

// ifrs17SharedCohorts is the quiet line on the in-scope products that
// share a cohort (one block, or their entity for products in none; one
// product type, or the whole block where its cohorts are by whole block)
// and chose differently for finance income, as the valuation's file gives
// them: the first in the model's order keeps its choice ("" for none).
func ifrs17SharedCohorts(vc *valuationCtx, members []valuationMember, h valuationHome) string {
	type key struct{ entity, block, product string }
	first := map[key]string{}
	choice := func(line string) string {
		if c := vc.setup.IFRS17.Line(line).FinanceIncome; c != "" {
			return c
		}
		return reporting.IFRS17FinanceIncomeBlank
	}
	var lines []string
	for _, l := range vc.set.Lines {
		if slices.ContainsFunc(members, func(m valuationMember) bool { return m.Name == l.Name }) && !vc.setup.IFRS17.Line(l.Name).OutOfScope {
			lines = append(lines, l.Name)
		}
	}
	var said []string
	for _, l := range lines {
		entity := lineEntity(vc, l)
		block, product := compile.IFRS17NoBlock, lineProduct(vc, l)
		if st := vc.set.Structure; st != nil {
			if b := st.BlockOf(l); b != nil && !builtBlock(*b) {
				block = b.Name
				if vc.setup.IFRS17.CohortsBy(b.Name) == reporting.IFRS17WholeBlock {
					product = reporting.IFRS17WholeBlock
				}
			}
		}
		k := key{entity, block, product}
		lead, ok := first[k]
		if !ok {
			first[k] = l
			continue
		}
		if choice(lead) != choice(l) {
			said = append(said, fmt.Sprintf(textIFRS17SharedCohort, lead, l, lead, valuationValueWords(cellHome(h), choice(lead))))
		}
	}
	return strings.Join(said, " ")
}

// ifrs17TreatyRows are Reinsurance held's rows: one for each treaty of the
// valuation's products, in the model's order (none when no product
// cedes).
func ifrs17TreatyRows(s *Server, vc *valuationCtx, h valuationHome) []valuationHome {
	var out []valuationHome
	seen := map[string]bool{}
	for _, m := range s.valuationMemberList(vc, "line") {
		for _, l := range vc.set.Lines {
			if l.Name != m.Name {
				continue
			}
			for _, f := range l.Reinsurance {
				ts, err := reinsurance.Load(f.Path)
				if err != nil || ts == nil {
					continue
				}
				for _, t := range ts.Treaties {
					if t == nil || seen[t.Name] {
						continue
					}
					seen[t.Name] = true
					row := h
					row.Key, row.Label, row.Expand = memberKey(h, t.Name), fmt.Sprintf(textIFRS17Treaty, t.Name), nil
					out = append(out, row)
				}
			}
		}
	}
	return out
}

// ifrs17RiskNote is Risk adjustment's quiet line: each legal entity with
// every shock blank and a product on a method that reads them has a risk
// adjustment of 0 until a shock is given.
func ifrs17RiskNote(s *Server, vc *valuationCtx) string {
	var names []string
	method := valuationHome{In: vinSetting, Key: "ra_method", Per: "line"}
	raw := vc.setup.Settings[vc.regime]["ra_method"]
	for _, e := range s.valuationMemberList(vc, "entity") {
		given := false
		for _, k := range ifrs17Shocks {
			v := vc.setup.Settings[vc.regime][k]
			def, own := memberValues(v, "entity")
			if x, ok := own[e.Name]; ok && x != nil || def != nil {
				given = true
			}
		}
		if given {
			continue
		}
		reads := false
		for _, m := range s.valuationMemberList(vc, "line") {
			if lineEntity(vc, m.Name) != e.Name || vc.setup.IFRS17.Line(m.Name).OutOfScope {
				continue
			}
			_, own := memberValues(raw, "line")
			v := own[m.Name]
			if v == nil {
				v = memberRunsAs(vc, method, raw, m.Name)
			}
			if x := fmt.Sprint(v); x == "stressed_pv" || x == "cost_of_capital" {
				reads = true
			}
		}
		if reads {
			names = append(names, e.Label+"'s")
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf(textIFRS17NoShock, joinWords(names))
}

// ifrs17ScenariosNote is Scenarios and rates' quiet line while no current
// discount curve is given.
func ifrs17ScenariosNote(_ *Server, vc *valuationCtx) string {
	if name, _ := vc.setup.Settings[vc.regime]["current_curve"].(string); strings.TrimSpace(name) == "" {
		return textIFRS17NoCurve
	}
	return ""
}

// ifrs17CorrelationCheck is the correlations file's check: the file read
// as the close reads it, "" when it takes it.
func ifrs17CorrelationCheck(_ *Server, _ *valuationCtx, path string) string {
	if _, _, err := compile.ReadRACorrelation(path); err != nil {
		return strings.TrimSpace(uiMessage(err).Text)
	}
	return ""
}
