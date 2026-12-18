package aoc

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// TestIFRS17PayoutAcceptance (IF5 §1): the payout case (D1) through its
// initial recognition at 2026-01-31 and two subsequent closes, 2026-04-30
// and 2026-07-31, tied by hand. The chain is the payout case with its
// payments 20% lower for the same single premium, so its group carries a
// CSM (payoutCSMStatements), and the risk adjustment's mortality and
// longevity shocks given.
//
// What is worked here, not read from the close: the curves' month spots
// from the market files' quoted points; every discount factor; the
// locked-in curve rolled on its own forward rates; the group's present
// values by component from its projected monthly cash flows; the risk
// adjustment from the stressed projections; the cash before the close from
// the in-force file and the actuals file; the CSM or loss at initial
// recognition; the accretion; the coverage units (the payment in force,
// those to come discounted at the locked-in curve, those provided in the
// period undiscounted, as the close counts them) and the release. What is
// read from the close is the projection itself (the group's monthly cash
// flows, as the engine projected them) and the items the analysis of change
// attributes to future service, tied by handCSM. The independent check
// script (check/independent_ifrs17.py) projects the records itself.
//
// Revenue, service expenses and finance income are the statements' hand
// calculation (checkHand); the reconciliations of 100 and 101 close
// (checkReconciliations, checkReconRows); every close signs and verifies
// (verifyAll); each close's information says the payout annuity's line of
// what is not covered once and names no engine key. The group's rows are
// frozen in testdata/reporting/ifrs17/payout/expected/values.yaml
// (IF5_RECORD=1 rewrites it).
func TestIFRS17PayoutAcceptance(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	c := payoutCSMStatements(t)
	if len(c.ps) != 3 {
		t.Fatalf("%d closes, want 3", len(c.ps))
	}
	ir := c.ps[0].Date
	// The current curve at each close, by hand from its market file.
	current := map[string][]float64{}
	for _, p := range c.ps {
		current[p.Date] = handCurve(t, filepath.Join(c.dir, "..", "market", p.Date+".yaml"), "ifrs_rf", payoutMonths)
	}
	in := payoutRecords(t, filepath.Join(c.dir, "inforce", "spia.csv"))
	values := map[string]float64{}
	prior := map[string]payoutHand{}
	for k, p := range c.ps {
		n := monthsBetween(t, ir, p.Date) // months since initial recognition
		act := actualRows(t, p)
		us := units(t, p)
		if len(us) == 0 {
			t.Fatalf("%s: no group", p.Date)
		}
		seen := map[string]bool{}
		for _, u := range sortedUnits(us) {
			ids := us[u]["spia"]
			for _, id := range ids {
				if _, ok := in[id]; !ok || seen[id] {
					t.Errorf("%s: %s's record %s is not in the in-force file or is in two groups", p.Date, u, id)
				}
				seen[id] = true
			}
			// The locked-in curve: the current curve at initial recognition,
			// stored as a curve file at the close and rolled n months on
			// its own forward rates.
			_, ref := balance(t, p, u, "locked_in_curve")
			stored, date := c.curveSpots(t, ref, 0)
			if date != p.Date {
				t.Errorf("%s %s: the locked-in curve is dated %s", p.Date, u, date)
			}
			lockedAtIR := current[ir]
			locked := handRolled(lockedAtIR, n)
			for m := 1; m < min(len(stored), payoutMonths); m++ {
				if math.Abs(stored[m]-locked.spot(m)) > 1e-12 {
					t.Fatalf("%s %s: the locked-in curve's spot at month %d is %.15f, by hand %.15f", p.Date, u, m, stored[m], locked.spot(m))
				}
			}
			a := closingAggregate(t, c, k, "ifrs17/base/unit="+u, "spia")
			h := payoutHand{agg: a, locked: locked}
			h.cur = handPayoutPV(t, a, handFlat(current[p.Date]).d)
			h.lock = handPayoutPV(t, a, locked.d)
			for _, part := range []string{"premiums", "claims", "investment_component", "expenses", "acquisition", "fcf_pv", "cu_future"} {
				if got := scalar(t, p, "ifrs17/fcf_current/unit="+u+"/"+part); !nearRel(got, h.cur[part]) {
					t.Errorf("%s %s: %s at the current curve %.6f, by hand %.6f", p.Date, u, part, got, h.cur[part])
				}
				if got := scalar(t, p, "ifrs17/fcf_locked/unit="+u+"/"+part); !nearRel(got, h.lock[part]) {
					t.Errorf("%s %s: %s at the locked-in curve %.6f, by hand %.6f", p.Date, u, part, got, h.lock[part])
				}
			}
			// The risk adjustment: the stresses' losses at the current
			// curve, the blank combination (lapse and expense stresses not
			// run: their shocks are blank).
			loss := map[string]float64{}
			for _, s := range []string{"mortality_up", "longevity"} {
				sa := closingAggregate(t, c, k, "ifrs17/stressed/stress="+s+"/unit="+u, "spia")
				loss[s] = math.Max(0, handPayoutPV(t, sa, handFlat(current[p.Date]).d)["fcf_pv"]-h.cur["fcf_pv"])
			}
			h.ra = math.Max(loss["mortality_up"], loss["longevity"])
			if got := scalar(t, p, "ifrs17/ra/unit="+u); !nearRel(got, h.ra) {
				t.Errorf("%s %s: risk adjustment %.6f, by hand %.6f (mortality %.6f, longevity %.6f)", p.Date, u, got, h.ra, loss["mortality_up"], loss["longevity"])
			}
			if h.ra <= 0 {
				t.Errorf("%s %s: no risk adjustment: the test does not exercise it", p.Date, u)
			}
			it := csmItems(t, p, u)
			if k == 0 {
				// Initial recognition: the cash before the close of the
				// records issued in the period, from the in-force file's
				// premiums paid and the actuals file's rows (the group takes
				// at most the line's rows).
				groupPaid, linePaid := 0.0, 0.0
				for id, r := range in {
					if r.issued >= "2026-01-01" {
						linePaid += r.paid
						if slices.Contains(ids, id) {
							groupPaid += r.paid
						}
					}
				}
				p0 := groupPaid / math.Max(act["spia|premiums"], linePaid) *
					(act["spia|premiums"] - act["spia|acquisition"] - act["spia|claims"] - act["spia|expenses"])
				x := h.lock["fcf_pv"] + h.ra - p0
				want := map[string]float64{"csm": math.Max(0, -x), "loss_component": math.Max(0, x), "new": -x, "loss_on_onerous": math.Max(0, x)}
				for _, part := range compile.IFRS17CSMRollParts {
					if !csmNear(it[part], want[part]) {
						t.Errorf("%s %s at initial recognition: %s %.6f, by hand %.6f (F %.6f, R %.6f, cash before %.6f)", p.Date, u, part, it[part], want[part], h.lock["fcf_pv"], h.ra, p0)
					}
				}
				if want["csm"] <= 0 {
					t.Errorf("%s %s: no CSM at initial recognition: the roll-forward is not exercised", p.Date, u)
				}
			} else {
				ph, ok := prior[u]
				if !ok {
					t.Fatalf("%s %s: not at the prior close", p.Date, u)
				}
				open := csmItems(t, c.ps[k-1], u)
				m := monthsBetween(t, c.ps[k-1].Date, p.Date)
				// Accretion at the opening locked-in curve over the months
				// between the closes.
				acc := open["csm"] * (1/ph.locked.d(m, 0) - 1)
				if !csmNear(it["accretion"], acc) {
					t.Errorf("%s %s: accretion %.6f, by hand %.6f", p.Date, u, it["accretion"], acc)
				}
				// The release by the payment in force: the coverage units of
				// the months between the closes as the prior close expected
				// them, undiscounted (as the close counts them, its monthly
				// path), against those and the units to come, discounted at
				// the close's locked-in curve (an open question in the IF5
				// report: the units provided are not discounted).
				provided := 0.0
				for t := range m {
					provided += ph.agg.AnnuityPayments[t]
				}
				before := open["csm"] + acc + it["new"] + it["model_setup"] + it["experience"] + it["non_economic"] +
					it["premium_experience"] + it["investment_component_experience"] - it["lc_reversal"] + it["loss_on_onerous"]
				before = math.Max(0, before)
				release := before * provided / (provided + h.lock["cu_future"])
				if !csmNear(it["release"], release) {
					t.Errorf("%s %s: release %.6f, by hand %.6f (units provided %.4f, to come %.4f)", p.Date, u, it["release"], release, provided, h.lock["cu_future"])
				}
				if release <= 0 {
					t.Errorf("%s %s: no release: the test does not exercise it", p.Date, u)
				}
				// Opening plus the items is the closing, to the cent; the
				// opening is the prior close's closing.
				for _, bal := range []string{"csm", "loss_component"} {
					sum := open[bal]
					for _, part := range compile.IFRS17CSMRollParts[2:] {
						sum += payoutSign(bal, part) * it[part]
					}
					if !csmNear(sum, it[bal]) {
						t.Errorf("%s %s: the prior close's %s %.6f plus the items %.6f is not the closing %.6f", p.Date, u, bal, open[bal], sum-open[bal], it[bal])
					}
				}
			}
			prior[u] = h
			for col, v := range ifrsGroupRows(t, p)[u] {
				values[p.Date+"."+u+"."+col] = v
			}
			values[p.Date+"."+u+".hand_fcf_current"] = h.cur["fcf_pv"]
			values[p.Date+"."+u+".hand_ra"] = h.ra
		}
		if len(seen) != len(in) {
			t.Errorf("%s: %d of the in-force file's %d records are in a group", p.Date, len(seen), len(in))
		}
		// The roll-forward's future-service items by hand from the rungs
		// (IF3a's hand calculation).
		c.handCSM(t, k)
	}
	// The statements by hand, the reconciliations of 100 and 101 closing,
	// every close signed and verified.
	checkHand(t, c, "insurance_revenue", "insurance_service_expenses", "insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci",
		"acquisition_recovery", "acquisition_unrecovered", "lc_allocation_ra")
	checkReconciliations(t, c)
	checkReconRows(t, c)
	verifyAll(t, c)
	for _, p := range c.ps {
		if s, err := p.Signed(); err != nil || s == "" {
			t.Errorf("%s: not signed: %v", p.Date, err)
		}
	}
	// The information: the payout annuity's line of what is not covered
	// once, the common line once, and no engine key.
	missing, err := compile.LoadIFRS17Missing(filepath.Join("..", "..", "regimes", "ifrs17", compile.IFRS17MissingFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range c.ps {
		info := closeInformation(t, p)
		for _, want := range []string{compile.IFRS17MissingLineText("spia", missing["spia"]), compile.IFRS17MissingCommonText(missing[compile.IFRS17MissingCommon])} {
			if n := countOf(info, want); n != 1 {
				t.Errorf("%s: %q said %d times", p.Date, want, n)
			}
		}
		for _, l := range info {
			if k := infoKey(l, "spia", "payout_co"); k != "" {
				t.Errorf("%s: %q names the engine key %s", p.Date, l, k)
			}
		}
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	checkFrozen(t, filepath.Join(repo, "testdata/reporting/ifrs17/payout/expected/values.yaml"), values,
		"# IF5 §1: the payout case's group at each close (ifrs17_groups.csv's columns and the hand present value and risk\n# adjustment), frozen by TestIFRS17PayoutAcceptance. Synthetic, unvetted, not IFRS 17 financial statements.\n")
}

// payoutMonths are the months the hand curves run to: the payout case's
// 45-year horizon and a year more.
const payoutMonths = 46 * 12

// payoutHand is a group's hand values at a close.
type payoutHand struct {
	agg       *projection.Aggregate
	locked    handDiscounts
	cur, lock map[string]float64
	ra        float64
}

// payoutRecord is an in-force record's issue date and premiums paid.
type payoutRecord struct {
	issued string
	paid   float64
}

// payoutRecords are the payout in-force file's records by id.
func payoutRecords(t *testing.T, path string) map[string]payoutRecord {
	t.Helper()
	out := map[string]payoutRecord{}
	for _, r := range csvRows(t, path) {
		out[r["id"]] = payoutRecord{r["issue_date"], num(t, r["premiums_paid"])}
	}
	if len(out) == 0 {
		t.Fatalf("%s: no records", path)
	}
	return out
}

// handCurve is a market file's curve's annual effective spots by month
// term, 0 to months, by hand: each quoted rate at its tenor's month, linear
// in the month between tenors, the first quote before the first tenor, the
// last held beyond the last, the spot at 0 that of month 1.
func handCurve(t *testing.T, path, name string, months int) []float64 {
	t.Helper()
	var f struct {
		Curves []struct {
			Name   string             `yaml:"name"`
			Values map[string]float64 `yaml:"values"`
		} `yaml:"curves"`
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	type point struct {
		m int
		r float64
	}
	var pts []point
	for _, cv := range f.Curves {
		if cv.Name != name {
			continue
		}
		for tenor, r := range cv.Values {
			n, err := strconv.Atoi(tenor[:len(tenor)-1])
			if err != nil {
				t.Fatalf("%s: tenor %q", path, tenor)
			}
			switch tenor[len(tenor)-1] {
			case 'm':
			case 'y':
				n *= 12
			default:
				t.Fatalf("%s: tenor %q", path, tenor)
			}
			pts = append(pts, point{n, r})
		}
	}
	if len(pts) == 0 {
		t.Fatalf("%s: no curve %s", path, name)
	}
	slices.SortFunc(pts, func(a, b point) int { return a.m - b.m })
	out := make([]float64, months+1)
	for m := 1; m <= months; m++ {
		switch {
		case m <= pts[0].m:
			out[m] = pts[0].r
		case m >= pts[len(pts)-1].m:
			out[m] = pts[len(pts)-1].r
		default:
			k := 1
			for pts[k].m < m {
				k++
			}
			w := float64(m-pts[k-1].m) / float64(pts[k].m-pts[k-1].m)
			out[m] = (1-w)*pts[k-1].r + w*pts[k].r
		}
	}
	out[0] = out[1]
	return out
}

// handDiscounts is a curve's discount factor at month m: D(m).
type handDiscounts func(m int) float64

// handFlat are the discount factors of spots held flat beyond the last:
// D(m) = (1 + s(m))^(−m/12).
func handFlat(spots []float64) handDiscounts {
	return func(m int) float64 { return math.Pow(1+spots[min(m, len(spots)-1)], -float64(m)/12) }
}

// handRolled is a curve seen n months on, on its own forward rates:
// D'(m) = D(m + n) ÷ D(n), D the spots' factors, beyond the last spot the
// last month's forward held.
func handRolled(spots []float64, n int) handDiscounts {
	last := len(spots) - 1
	D := func(m int) float64 {
		if m <= last {
			return math.Pow(1+spots[m], -float64(m)/12)
		}
		dl, dp := math.Pow(1+spots[last], -float64(last)/12), math.Pow(1+spots[last-1], -float64(last-1)/12)
		return dl * math.Pow(dl/dp, float64(m-last))
	}
	return func(m int) float64 { return D(m+n) / D(n) }
}

// d is the factor of a flow paid at τ in month t: D(t) × (D(t+1)/D(t))^τ.
func (D handDiscounts) d(t int, tau float64) float64 { return D(t) * math.Pow(D(t+1)/D(t), tau) }

// spot is the curve's annual effective spot at month m.
func (D handDiscounts) spot(m int) float64 { return math.Pow(D(m), -12/float64(m)) - 1 }

// handPayoutPV is a payout group's present values by component, by hand
// from its monthly columns at their timings: no premiums after the close
// but what the columns hold, the claims the death benefits, surrenders and
// annuity payments (no investment component: the product's blank), the
// expenses the maintenance, premium tax and commissions in full (shares of
// 1, the blanks), the coverage units the payment in force at the start of
// each month's factor. A payout annuity has no account value, loan, rider,
// dividend or endowment column.
func handPayoutPV(t *testing.T, a *projection.Aggregate, d func(int, float64) float64) map[string]float64 {
	t.Helper()
	if a.AV != nil || a.Loans != nil || a.Riders != nil || a.Par != nil || a.Endowment != nil {
		t.Fatal("the payout group has a column a payout annuity has none of")
	}
	tm := a.Timing
	out := map[string]float64{}
	for m := range a.Len() {
		maintenance := a.Expenses[m] - a.AcqExpenses[m] - a.PremiumTax[m]
		out["premiums"] += a.Premiums[m] * d(m, tm.Premiums)
		out["claims"] += a.DeathBenefits[m]*d(m, tm.DeathBenefits) + a.Surrenders[m]*d(m, tm.Surrenders) +
			a.AnnuityPayments[m]*d(m, tm.AnnuityPayments) + a.AnnuitizationAV[m]*d(m, tm.Annuitizations)
		year1 := a.NetCommissionsYear1(m) // policy year 1 commission: acquisition (IP1 §3)
		out["expenses"] += maintenance*d(m, tm.Maintenance) + a.PremiumTax[m]*d(m, tm.PremiumTax) + (a.NetCommissions(m)-year1)*d(m, tm.Commissions)
		out["acquisition"] += a.AcqExpenses[m]*d(m, tm.Acquisition) + year1*d(m, tm.Commissions)
		out["cu_future"] += a.AnnuityPayments[m] * d(m, 0)
	}
	if h, last := a.Horizon, a.Len()-1; h.Paid != 0 || h.Cash != 0 {
		out["claims"] += (h.Paid + h.Cash) * (d(last, 1) - d(last, tm.Surrenders))
	}
	out["fcf_pv"] = out["claims"] + out["expenses"] + out["acquisition"] - out["premiums"]
	return out
}

// closingAggregate is a line's projection in a node of close k at its
// closing: the close's own node at a first close, else the last rung of
// the analysis of change that projected it.
func closingAggregate(t *testing.T, c *csmChain, k int, node, line string) *projection.Aggregate {
	t.Helper()
	ids := []string{node}
	for _, r := range []string{"economic", "non_economic", "experience_asset", "experience_liability", "new_business", "expected", "model_setup"} {
		ids = append(ids, "aoc/ifrs17/"+r+"/"+node)
	}
	for _, id := range ids {
		out, ok := c.runs[k].Report.Output(id)
		if !ok {
			continue
		}
		if r, ok := out.(*compile.Result); ok && len(r.Lines[line]) == 1 {
			return r.Lines[line][0].Total()
		}
	}
	t.Fatalf("close %s: no projection of %s in %s", c.ps[k].Date, line, node)
	return nil
}

// payoutSign is how a roll-forward item moves a balance: the CSM's items
// add, but the loss component's (lc_reversal, lc_allocation) and the
// release subtract; the loss component takes only its own items.
func payoutSign(bal, part string) float64 {
	csm := map[string]float64{"new": 1, "accretion": 1, "model_setup": 1, "experience": 1, "non_economic": 1, "premium_experience": 1,
		"investment_component_experience": 1, "lc_reversal": -1, "loss_on_onerous": 1, "release": -1}
	lc := map[string]float64{"loss_on_onerous": 1, "lc_reversal": -1, "lc_allocation": -1}
	if bal == "csm" {
		return csm[part]
	}
	return lc[part]
}

// nearRel is agreement to 1e-9 relative (a cent floor for amounts near 0).
func nearRel(a, b float64) bool { return math.Abs(a-b) <= math.Max(1e-6, 1e-9*math.Abs(b)) }

// countOf is how many times s is in list.
func countOf(list []string, s string) int {
	n := 0
	for _, l := range list {
		if l == s {
			n++
		}
	}
	return n
}

// infoEngineKey is a dotted or underscored word (an engine key's shape).
var infoEngineKey = regexp.MustCompile(`[A-Za-z0-9]+(?:[._][A-Za-z0-9]+)+`)

// infoKey is the first engine key an information line names, the user's
// own names (lines, entities, blocks, groups), file names and decimals
// aside; "" for none.
func infoKey(line string, names ...string) string {
	rest := regexp.MustCompile(`\S+\.(?:yaml|csv|txt)\b|\b\d[\d,]*\.\d+\b`).ReplaceAllString(line, "")
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	for _, n := range names {
		rest = strings.ReplaceAll(rest, n, "")
	}
	return infoEngineKey.FindString(rest)
}
