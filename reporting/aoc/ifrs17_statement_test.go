package aoc

import (
	"context"
	"github.com/actuarigo/actuarigo/projection"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The IF4 tests: the statements, finance income and the disclosures of
// contracts issued, on the payout case first, then on the mixed fixture's
// four closes (the third close's curve move, a fourth after it; the line
// spia under the OCI option). Every expected value is worked by hand in
// the test from what a close writes (movements.csv, ifrs17_groups.csv,
// the results' scalars and monthly paths) and the actuals files; no test
// calls the statement code.

const csmD4 = "2026-10-31"

// sharedChains are the chains several tests read, built once in folders
// TestMain removes.
var sharedChains struct {
	sync.Mutex
	dirs   []string
	chains map[string]*csmChain
}

// TestMain removes the shared chains' folders after the tests.
func TestMain(m *testing.M) {
	code := m.Run()
	for _, d := range sharedChains.dirs {
		os.RemoveAll(d)
	}
	os.Exit(code)
}

// sharedChain is the named chain, built by build the first time.
func sharedChain(t *testing.T, name string, build func(t *testing.T, root string) *csmChain) *csmChain {
	t.Helper()
	sharedChains.Lock()
	defer sharedChains.Unlock()
	if c, ok := sharedChains.chains[name]; ok {
		if c == nil {
			t.Fatalf("the shared chain %s failed in an earlier test", name)
		}
		return c
	}
	if sharedChains.chains == nil {
		sharedChains.chains = map[string]*csmChain{}
	}
	sharedChains.chains[name] = nil
	root, err := os.MkdirTemp("", "if4-"+name+"-")
	if err != nil {
		t.Fatal(err)
	}
	sharedChains.dirs = append(sharedChains.dirs, root)
	c := build(t, root)
	sharedChains.chains[name] = c
	return c
}

// raShocks are made-up shocks for the mortality and longevity stresses,
// so the risk adjustment is not 0 (the others blank: not run).
const raShocks = "  ra_mortality_shock: 0.15\n  ra_longevity_shock: 0.2\n"

// withShocks gives the valuation the made-up shocks.
func withShocks(t *testing.T, dir string) {
	replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "settings:\n", "settings:\n"+raShocks)
}

// payoutStatements is the payout case's three closes with the shocks (one
// worker, so a strict Verify holds): both groups onerous at recognition.
func payoutStatements(t *testing.T) *csmChain {
	return sharedChain(t, "payout", func(t *testing.T, root string) *csmChain {
		c := newCSMChainAt(t, root, true, 4, withShocks)
		c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2}, csmClose{date: csmD3})
		return c
	})
}

// payoutCSMStatements is the payout case's three closes with the shocks
// and every annuity payment 20% lower for the same single premium (made
// up), so its groups are recognized with a CSM.
func payoutCSMStatements(t *testing.T) *csmChain {
	return sharedChain(t, "payout_csm", func(t *testing.T, root string) *csmChain {
		c := newCSMChainAt(t, root, true, 1, func(t *testing.T, dir string) {
			withShocks(t, dir)
			path := filepath.Join(dir, "inforce", "spia.csv")
			rows := csvRows(t, path)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			header := strings.SplitN(string(raw), "\n", 2)[0]
			cols := strings.Split(header, ",")
			out := header + "\n"
			for _, r := range rows {
				var cells []string
				for _, col := range cols {
					v := r[col]
					if col == "annuity_payment" {
						v = strconv.FormatFloat(num(t, v)*0.8, 'f', 2, 64)
					}
					cells = append(cells, v)
				}
				out += strings.Join(cells, ",") + "\n"
			}
			write(t, path, out)
		})
		c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2}, csmClose{date: csmD3})
		return c
	})
}

// ociSPIA puts the line spia under the OCI option.
func ociSPIA(t *testing.T, dir string) {
	path := filepath.Join(dir, "valuations", "ifrs17.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(raw)+"    spia: {finance_income: oci}\n")
}

// mixedStatements is the mixed fixture's four closes (spia under OCI): the second with
// contracts initially recognized, an actuals file (outstanding claims on
// term among them) and no assumption change, the third and fourth on the
// rolled in-force with a curve move only.
func mixedStatements(t *testing.T) *csmChain {
	return sharedChain(t, "mixed", func(t *testing.T, root string) *csmChain {
		c := newCSMChainAt(t, root, false, 1, func(t *testing.T, dir string) { ociSPIA(t, dir); withShocks(t, dir) })
		c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: func(t *testing.T, dir string) {
			mixedClose2("")(t, dir)
			path := filepath.Join(dir, "actuals", "2026-04-30.csv")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			write(t, path, string(raw)+"term,,outstanding_claims,800.00\n")
		}}, csmClose{date: csmD3, edit: rolledInforce(3)}, csmClose{date: csmD4, edit: rolledInforce(3)})
		return c
	})
}

// ifrsGroupRows are a close's ifrs17_cohorts.csv rows of contracts issued
// by cohort label.
func ifrsGroupRows(t *testing.T, p *period.Period) map[string]map[string]float64 {
	t.Helper()
	out := map[string]map[string]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
		if r["held"] == "yes" {
			continue // a group of reinsurance contracts held (ifrs17_held_test.go)
		}
		label := groupsRowUnit(r)
		if why := cohortColumnWrong(r); why != "" {
			t.Errorf("%s: %s", compile.IFRS17GroupsFile, why)
		}
		m := map[string]float64{}
		for k, v := range r {
			switch k {
			case "cohort", "entity", "block", "product", "issue_year", "profitability", "locked_in_curve", "held":
				continue
			}
			m[k] = num(t, v)
		}
		out[label] = m
	}
	return out
}

// handSt is a group's statement items by hand.
type handSt struct {
	kind                           string
	rev, exp, fin, pl, oci         float64
	rec, acqUnrec, lcRA, ociAccum  float64
	expectedClaims, actualClaims   float64
	premiumExp, invCompExp, unwind float64
	// r100 and r101 are the group's rows of the reconciliations by hand
	// (the liability for incurred claims' balances apart: the
	// portfolio's).
	r100, r101 map[string][3]float64
}

// ociPortfolio reports whether a group's portfolio takes OCI in the
// chain's valuation file (only spia's line is given oci in the fixture).
func (c *csmChain) ociPortfolio(t *testing.T, unit string) bool {
	raw, err := os.ReadFile(filepath.Join(c.dir, "valuations", "ifrs17.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), "spia: {finance_income: oci}") && strings.Contains(unit, "/spia/")
}

// handStatements are every group's statement items at close k, by hand.
func (c *csmChain) handStatements(t *testing.T, k int) map[string]handSt {
	t.Helper()
	p := c.ps[k]
	us := units(t, p)
	gr := ifrsGroupRows(t, p)
	act := actualRows(t, p)
	var prior *period.Period
	var priorUnits map[string]map[string][]string
	var priorGr map[string]map[string]float64
	var mv map[string]float64
	from := "2026-01-01"
	n := 0
	if k > 0 {
		prior, priorUnits, priorGr, mv = c.ps[k-1], units(t, c.ps[k-1]), ifrsGroupRows(t, c.ps[k-1]), moves(t, p)
		from = dayAfter(t, prior.Date)
		n = monthsBetween(t, prior.Date, p.Date)
	}
	paid := map[string]map[string]float64{}
	linePaid := map[string]float64{}
	lineUnits := map[string][]string{}
	for _, u := range sortedUnits(us) {
		for line := range us[u] {
			if paid[line] == nil {
				paid[line] = c.paidFrom(t, p, line, from)
				for _, v := range paid[line] {
					linePaid[line] += v
				}
			}
			lineUnits[line] = append(lineUnits[line], u)
		}
	}
	// The cash before the close of a group's records issued in the
	// period, by item (premiums positive, the rest paid out positive).
	cashOf := func(u string) (cash map[string]float64, older bool) {
		cash = map[string]float64{}
		for line, ids := range us[u] {
			groupPaid := 0.0
			for _, id := range ids {
				v, issued := paid[line][id]
				if !issued {
					older = true
				}
				groupPaid += v
			}
			if groupPaid == 0 {
				continue
			}
			prem := act[line+"|premiums"]
			if prem == 0 {
				cash["premiums"] += groupPaid
				continue
			}
			// The line's records take at most the whole row.
			share := groupPaid / max(prem, linePaid[line])
			for _, it := range []string{"premiums", "acquisition", "claims", "expenses"} {
				cash[it] += share * act[line+"|"+it]
			}
		}
		return cash, older
	}
	sc := func(pp *period.Period, u, step string) float64 { return scalar(t, pp, "ifrs17/"+step+"/unit="+u) }
	out := map[string]handSt{}
	for _, u := range sortedUnits(us) {
		g := gr[u]
		h := handSt{}
		FC, FL := sc(p, u, "fcf_current"), sc(p, u, "fcf_locked")
		if c.ociPortfolio(t, u) {
			h.ociAccum = FC - FL
		}
		if _, known := priorUnits[u]; !known {
			cash, older := cashOf(u)
			p0 := cash["premiums"] - cash["acquisition"] - cash["claims"] - cash["expenses"]
			R, csm, lc := sc(p, u, "ra"), g["csm"], g["loss_component"]
			if k == 0 && older && p0 == 0 {
				h.kind = "fresh"
				h.acqUnrec = scalar(t, p, "ifrs17/fcf_locked/unit="+u+"/acquisition")
				h.r100 = map[string][3]float64{compile.RowFresh: {FC + R + csm - lc, lc}, compile.RowClosing: {FC + R + csm - lc, lc}}
				h.r101 = map[string][3]float64{compile.RowFresh: {FC, R, csm}, compile.RowClosing: {FC, R, csm}}
				out[u] = h
				continue
			}
			h.kind = "initial"
			h.exp = g["loss_on_onerous"]
			h.fin = FC - FL
			h.oci = h.ociAccum
			h.pl = h.fin - h.oci
			h.acqUnrec = cash["acquisition"] + scalar(t, p, "ifrs17/fcf_locked/unit="+u+"/acquisition")
			// Initial recognition: the cash before the close, the finance
			// effect of the current curve, the measurement.
			h.r100 = map[string][3]float64{compile.RowOnerous: {0, g["loss_on_onerous"]}, compile.RowFinance: {FC - FL},
				compile.RowPremiums: {cash["premiums"]}, compile.RowAcqPaid: {-cash["acquisition"]}, compile.RowClaimsPaid: {-cash["claims"]},
				compile.RowExpensesPaid: {-cash["expenses"]}, compile.RowClosing: {FC + R + csm - lc, lc}}
			h.r101 = map[string][3]float64{compile.RowNewContracts: {FL - p0, R, csm}, compile.RowFinance: {FC - FL}, compile.RowCashFlows: {p0},
				compile.RowClosing: {FC, R, csm}}
			out[u] = h
			continue
		}
		h.kind = "existing"
		pg := priorGr[u]
		E := func(unit, part string) float64 {
			if _, was := priorUnits[unit]; !was {
				return 0
			}
			return sumPath(path(t, prior, "ifrs17/fcf_locked/unit="+unit+"/"+part), n)
		}
		Ep, Ec, Eic, Ee, Ea, El := E(u, "premiums"), E(u, "claims"), E(u, "investment_component"), E(u, "expenses"), E(u, "acquisition"), E(u, "loans")
		// The actual amounts of the group's contracts recognized before:
		// its share of each line's row less the new records' share, by the
		// expected amounts of the line's groups; blank, the expected.
		actual := func(item string, expected func(unit string) float64, premiums bool) float64 {
			if v, ok := act[u+"|"+item]; ok {
				return v
			}
			a, given := 0.0, false
			for line := range us[u] {
				row, ok := act[line+"|"+item]
				if !ok {
					continue
				}
				given = true
				if premiums {
					row -= min(linePaid[line], row)
				} else if prem := act[line+"|premiums"]; prem != 0 {
					row -= min(linePaid[line]/prem, 1) * row
				}
				total := 0.0
				for _, other := range lineUnits[line] {
					total += expected(other)
				}
				if total != 0 {
					a += row * expected(u) / total
				}
			}
			if !given {
				return expected(u)
			}
			return a
		}
		exp := func(parts ...string) func(string) float64 {
			return func(unit string) float64 {
				s := 0.0
				for _, part := range parts {
					s += E(unit, part)
				}
				return s
			}
		}
		// A line's row none of the line's groups expects: the group's
		// share by the coverage units of the period of the line's groups
		// recognized before, equal shares where they have none (the
		// statement's; the CSM does not take it).
		cu := func(unit string) float64 { return E(unit, "cu_future") }
		unexpected := func(item string, expected func(unit string) float64, premiums bool) float64 {
			if _, ok := act[u+"|"+item]; ok {
				return 0
			}
			x := 0.0
			for line := range us[u] {
				row, ok := act[line+"|"+item]
				if !ok {
					continue
				}
				if premiums {
					row -= min(linePaid[line], row)
				} else if prem := act[line+"|premiums"]; prem != 0 {
					row -= min(linePaid[line]/prem, 1) * row
				}
				total, units, count := 0.0, 0.0, 0
				for _, other := range lineUnits[line] {
					total += expected(other)
					if _, was := priorUnits[other]; was {
						units += cu(other)
						count++
					}
				}
				switch {
				case total != 0 || count == 0:
				case units != 0:
					x += row * cu(u) / units
				default:
					x += row / float64(count)
				}
			}
			return x
		}
		Ap := actual("premiums", exp("premiums"), true)
		ApX := unexpected("premiums", exp("premiums"), true)
		Aic := actual("investment_components", exp("investment_component"), false)
		Ac := actual("claims", exp("claims", "investment_component"), false) + unexpected("claims", exp("claims", "investment_component"), false)
		Ae := actual("expenses", exp("expenses"), false) + unexpected("expenses", exp("expenses"), false)
		Aacq := actual("acquisition", exp("acquisition"), false) + unexpected("acquisition", exp("acquisition"), false)
		Acx := Ac - Aic
		cash, _ := cashOf(u)
		row := func(comp, r string) float64 { return mv[u+"|"+comp+"|"+r] }
		six := []string{"model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic"}
		sum6 := func(comp string) float64 {
			s := 0.0
			for _, r := range six {
				s += row(comp, r)
			}
			return s
		}
		R, Ro := sc(p, u, "ra"), sc(prior, u, "ra")
		raExpired := -row("ra", "expected")
		raOther := row("ra", "experience_asset") + (R - Ro - sum6("ra"))
		// The loss component's allocation, its risk adjustment part by the
		// period's claims and expenses and the risk adjustment's release.
		lcA := g["lc_allocation"]
		rRel := -(row("ra", "model_setup") + row("ra", "expected"))
		if tot := Ec + Ee + rRel; tot != 0 {
			h.lcRA = lcA * rRel / tot
		}
		// The acquisition cash flows recovered (B125).
		pre := pg["acquisition_unrecovered"] + cash["acquisition"] + row("fcf_locked.acquisition", "new_business")
		U := sumPath(path(t, prior, "ifrs17/fcf_locked/unit="+u+"/cu_future"), n)
		Uf := g["cu_future"]
		h.rec = pre
		if U+Uf != 0 {
			h.rec = pre * U / (U + Uf)
		}
		h.acqUnrec = pre - h.rec
		PEcur := 0.0
		if !c.premiumExperience() {
			PEcur = Ap - Ep
		}
		PEcur += ApX
		h.rev = (Ec + Ee) - (lcA - h.lcRA) + (raExpired - raOther) - h.lcRA + g["release"] + h.rec + PEcur
		h.exp = Acx + Ae + h.rec + (Aacq - Ea) + (g["loss_on_onerous"] - g["lc_reversal"]) - lcA
		FCo, FLo := sc(prior, u, "fcf_current"), sc(prior, u, "fcf_locked")
		fs := row("fcf_locked", "model_setup") + row("fcf_locked", "new_business") + row("fcf_locked", "experience_liability") + row("fcf_locked", "non_economic")
		h.fin = (FC - FCo) - fs + (Ec + Eic + Ee + Ea + El - Ep) + g["accretion"]
		h.oci = h.ociAccum - pg["oci_accumulated"]
		h.pl = h.fin - h.oci
		// The unwind at the locked-in curve with the CSM's accretion and
		// the locked-in measurement's other changes not from future service.
		h.unwind = row("fcf_locked", "expected") + (Ec + Eic + Ee + Ea + El - Ep) + row("fcf_locked", "experience_asset") + (FL - FLo - sum6("fcf_locked")) + g["accretion"]
		h.expectedClaims, h.actualClaims = Ec, Acx
		h.premiumExp, h.invCompExp = g["premium_experience"], g["investment_component_experience"]
		// The reconciliations' rows: the opening (the prior close's
		// measurement), the period's items, the cash flows (the actual
		// amounts and the joining contracts' cash before the close), the
		// closing.
		csmO, lcO, csm, lc := pg["csm"], pg["loss_component"], g["csm"], g["loss_component"]
		Jp, Ja, Jc, Je := cash["premiums"], -cash["acquisition"], -cash["claims"], -cash["expenses"]
		Jsum := Jp + Ja + Jc + Je
		loss, reversal, release, acc := g["loss_on_onerous"], g["lc_reversal"], g["release"], g["accretion"]
		onerous := loss - reversal
		nbL, msL, elL, neL := row("fcf_locked", "new_business"), row("fcf_locked", "model_setup"), row("fcf_locked", "experience_liability"), row("fcf_locked", "non_economic")
		nbR, msR, elR, neR := row("ra", "new_business"), row("ra", "model_setup"), row("ra", "experience_liability"), row("ra", "non_economic")
		PE, ICE := g["premium_experience"], g["investment_component_experience"]
		S := g["new"] + g["model_setup"] + g["experience"] + g["non_economic"] + PE + ICE
		dS := S + onerous
		cNB := 0.0
		if S != 0 {
			cNB = dS * g["new"] / S
		}
		h.r100 = map[string][3]float64{
			compile.RowOpening: {FCo + Ro + csmO - lcO, lcO}, compile.RowRevenue: {-h.rev}, compile.RowIncurred: {0, 0, Acx + Ae},
			compile.RowAcqAmortization: {h.rec}, compile.RowAcqExperience: {Aacq - Ea}, compile.RowOnerous: {0, onerous}, compile.RowLCAllocation: {0, -lcA},
			compile.RowFinance: {h.fin}, compile.RowInvComponents: {-Aic, 0, Aic}, compile.RowPremiums: {Ap + ApX + Jp}, compile.RowAcqPaid: {-Aacq + Ja},
			compile.RowClaimsPaid: {Jc, 0, -Acx}, compile.RowInvCompPaid: {0, 0, -Aic}, compile.RowExpensesPaid: {Je, 0, -Ae}, compile.RowLoans: {-El},
			compile.RowClosing: {FC + R + csm - lc, lc}}
		h.r101 = map[string][3]float64{
			compile.RowOpening: {FCo, Ro, csmO}, compile.RowNewContracts: {nbL - Jsum, nbR, cNB},
			compile.RowAdjustCSM: {msL + elL + neL - PE - ICE - onerous, msR + elR + neR, dS - cNB}, compile.RowNotAdjustCSM: {onerous},
			compile.RowCSMRelease: {0, 0, -release}, compile.RowRAExpired: {0, -raExpired}, compile.RowRAOther: {0, raOther},
			compile.RowExperience: {(Acx - Ec) + (Ae - Ee) + (Aacq - Ea) - PEcur}, compile.RowFinance: {h.fin - acc, 0, acc},
			compile.RowCashFlows: {Ap + ApX + Jp - Aacq + Ja - Acx - Aic + Jc - Ae + Je - El}, compile.RowClosing: {FC, R, csm}}
		out[u] = h
	}
	return out
}

// dayAfter is the date after a date.
func dayAfter(t *testing.T, date string) string {
	t.Helper()
	switch date {
	case csmD1:
		return "2026-02-01"
	case csmD2:
		return "2026-05-01"
	case csmD3:
		return "2026-08-01"
	case csmD4:
		return "2026-11-01"
	}
	t.Fatalf("no day after %s in the tests", date)
	return ""
}

// checkHand compares the named statement items of every group at every
// close with the hand calculation.
func checkHand(t *testing.T, c *csmChain, items ...string) {
	t.Helper()
	checked := 0
	for k, p := range c.ps {
		gr := ifrsGroupRows(t, p)
		for u, h := range c.handStatements(t, k) {
			g := gr[u]
			want := map[string]float64{"insurance_revenue": h.rev, "insurance_service_expenses": h.exp,
				"insurance_finance_expenses_profit_or_loss": h.pl, "insurance_finance_expenses_oci": h.oci,
				"acquisition_recovery": h.rec, "acquisition_unrecovered": h.acqUnrec, "lc_allocation_ra": h.lcRA, "oci_accumulated": h.ociAccum}
			if h.kind != "existing" {
				want["acquisition_recovery"], want["lc_allocation_ra"] = 0, 0
			}
			for _, it := range items {
				if !csmNear(g[it], want[it]) {
					t.Errorf("%s %s (%s): %s %.6f, by hand %.6f", p.Date, u, h.kind, it, g[it], want[it])
				}
				checked++
			}
			if slices.Contains(items, "insurance_finance_expenses_profit_or_loss") && !csmNear(g["insurance_finance_expenses_profit_or_loss"]+g["insurance_finance_expenses_oci"], h.fin) {
				t.Errorf("%s %s: finance %.6f, by hand %.6f", p.Date, u, g["insurance_finance_expenses_profit_or_loss"]+g["insurance_finance_expenses_oci"], h.fin)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no group checked")
	}
}

// statementRows are a close's ifrs17_statement.csv rows by row kind,
// entity, block and (a product's row) product (a held row's key ends
// "|held").
func statementRows(t *testing.T, p *period.Period) map[string]map[string]float64 {
	t.Helper()
	out := map[string]map[string]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17StatementFile)) {
		m := map[string]float64{}
		for k, v := range r {
			if k != "row" && k != "entity" && k != "block" && k != "product" && k != "coverage" {
				m[k] = num(t, v)
			}
		}
		key := r["row"] + "|" + r["entity"] + "|" + r["block"]
		if r["product"] != "" {
			key += "|" + r["product"]
		}
		if r["coverage"] == compile.IFRS17CoverageHeld {
			key += "|" + compile.IFRS17CoverageHeld // reinsurance held: its own rows, its own entity total
		}
		out[key] = m
	}
	return out
}

// checkPortfolioSums: each block's statement, and each product's in a
// block by product type, is its cohorts' sum (IP1 §4.8), the service
// expenses with the change in its lines' outstanding claims.
func checkPortfolioSums(t *testing.T, c *csmChain, ocl func(k int, block, product string) (open, close float64)) {
	t.Helper()
	for k, p := range c.ps {
		st := statementRows(t, p)
		sums := map[string]map[string]float64{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
			if r["held"] == "yes" {
				continue // reinsurance held's rows: TestIFRS17ReinsuranceResult
			}
			keys := []string{"block|" + r["entity"] + "|" + r["block"]}
			if r["product"] != "" {
				keys = append(keys, "product|"+r["entity"]+"|"+r["block"]+"|"+r["product"])
			}
			for _, key := range keys {
				if sums[key] == nil {
					sums[key] = map[string]float64{}
				}
				for _, col := range []string{"insurance_revenue", "insurance_service_expenses", "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci", "lrc"} {
					sums[key][col] += num(t, r[col])
				}
			}
		}
		for key, s := range sums {
			got, ok := st[key]
			if !ok {
				t.Errorf("%s: no statement row %s", p.Date, key)
				continue
			}
			parts := strings.Split(key, "|")
			product := ""
			if len(parts) == 4 {
				product = parts[3]
			}
			o, cl := ocl(k, parts[2], product)
			past := cl - o
			if k == 0 {
				past = 0 // the first close's outstanding claims are its opening
			}
			want := map[string]float64{"insurance_revenue": s["insurance_revenue"], "insurance_service_expenses": s["insurance_service_expenses"] + past,
				"insurance_finance_expenses_profit_or_loss": s["insurance_finance_expenses_profit_or_loss"], "insurance_finance_expenses_oci": s["insurance_finance_expenses_oci"],
				"liability_for_remaining_coverage": s["lrc"], "liability_for_incurred_claims": cl}
			want["insurance_service_result"] = want["insurance_revenue"] - want["insurance_service_expenses"]
			for col, w := range want {
				if !csmNear(got[col], w) {
					t.Errorf("%s %s: %s %.6f, its groups' %.6f", p.Date, key, col, got[col], w)
				}
			}
		}
	}
}

// noOCL is a chain with no outstanding claims.
func noOCL(int, string, string) (float64, float64) { return 0, 0 }

// mixedOCL are the mixed chain's outstanding claims: term (block general)
// 800 at the second close only.
func mixedOCL(k int, block, product string) (float64, float64) {
	at := func(k int) float64 {
		if k == 1 && block == "general" && (product == "" || product == compile.IFRS17ProductWords(projection.ProductTerm)) {
			return 800
		}
		return 0
	}
	if k == 0 {
		return 0, at(0)
	}
	return at(k - 1), at(k)
}

// TestIFRS17PayoutStatements (D1): on the payout case, insurance revenue
// (the expected payments and expenses, the risk adjustment's release, the
// CSM release and the acquisition cash flows' recovery; no investment
// component, no premium), the service expenses (the actual payments and
// expenses), the finance expenses and the reconciliations by hand, each
// closing to the cent; at the first close (initial recognition) revenue
// is 0 and the disclosure of contracts initially recognized in the period
// is the groups' measurement.
func TestIFRS17PayoutStatements(t *testing.T) {
	c := payoutStatements(t)
	checkHand(t, c, "insurance_revenue", "insurance_service_expenses", "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci",
		"acquisition_recovery", "acquisition_unrecovered", "lc_allocation_ra")
	checkPortfolioSums(t, c, noOCL)
	checkReconciliations(t, c)
	if checkReconRows(t, c) == 0 {
		t.Error("no reconciliation row with a risk adjustment: the test does not check it")
	}
	for k := 1; k < len(c.ps); k++ {
		act := actualRows(t, c.ps[k])
		paidOut, expected := 0.0, 0.0
		for u, h := range c.handStatements(t, k) {
			if h.kind != "existing" {
				t.Fatalf("%s %s is %s, not rolled forward", c.ps[k].Date, u, h.kind)
			}
			if !zeroItem(h.premiumExp) || !zeroItem(h.invCompExp) {
				t.Errorf("%s %s: premium experience %.2f, investment component experience %.2f", c.ps[k].Date, u, h.premiumExp, h.invCompExp)
			}
			paidOut += h.actualClaims
			expected += h.expectedClaims
		}
		// The groups' actual payments are the actuals file's, shared by
		// their expected payments.
		if !csmNear(paidOut, act["spia|claims"]) {
			t.Errorf("%s: the groups' actual payments %.2f, the actuals file's %.2f", c.ps[k].Date, paidOut, act["spia|claims"])
		}
		if expected <= 0 {
			t.Errorf("%s: no expected payments", c.ps[k].Date)
		}
	}
	// The first close: no revenue; 107 is the groups' measurement.
	p := c.ps[0]
	gr := ifrsGroupRows(t, p)
	for u, g := range gr {
		if !zeroItem(g["insurance_revenue"]) {
			t.Errorf("%s %s: revenue %.2f at initial recognition", p.Date, u, g["insurance_revenue"])
		}
	}
	want := map[string]float64{}
	for u, g := range gr {
		sc := func(part string) float64 { return scalar(t, p, "ifrs17/fcf_locked/unit="+u+"/"+part) }
		// Onerous by the loss measured at recognition, whatever the label.
		kind := "not onerous"
		if g["loss_component"] > 0 {
			kind = "onerous"
		}
		pre := "Contracts initially recognized in the period (107), " + kind + "|"
		want[pre+"Present value of future cash outflows other than insurance acquisition cash flows"] += sc("outflows") - sc("acquisition") + sc("loans")
		want[pre+"Insurance acquisition cash flows (present value)"] += sc("acquisition")
		want[pre+"Present value of future cash inflows"] += sc("premiums")
		want[pre+"Risk adjustment for non-financial risk"] += g["ra"]
		want[pre+"Contractual service margin"] += g["csm"]
		want[pre+"Loss recognized"] += g["loss_component"]
	}
	got := map[string]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17DisclosuresFile)) {
		if r["level"] == compile.IFRS17LevelBlock {
			got[r["section"]+"|"+r["item"]] += num(t, r["value"])
		}
	}
	for k, w := range want {
		if !csmNear(got[k], w) {
			t.Errorf("%s: %s %.2f, the cohorts' %.2f", p.Date, k, got[k], w)
		}
	}
	verifyAll(t, c)
}

// verifyAll: Verify reproduces every close of the chain, the statements'
// files among the compared files.
func verifyAll(t *testing.T, c *csmChain) {
	t.Helper()
	for _, p := range c.ps {
		for _, f := range []string{compile.IFRS17StatementFile, compile.IFRS17ReconciliationFile, compile.IFRS17DisclosuresFile} {
			raw, err := os.ReadFile(filepath.Join(p.Dir, f))
			if err != nil {
				t.Fatalf("%s: %v", p.Date, err)
			}
			if !strings.Contains(string(raw), "These calculations have not been vetted. Do not rely on them for valuation reporting. These are not IFRS 17 financial statements.") {
				t.Errorf("%s %s: no unvetted note", p.Date, f)
			}
		}
		if v, err := c.f.Verify(context.Background(), p.Date); err != nil {
			t.Errorf("verify %s: %v (%+v)", p.Date, err, v)
		}
	}
}

// TestIFRS17RevenueHand: every group's insurance revenue at each close of
// the mixed fixture, by hand (with the acquisition cash flows' recovery
// and the loss component's risk adjustment share).
func TestIFRS17RevenueHand(t *testing.T) {
	c := mixedStatements(t)
	checkHand(t, c, "insurance_revenue", "acquisition_recovery", "acquisition_unrecovered", "lc_allocation_ra")
	checkPortfolioSums(t, c, mixedOCL)
	// The risk adjustment's release and the loss component's share of it
	// are exercised, not 0 = 0.
	raRelease, lcRA := false, false
	for k := 1; k < len(c.ps); k++ {
		for _, g := range ifrsGroupRows(t, c.ps[k]) {
			lcRA = lcRA || !zeroItem(g["lc_allocation_ra"])
		}
		for key, x := range moves(t, c.ps[k]) {
			raRelease = raRelease || strings.HasSuffix(key, "|ra|expected") && !zeroItem(x)
		}
	}
	if !raRelease || !lcRA {
		t.Errorf("the risk adjustment's release seen %v, the loss component's share of it %v: the test needs both", raRelease, lcRA)
	}
}

// TestIFRS17PayoutCSMStatements (D1): the payout case recognized with a CSM
// (higher single premiums before the first close): its release in revenue,
// the risk adjustment, the reconciliations row by row and 109's bands,
// each by hand at every close.
func TestIFRS17PayoutCSMStatements(t *testing.T) {
	c := payoutCSMStatements(t)
	checkHand(t, c, "insurance_revenue", "insurance_service_expenses", "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci",
		"acquisition_recovery", "acquisition_unrecovered", "lc_allocation_ra")
	checkPortfolioSums(t, c, noOCL)
	checkReconciliations(t, c)
	if checkReconRows(t, c) == 0 {
		t.Error("no reconciliation row with a risk adjustment")
	}
	if !checkBands(t, c) {
		t.Error("no CSM in the payout variant")
	}
	released := false
	for k := 1; k < len(c.ps); k++ {
		for u, g := range ifrsGroupRows(t, c.ps[k]) {
			if g["release"] < 0 {
				t.Errorf("%s %s: release %.2f", c.ps[k].Date, u, g["release"])
			}
			released = released || g["release"] > 0.005
		}
	}
	if !released {
		t.Error("no CSM released in the payout variant")
	}
	verifyAll(t, c)
}

// TestIFRS17ServiceExpensesHand: every group's insurance service expenses
// at each close of the mixed fixture, by hand, and each portfolio's with
// the change in its outstanding claims.
func TestIFRS17ServiceExpensesHand(t *testing.T) {
	c := mixedStatements(t)
	checkHand(t, c, "insurance_service_expenses")
	checkPortfolioSums(t, c, mixedOCL)
}

// TestIFRS17FinanceHand: every group's insurance finance income or
// expenses at each close of the mixed fixture, by hand.
func TestIFRS17FinanceHand(t *testing.T) {
	c := mixedStatements(t)
	checkHand(t, c, "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci", "oci_accumulated")
}

// reconPlace is a reconciliation row's level and place (IP1 §4.8).
func reconPlace(r map[string]string) string {
	return strings.Join([]string{r["level"], r["entity"], r["block"], r["product"], r["issue_year"], r["profitability"], r["coverage"]}, "|")
}

// checkReconciliations: each cohort's, block's and entity's
// reconciliations (100 and 101) close to the cent at every close, and
// each block's and entity's rows are its cohorts' sums (IP1 §4.8).
func checkReconciliations(t *testing.T, c *csmChain) {
	t.Helper()
	cols := map[string][]string{compile.IFRS17Reconcile100: {"lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims"},
		compile.IFRS17Reconcile101: {"pv_future_cash_flows", "risk_adjustment", "csm"}}
	for _, p := range c.ps {
		sums := map[string]float64{}
		closing := map[string]float64{}
		rows := 0
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
			for _, col := range cols[r["table"]] {
				key := reconPlace(r) + "|" + r["table"] + "|" + col
				if r["row"] == compile.RowClosing {
					closing[key] = num(t, r[col])
				} else {
					sums[key] += num(t, r[col])
				}
			}
			rows++
		}
		if rows == 0 {
			t.Fatalf("%s: no reconciliation rows", p.Date)
		}
		for key, cl := range closing {
			if !csmNear(sums[key], cl) {
				t.Errorf("%s %s: opening plus the rows %.6f, closing %.6f", p.Date, key, sums[key], cl)
			}
		}
		// A block's (or treaty's) and an entity's rows are its cohorts'.
		fromCohorts, levels := map[string]float64{}, map[string]float64{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
			for _, col := range cols[r["table"]] {
				row := "|" + r["coverage"] + "|" + r["table"] + "|" + r["row"] + "|" + col
				switch r["level"] {
				case compile.IFRS17LevelCohort:
					fromCohorts["block|"+r["entity"]+"|"+r["block"]+row] += num(t, r[col])
					fromCohorts["entity|"+r["entity"]+"|"+row] += num(t, r[col])
				case compile.IFRS17LevelBlock, compile.IFRS17LevelTreaty:
					levels["block|"+r["entity"]+"|"+r["block"]+row] = num(t, r[col])
				case compile.IFRS17LevelEntity:
					levels["entity|"+r["entity"]+"|"+row] = num(t, r[col])
				}
			}
		}
		if len(levels) == 0 {
			t.Fatalf("%s: no block or entity reconciliation rows", p.Date)
		}
		for key, x := range levels {
			if !csmNear(fromCohorts[key], x) {
				t.Errorf("%s %s: %.6f, its cohorts' %.6f", p.Date, key, x, fromCohorts[key])
			}
		}
	}
}

// TestIFRS17ReconciliationsClose: 100 and 101 close to the cent for every
// portfolio at every close; a perturbed item is a defect that holds
// sign-off, naming the group.
func TestIFRS17ReconciliationsClose(t *testing.T) {
	checkReconciliations(t, mixedStatements(t))
	if checkReconRows(t, mixedStatements(t)) == 0 {
		t.Error("no reconciliation row with a risk adjustment: the test does not check it")
	}
	c := newCSMChainWith(t, true, 1, nil)
	c.close(t, csmClose{date: csmD1})
	setValuationDate(t, c.dir, csmD2)
	p, err := c.f.New(c.model, csmD2, csmD1)
	if err != nil {
		t.Fatal(err)
	}
	perturbed := ""
	compile.IFRS17StatementHook = func(unit string, s *compile.IFRS17GroupStatement) {
		if perturbed == "" && len(s.Recon100) > 1 {
			perturbed = unit
			s.Recon100[1].Values[0] += 1
		}
	}
	defer func() { compile.IFRS17StatementHook = nil }()
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if perturbed == "" {
		t.Fatal("no group to perturb")
	}
	found := false
	for _, o := range res.Open {
		if strings.Contains(o, "does not close") && strings.Contains(o, compile.GroupLabelWords(perturbed)) && strings.Contains(o, "defect") {
			found = true
		}
	}
	if !found {
		t.Errorf("the perturbed group %s is no defect: open %v", perturbed, res.Open)
	}
	if err := p.Sign("A. Actuary"); err == nil {
		t.Error("a close whose reconciliation does not close signs")
	}
}

// TestIFRS17OCI: under the OCI option (spia), the period's OCI is the
// change in the accumulated OCI (F at current less F at locked-in rates),
// and profit or loss takes the unwind at the locked-in curve and the
// CSM's accretion; the lines in profit or loss have no OCI.
func TestIFRS17OCI(t *testing.T) {
	c := mixedStatements(t)
	moved := false
	for k, p := range c.ps {
		gr := ifrsGroupRows(t, p)
		for u, h := range c.handStatements(t, k) {
			g := gr[u]
			if !c.ociPortfolio(t, u) {
				if !zeroItem(g["insurance_finance_expenses_oci"]) || !zeroItem(g["oci_accumulated"]) {
					t.Errorf("%s %s: OCI %.2f, accumulated %.2f, in profit or loss", p.Date, u, g["insurance_finance_expenses_oci"], g["oci_accumulated"])
				}
				continue
			}
			if !csmNear(g["oci_accumulated"], scalar(t, p, "ifrs17/fcf_current/unit="+u)-scalar(t, p, "ifrs17/fcf_locked/unit="+u)) {
				t.Errorf("%s %s: accumulated OCI %.2f is not F at current less F at locked-in rates", p.Date, u, g["oci_accumulated"])
			}
			if h.kind != "existing" {
				continue
			}
			prior := ifrsGroupRows(t, c.ps[k-1])[u]
			if !csmNear(g["insurance_finance_expenses_oci"], g["oci_accumulated"]-prior["oci_accumulated"]) {
				t.Errorf("%s %s: OCI %.2f, the change in accumulated OCI %.2f", p.Date, u, g["insurance_finance_expenses_oci"], g["oci_accumulated"]-prior["oci_accumulated"])
			}
			if !csmNear(g["insurance_finance_expenses_profit_or_loss"], h.unwind) {
				t.Errorf("%s %s: profit or loss %.2f, at the locked-in curve by hand %.2f", p.Date, u, g["insurance_finance_expenses_profit_or_loss"], h.unwind)
			}
			moved = moved || !zeroItem(g["insurance_finance_expenses_oci"])
		}
	}
	if !moved {
		t.Error("no OCI in any close: the test checks nothing")
	}
	// The balance is written for the next close.
	last := c.ps[len(c.ps)-1]
	for u, g := range ifrsGroupRows(t, last) {
		if c.ociPortfolio(t, u) {
			if v, _ := balance(t, last, u, compile.IFRS17OCIAccumulated); !csmNear(v, g["oci_accumulated"]) {
				t.Errorf("%s %s: the balance %.2f, the group's %.2f", last.Date, u, v, g["oci_accumulated"])
			}
		}
	}
}

// TestIFRS17CSMReleaseBands: 109's bands are each group's closing CSM by
// its share of discounted future coverage units in the band, by hand, and
// sum to the closing CSM.
func TestIFRS17CSMReleaseBands(t *testing.T) {
	checkBands(t, mixedStatements(t))
}

// checkBands: 109's bands at every close of the chain, by hand, summing to
// the closing CSM; it returns whether any CSM was not 0.
func checkBands(t *testing.T, c *csmChain) (csmSeen bool) {
	t.Helper()
	for _, p := range c.ps {
		want := map[string]float64{}
		csm := map[string]float64{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
			u := groupsRowUnit(r)
			step := "fcf_locked"
			if r["held"] == "yes" {
				step = "held_fcf_locked" // a cohort of reinsurance held: its own step
			}
			cu := num(t, r["cu_future"])
			// The block's (or treaty's) and the entity's disclosures.
			for _, key := range []string{"B|" + r["entity"] + "|" + r["block"] + "|" + r["held"], "E|" + r["entity"] + "||" + r["held"]} {
				csm[key] += num(t, r["csm"])
				for i, b := range compile.IFRS17CUBands {
					if cu != 0 {
						want[key+"|"+compile.IFRS17CUBandWords[i]] += num(t, r["csm"]) * scalar(t, p, "ifrs17/"+step+"/unit="+u+"/"+b) / cu
					}
				}
			}
		}
		got := map[string]float64{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17DisclosuresFile)) {
			if strings.Contains(r["section"], "(109)") {
				level, held := "B", "no"
				if r["level"] == compile.IFRS17LevelEntity {
					level = "E"
				}
				if r["coverage"] == compile.IFRS17CoverageHeld {
					held = "yes"
				}
				got[level+"|"+r["entity"]+"|"+r["block"]+"|"+held+"|"+r["item"]] = num(t, r["value"])
			}
		}
		for k, w := range want {
			if !csmNear(got[k], w) {
				t.Errorf("%s %s: %.2f, by hand %.2f", p.Date, k, got[k], w)
			}
		}
		for key, x := range csm {
			if !csmNear(got[key+"|Total"], x) {
				t.Errorf("%s %s: the bands sum to %.2f, the closing CSM is %.2f", p.Date, key, got[key+"|Total"], x)
			}
			csmSeen = csmSeen || !zeroItem(x)
		}
	}
	return csmSeen
}

// TestIFRS17FinancialPosition: each block's, product's and treaty's net
// position (the liability for remaining coverage plus the liability for
// incurred claims) is an asset when negative and a liability when positive
// (78), and each entity's totals add its blocks' and treaties' up apart.
func TestIFRS17FinancialPosition(t *testing.T) {
	c := mixedStatements(t)
	assets, liabilities := 0, 0
	for _, p := range c.ps {
		totals := map[string][2]float64{}
		st := statementRows(t, p)
		for key, r := range st {
			if !strings.HasPrefix(key, "block|") && !strings.HasPrefix(key, "product|") && !strings.HasPrefix(key, "treaty|") {
				continue
			}
			net := r["liability_for_remaining_coverage"] + r["liability_for_incurred_claims"]
			wantA, wantL := math.Max(0, -net), math.Max(0, net)
			if !csmNear(r["insurance_contract_assets"], wantA) || !csmNear(r["insurance_contract_liabilities"], wantL) {
				t.Errorf("%s %s: net %.2f shown as asset %.2f, liability %.2f", p.Date, key, net, r["insurance_contract_assets"], r["insurance_contract_liabilities"])
			}
			if net < 0 {
				assets++
			} else {
				liabilities++
			}
			if strings.HasPrefix(key, "product|") {
				continue // a product's row is in its block's
			}
			parts := strings.Split(key, "|")
			entity := parts[1] + "|" // the entity's total of its coverage (issued, else held)
			if len(parts) > 3 {
				entity += "|" + parts[3]
			}
			x := totals[entity]
			x[0] += wantA
			x[1] += wantL
			totals[entity] = x
		}
		for e, x := range totals {
			r := st["total|"+e]
			if !csmNear(r["insurance_contract_assets"], x[0]) || !csmNear(r["insurance_contract_liabilities"], x[1]) {
				t.Errorf("%s %s: totals %.2f and %.2f, the blocks' %.2f and %.2f", p.Date, e, r["insurance_contract_assets"], r["insurance_contract_liabilities"], x[0], x[1])
			}
		}
	}
	if assets == 0 || liabilities == 0 {
		t.Errorf("the chain has %d rows in an asset position and %d in a liability position: the test needs both", assets, liabilities)
	}
}

// TestIFRS17MovementNames: movements.csv names the rows in IFRS 17's words
// (experience_asset keeps its own) and every close's residual is zero
// (no close of the chain has a defect).
func TestIFRS17MovementNames(t *testing.T) {
	c := mixedStatements(t)
	want := map[string]string{"model_setup": "Changes in methodology", "expected": "Expected movement (release and unwind)",
		"new_business": "Contracts initially recognized in the period", "experience_liability": "Experience",
		"non_economic": "Changes in non-financial assumptions", "economic": "Changes in discount rates and financial assumptions",
		"experience_asset": "experience_asset"}
	for k, p := range c.ps[1:] {
		seen := map[string]bool{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, "movements.csv")) {
			if w, ok := want[r["row"]]; ok {
				seen[r["row"]] = true
				if r["name"] != w {
					t.Errorf("%s: row %s is named %q, want %q", p.Date, r["row"], r["name"], w)
				}
			}
		}
		for row := range want {
			if !seen[row] {
				t.Errorf("%s: no row %s", p.Date, row)
			}
		}
		if len(c.runs[k+1].Open) > 0 {
			t.Errorf("%s: open %v", p.Date, c.runs[k+1].Open)
		}
	}
}

// TestIFRS17Information: every information line of the payout case's
// three closes and the mixed fixture's four, each said once, as frozen in
// testdata/reporting/ifrs17/expected (IF4_RECORD=1 records them); the GUI
// reads the frozen lines in words (TestIFRS17MessagesHaveNoKeys).
func TestIFRS17Information(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*csmChain{"payout": payoutStatements(t), "mixed": mixedStatements(t)} {
		for _, p := range c.ps {
			info := closeInformation(t, p)
			seen := map[string]bool{}
			for _, l := range info {
				if seen[l] {
					t.Errorf("%s %s: said twice: %q", name, p.Date, l)
				}
				seen[l] = true
			}
			frozen := filepath.Join(repo, "testdata/reporting/ifrs17/expected/information_"+name+"_"+p.Date+".txt")
			if os.Getenv("IF4_RECORD") != "" {
				if err := os.MkdirAll(filepath.Dir(frozen), 0o755); err != nil {
					t.Fatal(err)
				}
				write(t, frozen, strings.Join(info, "\n")+"\n")
			}
			raw, err := os.ReadFile(frozen)
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n"); !slices.Equal(info, want) {
				t.Errorf("%s %s: information\n%s\nwant\n%s", name, p.Date, strings.Join(info, "\n"), strings.Join(want, "\n"))
			}
		}
	}
}

// appendActuals adds rows to a close's actuals file of the payout case.
func appendActuals(t *testing.T, dir, date, rows string) {
	path := filepath.Join(dir, "actuals", date+".csv")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(raw)+rows)
}

// TestIFRS17OutstandingClaims: a line's outstanding claims are shared among
// its groups by their expected claims of the period (as the actual claims
// are), each group's share kept as its balance; a group whose contracts
// have all left keeps its outstanding claims, so the next close opens the
// liability for incurred claims with them (the prior close's closing) and
// their release is the change to incurred claims, not a loss of them.
func TestIFRS17OutstandingClaims(t *testing.T) {
	c := newCSMChainWith(t, true, 1, addShortLine)
	rows := map[string]float64{"spia": 1500, "short": 600}
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: func(t *testing.T, dir string) {
		leaveShort(t, dir)
		appendActuals(t, dir, csmD2, "spia,,outstanding_claims,1500.00\nshort,,outstanding_claims,600.00\n")
	}}, csmClose{date: csmD3})
	p1, p2, p3 := c.ps[0], c.ps[1], c.ps[2]
	n := monthsBetween(t, p1.Date, p2.Date)
	// Each group's lines: at the first close (the short-term line's groups
	// have no record at the second).
	lineGroups := map[string][]string{}
	for _, u := range sortedUnits(units(t, p1)) {
		for line := range units(t, p1)[u] {
			lineGroups[line] = append(lineGroups[line], u)
		}
	}
	expectedClaims := func(u string) float64 {
		return sumPath(path(t, p1, "ifrs17/fcf_locked/unit="+u+"/claims"), n) + sumPath(path(t, p1, "ifrs17/fcf_locked/unit="+u+"/investment_component"), n)
	}
	unequal := false
	for line, groups := range lineGroups {
		total := 0.0
		for _, u := range groups {
			total += expectedClaims(u)
		}
		if total <= 0 {
			t.Fatalf("line %s: its groups expect no claims", line)
		}
		sum := 0.0
		for _, u := range groups {
			want := rows[line] * expectedClaims(u) / total
			got, _ := balance(t, p2, u, compile.IFRS17OutstandingClaims)
			if !csmNear(got, want) {
				t.Errorf("%s %s: outstanding claims %.6f, its share by expected claims %.6f", p2.Date, u, got, want)
			}
			unequal = unequal || len(groups) > 1 && !csmNear(want, rows[line]/float64(len(groups)))
			sum += got
		}
		if !csmNear(sum, rows[line]) {
			t.Errorf("%s line %s: the groups' outstanding claims %.6f, the row %.2f", p2.Date, line, sum, rows[line])
		}
	}
	if !unequal {
		t.Error("every share is an equal share: the test does not tell the sharing apart")
	}
	// The third close: the short-term line's groups, with no contract and
	// no CSM or loss component left, are valued for their outstanding
	// claims; each portfolio opens with the second close's closing.
	gr := ifrsGroupRows(t, p3)
	for _, u := range lineGroups["short"] {
		if _, ok := gr[u]; !ok {
			t.Errorf("%s: %s is not valued, its outstanding claims are lost", p3.Date, u)
		}
	}
	incurred := func(p *period.Period, row string) map[string]float64 {
		out := map[string]float64{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
			if r["level"] == compile.IFRS17LevelBlock && r["table"] == compile.IFRS17Reconcile100 && r["row"] == row {
				out[r["entity"]+"|"+r["block"]] = num(t, r["liability_for_incurred_claims"])
			}
		}
		return out
	}
	closing2, opening3, past3 := incurred(p2, compile.RowClosing), incurred(p3, compile.RowOpening), incurred(p3, compile.RowPastService)
	total := 0.0
	for k, x := range closing2 {
		total += x
		if !csmNear(opening3[k], x) {
			t.Errorf("%s %s: opening outstanding claims %.6f, the prior closing %.6f", p3.Date, k, opening3[k], x)
		}
		if !csmNear(past3[k], -x) {
			t.Errorf("%s %s: change to incurred claims %.6f, want %.6f (released, none given)", p3.Date, k, past3[k], -x)
		}
	}
	if !csmNear(total, 2100) {
		t.Errorf("%s: outstanding claims %.2f at the closing, the actuals' 2100", p2.Date, total)
	}
	// The third close gives no outstanding claims after the second gave
	// some: it keeps its calculation (none carried, above) and says so in
	// one quiet line; the second, after a first with none, says nothing.
	note := compile.IFRS17NoOutstandingClaimsText(p2.Date)
	if note != "The "+p2.Date+" close had outstanding claims; this close gives none, so none are carried." {
		t.Errorf("the note reads %q", note)
	}
	for _, p := range []*period.Period{p2, p3} {
		said := 0
		for _, l := range closeInformation(t, p) {
			if strings.Contains(l, "had outstanding claims; this close gives none") {
				said++
				if l != note {
					t.Errorf("%s: %q, want %q", p.Date, l, note)
				}
			}
		}
		if want := map[bool]int{true: 1, false: 0}[p == p3]; said != want {
			t.Errorf("%s: the no outstanding claims note said %d times, want %d", p.Date, said, want)
		}
	}
}

// TestIFRS17RecognizedOnerousByMeasure: 107 puts a group under onerous by
// the loss measured at recognition, not by its label: at the payout case's
// first close the group labeled other with a loss is onerous, and the
// section of contracts not onerous carries no loss.
func TestIFRS17RecognizedOnerousByMeasure(t *testing.T) {
	c := payoutStatements(t)
	p := c.ps[0]
	other := ""
	for u, g := range ifrsGroupRows(t, p) {
		if strings.Contains(u, "/other/") && g["loss_component"] > 0 {
			other = u
		}
	}
	if other == "" {
		t.Fatal("no group labeled other with a loss at the first close")
	}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17DisclosuresFile)) {
		if strings.HasSuffix(r["section"], "not onerous") && r["item"] == "Loss recognized" && !zeroItem(num(t, r["value"])) {
			t.Errorf("the contracts not onerous carry a loss of %s (the group %s)", r["value"], other)
		}
	}
}

// reconRows are a close's blocks' reconciliation rows by
// entity|block|table|row (table "100" or "101"), each with its three
// columns: contracts issued only.
func reconRows(t *testing.T, p *period.Period) map[string][3]float64 {
	t.Helper()
	out := map[string][3]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
		if r["coverage"] == compile.IFRS17CoverageHeld || r["level"] != compile.IFRS17LevelBlock {
			continue // reinsurance held's rows: TestIFRS17ReinsuranceResult; the other levels: checkReconciliations
		}
		switch r["table"] {
		case compile.IFRS17Reconcile100:
			out[r["entity"]+"|"+r["block"]+"|100|"+r["row"]] = [3]float64{num(t, r["lrc_excluding_loss_component"]), num(t, r["loss_component"]), num(t, r["liability_for_incurred_claims"])}
		case compile.IFRS17Reconcile101:
			out[r["entity"]+"|"+r["block"]+"|101|"+r["row"]] = [3]float64{num(t, r["pv_future_cash_flows"]), num(t, r["risk_adjustment"]), num(t, r["csm"])}
		}
	}
	return out
}

// checkReconRows: each portfolio's reconciliation rows (100 and 101), one by
// one, are its groups' rows by hand, the liability for incurred claims its
// groups' outstanding claims; each opening is the prior close's closing
// (0 at a first close); the revenue and finance rows are the statement's;
// from the second close on, the cash flow rows are the actuals file's
// rows of the portfolio's lines. It returns the number of rows checked
// with a risk adjustment that is not 0.
func checkReconRows(t *testing.T, c *csmChain) (raRows int) {
	t.Helper()
	var prior map[string][3]float64
	compared := 0
	defer func() {
		if compared == 0 {
			t.Error("no reconciliation row compared with the actuals file")
		}
	}()
	for k, p := range c.ps {
		got := reconRows(t, p)
		port := map[string]string{}
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
			port[groupsRowUnit(r)] = r["entity"] + "|" + r["block"]
		}
		want := map[string][3]float64{}
		add := func(key string, x [3]float64) {
			w := want[key]
			for i := range 3 {
				w[i] += x[i]
			}
			want[key] = w
		}
		incurred, ports := map[string]float64{}, map[string]bool{}
		portLines := map[string]map[string]bool{}
		us := units(t, p)
		for u, h := range c.handStatements(t, k) {
			key := port[u]
			ports[key] = true
			for row, x := range h.r100 {
				add(key+"|100|"+row, x)
			}
			for row, x := range h.r101 {
				add(key+"|101|"+row, x)
			}
			v, _ := balance(t, p, u, compile.IFRS17OutstandingClaims)
			incurred[key] += v
			if portLines[key] == nil {
				portLines[key] = map[string]bool{}
			}
			for line := range us[u] {
				portLines[key][line] = true
			}
		}
		for key := range ports {
			closing := incurred[key]
			add(key+"|100|"+compile.RowClosing, [3]float64{0, 0, closing})
			if k == 0 {
				if closing != 0 {
					add(key+"|100|"+compile.RowIncurredClaimsFirst, [3]float64{0, 0, closing})
				}
				continue
			}
			opening := prior[key+"|100|"+compile.RowClosing][2]
			add(key+"|100|"+compile.RowOpening, [3]float64{0, 0, opening})
			add(key+"|100|"+compile.RowPastService, [3]float64{0, 0, closing - opening})
		}
		for key, w := range want {
			if g := got[key]; !csmNear(g[0], w[0]) || !csmNear(g[1], w[1]) || !csmNear(g[2], w[2]) {
				t.Errorf("%s %s: %v, by hand %v", p.Date, key, g, w)
			}
			if strings.Contains(key, "|101|") && !zeroItem(w[1]) {
				raRows++
			}
		}
		for key, g := range got {
			if _, ok := want[key]; !ok && (!zeroItem(g[0]) || !zeroItem(g[1]) || !zeroItem(g[2])) {
				t.Errorf("%s %s: %v, none by hand", p.Date, key, g)
			}
			// The opening is the prior close's closing.
			if base, ok := strings.CutSuffix(key, "|"+compile.RowOpening); ok {
				was := prior[base+"|"+compile.RowClosing]
				if !csmNear(g[0], was[0]) || !csmNear(g[1], was[1]) || !csmNear(g[2], was[2]) {
					t.Errorf("%s %s: opening %v, the prior closing %v", p.Date, base, g, was)
				}
			}
		}
		// The revenue and finance rows are the statement's.
		st := statementRows(t, p)
		for key := range ports {
			s := st["block|"+key]
			if r := got[key+"|100|"+compile.RowRevenue]; !csmNear(r[0], -s["insurance_revenue"]) {
				t.Errorf("%s %s: the revenue row %.6f, the statement's revenue %.6f", p.Date, key, r[0], s["insurance_revenue"])
			}
			fin := s["insurance_finance_expenses_profit_or_loss"] + s["insurance_finance_expenses_oci"]
			if r := got[key+"|100|"+compile.RowFinance]; !csmNear(r[0], fin) {
				t.Errorf("%s %s: the finance row %.6f, the statement's %.6f", p.Date, key, r[0], fin)
			}
		}
		// The cash flow rows add up to the actuals file's, every row given
		// (once a prior close gives the expected amounts the rows are
		// shared by; at a first close a group started fresh takes none).
		if k > 0 {
			act := actualRows(t, p)
			for key, lines := range portLines {
				row := func(r string) [3]float64 { return got[key+"|100|"+r] }
				for item, paid := range map[string]float64{
					"premiums":    row(compile.RowPremiums)[0],
					"acquisition": -row(compile.RowAcqPaid)[0],
					"claims":      -(row(compile.RowClaimsPaid)[0] + row(compile.RowClaimsPaid)[2] + row(compile.RowInvCompPaid)[2]),
					"expenses":    -(row(compile.RowExpensesPaid)[0] + row(compile.RowExpensesPaid)[2]),
				} {
					total, given := 0.0, true
					for line := range lines {
						x, ok := act[line+"|"+item]
						given = given && ok
						total += x
					}
					if given {
						compared++
						if !csmNear(paid, total) {
							t.Errorf("%s %s: %s %.6f in the reconciliation, the actuals' %.6f", p.Date, key, item, paid, total)
						}
					}
				}
			}
		}
		prior = got
	}
	return raRows
}

// TestIFRS17JoinersCapped: at the mixed fixture's second close spia's
// records issued in the period paid more premiums before the close than
// the actuals file's premiums row for the line. They take the whole row
// (their share is at most 1, said once), so the cash rows are the file's
// and the contracts recognized before take no negative claims.
func TestIFRS17JoinersCapped(t *testing.T) {
	c := mixedStatements(t)
	p := c.ps[1]
	act := actualRows(t, p)
	paid := 0.0
	for _, v := range c.paidFrom(t, p, "spia", dayAfter(t, c.ps[0].Date)) {
		paid += v
	}
	row := act["spia|premiums"]
	if !(row > 0 && paid > row) {
		t.Fatalf("the records paid %.2f against the row %.2f: the test needs more than the row", paid, row)
	}
	if !slices.Contains(closeInformation(t, p), compile.IFRS17JoinersCappedText("spia")) {
		t.Errorf("no line %q", compile.IFRS17JoinersCappedText("spia"))
	}
	// The payout annuity's cohorts' rows, summed (its block holds the
	// term and whole life lines too).
	got := map[string][3]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
		if r["level"] == compile.IFRS17LevelCohort && r["product"] == compile.IFRS17ProductWords(projection.ProductSPIA) && r["coverage"] != compile.IFRS17CoverageHeld && r["table"] == compile.IFRS17Reconcile100 {
			g := got["spia|100|"+r["row"]]
			for i, c := range []string{"lrc_excluding_loss_component", "loss_component", "liability_for_incurred_claims"} {
				g[i] += num(t, r[c])
			}
			got["spia|100|"+r["row"]] = g
		}
	}
	key := "spia|100|"
	if g := got[key+compile.RowPremiums][0]; !csmNear(g, row) {
		t.Errorf("premiums received %.6f, the actuals file's %.6f", g, row)
	}
	for _, it := range []struct{ row, item string }{{compile.RowAcqPaid, "acquisition"}, {compile.RowExpensesPaid, "expenses"}} {
		g := got[key+it.row]
		if !csmNear(-(g[0] + g[2]), act["spia|"+it.item]) {
			t.Errorf("%s paid %.6f, the actuals file's %.6f", it.item, -(g[0] + g[2]), act["spia|"+it.item])
		}
	}
	// The contracts recognized before take none of the row: no claims
	// incurred, never negative ones.
	if g := got[key+compile.RowIncurred][2]; !zeroItem(g) {
		t.Errorf("claims and expenses incurred by the contracts recognized before %.6f, want 0", g)
	}
}
