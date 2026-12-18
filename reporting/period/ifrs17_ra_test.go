package period

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// The IFRS 17 risk adjustment (IF2c), per group (IF2a): the shipped plan,
// its groups and its products table copied into the temporary model (so a
// test can change the groups), the shocks given in the valuation files
// (made up). The payout case's annuities are priced alike for both sexes,
// so its records fall in two groups, payout/spia/2026/other/payout_co and
// payout/spia/2026/onerous/payout_co; each group's values are found by hand from
// its own projections.

// raShocks are made-up shocks for every stress.
const raShocks = "  ra_mortality_shock: 0.15\n  ra_longevity_shock: 0.2\n  ra_lapse_up_shock: 0.4\n  ra_lapse_down_shock: 0.3\n  ra_expense_shock: 0.1\n"

// raModel is an IFRS 17 fixture (sub as ifrs17Fixture's) valued by a copy
// of the shipped plan with extra added to the valuation file's settings, and its
// folder.
func raModel(t *testing.T, sub, extra string) (Model, string) {
	t.Helper()
	model, _, dir := ifrs17Fixture(t, sub)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pdir := filepath.Join(dir, "regimes", "ifrs17_ra")
	for _, f := range []string{"plan.yaml", "groups.yaml", "held_groups.yaml", compile.IFRS17ProductsFile} {
		write(t, filepath.Join(pdir, f), readText(t, filepath.Join(repo, "regimes", "ifrs17", f)))
	}
	valuation := filepath.Join(dir, "valuations", "ifrs17.yaml")
	rel, err := filepath.Rel(filepath.Dir(valuation), pdir)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(readText(t, valuation), "basis: ifrs17", "basis: "+filepath.ToSlash(rel), 1)
	write(t, valuation, strings.Replace(raw, "settings:\n", "settings:\n"+extra, 1))
	return model, dir
}

// raClose runs the model's first close; nothing may be open or failed.
func raClose(t *testing.T, model Model) (*Period, *RunResult) {
	t.Helper()
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	return p, run
}

// raGroups are a close's groups (its base run's units), each with the
// lines it holds.
func raGroups(t *testing.T, run *RunResult) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, n := range run.Report.Nodes {
		u, ok := strings.CutPrefix(n.ID, "ifrs17/base/unit=")
		if !ok {
			continue
		}
		for l, vs := range reportResult(t, run.Report, n.ID).Lines {
			if len(vs) > 0 {
				out[u] = append(out[u], l)
			}
		}
		slices.Sort(out[u])
	}
	if len(out) == 0 {
		t.Fatal("the close has no groups")
	}
	return out
}

// lineAggregate is a line's one projection in a node of the close.
func lineAggregate(t *testing.T, run *RunResult, node, line string) *projection.Aggregate {
	t.Helper()
	vs := reportResult(t, run.Report, node).Lines[line]
	if len(vs) != 1 {
		t.Fatalf("%s: %d projections of %s, want 1", node, len(vs), line)
	}
	return vs[0].Total()
}

// addTo adds src's components into dst.
func addTo(dst, src map[string]float64) {
	for k, v := range src {
		dst[k] += v
	}
}

// raHand is a group's hand values on a close at the curve (the fixtures'
// lines have no illiquidity premium): the base's components and each
// stressed cell's fcf_pv, each summed over the group's lines.
type raHand struct {
	base     map[string]float64
	stressed map[string]float64
}

// raHandOf reads the group's lines' base and stressed aggregates from the
// close and values them by hand (IF2b's hand pieces), b giving each
// line's basis.
func raHandOf(t *testing.T, run *RunResult, unit string, lines []string, spots []float64, b map[string]handBasis) raHand {
	t.Helper()
	d := handDiscount(spots, 0)
	h := raHand{base: map[string]float64{}, stressed: map[string]float64{}}
	for _, line := range lines {
		addTo(h.base, handFCF(lineAggregate(t, run, "ifrs17/base/unit="+unit, line), d, b[line]))
		for _, s := range compile.IFRS17RAStresses {
			h.stressed[s] += handFCF(lineAggregate(t, run, "ifrs17/stressed/stress="+s+"/unit="+unit, line), d, b[line])["fcf_pv"]
		}
	}
	return h
}

// losses are the stresses' losses in the combination's order, by hand.
func (h raHand) losses() []float64 {
	out := make([]float64, len(compile.IFRS17RAStresses))
	for i, s := range compile.IFRS17RAStresses {
		out[i] = math.Max(0, h.stressed[s]-h.base["fcf_pv"])
	}
	return out
}

// handBlank is the blank combination, written out.
func handBlank(l []float64) float64 { return math.Max(l[2], l[3]) + math.Max(l[0], l[1]) + l[4] }

// checkLosses compares a group's losses with the hand values.
func checkLosses(t *testing.T, dir, node string, l []float64) {
	t.Helper()
	for i, s := range compile.IFRS17RAStresses {
		if got := scalar(t, dir, node+"/loss_"+s); !nearCent(got, l[i]) {
			t.Errorf("%s loss_%s %.6f, by hand %.6f", node, s, got, l[i])
		}
	}
}

// closeInfo is a close's information lines.
func closeInfo(t *testing.T, p *Period) []string { return ifrs17Requirements(t, p).Information }

// payoutBasis and mixedBasis are the fixtures' lines' hand bases (the
// built-in products table's).
var (
	payoutBasis = map[string]handBasis{"spia": productBasis["spia"]}
	mixedBasis  = map[string]handBasis{"term": productBasis["term"], "term_coins": productBasis["term"], "wl": productBasis["whole_life"], "spia": productBasis["spia"]}
)

// payoutGroups are the payout case's groups, checked to be the two the
// shipped grouping gives it.
func payoutGroups(t *testing.T, run *RunResult) map[string][]string {
	t.Helper()
	g := raGroups(t, run)
	if got := slices.Sorted(maps.Keys(g)); !slices.Equal(got, []string{"payout/spia/2026/onerous/payout_co", "payout/spia/2026/other/payout_co"}) {
		t.Fatalf("payout groups %v, want payout/spia/2026/onerous/payout_co and payout/spia/2026/other/payout_co", got)
	}
	return g
}

// TestIFRS17RAStressedPV: first the payout case's two groups (D1): in
// each, only the longevity and expense stresses raise what it pays; the
// mortality increase lowers its payments (projected, its loss floored at
// 0) and the lapse stresses change nothing its product has (their cells
// are the base run by key: TestIFRS17RASharesBase) and add 0. Then each
// group of the mixed fixture, every loss and the risk adjustment by hand,
// blank and with a matrix; the entity's is the groups' sum (no
// diversification between groups).
func TestIFRS17RAStressedPV(t *testing.T) {
	t.Run("payout", func(t *testing.T) {
		model, dir := raModel(t, "payout", raShocks)
		p, run := raClose(t, model)
		spots := curveSpots(t, filepath.Join(dir, "..", "market", "2026-01-31.yaml"), "ifrs_rf", 45*12)
		total := 0.0
		for unit, lines := range payoutGroups(t, run) {
			node := "ifrs17/ra/unit=" + unit
			h := raHandOf(t, run, unit, lines, spots, payoutBasis)
			l := h.losses()
			checkLosses(t, p.Dir, node, l)
			if l[1] <= 0 || l[4] <= 0 {
				t.Errorf("%s: longevity %.2f, expense %.2f: both should cost the group", unit, l[1], l[4])
			}
			if l[0] != 0 || l[2] != 0 || l[3] != 0 {
				t.Errorf("%s: mortality up %.2f, lapses %.2f %.2f: none should cost an annuity", unit, l[0], l[2], l[3])
			}
			if h.stressed["mortality_up"] >= h.base["fcf_pv"] {
				t.Errorf("%s: the mortality increase %.2f does not lower the payments (base %.2f)", unit, h.stressed["mortality_up"], h.base["fcf_pv"])
			}
			want := handBlank(l)
			if got := scalar(t, p.Dir, node); !nearCent(got, want) {
				t.Errorf("%s: ra %.6f, by hand %.6f", unit, got, want)
			}
			if got := scalar(t, p.Dir, node+"/outflows"); !nearCent(got, h.base["outflows"]) {
				t.Errorf("%s: outflows %.6f, by hand %.6f", unit, got, h.base["outflows"])
			}
			total += want
		}
		if got := scalar(t, p.Dir, "ifrs17/ra_entity/entity=payout_co"); math.Abs(got-total) > 0.02 {
			t.Errorf("the entity's ra %.6f, the groups' sum %.6f", got, total)
		}
	})
	t.Run("mixed", func(t *testing.T) {
		matrix := ",mortality_up,longevity,lapse_up,lapse_down,expense_up\n" +
			"mortality_up,1,-0.5,0.25,0,0\nlongevity,-0.5,1,0,0,0\nlapse_up,0.25,0,1,-0.5,0.25\nlapse_down,0,0,-0.5,1,0\nexpense_up,0,0,0.25,0,1\n"
		// The same matrix, written out in the stresses' order.
		mx := [][]float64{{1, -0.5, 0.25, 0, 0}, {-0.5, 1, 0, 0, 0}, {0.25, 0, 1, -0.5, 0.25}, {0, 0, -0.5, 1, 0}, {0, 0, 0.25, 0, 1}}
		for _, withMatrix := range []bool{false, true} {
			extra := raShocks
			if withMatrix {
				extra += "  ra_correlation: corr.csv\n"
			}
			model, dir := raModel(t, "", extra)
			if withMatrix {
				write(t, filepath.Join(dir, "valuations", "corr.csv"), matrix)
			}
			p, run := raClose(t, model)
			spots := curveSpots(t, filepath.Join(dir, "market", "2026-01-31.yaml"), "ifrs_rf", 15*12)
			groups := raGroups(t, run)
			t.Logf("mixed groups: %v", groups)
			total := 0.0
			for unit, lines := range groups {
				l := raHandOf(t, run, unit, lines, spots, mixedBasis).losses()
				want := handBlank(l)
				if withMatrix {
					q := 0.0
					for i := range l {
						for j := range l {
							q += l[i] * mx[i][j] * l[j]
						}
					}
					want = math.Sqrt(q)
				}
				node := "ifrs17/ra/unit=" + unit
				checkLosses(t, p.Dir, node, l)
				if got := scalar(t, p.Dir, node); !nearCent(got, want) {
					t.Errorf("%s ra %.6f, by hand %.6f (matrix %v)", unit, got, want, withMatrix)
				}
				total += want
			}
			if got := scalar(t, p.Dir, "ifrs17/ra_entity/entity=ifrs_co"); math.Abs(got-total) > 0.02 {
				t.Errorf("the entity's ra %.6f, the groups' sum %.6f", got, total)
			}
		}
	})
}

// handCostOfCapital is a group's risk adjustment by cost of capital by
// hand (its lines' aggregates at the curve with no spread): the combined
// loss as the capital, run off by the group's PV of future outflows at
// each year end, at the rate, each year's charge discounted at the curve's
// spot for the year after it (the annual grid). It returns the risk
// adjustment and the capital.
func handCostOfCapital(t *testing.T, run *RunResult, unit string, lines []string, spots []float64, b map[string]handBasis, rate float64) (float64, float64) {
	t.Helper()
	capital := handBlank(raHandOf(t, run, unit, lines, spots, b).losses())
	d := handDiscount(spots, 0)
	years := 0
	aggs := map[string]*projection.Aggregate{}
	for _, line := range lines {
		aggs[line] = lineAggregate(t, run, "ifrs17/base/unit="+unit, line)
		years = max(years, (aggs[line].Len()+11)/12)
	}
	pv := func(k int) float64 {
		at := 12 * k
		sum := 0.0
		for _, line := range lines {
			sum += handFCF(aggs[line], func(m int, tau float64) float64 {
				if m < at {
					return 0
				}
				return d(m, tau) / d(at, 0)
			}, b[line])["outflows"]
		}
		return sum
	}
	pv0 := pv(0)
	want := 0.0
	for k := range years {
		want += capital * pv(k) / pv0 * math.Pow(1+spots[min(12*(k+1), len(spots)-1)], -float64(k+1))
	}
	return rate * want, capital
}

// TestIFRS17RACostOfCapital: the risk adjustment by cost of capital by
// hand (handCostOfCapital), first on the payout case's two groups, then on
// each group of the mixed fixture (premiums, and outflows that run off
// differently); the entity's is the groups' sum.
func TestIFRS17RACostOfCapital(t *testing.T) {
	const coc = "  ra_method: cost_of_capital\n  ra_coc_rate: 0.06\n"
	check := func(t *testing.T, p *Period, run *RunResult, groups map[string][]string, spots []float64, b map[string]handBasis, entity string) {
		t.Helper()
		total := 0.0
		for unit, lines := range groups {
			want, capital := handCostOfCapital(t, run, unit, lines, spots, b, 0.06)
			node := "ifrs17/ra/unit=" + unit
			if got := scalar(t, p.Dir, node); !nearCent(got, want) {
				t.Errorf("%s: ra by cost of capital %.6f, by hand %.6f (capital %.2f)", unit, got, want, capital)
			}
			if got := scalar(t, p.Dir, node+"/combined"); !nearCent(got, capital) {
				t.Errorf("%s: combined %.6f, by hand %.6f", unit, got, capital)
			}
			if want <= 0 {
				t.Errorf("%s: the hand risk adjustment %.6f is not positive: the case tests nothing", unit, want)
			}
			total += want
		}
		if got := scalar(t, p.Dir, "ifrs17/ra_entity/entity="+entity); math.Abs(got-total) > 0.02 {
			t.Errorf("the entity's ra %.6f, the groups' sum %.6f", got, total)
		}
	}
	t.Run("payout", func(t *testing.T) {
		model, dir := raModel(t, "payout", raShocks+coc)
		p, run := raClose(t, model)
		spots := curveSpots(t, filepath.Join(dir, "..", "market", "2026-01-31.yaml"), "ifrs_rf", 45*12)
		check(t, p, run, payoutGroups(t, run), spots, payoutBasis, "payout_co")
	})
	t.Run("mixed", func(t *testing.T) {
		model, dir := raModel(t, "", raShocks+coc)
		p, run := raClose(t, model)
		spots := curveSpots(t, filepath.Join(dir, "market", "2026-01-31.yaml"), "ifrs_rf", 15*12)
		check(t, p, run, raGroups(t, run), spots, mixedBasis, "ifrs_co")
	})
}

// TestIFRS17RABlankShock: a blank shock projects nothing for its stress
// (one projection fewer for each of the payout case's two groups), adds
// nothing, and is said once.
func TestIFRS17RABlankShock(t *testing.T) {
	model, _ := raModel(t, "payout", raShocks)
	_, full := raClose(t, model)
	blank := strings.Replace(raShocks, "  ra_longevity_shock: 0.2\n", "", 1)
	model, _ = raModel(t, "payout", blank)
	p, run := raClose(t, model)
	groups := payoutGroups(t, run)
	if got, want := len(runLCFKeys(run)), len(runLCFKeys(full))-len(groups); got != want {
		t.Errorf("%d projections with the longevity shock blank, want %d", got, want)
	}
	for unit := range groups {
		node := "ifrs17/ra/unit=" + unit
		if got := scalar(t, p.Dir, node+"/loss_longevity"); got != 0 {
			t.Errorf("%s: loss_longevity %.2f with a blank shock", unit, got)
		}
		expense := scalar(t, p.Dir, node+"/loss_expense_up")
		if got := scalar(t, p.Dir, node); !nearCent(got, expense) {
			t.Errorf("%s: ra %.6f, the rest's (the expense loss) %.6f", unit, got, expense)
		}
	}
	if n := countOf(closeInfo(t, p), compile.IFRS17NoShockText("payout_co", "longevity")); n != 1 {
		t.Errorf("the blank longevity shock said %d times: %v", n, closeInfo(t, p))
	}
}

// TestIFRS17RACorrelationErrors: an asymmetric matrix is refused naming
// the cell (the close's requirement); one not positive semi-definite runs
// and is said once (the reading's cases: TestIFRS17RACombination).
func TestIFRS17RACorrelationErrors(t *testing.T) {
	head := ",mortality_up,longevity,lapse_up,lapse_down,expense_up\n"
	t.Run("asymmetric", func(t *testing.T) {
		model, dir := raModel(t, "payout", raShocks+"  ra_correlation: corr.csv\n")
		write(t, filepath.Join(dir, "valuations", "corr.csv"), head+"mortality_up,1,0.2,0,0,0\nlongevity,0,1,0,0,0\nlapse_up,0,0,1,0,0\nlapse_down,0,0,0,1,0\nexpense_up,0,0,0,0,1\n")
		_, p, _ := ifrs17Close(t, model)
		if raw := readText(t, filepath.Join(p.Dir, RequirementsFile)); !strings.Contains(raw, "row mortality_up, column longevity") {
			t.Errorf("the requirement does not name the cell:\n%s", raw)
		}
	})
	t.Run("not PSD", func(t *testing.T) {
		model, dir := raModel(t, "payout", raShocks+"  ra_correlation: corr.csv\n")
		write(t, filepath.Join(dir, "valuations", "corr.csv"), head+"mortality_up,1,-0.9,-0.9,0,0\nlongevity,-0.9,1,-0.9,0,0\nlapse_up,-0.9,-0.9,1,0,0\nlapse_down,0,0,0,1,0\nexpense_up,0,0,0,0,1\n")
		p, _ := raClose(t, model)
		if n := countOf(closeInfo(t, p), compile.IFRS17NotPSDText("payout_co")); n != 1 {
			t.Errorf("not positive semi-definite said %d times: %v", n, closeInfo(t, p))
		}
	})
}

// countOf counts s in xs.
func countOf(xs []string, s string) int {
	n := 0
	for _, x := range xs {
		if x == s {
			n++
		}
	}
	return n
}

// TestIFRS17RARatioCarried (IP1 §2, D2): with the stresses given, the
// payout line's ratio of risk adjustment to outflows at the first close is
// the onerous test's load at the second (the line gives none). A contract
// recognized there whose premium is its PV of outflows times 1 + half that
// ratio is profitable without the load and a loss with it: it is sorted
// Onerous, the line said once with the ratio. With no ratio at the prior
// close (its risk adjustment supplied with nothing given: none
// calculated), there is no load: the contract is Other, and the line says
// so once. With the prior re-opened, and run again with no ratio, the
// successor still takes the ratio of the prior's last signed close.
func TestIFRS17RARatioCarried(t *testing.T) {
	// The new contract's PV of outflows at the second close's curve, by
	// hand from its own projection.
	const second = "2026-04-30"
	row := "P99,SPIA_L,F,66,2026-03-16,1,%s,life,500.00,monthly,payout"
	hm, hdir := ifrs17Groups(t, "payout", "ifrs_rf", "")
	header, _, _ := inforceRows(t, filepath.Join(hdir, "inforce", "spia.csv"))
	write(t, filepath.Join(hdir, "inforce", "spia.csv"), header+"\n"+fmt.Sprintf(row, "100000.00")+"\n")
	hf := open(t, ifrs17Setup(t, hm), hm)
	hres := run(t, newPeriod(t, hf, hm, second, ""))
	outflows := handFCF(unitAggregate(t, hres, "ifrs17", "spia"), handDiscount(curveSpots(t, filepath.Join(hdir, "..", "market", second+".yaml"), "ifrs_rf", 45*12), 0), productBasis["spia"])["outflows"]
	// The ratio the first close gives with the shocks, for the premium.
	rm, _ := raModel(t, "payout", raShocks)
	_, rp, _ := ifrs17Close(t, rm)
	ratio := scalar(t, rp.Dir, "ifrs17/ra_ratio")
	if ratio <= 0 {
		t.Fatalf("the first close's ratio %v: the test needs a risk adjustment", ratio)
	}
	for _, tc := range []struct {
		name  string
		extra string // the valuation's settings beside the shocks
		want  string
	}{{"prior ratio", "", "onerous"}, {"no ratio", "  ra_method: supplied\n", "other"}} {
		t.Run(tc.name, func(t *testing.T) {
			// No ratio: the risk adjustment is supplied with nothing given,
			// so the prior close calculates none for the product.
			model, dir := raModel(t, "payout", raShocks+tc.extra)
			f, p1, _ := ifrs17Close(t, model)
			if got := scalar(t, p1.Dir, "ifrs17/ra_ratio"); (tc.extra == "") != (got == ratio) || tc.extra != "" && got != 0 {
				t.Fatalf("the first close's ratio %v (with the shocks alone %v)", got, ratio)
			}
			premium := outflows * (1 + ratio/2)
			if r := (outflows - premium) / premium; r >= 0 {
				t.Fatalf("without the load the contract's ratio %v is not profitable", r)
			}
			if r := (outflows*(1+ratio) - premium) / premium; r <= 0 {
				t.Fatalf("with the load the contract's ratio %v is not a loss", r)
			}
			path := filepath.Join(dir, "inforce", "spia.csv")
			write(t, path, readText(t, path)+fmt.Sprintf(row, strconv.FormatFloat(premium, 'f', 2, 64))+"\n")
			sign(t, f, "2026-01-31")
			p2 := newPeriod(t, f, model, second, "2026-01-31")
			run(t, p2)
			if got, want := ifrs17GroupsOf(t, p2)["spia/P99"], "payout/spia/2026/"+tc.want+"/payout_co"; got != want {
				t.Errorf("P99 (premium %.2f, outflows %.2f, ratio %.6f): group %s, want %s", premium, outflows, ratio, got, want)
			}
			said := compile.IFRS17PriorRALoadText("spia", ratio)
			if tc.extra != "" {
				said = compile.IFRS17NoRALoadText("spia", false)
			}
			if n := countOf(closeInfo(t, p2), said); n != 1 {
				t.Errorf("%q said %d times: %v", said, n, closeInfo(t, p2))
			}
			if tc.extra != "" {
				return
			}
			// The prior re-opened: the successor still reads the ratio of
			// the close its opening comes from (the last signed), before
			// and after the re-opened prior is run again on other
			// settings (its shocks gone: no ratio in its new results).
			p1, err := f.Reopen("2026-01-31", "the shocks restated")
			if err != nil {
				t.Fatal(err)
			}
			for _, step := range []string{"re-opened", "re-run"} {
				if step == "re-run" {
					valuation := filepath.Join(dir, "valuations", "ifrs17.yaml")
					write(t, valuation, strings.Replace(readText(t, valuation), raShocks, "", 1))
					// The prior's in-force as at its date (the new
					// contract is the successor's).
					path := filepath.Join(dir, "inforce", "spia.csv")
					write(t, path, strings.Replace(readText(t, path), fmt.Sprintf(row, strconv.FormatFloat(premium, 'f', 2, 64))+"\n", "", 1))
					if err := p1.Refresh(model.Files); err != nil {
						t.Fatal(err)
					}
					run(t, p1)
					if got := scalar(t, p1.Dir, "ifrs17/ra_ratio"); got != 0 {
						t.Fatalf("the re-run prior's ratio %v, want none", got)
					}
				}
				run(t, p2)
				if got, want := ifrs17GroupsOf(t, p2)["spia/P99"], "payout/spia/2026/onerous/payout_co"; got != want {
					t.Errorf("prior %s: P99's group %s, want %s", step, got, want)
				}
				if n := countOf(closeInfo(t, p2), said); n != 1 {
					t.Errorf("prior %s: %q said %d times: %v", step, said, n, closeInfo(t, p2))
				}
			}
		})
	}
}

// TestIFRS17RASupplied: on the payout case's two groups, a share of 0.04
// gives 0.04 × each group's outflows by hand; an amount of 1,200 is the
// line's, shared between the groups by their outflows (their sum the
// amount, the line's ratio the amount over its outflows); neither gives 0
// and is said once. No stressed projection runs for a supplied line. (On
// the steps of the analysis of change, the share, the amount and the
// close's split of its change are TestIFRS17RASuppliedRungs',
// TestIFRS17RASuppliedShareRungs' and TestIFRS17RASuppliedSharedRungs'.)
func TestIFRS17RASupplied(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		want        func(outflows, total float64) float64
	}{
		{"share", "  ra_method: supplied\n  ra_supplied: {share: 0.04}\n", func(o, _ float64) float64 { return 0.04 * o }},
		{"amount", "  ra_method: supplied\n  ra_supplied: {amount: 1200}\n", func(o, total float64) float64 { return 1200 * o / total }},
		{"neither", "  ra_method: supplied\n", func(float64, float64) float64 { return 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model, dir := raModel(t, "payout", raShocks+tc.extra)
			p, run := raClose(t, model)
			spots := curveSpots(t, filepath.Join(dir, "..", "market", "2026-01-31.yaml"), "ifrs_rf", 45*12)
			groups := payoutGroups(t, run)
			outflows := map[string]float64{}
			total := 0.0
			for unit := range groups {
				outflows[unit] = handFCF(lineAggregate(t, run, "ifrs17/base/unit="+unit, "spia"), handDiscount(spots, 0), productBasis["spia"])["outflows"]
				total += outflows[unit]
			}
			sum := 0.0
			for unit, o := range outflows {
				want := tc.want(o, total)
				if got := scalar(t, p.Dir, "ifrs17/ra/unit="+unit); !nearCent(got, want) {
					t.Errorf("%s: ra %.6f, by hand %.6f (outflows %.2f of %.2f)", unit, got, want, o, total)
				}
				sum += want
				cell := reportResult(t, run.Report, "ifrs17/stressed/stress=longevity/unit="+unit)
				if len(cell.Lines["spia"]) != 0 {
					t.Errorf("%s: a supplied line is in the stressed run", unit)
				}
			}
			if tc.name == "amount" && !nearCent(sum, 1200) {
				t.Errorf("the groups' ra by hand sum to %.6f, not the amount 1,200", sum)
			}
			if got := scalar(t, p.Dir, "ifrs17/ra_entity/entity=payout_co"); !nearCent(got, sum) {
				t.Errorf("the entity's ra %.6f, the groups' %.6f", got, sum)
			}
			if got := scalar(t, p.Dir, "ifrs17/ra_ratio"); !nearCent(got*total, sum) {
				t.Errorf("ra_ratio %.8f × outflows %.2f is not the groups' ra %.2f", got, total, sum)
			}
			if n := countOf(closeInfo(t, p), compile.IFRS17NoRAText("spia")); (tc.name == "neither") != (n == 1) || n > 1 {
				t.Errorf("no risk adjustment given said %d times: %v", n, closeInfo(t, p))
			}
		})
	}
}

// TestIFRS17RASharesBase: a stress that changes nothing a line's product
// has (lapses on a payout annuity) reads the base's projection by key:
// shocking the lapses projects nothing more.
func TestIFRS17RASharesBase(t *testing.T) {
	model, _ := raModel(t, "payout", raShocks)
	_, with := raClose(t, model)
	without := strings.Replace(strings.Replace(raShocks, "  ra_lapse_up_shock: 0.4\n", "", 1), "  ra_lapse_down_shock: 0.3\n", "", 1)
	model, _ = raModel(t, "payout", without)
	_, run := raClose(t, model)
	a, b := runLCFKeys(with), runLCFKeys(run)
	if len(a) != len(b) {
		t.Errorf("%d projections with the lapse shocks, %d without", len(a), len(b))
	}
	for k := range a {
		if !b[k] {
			t.Errorf("projection %s only with the lapse shocks", k)
		}
	}
}
