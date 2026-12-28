package stress

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// ACT-364: a close's steps valued per group are built while the close runs,
// one goroutine per rule set, and wrote the reasons they found into the
// close's one list of requirements with no lock. Here many rule sets meet
// three such reasons in every group at once (an engine requirement, an
// input and an input with its reference): under -race the old compiler
// fails. The list the close was given does not change while it runs, nor
// does what the caller added to it, and every reason is still reported.
func TestACT364RequirementsWhileExpanding(t *testing.T) {
	within(t, 10*time.Second, func() {
		const sets = 24
		dir := t.TempDir()
		m := earnedRateModel(t, dir)
		var steps strings.Builder
		for k := range sets {
			rules := put(t, dir, fmt.Sprintf("r%d.yaml", k), fmt.Sprintf("units:\n  name: r%d\n  key:\n    - issue_year: calendar\n    - map: {of: [{line: product}], values: {fda: r%d}}\n", k, k))
			fmt.Fprintf(&steps, `  - {id: g%[1]d, kind: derived, fn: group, of: [inforce], args: {rules: %[2]s}}
  - {id: engine%[1]d, kind: derived, per: "unit:r%[1]d", fn: formula_reserve, of: [g%[1]d], args: {method: line}}
  - {id: input%[1]d, kind: derived, per: "unit:r%[1]d", fn: scale, of: [engine%[1]d], args: {by: setting.input}}
  - {id: ref%[1]d, kind: derived, per: "unit:r%[1]d", fn: scale, of: [engine%[1]d], args: {by: 1, divide_by: setting.ref}}
`, k, rules)
		}
		// Three requirements the close has before it runs, so its list has
		// room for one more: the period adds the analysis of change's there.
		static := ""
		for k := range 3 {
			static += fmt.Sprintf("  - {id: static%d, kind: derived, fn: scale, of: [inforce], args: {by: setting.input}}\n", k)
		}
		reg := plan.NewRegistry()
		if err := compile.Register(reg); err != nil {
			t.Error(err)
			return
		}
		p, err := plan.LoadWith(put(t, dir, "plan.yaml", "format_version: 1\nregime: s\nsettings:\n  - {name: input, kind: text, label: Input}\n  - {name: ref, kind: text, label: Reference}\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n"+static+steps.String()), reg)
		if err != nil {
			t.Error(err)
			return
		}
		g, req, err := compile.Compile(reporting.Setup{Settings: map[string]map[string]any{"s": {"input": "none", "ref": "none"}}}, []*plan.Plan{p}, m, compile.Inputs{})
		if err != nil {
			t.Error(err)
			return
		}
		if len(req.Inputs) != 3 {
			t.Errorf("%d requirements before the run, want the 3 static steps': %v", len(req.Inputs), req.Sentences())
		}
		req.Inputs = append(req.Inputs, compile.MissingInput{Basis: "s", What: "added by the caller"})
		before := fmt.Sprintf("%+v", req)
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 8}, nil)
		if err != nil {
			t.Error(err)
			return
		}
		if after := fmt.Sprintf("%+v", req); after != before {
			t.Errorf("the close's requirements changed while it ran:\n%s\nwere\n%s", after, before)
		}
		// Each reason found while it ran is reported once, with every
		// group's node of every rule set (the annuities' issue years).
		said := map[string]int{}
		for _, in := range compile.RunNotComputed(rep, req) {
			said[in.What] = len(in.Nodes)
		}
		const groups = 8
		for why, nodes := range map[string]int{
			"not computed: scale: by setting.input is not a number (a setting that is not set?)": sets * groups,
			"not computed: scale: divide_by ref must be a nonzero number: not computed":          sets * groups,
			// The line's own node and the step's.
			"not computed: a reserve basis override (formula_reserve) of a line reading the asset pool's earned rate is not built": 2 * sets * groups,
		} {
			if said[why] != nodes {
				t.Errorf("%q is reported for %d nodes, want %d", why, said[why], nodes)
			}
		}
		if len(said) != 3 {
			t.Errorf("reasons %v, want 3", said)
		}
	})
}

// earnedRateModel is a model of one line, a deferred annuity crediting the
// asset portfolio's earned rate, which a reserve basis override does not
// value.
func earnedRateModel(t *testing.T, dir string) *runner.Model {
	t.Helper()
	td := testdata(t)
	ef := filepath.Join(td, "earned_strong_feedback")
	projection := put(t, dir, "projection.yaml", `format_version: 2
valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
cash_flow_timing: 0.5
scenarios:
  interest: `+filepath.Join(ef, "assets", "interest_scenarios.yaml")+`
  run: 1
lines_of_business:
  - name: fda
    product: fda
    inforce: `+filepath.Join(ef, "fda_inforce.csv")+`
    inforce_layout: `+filepath.Join(td, "inforce", "actuarigo_fda.yaml")+`
    assumptions: `+filepath.Join(ef, "fda.yaml")+`
    reserve_method: account_value
asset_portfolios:
  - name: starter
    classes:
      - {name: starter, file: `+filepath.Join(ef, "assets", "holdings.csv")+`, layout: `+filepath.Join(ef, "formats", "assets", "starter_bonds.yaml")+`, assumptions: `+filepath.Join(ef, "assets", "bonds_assumptions.yaml")+`}
    assumptions: `+filepath.Join(ef, "assets", "portfolio_assumptions.yaml")+`
asset_strategies:
  - name: starter_fixed
    file: `+filepath.Join(ef, "strategies", "starter_fixed.yaml")+`
structure: {blocks: blocks.yaml, segments: segments.yaml}
`)
	put(t, dir, "blocks.yaml", "format_version: 1\nblocks:\n  - {name: general, entity: company, fungibility: pooled, segment: general, strategy: starter_fixed, lines: [fda]}\n")
	put(t, dir, "segments.yaml", "format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n")
	m, err := runner.LoadModel(runner.Options{Projection: projection, Financials: filepath.Join(ef, "financials.yaml"), Nonforfeiture: "none", Workers: 1, Store: filepath.Join(dir, "store")})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// put writes dir's file name and returns its path.
func put(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
