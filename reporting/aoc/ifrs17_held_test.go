package aoc

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The IF6a tests: reinsurance contracts held, on the mixed fixture's
// coinsured term deal (term_coins: 50% coinsurance, coins_term_50; one of
// its underlying groups onerous at initial recognition). The payout case
// has no treaty: nothing in it cedes, so it has no held group (its
// frozen information files carry no held line). Every expected value is
// worked by hand from the ceded columns of the underlying groups' own
// projections (the aggregates' ByTreaty), the market files' quoted curves
// and what a close writes; no test calls the held measurement.

const heldLine = "term_coins"

// heldUnit is the close's one group of reinsurance contracts held and the
// records of its lines.
func heldUnit(t *testing.T, p *period.Period) (string, map[string][]string) {
	t.Helper()
	hs := heldUnits(t, p)
	if len(hs) != 1 {
		t.Fatalf("%s: %d groups of reinsurance contracts held %v, want 1", p.Date, len(hs), sortedUnits(hs))
	}
	for u, lines := range hs {
		return u, lines
	}
	return "", nil
}

// underlyingOf are the close's groups of contracts issued holding records
// of the line.
func underlyingOf(t *testing.T, p *period.Period, line string) []string {
	t.Helper()
	var out []string
	for _, u := range sortedUnits(units(t, p)) {
		if len(units(t, p)[u][line]) > 0 {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s: no group holds records of %s", p.Date, line)
	}
	return out
}

// heldPV is a held group's part over one underlying group's projection,
// by hand: its present values by component, the recoveries before
// non-performance and the share of the gross claims they are, and the
// coverage units of its first months, undiscounted.
type heldPV struct {
	pv        map[string]float64
	recovered float64
	share     float64
	unitPath  []float64
}

// coinsTreaty is the fixture's coinsurance of the coinsured term deal.
const coinsTreaty = "coins_term_50"

// heldHand is one treaty's cash flows with the reinsurer in a term line's
// projection (shares of 1, no investment component), by hand from the
// treaty's ceded columns at their timings:
//
//   - the premiums paid to the reinsurer: the ceded premiums and the YRT
//     premiums at the premiums' timing, the initial premium at the start;
//   - the claims recovered: the ceded death benefits and rider claims at
//     the death benefits' timing, the ceded surrenders at theirs (and the
//     coinsurance's share of the lapse at the horizon, at the end of the
//     last month), less the non-performance share np;
//   - the other amounts from the reinsurer: the allowances at the
//     premiums' timing, the modco adjustment and the recapture payment at
//     the end of the month, the ceding commission at the start;
//   - the coverage units, the underlying units ceded, cu the line's gross
//     units (death_benefit: the death benefit in force, the policies in
//     force times their death benefit; policies: the policies in force): a YRT treaty's, each
//     month's gross units times its ceded amount at risk over the amount at
//     risk; a coinsurance's the gross units times its recoveries' share of
//     the gross claims' present value (before non-performance).
func heldHand(t *testing.T, a *projection.Aggregate, d func(int, float64) float64, np float64, treaty, cu string) heldPV {
	t.Helper()
	if a.AV != nil || a.Par != nil || a.Endowment != nil || a.Loans != nil {
		t.Fatal("the term line has a column a term product has none of")
	}
	at := func(xs []float64, m int) float64 {
		if m < len(xs) {
			return xs[m]
		}
		return 0
	}
	tm := a.Timing
	n := a.Len()
	paths := min(n, 12)
	grossClaims := 0.0
	grossUnits, units := 0.0, make([]float64, n)
	for m := range n {
		riders := 0.0
		if a.Riders != nil {
			riders = a.Riders.Claims[m]
		}
		grossClaims += (a.DeathBenefits[m]+riders)*d(m, tm.DeathBenefits) + a.Surrenders[m]*d(m, tm.Surrenders) +
			a.AnnuityPayments[m]*d(m, tm.AnnuityPayments) + a.AnnuitizationAV[m]*d(m, tm.Annuitizations)
		switch cu {
		case "death_benefit":
			units[m] = a.DBInForce.DeathBenefitInForce[m]
		case "policies":
			units[m] = a.InForce[m]
		default:
			t.Fatalf("the hand calculation has no coverage units %s", cu)
		}
		grossUnits += units[m] * d(m, 0)
	}
	last := n - 1
	if h := a.Horizon; h.Paid != 0 || h.Cash != 0 {
		grossClaims += (h.Paid + h.Cash) * (d(last, 1) - d(last, tm.Surrenders))
	}
	out := heldPV{pv: map[string]float64{}, unitPath: make([]float64, paths)}
	coinsured, found := 0, false
	for _, ta := range a.ByTreaty {
		if ta.Form != reinsurance.YRT {
			coinsured++
		}
		if ta.Name != treaty {
			continue
		}
		found = true
		rec := 0.0
		for m := range n {
			rec += (at(ta.DeathBenefits, m)+at(ta.RiderClaims, m))*d(m, tm.DeathBenefits) + at(ta.Surrenders, m)*d(m, tm.Surrenders) +
				at(ta.AnnuityPayments, m)*d(m, tm.AnnuityPayments) + at(ta.Annuitizations, m)*d(m, tm.Annuitizations)
			out.pv["premiums"] += (at(ta.Premiums, m)+at(ta.YRTPremiums, m))*d(m, tm.Premiums) + at(ta.InitialPremium, m)*d(m, 0)
			out.pv["expenses"] += at(ta.Allowances, m)*d(m, tm.Premiums) + (at(ta.ModcoAdjustment, m)+at(ta.RecapturePayment, m))*d(m, 1) +
				at(ta.CedingCommission, m)*d(m, 0)
			if ta.Form == reinsurance.YRT {
				u := 0.0
				if aar := at(ta.AmountAtRisk, m); aar > 0 {
					u = units[m] * at(ta.NAR, m) / aar
				}
				out.pv["cu_future"] += u * d(m, 0)
				if m < paths {
					out.unitPath[m] += u
				}
			}
		}
		if ta.Form != reinsurance.YRT {
			rec += a.Horizon.CededPaid * (d(last, 1) - d(last, tm.Surrenders))
			share := rec / grossClaims
			out.pv["cu_future"] += share * grossUnits
			for m := range paths {
				out.unitPath[m] += share * units[m]
			}
		}
		out.recovered += rec
		out.pv["claims"] += (1 - np) * rec
	}
	if !found {
		t.Fatalf("the line's projection has no treaty %s", treaty)
	}
	if coinsured > 1 {
		t.Fatal("the hand calculation takes the horizon's ceded lapse for one coinsurance treaty")
	}
	out.share = out.recovered / grossClaims
	out.pv["outflows"] = out.pv["claims"] + out.pv["expenses"]
	out.pv["fcf_pv"] = out.pv["outflows"] - out.pv["premiums"]
	return out
}

// heldSum is heldHand of the coinsurance summed over the line's
// underlying groups at close k (their projections at the close), and each
// group's part.
func heldSum(t *testing.T, c *csmChain, k int, node string, d func(int, float64) float64, np float64) (map[string]float64, map[string]heldPV) {
	t.Helper()
	return heldSumOf(t, c, k, node, d, np, coinsTreaty, "death_benefit")
}

// heldSumOf is heldSum for a treaty on the gross units cu.
func heldSumOf(t *testing.T, c *csmChain, k int, node string, d func(int, float64) float64, np float64, treaty, cu string) (map[string]float64, map[string]heldPV) {
	t.Helper()
	total, by := map[string]float64{}, map[string]heldPV{}
	for _, u := range underlyingOf(t, c.ps[k], heldLine) {
		h := heldHand(t, closingAggregate(t, c, k, "ifrs17/"+node+"/unit="+u, heldLine), d, np, treaty, cu)
		for part, v := range h.pv {
			total[part] += v
		}
		by[u] = h
	}
	return total, by
}

// heldComponents are the parts of a held fulfillment cash flow step the
// hand calculation gives (the others 0: no investment component, no
// acquisition, no expenses not attributable, no loans).
var heldComponents = []string{"premiums", "claims", "investment_component", "expenses", "acquisition", "not_attributable", "loans", "outflows", "fcf_pv", "cu_future"}

// checkHeldFCF compares a held step's parts with the hand values.
func checkHeldFCF(t *testing.T, p *period.Period, node string, want map[string]float64) {
	t.Helper()
	for _, part := range heldComponents {
		if got := scalar(t, p, node+"/"+part); !nearRel(got, want[part]) {
			t.Errorf("%s %s: %s %.6f, by hand %.6f", p.Date, node, part, got, want[part])
		}
	}
	if got := scalar(t, p, node); !nearRel(got, want["fcf_pv"]) {
		t.Errorf("%s %s = %.6f, by hand %.6f", p.Date, node, got, want["fcf_pv"])
	}
}

// heldItems are the held group's CSM step values at the close by part.
func heldItems(t *testing.T, p *period.Period, unit string) map[string]float64 {
	t.Helper()
	id := "ifrs17/held_csm/unit=" + unit
	out := map[string]float64{compile.IFRS17CSMPart: scalar(t, p, id)}
	for _, part := range append(slices.Clone(compile.IFRS17CSMRollParts[1:]), compile.IFRS17LossRecovery) {
		out[part] = scalar(t, p, id+"/"+part)
	}
	return out
}

// marketCurve is the close's current curve (ifrs_rf), by hand from its
// market file's quotes.
func marketCurve(t *testing.T, c *csmChain, date string) []float64 {
	t.Helper()
	return handCurve(t, filepath.Join(c.dir, "market", date+".yaml"), "ifrs_rf", 16*12)
}

// heldRAHand is the held group's risk adjustment by hand: for each
// underlying group of the line, the larger of the mortality and longevity
// stresses' losses gross of the treaty less the larger of those net of it
// (the blank combination; the other stresses are not run), each loss the
// stressed present value's rise at the close's current curve, floored at 0.
func heldRAHand(t *testing.T, c *csmChain, k int, d func(int, float64) float64) (held float64, gross map[string]float64) {
	t.Helper()
	gross = map[string]float64{}
	for _, u := range underlyingOf(t, c.ps[k], heldLine) {
		a := closingAggregate(t, c, k, "ifrs17/base/unit="+u, heldLine)
		g0, h0 := handPayoutPV(t, a, d)["fcf_pv"], heldHand(t, a, d, 0, coinsTreaty, "death_benefit").pv["fcf_pv"]
		grossL, netL := 0.0, 0.0
		for _, s := range []string{"mortality_up", "longevity"} {
			sa := closingAggregate(t, c, k, "ifrs17/stressed/stress="+s+"/unit="+u, heldLine)
			dG := handPayoutPV(t, sa, d)["fcf_pv"] - g0
			dH := heldHand(t, sa, d, 0, coinsTreaty, "death_benefit").pv["fcf_pv"] - h0
			grossL, netL = math.Max(grossL, math.Max(0, dG)), math.Max(netL, math.Max(0, dG-dH))
		}
		gross[u] = grossL
		held += math.Max(0, grossL-netL)
	}
	return math.Max(0, held), gross
}

// TestIFRS17HeldHand: the held group's components, risk adjustment and
// CSM at initial recognition (the first close) and at the next close, by
// hand from the ceded columns.
func TestIFRS17HeldHand(t *testing.T) {
	c := mixedStatements(t)
	var lockedAtIR []float64
	for k := range 2 {
		p := c.ps[k]
		hu, lines := heldUnit(t, p)
		if want := "held/coins_term_50/2026/ifrs_co"; hu != want {
			t.Fatalf("%s: the held group is %s, want %s", p.Date, hu, want)
		}
		if len(lines) != 1 || len(lines[heldLine]) == 0 {
			t.Fatalf("%s: the held group's lines %v, want %s's records only", p.Date, slices.Sorted(func(yield func(string) bool) {
				for l := range lines {
					if !yield(l) {
						return
					}
				}
			}), heldLine)
		}
		cur := marketCurve(t, c, p.Date)
		if k == 0 {
			lockedAtIR = cur
		}
		var locked handDiscounts = handFlat(lockedAtIR)
		m := 0
		if k > 0 {
			m = monthsBetween(t, c.ps[0].Date, p.Date)
			locked = handRolled(lockedAtIR, m)
		}
		hc, byCur := heldSum(t, c, k, "base", handFlat(cur).d, 0)
		hl, _ := heldSum(t, c, k, "base", locked.d, 0)
		checkHeldFCF(t, p, "ifrs17/held_fcf_current/unit="+hu, hc)
		checkHeldFCF(t, p, "ifrs17/held_fcf_locked/unit="+hu, hl)
		if hc["claims"] <= 0 || hc["premiums"] <= 0 || hc["expenses"] <= 0 {
			t.Errorf("%s: recoveries %.2f, premiums paid %.2f, allowances %.2f: the test does not exercise them", p.Date, hc["claims"], hc["premiums"], hc["expenses"])
		}
		// The held lines' groups are each half recovered (50% coinsurance).
		for u, h := range byCur {
			if math.Abs(h.share-0.5) > 1e-9 {
				t.Errorf("%s %s: the recoveries are %.12f of the gross claims, want the quota share 0.5", p.Date, u, h.share)
			}
		}
		// The risk adjustment: the risk transferred.
		ra, gross := heldRAHand(t, c, k, handFlat(cur).d)
		for u, g := range gross {
			if got := scalar(t, p, "ifrs17/ra/unit="+u); !nearRel(got, g) {
				t.Errorf("%s %s: the underlying group's risk adjustment %.6f, by hand %.6f", p.Date, u, got, g)
			}
		}
		if got := scalar(t, p, "ifrs17/held_ra/unit="+hu); !nearRel(got, ra) {
			t.Errorf("%s %s: risk adjustment %.6f, by hand %.6f", p.Date, hu, got, ra)
		}
		if ra <= 0 {
			t.Errorf("%s %s: no risk adjustment: the test does not exercise it", p.Date, hu)
		}
		it := heldItems(t, p, hu)
		// What the underlying groups' losses give the held group: each
		// group's item times its recoveries' share of its gross claims at
		// the current curve.
		under := map[string]float64{}
		for _, u := range underlyingOf(t, p, heldLine) {
			ui := csmItems(t, p, u)
			s := byCur[u].share
			for _, part := range []string{"loss_on_onerous", "lc_reversal", "lc_allocation", "loss_component", "new"} {
				under[part] += s * ui[part]
			}
		}
		if k == 0 {
			// Initial recognition (65, 66A): no cash before the close of
			// its own; −(F + R) plus the loss recovered.
			x := hl["fcf_pv"] + ra
			want := map[string]float64{"new": -x, "loss_on_onerous": under["loss_on_onerous"], "csm": -x + under["loss_on_onerous"],
				compile.IFRS17LossRecovery: under["loss_on_onerous"], "accretion": 0, "release": 0}
			for part, w := range want {
				if !csmNear(it[part], w) {
					t.Errorf("%s %s at initial recognition: %s %.6f, by hand %.6f (F %.6f, R %.6f)", p.Date, hu, part, it[part], w, hl["fcf_pv"], ra)
				}
			}
			if under["loss_on_onerous"] <= 0 {
				t.Errorf("%s: no underlying loss: the loss-recovery component is not exercised", p.Date)
			}
			continue
		}
		// The next close: accretion at the opening locked-in curve (the
		// initial recognition curve) over the months between the closes;
		// the loss recovered and its reversal; the release by coverage
		// units (those of the period as the prior close expected them,
		// undiscounted, against those and the units to come at the
		// locked-in curve); no floor.
		open := heldItems(t, c.ps[k-1], hu)
		acc := open["csm"] * (1/handFlat(lockedAtIR).d(m, 0) - 1)
		if !csmNear(it["accretion"], acc) {
			t.Errorf("%s %s: accretion %.6f, by hand %.6f", p.Date, hu, it["accretion"], acc)
		}
		for _, part := range []string{"loss_on_onerous", "lc_reversal"} {
			if !csmNear(it[part], under[part]) {
				t.Errorf("%s %s: %s %.6f, by hand %.6f", p.Date, hu, part, it[part], under[part])
			}
		}
		_, priorBy := heldSum(t, c, k-1, "base", handFlat(lockedAtIR).d, 0)
		provided := 0.0
		for _, h := range priorBy {
			for i := range min(m, len(h.unitPath)) {
				provided += h.unitPath[i]
			}
		}
		before := open["csm"] + acc + it["new"] + it["model_setup"] + it["experience"] + it["non_economic"] + it["loss_on_onerous"] - it["lc_reversal"]
		release := before * provided / (provided + hl["cu_future"])
		if !csmNear(it["release"], release) {
			t.Errorf("%s %s: release %.6f, by hand %.6f (units provided %.4f, to come %.4f)", p.Date, hu, it["release"], release, provided, hl["cu_future"])
		}
		if !csmNear(it["csm"], before-release) {
			t.Errorf("%s %s: closing CSM %.6f, by hand %.6f", p.Date, hu, it["csm"], before-release)
		}
		// The loss-recovery component: the opening plus the loss recovered
		// less its reversal and allocation, never above the underlying
		// loss components' recoverable part.
		lr := open[compile.IFRS17LossRecovery] + under["loss_on_onerous"] - under["lc_reversal"]
		closing := math.Min(math.Max(0, lr-under["lc_allocation"]), math.Max(0, under["loss_component"]))
		if !csmNear(it[compile.IFRS17LossRecovery], closing) || !csmNear(it["lc_allocation"], lr-closing) {
			t.Errorf("%s %s: loss-recovery component %.6f (allocation %.6f), by hand %.6f (%.6f)", p.Date, hu, it[compile.IFRS17LossRecovery], it["lc_allocation"], closing, lr-closing)
		}
		// The balances the next close opens with.
		for name, want := range map[string]float64{compile.IFRS17HeldCSMBalance: it["csm"], compile.IFRS17LossRecovery: it[compile.IFRS17LossRecovery]} {
			if got, _ := balance(t, p, hu, name); !csmNear(got, want) {
				t.Errorf("%s %s: balance %s %.6f, the step's %.6f", p.Date, hu, name, got, want)
			}
		}
	}
}

// TestIFRS17LossRecovery: the onerous underlying group's loss at initial
// recognition gives a loss-recovery component of the loss times 50% (the
// coinsurance's recovery share is its quota share), and at each later
// close it is half the underlying loss components: it falls as they do.
func TestIFRS17LossRecovery(t *testing.T) {
	c := mixedStatements(t)
	fell := false
	prev := 0.0
	for k, p := range c.ps {
		hu, _ := heldUnit(t, p)
		lc, loss := 0.0, 0.0
		for _, u := range underlyingOf(t, p, heldLine) {
			it := csmItems(t, p, u)
			lc += it["loss_component"]
			if k == 0 {
				loss += it["loss_on_onerous"]
			}
		}
		got := heldItems(t, p, hu)[compile.IFRS17LossRecovery]
		if k == 0 {
			if loss <= 0 {
				t.Fatalf("%s: no underlying group of %s is onerous", p.Date, heldLine)
			}
			if !csmNear(got, 0.5*loss) {
				t.Errorf("%s: loss-recovery component %.6f, want half the underlying loss %.6f", p.Date, got, 0.5*loss)
			}
		}
		if !csmNear(got, 0.5*lc) {
			t.Errorf("%s: loss-recovery component %.6f, want half the underlying loss components %.6f", p.Date, got, 0.5*lc)
		}
		if k > 0 && got < prev-0.005 {
			fell = true
		}
		prev = got
	}
	if !fell {
		t.Error("the loss-recovery component never falls: the test does not exercise it")
	}
}

// TestIFRS17HeldSharesLCF: the held groups are measured from the
// underlying groups' own projections: every projection a close runs is a
// step of the contracts issued (no held step projects), and the held
// steps' projections are the underlying groups' base and stressed runs of
// the held lines.
func TestIFRS17HeldSharesLCF(t *testing.T) {
	c := mixedStatements(t)
	for k, p := range c.ps {
		rep := c.runs[k].Report
		projected := map[string]bool{}
		for _, n := range rep.Nodes {
			out, ok := rep.Output(n.ID)
			if !ok {
				continue
			}
			if r, ok := out.(*compile.Result); ok && len(r.Lines) > 0 {
				projected[n.ID] = true
				if strings.Contains(n.ID, "held") || strings.Contains(n.ID, "/ceded") {
					t.Errorf("%s: %s projects: a held step runs its own projection", p.Date, n.ID)
				}
			}
		}
		hu, _ := heldUnit(t, p)
		// Every projection the held steps read, through the collector.
		reached := map[string]bool{}
		var walk func(id string)
		walk = func(id string) {
			for _, d := range rep.Dependencies(id) {
				if reached[d] {
					continue
				}
				reached[d] = true
				if !projected[d] {
					walk(d)
				}
			}
		}
		for _, step := range []string{"held_fcf_current", "held_fcf_locked", "held_ra", "held_csm"} {
			walk("ifrs17/" + step + "/unit=" + hu)
		}
		var read []string
		for id := range reached {
			if projected[id] {
				read = append(read, id)
			}
		}
		slices.Sort(read)
		want := map[string]bool{}
		for _, u := range underlyingOf(t, p, heldLine) {
			n, ok := rep.Node("ifrs17/base/unit=" + u) // the node, under the name it runs by
			if !ok {
				t.Fatalf("%s: no projection of %s", p.Date, u)
			}
			want[n.ID] = true
		}
		for _, id := range read {
			ok := false
			for _, u := range sortedUnits(units(t, p)) {
				if strings.HasSuffix(id, "/unit="+u) && (strings.Contains(id, "ifrs17/base/") || strings.Contains(id, "ifrs17/stressed/")) {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s: the held steps read the projection %s, not an underlying group's", p.Date, id)
			}
			delete(want, id)
		}
		for id := range want {
			t.Errorf("%s: the held steps do not read the underlying group's projection %s", p.Date, id)
		}
	}
}

// withTreatyFacts gives the valuation file treaty facts under ifrs17:.
func withTreatyFacts(facts string) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "ifrs17:\n  lines:\n", "ifrs17:\n  treaties:\n"+facts+"  lines:\n")
	}
}

// TestIFRS17NonPerformance: a 2% non-performance rate on the treaty lowers
// the held group's fulfillment cash flows by 2% of the recoveries' present
// value, and nothing of the contracts issued moves.
func TestIFRS17NonPerformance(t *testing.T) {
	base := mixedStatements(t)
	c := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
		ociSPIA(t, dir)
		withShocks(t, dir)
		withTreatyFacts("    coins_term_50: {non_performance: 0.02}\n")(t, dir)
	})
	p := c.close(t, csmClose{date: csmD1})
	p0 := base.ps[0]
	hu, _ := heldUnit(t, p)
	for _, step := range []string{"held_fcf_current", "held_fcf_locked"} {
		id := "ifrs17/" + step + "/unit=" + hu
		recoveries := scalar(t, p0, id+"/claims")
		if got, want := scalar(t, p, id), scalar(t, p0, id)-0.02*recoveries; !nearRel(got, want) {
			t.Errorf("%s with 2%% non-performance %.6f, want %.6f less 2%% of the recoveries %.6f", step, got, scalar(t, p0, id), recoveries)
		}
		if got := scalar(t, p, id+"/claims"); !nearRel(got, 0.98*recoveries) {
			t.Errorf("%s's recoveries with 2%% non-performance %.6f, want 98%% of %.6f", step, got, recoveries)
		}
		for _, part := range []string{"premiums", "expenses", "cu_future"} {
			if got, want := scalar(t, p, id+"/"+part), scalar(t, p0, id+"/"+part); !nearRel(got, want) {
				t.Errorf("%s's %s moved with the non-performance: %.6f, was %.6f", step, part, got, want)
			}
		}
	}
	// The held group's lines' measurement is by hand too.
	hc, _ := heldSum(t, c, 0, "base", handFlat(marketCurve(t, c, csmD1)).d, 0.02)
	checkHeldFCF(t, p, "ifrs17/held_fcf_current/unit="+hu, hc)
	for _, u := range sortedUnits(units(t, p)) {
		for _, step := range []string{"fcf_current", "ra", "csm"} {
			if got, want := scalar(t, p, "ifrs17/"+step+"/unit="+u), scalar(t, p0, "ifrs17/"+step+"/unit="+u); got != want {
				t.Errorf("%s of %s moved with the treaty's non-performance: %.6f, was %.6f", step, u, got, want)
			}
		}
	}
}

// yrtTreaty is a made-up 50% YRT treaty on the coinsured term deal's line
// in place of its coinsurance.
const yrtTreaty = `# TEST FIXTURE (IF6a): a made-up 50% YRT treaty of the coinsured term deal.
format_version: 2
treaties:
  - name: yrt_term_50
    form: yrt
    quota_share: 0.50
    nar_basis: death_benefit
    rates:
      table: yrt_rates_made_up.csv
      scalar: 1.00
`

// withYRTRates copies the made-up YRT rate table beside the model's
// treaty files.
func withYRTRates(t *testing.T, dir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "yrt_rates_made_up.csv"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "reinsurance", "yrt_rates_made_up.csv"), string(raw))
}

// withLineUnits gives the coinsured term line the coverage units cu in the
// valuation file.
func withLineUnits(cu string) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "ifrs17:\n  lines:\n", "ifrs17:\n  lines:\n    "+heldLine+": {coverage_units: "+cu+"}\n")
	}
}

// TestIFRS17HeldYRT: a YRT treaty on the same block, the line's coverage
// units the policies in force (not the death benefit, so the ceded amount
// at risk alone is not the units ceded): the held group's coverage units
// are each month's underlying units times the ceded amount at risk over
// the amount at risk (discounted at the curve; the path undiscounted), its
// premiums the YRT premiums and its recoveries the ceded death benefits,
// by hand.
func TestIFRS17HeldYRT(t *testing.T) {
	c := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "reinsurance", "yrt_50.yaml"), yrtTreaty)
		withYRTRates(t, dir)
		replaceIn(t, filepath.Join(dir, "projection.yaml"), "reinsurance: reinsurance/coins_50.yaml", "reinsurance: reinsurance/yrt_50.yaml")
		withLineUnits("policies")(t, dir)
	})
	p := c.close(t, csmClose{date: csmD1})
	hu, _ := heldUnit(t, p)
	if want := "held/yrt_term_50/2026/ifrs_co"; hu != want {
		t.Fatalf("the held group is %s, want %s", hu, want)
	}
	cur := marketCurve(t, c, csmD1)
	hc, by := heldSumOf(t, c, 0, "base", handFlat(cur).d, 0, "yrt_term_50", "policies")
	id := "ifrs17/held_fcf_current/unit=" + hu
	checkHeldFCF(t, p, id, hc)
	nar := 0.0
	cededNAR := make([]float64, 12) // the reading the units are not: the ceded amount at risk itself
	for _, u := range underlyingOf(t, p, heldLine) {
		a := closingAggregate(t, c, 0, "ifrs17/base/unit="+u, heldLine)
		if len(a.ByTreaty) != 1 || a.ByTreaty[0].Form != reinsurance.YRT {
			t.Fatalf("%s: the line's treaties are not the one YRT treaty", u)
		}
		nar += a.ByTreaty[0].NAR[0]
		for m := range cededNAR {
			cededNAR[m] += a.ByTreaty[0].NAR[m]
		}
	}
	if nar <= 0 || hc["premiums"] <= 0 || hc["claims"] <= 0 || hc["cu_future"] <= 0 {
		t.Fatalf("ceded amount at risk %.2f, YRT premiums %.2f, recoveries %.2f, units %.2f: the test does not exercise them", nar, hc["premiums"], hc["claims"], hc["cu_future"])
	}
	// The coverage units' path: each of the first 12 months' policies in
	// force times the ceded amount at risk over the amount at risk,
	// undiscounted (month 0 the close); far from the ceded amount at risk.
	got := path(t, p, id+"/cu_future")
	for m := range 12 {
		want := 0.0
		for _, h := range by {
			want += h.unitPath[m]
		}
		if !nearRel(got[m+1], want) {
			t.Errorf("coverage units month %d: %.6f, want the policies times the ceded share of the amount at risk %.6f", m+1, got[m+1], want)
		}
		if nearRel(got[m+1], cededNAR[m]) {
			t.Errorf("coverage units month %d: %.6f is the ceded amount at risk: the case does not tell the readings apart", m+1, got[m+1])
		}
	}
	if got := scalar(t, p, "ifrs17/held_ra/unit="+hu); got < 0 {
		t.Errorf("the YRT group's risk adjustment %.6f is negative", got)
	}
}

// yrtLater is the coinsured term deal's treaty file with a made-up 30%
// YRT treaty on the line beside the coinsurance, effective a year after
// the first close.
const yrtLater = `# TEST FIXTURE (IF6a): the coinsurance of the coinsured term deal and a
# made-up 30% YRT treaty on the same line taking effect a year later.
format_version: 2
treaties:
  - name: coins_term_50
    form: coinsurance
    quota_share: 0.50
    allowance_pct_of_premium_by_policy_year: [0.60, 0.05]
  - name: yrt_term_30
    form: yrt
    quota_share: 0.30
    nar_basis: death_benefit
    applies_to_retained: true
    effective: 2027-02-01
    rates:
      table: yrt_rates_made_up.csv
      scalar: 1.00
`

// TestIFRS17HeldPerTreaty: one group of reinsurance contracts held per
// treaty. A YRT treaty added at the second close beside the line's
// coinsurance, effective a year after the first close, forms its own group
// (its cohort the fiscal year of its effective date) and the coinsurance's
// group keeps its label and records; every record of the line is a member
// of both, the close runs, and each group's measurement is its own
// treaty's by hand (the YRT's units its ceded amount at risk's share of the
// underlying units, the coinsurance's its share of the claims: not added
// together).
func TestIFRS17HeldPerTreaty(t *testing.T) {
	c := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
		ociSPIA(t, dir)
		withShocks(t, dir)
		withYRTRates(t, dir)
	})
	p0 := c.close(t, csmClose{date: csmD1})
	coinsGroup := "held/coins_term_50/2026/ifrs_co"
	first := heldUnits(t, p0)
	if len(first) != 1 || first[coinsGroup] == nil {
		t.Fatalf("%s: groups of reinsurance contracts held %v, want %s", p0.Date, sortedUnits(first), coinsGroup)
	}
	p := c.close(t, csmClose{date: csmD2, edit: func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "reinsurance", "coins_50.yaml"), yrtLater)
	}})
	yrtGroup := "held/yrt_term_30/2027/ifrs_co"
	hs := heldUnits(t, p)
	if got := sortedUnits(hs); !slices.Equal(got, []string{coinsGroup, yrtGroup}) {
		t.Fatalf("%s: groups of reinsurance contracts held %v, want %s and %s", p.Date, got, coinsGroup, yrtGroup)
	}
	ids := func(u, treaty string) []string {
		var out []string
		for _, id := range hs[u][heldLine] {
			rec, tr, ok := strings.Cut(id, "@")
			if !ok || tr != treaty {
				t.Errorf("%s: %s's member %s is not a record of %s", p.Date, u, id, treaty)
			}
			out = append(out, rec)
		}
		slices.Sort(out)
		return out
	}
	coinsRecs, yrtRecs := ids(coinsGroup, coinsTreaty), ids(yrtGroup, "yrt_term_30")
	var firstRecs []string
	for _, id := range first[coinsGroup][heldLine] {
		rec, _, _ := strings.Cut(id, "@")
		firstRecs = append(firstRecs, rec)
	}
	slices.Sort(firstRecs)
	if !slices.Equal(coinsRecs, firstRecs) || !slices.Equal(yrtRecs, coinsRecs) || len(coinsRecs) == 0 {
		t.Errorf("%s: the coinsurance's group has %d records (%d at the first close), the YRT's %d: want the line's records in both", p.Date, len(coinsRecs), len(firstRecs), len(yrtRecs))
	}
	cur := marketCurve(t, c, p.Date)
	for _, g := range []struct{ unit, treaty string }{{coinsGroup, coinsTreaty}, {yrtGroup, "yrt_term_30"}} {
		hc, _ := heldSumOf(t, c, 1, "base", handFlat(cur).d, 0, g.treaty, "death_benefit")
		checkHeldFCF(t, p, "ifrs17/held_fcf_current/unit="+g.unit, hc)
		if hc["cu_future"] <= 0 || hc["claims"] <= 0 {
			t.Errorf("%s %s: units %.2f, recoveries %.2f: the test does not exercise them", p.Date, g.unit, hc["cu_future"], hc["claims"])
		}
		for _, step := range []string{"held_ra", "held_csm"} {
			scalar(t, p, "ifrs17/"+step+"/unit="+g.unit) // valued, not "not computed"
		}
	}
	// The YRT cedes nothing before its effective date: its first months'
	// units are 0, its later ones not.
	yp := path(t, p, "ifrs17/held_fcf_current/unit="+yrtGroup+"/cu_future")
	if yp[1] != 0 || yp[len(yp)-1] <= 0 {
		t.Errorf("%s: the YRT group's units path %v: want 0 before its effective date and more after", p.Date, yp)
	}
}

// heldRecon are the close's treaty's reconciliation rows of reinsurance
// held by table and row.
func heldRecon(t *testing.T, p *period.Period) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17ReconciliationFile)) {
		if r["coverage"] == compile.IFRS17CoverageHeld && r["level"] == compile.IFRS17LevelTreaty {
			out[r["table"]+"|"+r["row"]] = r
		}
	}
	return out
}

// issuedLines are a close's file's lines that are not reinsurance held's
// (col names the column that says so, held the value), the header kept.
func issuedLines(t *testing.T, path, col, held string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	idx := -1
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(l, "#") || l == "" {
			out = append(out, l)
			continue
		}
		cells := strings.Split(l, ",")
		if idx < 0 {
			idx = slices.Index(cells, col)
			if idx < 0 {
				t.Fatalf("%s has no column %s", path, col)
			}
			out = append(out, l)
			continue
		}
		if idx < len(cells) && cells[idx] == held {
			continue
		}
		out = append(out, l)
	}
	return out
}

// TestIFRS17ReinsuranceResult: the held portfolio's statement row (the
// reinsurance result, one net amount: no revenue or expenses of its own)
// and its reconciliation rows by hand at every close; and the rows of the
// contracts issued in every IF4 file are those of the same closes with no
// treaty on the line.
func TestIFRS17ReinsuranceResult(t *testing.T) {
	c := mixedStatements(t)
	const onerousRow = "Recoveries of losses on onerous underlying contracts and their reversals"
	for k, p := range c.ps {
		hu, _ := heldUnit(t, p)
		it := heldItems(t, p, hu)
		var row map[string]string
		for _, r := range csvRows(t, filepath.Join(p.Dir, compile.IFRS17StatementFile)) {
			if r["row"] == compile.IFRS17LevelTreaty && r["coverage"] == compile.IFRS17CoverageHeld {
				if row != nil {
					t.Fatalf("%s: more than one held portfolio row", p.Date)
				}
				row = r
			}
		}
		if row == nil {
			t.Fatalf("%s: no held portfolio row in the statement", p.Date)
		}
		if row["block"] != "coins_term_50" || row["insurance_revenue"] != "" || row["insurance_service_expenses"] != "" {
			t.Errorf("%s: the held row %v: want the treaty's portfolio, no revenue and no expenses", p.Date, row)
		}
		// The reinsurance result: at initial recognition the loss
		// recovered; later (no actuals for the held group: the expected
		// amounts are taken as received, so they cancel) the loss
		// recovered less its reversal, less the risk adjustment's release
		// (the risk expired and the other changes of the period not
		// adjusting the CSM: the expected, experience asset and economic
		// rungs' changes) and the CSM recognized.
		want := it["loss_on_onerous"]
		if k > 0 {
			mv := moves(t, p)
			raChange := -mv[hu+"|held_ra|expected"] - mv[hu+"|held_ra|experience_asset"] - mv[hu+"|held_ra|economic"]
			want = it["loss_on_onerous"] - it["lc_reversal"] - raChange - it["release"]
			if it["release"] == 0 {
				t.Errorf("%s: no CSM recognized: the test does not exercise it", p.Date)
			}
		}
		if got := num(t, row["insurance_service_result"]); !csmNear(got, want) {
			t.Errorf("%s: the reinsurance result %.6f, by hand %.6f", p.Date, got, want)
		}
		// The asset for remaining coverage is shown in the liabilities'
		// sign: −(F + R + CSM) at current rates.
		lrc := scalar(t, p, "ifrs17/held_fcf_current/unit="+hu) + scalar(t, p, "ifrs17/held_ra/unit="+hu) + it["csm"]
		if got := num(t, row["liability_for_remaining_coverage"]); !csmNear(got, -lrc) {
			t.Errorf("%s: the held row's remaining coverage %.6f, want −%.6f", p.Date, got, lrc)
		}
		if got := num(t, row["insurance_contract_assets"]) - num(t, row["insurance_contract_liabilities"]); !csmNear(got, lrc) {
			t.Errorf("%s: the held row's assets less liabilities %.6f, want the asset %.6f", p.Date, got, lrc)
		}
		// The reconciliations: the loss recovered on its own row, the
		// closing balances the held group's, the sign line.
		rec := heldRecon(t, p)
		if r, ok := rec[compile.IFRS17Reconcile100+"|"+onerousRow]; !ok || !csmNear(num(t, r["loss_component"]), it["loss_on_onerous"]-it["lc_reversal"]) {
			t.Errorf("%s: the held reconciliation's loss recovered %v, want %.6f", p.Date, r, it["loss_on_onerous"]-it["lc_reversal"])
		}
		r := rec[compile.IFRS17Reconcile101+"|"+compile.RowClosing]
		for col, want := range map[string]float64{"pv_future_cash_flows": scalar(t, p, "ifrs17/held_fcf_current/unit="+hu),
			"risk_adjustment": scalar(t, p, "ifrs17/held_ra/unit="+hu), "csm": it["csm"]} {
			if got := num(t, r[col]); !csmNear(got, want) {
				t.Errorf("%s: the held reconciliation's closing %s %.6f, want %.6f", p.Date, col, got, want)
			}
		}
		if _, ok := rec["|"+compile.IFRS17HeldSignText]; !ok {
			t.Errorf("%s: the held reconciliation has no sign line", p.Date)
		}
	}
	checkReconciliations(t, c)
	// The same closes with no treaty on the line: every IF4 file's rows
	// of the contracts issued are the same, byte for byte.
	plain := sharedChain(t, "mixed_no_treaty", func(t *testing.T, root string) *csmChain {
		c := newCSMChainAt(t, root, false, 1, func(t *testing.T, dir string) {
			ociSPIA(t, dir)
			withShocks(t, dir)
			replaceIn(t, filepath.Join(dir, "projection.yaml"), "    reinsurance: reinsurance/coins_50.yaml\n", "")
			replaceIn(t, filepath.Join(dir, "projection.yaml"), "    reserve_method: pv_cash_flows\n", "")
		})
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
	for k, p := range c.ps {
		if len(heldUnits(t, plain.ps[k])) != 0 {
			t.Fatalf("%s: a held group with no treaty", p.Date)
		}
		for _, f := range []struct{ file, col, held string }{
			{compile.IFRS17StatementFile, "coverage", compile.IFRS17CoverageHeld},
			{compile.IFRS17ReconciliationFile, "coverage", compile.IFRS17CoverageHeld},
			{compile.IFRS17DisclosuresFile, "coverage", compile.IFRS17CoverageHeld},
			{compile.IFRS17GroupsFile, "held", "yes"},
		} {
			with, without := issuedLines(t, filepath.Join(p.Dir, f.file), f.col, f.held), issuedLines(t, filepath.Join(plain.ps[k].Dir, f.file), f.col, f.held)
			if !slices.Equal(with, without) {
				for i := range max(len(with), len(without)) {
					a, b := "", ""
					if i < len(with) {
						a = with[i]
					}
					if i < len(without) {
						b = without[i]
					}
					if a != b {
						t.Errorf("%s %s: the contracts issued's rows move with the treaty: line %d\n with    %s\n without %s", p.Date, f.file, i, a, b)
						break
					}
				}
			}
		}
	}
}
