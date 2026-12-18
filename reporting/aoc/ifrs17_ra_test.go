package aoc

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// raLadderPlan is a test plan over the IFRS 17 payout case with a ladder:
// a group per line, its run, its risk adjustment (supplied by the
// valuation file), the supplied amounts' opening and their balances.
const raLadderPlan = `format_version: 1
regime: ifrs17
label: IFRS 17 (test supplied risk adjustment)
vetting: {status: unvetted, note: "A test plan."}
ladder: in_close
settings:
  - {name: current_curve, kind: text, values_from: market.curves, label: Current discount curve}
  - {name: ra_method, kind: choice, per: line, values: [stressed_pv, cost_of_capital, supplied], default: stressed_pv, label: Method}
  - {name: ra_supplied, kind: share_or_amount, per: line, label: Supplied}
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: market, kind: snapshot, source: market, curves: [setting.current_curve]}
  - {id: groups, kind: derived, fn: group, of: [inforce], args: {rules: groups.yaml}}
  - {id: base, kind: run, per: "unit:groups"}
  - {id: stressed, kind: run, per: "unit:groups", assumption_cells: [base], scope: {line_setting: {ra_method: [stressed_pv, cost_of_capital]}}}
  - {id: opening_ra, kind: balances, per: "unit:groups", read: [ra_supplied, ra_supplied_outflows], opening: {ra_supplied: zero_if_absent, ra_supplied_outflows: zero_if_absent}}
  - {id: ra, kind: derived, per: "unit:groups", fn: ifrs17_ra, of: [base, stressed, opening_ra], args: {curve: market.setting.current_curve}}
  - {id: ra_ratio, kind: derived, fn: ifrs17_ra_ratio, of: [ra]}
  - {id: ra_amount, kind: derived, fn: ifrs17_ra_amount, of: [ra]}
  - {id: ra_split, kind: compose, fn: ifrs17_ra_split, of: [ra_amount@opening, ra_amount@model_setup, ra_amount@expected, ra_amount@new_business, ra_amount@experience_liability, ra_amount@experience_asset, ra_amount@non_economic, ra_amount@economic, ra_amount]}
  - {id: prior_ratio, kind: compose, fn: opening_ratio, of: [ra_ratio@opening]}
  - {id: close, kind: balances, of: [ra.ra_supplied, ra.ra_supplied_outflows], write: [ra_supplied, ra_supplied_outflows]}
output: matrix
movements: []
`

// raLadderModel copies the IFRS 17 fixture into a scratch folder with the
// test plan as the payout case's basis and the supplied value given
// ("{amount: 1000}", "{share: 0.04}"), and registers opening_ratio.
func raLadderModel(t *testing.T, supplied string) (string, period.Model) {
	t.Helper()
	return raLadderModelRules(t, raByLine, supplied)
}

// raByLine and raBySex are the test plan's grouping rules: a group per
// line; the line's records by sex (units spia/male and spia/female).
const (
	raByLine = "format_version: 1\nunits:\n  name: ifrs17_line\n  key:\n    - {line: name}\n"
	raBySex  = raByLine + "    - map: {field: sex, values: {M: male, F: female}}\n"
)

// raLadderModelRules is raLadderModel grouped by rules.
func raLadderModelRules(t *testing.T, rules, supplied string) (string, period.Model) {
	t.Helper()
	undo, err := compile.RegisterReadsFunction(compile.ReadsFunction{Spec: plan.FuncSpec{Name: "opening_ratio", TakesAbsent: true}, Run: openingRatio})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(undo)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	fixture := filepath.Join(root, "testdata", "reporting", "ifrs17")
	if err := os.CopyFS(fixture, os.DirFS(filepath.Join(repo, "testdata", "reporting", "ifrs17"))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(fixture, "payout")
	pdir := filepath.Join(dir, "regimes", "ra")
	write(t, filepath.Join(pdir, "plan.yaml"), raLadderPlan)
	write(t, filepath.Join(pdir, "groups.yaml"), rules)
	copyFile(t, filepath.Join(repo, "regimes", "ifrs17", compile.IFRS17ProductsFile), filepath.Join(pdir, compile.IFRS17ProductsFile))
	setSupplied(t, dir, supplied)
	return dir, period.Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}
}

// openingRatio is a test reads function: the prior close's ra_ratio
// (of: [ra_ratio@opening]), -1 when the close has none.
func openingRatio(reads []compile.Read, _ map[string]any) (float64, error) {
	if reads[0].Absent != "" {
		return -1, nil
	}
	return reads[0].Value, nil
}

// setSupplied writes the valuation file with the supplied value.
func setSupplied(t *testing.T, dir, supplied string) {
	t.Helper()
	path := filepath.Join(dir, "valuations", "ifrs17.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(raw), "basis: ifrs17", "basis: ../regimes/ra", 1)
	if i := strings.Index(s, "  ra_method:"); i >= 0 {
		s = s[:i] + s[strings.Index(s, "at_close:"):]
	}
	s = strings.Replace(s, "at_close:", "  ra_method: supplied\n  ra_supplied: "+supplied+"\nat_close:", 1)
	write(t, path, s)
}

// raRun opens and runs a close; nothing may be open or failed.
func raRun(t *testing.T, f *period.Folder, model period.Model, date, prior string) *period.Period {
	t.Helper()
	p, err := f.New(model, date, prior)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("close %s: open %v failed %v", date, res.Open, res.Failed)
	}
	return p
}

// raRungs are the steps of the analysis of change the plan's split reads,
// in order.
var raRungs = []string{ModelSetup, Expected, NewBusiness, ExperienceLiability, ExperienceAsset, NonEconomic, Economic}

// raTwoCloses runs the payout case's first close with supplied value
// first, signs it, and its second close three months on with second.
func raTwoCloses(t *testing.T, first, second string) (p1, p2 *period.Period) {
	t.Helper()
	return raTwoClosesRules(t, raByLine, first, second)
}

// raTwoClosesRules is raTwoCloses grouped by rules.
func raTwoClosesRules(t *testing.T, rules, first, second string) (p1, p2 *period.Period) {
	t.Helper()
	dir, model := raLadderModelRules(t, rules, first)
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model.Projection, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	p1 = raRun(t, f, model, "2026-01-31", "")
	if err := p1.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "projection.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, strings.Replace(string(raw), "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1))
	setSupplied(t, dir, second)
	return p1, raRun(t, f, model, "2026-04-30", "2026-01-31")
}

// checkPriorRatio: the second close reads the first close's ra_ratio
// (ra_ratio@opening, with the ladder on); the first close has none.
func checkPriorRatio(t *testing.T, p1, p2 *period.Period) {
	t.Helper()
	if got := value(t, p1, "ifrs17/prior_ratio"); got != -1 {
		t.Errorf("the first close reads an opening ra_ratio %.8f", got)
	}
	want := value(t, p1, "ifrs17/ra_ratio")
	if got := value(t, p2, "ifrs17/prior_ratio"); got != want || want <= 0 {
		t.Errorf("the second close reads ra_ratio@opening %.8f, the first close's ra_ratio is %.8f", got, want)
	}
}

// handSplit is the close's line for spia's supplied amount, by hand: the
// change from the opening to each step read, the close's after the last.
func handSplit(opening, closing float64, onRung map[string]float64) string {
	words := map[string]string{ModelSetup: "model changes %s", Expected: "runoff %s (insurance revenue)", NewBusiness: "contracts recognized in the period %s",
		ExperienceLiability: "experience %s", ExperienceAsset: "asset experience %s", NonEconomic: "an assumption change %s (adjusts the CSM)", Economic: "economic changes %s"}
	signed := func(x float64) string {
		r := math.Round(x)
		n := strconv.FormatFloat(math.Abs(r), 'f', 0, 64)
		if len(n) > 3 {
			n = n[:len(n)-3] + "," + n[len(n)-3:]
		}
		if r < 0 {
			return "\u2212" + n
		}
		return "+" + n
	}
	var parts []string
	prev := opening
	for _, r := range raRungs {
		if d := onRung[r] - prev; math.Round(d) != 0 {
			parts = append(parts, fmt.Sprintf(words[r], signed(d)))
		}
		prev = onRung[r]
	}
	if d := closing - prev; math.Round(d) != 0 {
		parts = append(parts, "other changes "+signed(d))
	}
	list := parts[0]
	if len(parts) == 2 {
		list = parts[0] + " and " + parts[1]
	} else if len(parts) > 2 {
		list = strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
	}
	return fmt.Sprintf("spia: the risk adjustment was supplied as an amount. Its change of %s is split as %s.", strings.TrimPrefix(signed(closing-opening), "+"), list)
}

// TestIFRS17RASuppliedRungs: a supplied amount on the steps of the
// analysis of change (IF2c §3.3): before the non-financial assumptions
// step, the opening amount moved with the PV of outflows on that step; from
// it on, the amount given at this close. The second close says the change
// once, split by step (by hand), and reads the first close's ra_ratio.
func TestIFRS17RASuppliedRungs(t *testing.T) {
	p1, p2 := raTwoCloses(t, "{amount: 1000}", "{amount: 1200}")
	if got := value(t, p1, "ifrs17/ra/unit=spia"); got != 1000 {
		t.Fatalf("the first close's ra %.2f, the amount 1,000", got)
	}
	if n := countLine(closeInformation(t, p1), "spia: the risk adjustment was supplied as an amount, 1,000 at this close."); n != 1 {
		t.Errorf("the first close says its amount %d times: %v", n, closeInformation(t, p1))
	}
	open := value(t, p1, "ifrs17/ra/unit=spia/outflows")
	rung := func(r, node string) float64 { return value(t, p2, "aoc/ifrs17/"+r+"/"+node) }
	onRung := map[string]float64{}
	for _, r := range raRungs {
		onRung[r] = rung(r, "ifrs17/ra/unit=spia")
	}
	for _, r := range []string{ModelSetup, Expected, NewBusiness, ExperienceLiability, ExperienceAsset} {
		out := rung(r, "ifrs17/ra/unit=spia/outflows")
		want := 1000 * out / open
		if got := onRung[r]; !chainNear(got, want) {
			t.Errorf("%s: ra %.6f, want the opening moved with the outflows %.6f (outflows %.2f, opening %.2f)", r, got, want, out, open)
		}
	}
	for _, r := range []string{NonEconomic, Economic} {
		if got := onRung[r]; got != 1200 {
			t.Errorf("%s: ra %.6f, want the amount 1,200", r, got)
		}
	}
	if got := value(t, p2, "ifrs17/ra/unit=spia"); got != 1200 {
		t.Errorf("the close's ra %.6f, want 1,200", got)
	}
	want := handSplit(1000, 1200, onRung)
	if n := countLine(closeInformation(t, p2), want); n != 1 {
		t.Errorf("the split %q said %d times: %v", want, n, closeInformation(t, p2))
	}
	checkPriorRatio(t, p1, p2)
}

// TestIFRS17RASuppliedSharedRungs: a supplied amount shared between two
// groups whose names hold a slash (the payout line by sex: spia/male,
// spia/female), over two closes. The first close shares 1,000 by the
// groups' outflows and writes each group's balances as the unit's; on
// each step of the second close before the non-financial assumptions step
// a group's risk adjustment is its own opening moved with its outflows,
// from that step on its share of 1,200, all by hand; the split line is the
// groups' sum step by step, and no group is said to have no opening.
func TestIFRS17RASuppliedSharedRungs(t *testing.T) {
	p1, p2 := raTwoClosesRules(t, raBySex, "{amount: 1000}", "{amount: 1200}")
	units := []string{"spia/female", "spia/male"}
	ra := func(p *period.Period, prefix, u string) (float64, float64) {
		node := prefix + "ifrs17/ra/unit=" + u
		return value(t, p, node), value(t, p, node+"/outflows")
	}
	share := func(p *period.Period, prefix string, amount float64) map[string]float64 {
		out, total := map[string]float64{}, 0.0
		for _, u := range units {
			_, o := ra(p, prefix, u)
			out[u] = o
			total += o
		}
		for u := range out {
			out[u] = amount * out[u] / total
		}
		return out
	}
	opening, openOut := map[string]float64{}, map[string]float64{}
	want := share(p1, "", 1000)
	for _, u := range units {
		got, o := ra(p1, "", u)
		if !chainNear(got, want[u]) || got <= 0 || got >= 1000 {
			t.Errorf("first close, %s: ra %.6f, want its share of 1,000 %.6f", u, got, want[u])
		}
		opening[u], openOut[u] = got, o
	}
	onRung := map[string]float64{}
	for _, r := range raRungs {
		prefix := "aoc/ifrs17/" + r + "/"
		after := share(p2, prefix, 1200)
		for _, u := range units {
			got, o := ra(p2, prefix, u)
			w := opening[u] * o / openOut[u] // before the non-financial assumptions step
			if r == NonEconomic || r == Economic {
				w = after[u]
			}
			if !chainNear(got, w) {
				t.Errorf("%s, %s: ra %.6f, by hand %.6f (outflows %.2f, opening %.2f on %.2f)", r, u, got, w, o, opening[u], openOut[u])
			}
			onRung[r] += got
		}
	}
	if math.Abs(onRung[ModelSetup]-1200) < 1 {
		t.Errorf("model setup's groups sum to %.2f: the amount, not the opening moved with the outflows", onRung[ModelSetup])
	}
	closing := share(p2, "", 1200)
	for _, u := range units {
		if got, _ := ra(p2, "", u); !chainNear(got, closing[u]) {
			t.Errorf("the close, %s: ra %.6f, want its share of 1,200 %.6f", u, got, closing[u])
		}
	}
	info := closeInformation(t, p2)
	if line := handSplit(1000, 1200, onRung); countLine(info, line) != 1 {
		t.Errorf("the split %q is not said once: %v", line, info)
	}
	for _, line := range info {
		if strings.Contains(line, "opening ra_supplied") {
			t.Errorf("a group read no opening: %q", line)
		}
	}
}

// TestIFRS17RASuppliedShareRungs: a share of 0.04 gives the risk
// adjustment 0.04 × the group's PV of outflows on every step of the
// analysis of change and at the close; a share is not said as an amount.
func TestIFRS17RASuppliedShareRungs(t *testing.T) {
	p1, p2 := raTwoCloses(t, "{share: 0.04}", "{share: 0.04}")
	for _, r := range raRungs {
		node := "aoc/ifrs17/" + r + "/ifrs17/ra/unit=spia"
		out := value(t, p2, node+"/outflows")
		if got, want := value(t, p2, node), 0.04*out; !chainNear(got, want) || want <= 0 {
			t.Errorf("%s: ra %.6f, want 0.04 × outflows %.2f = %.6f", r, got, out, want)
		}
	}
	if got, want := value(t, p2, "ifrs17/ra/unit=spia"), 0.04*value(t, p2, "ifrs17/ra/unit=spia/outflows"); !chainNear(got, want) {
		t.Errorf("the close's ra %.6f, want %.6f", got, want)
	}
	for _, p := range []*period.Period{p1, p2} {
		for _, line := range closeInformation(t, p) {
			if strings.Contains(line, "supplied as an amount") {
				t.Errorf("a share is said as an amount: %q", line)
			}
		}
	}
	checkPriorRatio(t, p1, p2)
}

// countLine counts line in lines.
func countLine(lines []string, line string) int {
	n := 0
	for _, l := range lines {
		if l == line {
			n++
		}
	}
	return n
}
