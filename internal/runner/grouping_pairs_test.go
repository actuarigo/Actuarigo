package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/projection"
)

// groupingPairsFile holds, for every in-force line the test reads, what the
// first read gave on main before the read was made cheaper: each record's
// model point, the model points in order (id, records, policy count,
// account value, premium), each rejected row with its reason and fields,
// and the read's or the load's error. Regenerate only from a commit whose
// grouping is the reference: GROUPING_PAIRS_RECORD=<file> go test
// ./internal/runner -run TestGroupingPairsUnchanged writes the file, to be
// copied over this one (tests write nothing under testdata).
const groupingPairsFile = "../../testdata/grouping/pairs.txt"

// groupingRunLines are the in-force lines tools/run_outputs.sh projects,
// then every other in-force file under testdata (product, in-force file,
// layout, basis; testdata-relative), frozen here: each read on its own
// basis, so that the checks and grouping see what a run sees.
var groupingRunLines = [][4]string{
	{"preneed", "modelpoints.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions.yaml"},
	{"whole_life", "modelpoints_wl.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_wl.yaml"},
	{"term", "modelpoints_term.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term.yaml"},
	{"spia", "modelpoints_spia.csv", "inforce/actuarigo_spia.yaml", "liability_assumptions_spia.yaml"},
	{"fda", "modelpoints_fda.csv", "inforce/actuarigo_fda.yaml", "liability_assumptions_fda.yaml"},
	{"fda", "modelpoints_fda_flex.csv", "inforce/actuarigo_fda.yaml", "liability_assumptions_fda_flex.yaml"},
	{"fda", "modelpoints_fda.csv", "inforce/actuarigo_fda.yaml", "fda_three_scenarios.yaml"},
	{"ul", "modelpoints_ul.csv", "inforce/actuarigo_ul.yaml", "liability_assumptions_ul.yaml"},
	{"ul", "modelpoints_ulsg.csv", "inforce/actuarigo_ulsg.yaml", "liability_assumptions_ulsg.yaml"},
	{"ul", "modelpoints_ulsg.csv", "inforce/actuarigo_ulsg.yaml", "ulsg_annual.yaml"},
	{"ul", "modelpoints_ulsg_loans.csv", "inforce/actuarigo_ulsg_ext.yaml", "liability_assumptions_ulsg_loans.yaml"},
	{"ul", "modelpoints_ulsg_deficit.csv", "inforce/actuarigo_ulsg_ext.yaml", "ulsg_deficit.yaml"},
	{"ul", "modelpoints_ulsg.csv", "inforce/actuarigo_ulsg.yaml", "ulsg_deficit.yaml"},
	{"ul", "modelpoints_ulsg_shadow.csv", "inforce/actuarigo_ulsg.yaml", "ulsg_shadow.yaml"},
	{"whole_life", "modelpoints_wl_par.csv", "inforce/actuarigo_par.yaml", "liability_assumptions_wl_par.yaml"},
	{"iswl", "modelpoints_iswl.csv", "inforce/actuarigo_iswl.yaml", "liability_assumptions_iswl.yaml"},
	{"iswl", "modelpoints_iswl.csv", "inforce/actuarigo_iswl.yaml", "iswl_credited_to_fund.yaml"},
	{"iswl", "modelpoints_iswl.csv", "inforce/actuarigo_iswl.yaml", "iswl_per_1000.yaml"},
	{"iswl", "modelpoints_iswl_mva.csv", "inforce/actuarigo_iswl_mva.yaml", "iswl_mva.yaml"},
	{"iswl", "modelpoints_iswl_mva.csv", "inforce/actuarigo_iswl_mva.yaml", "iswl_mva_credited.yaml"},
	{"fia", "modelpoints_fia.csv", "inforce/actuarigo_fia.yaml", "liability_assumptions_fia.yaml"},
	{"fia", "modelpoints_fia_flex.csv", "inforce/actuarigo_fia.yaml", "fia_flex.yaml"},
	{"iul", "modelpoints_iul.csv", "inforce/actuarigo_iul.yaml", "liability_assumptions_iul.yaml"},
	{"iul", "modelpoints_iul.csv", "inforce/actuarigo_iul.yaml", "iul_fixed_first.yaml"},
	{"fia", "modelpoints_fia_glwb.csv", "inforce/actuarigo_fia_glwb.yaml", "fia_glwb.yaml"},
	{"fda", "modelpoints_fda_glwb.csv", "inforce/actuarigo_fda_glwb.yaml", "fda_glwb.yaml"},
	{"fia", "modelpoints_fia_glwb_income.csv", "inforce/actuarigo_fia_glwb.yaml", "fia_glwb_income.yaml"},
	{"fda", "modelpoints_fda.csv", "inforce/actuarigo_fda.yaml", "fda_trading_scenarios.yaml"},
	{"endowment", "modelpoints_endowment.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_endowment.yaml"},
	{"endowment", "modelpoints_endowment.csv", "inforce/actuarigo_standard.yaml", "endowment_reduced.yaml"},
	{"endowment", "modelpoints_endowment.csv", "inforce/actuarigo_standard.yaml", "endowment_pure.yaml"},
	{"endowment", "modelpoints_endowment_par.csv", "inforce/actuarigo_par.yaml", "endowment_par.yaml"},
	{"preneed", "modelpoints_riders_preneed.csv", "inforce/actuarigo_riders.yaml", "riders_preneed.yaml"},
	{"term", "modelpoints_riders_term.csv", "inforce/actuarigo_riders.yaml", "riders_term.yaml"},
	{"whole_life", "modelpoints_riders_wl.csv", "inforce/actuarigo_riders.yaml", "riders_wl.yaml"},
	{"ul", "modelpoints_riders_ul.csv", "inforce/actuarigo_ul_riders.yaml", "riders_ul.yaml"},
	{"endowment", "modelpoints_bonus_endowment.csv", "inforce/actuarigo_par.yaml", "bonus_endowment_uk.yaml"},
	{"endowment", "modelpoints_bonus_money_back.csv", "inforce/actuarigo_par.yaml", "bonus_money_back.yaml"},
	{"whole_life", "modelpoints_bonus_wl.csv", "inforce/actuarigo_par.yaml", "bonus_wl.yaml"},
	{"whole_life", "modelpoints_bonus_wl_cash.csv", "inforce/actuarigo_par.yaml", "bonus_wl_cash.yaml"},
	{"whole_life", "modelpoints_wl_modprem.csv", "inforce/actuarigo_modprem.yaml", "wl_modprem.yaml"},
	{"ul", "modelpoints_ul_sched.csv", "inforce/actuarigo_ul_modprem.yaml", "liability_assumptions_ul.yaml"},
	{"whole_life", "modelpoints_wl_loans.csv", "inforce/actuarigo_loans.yaml", "wl_loans.yaml"},
	{"whole_life", "modelpoints_wl_loans.csv", "inforce/actuarigo_loans.yaml", "wl_loans_variable.yaml"},
	{"ul", "modelpoints_ul_loans.csv", "inforce/actuarigo_ul_loans.yaml", "ul_loans.yaml"},
	{"ul", "modelpoints_ul_loans.csv", "inforce/actuarigo_ul_loans.yaml", "ul_loans_variable.yaml"},
	{"iul", "modelpoints_iul.csv", "inforce/actuarigo_iul.yaml", "iul_review.yaml"},
	{"ul", "modelpoints_ul.csv", "inforce/actuarigo_ul.yaml", "ul_bonus.yaml"},
	{"ul", "modelpoints_ul_loans.csv", "inforce/actuarigo_ul_loans.yaml", "ul_loans_by_year.yaml"},
	{"ul", "modelpoints_ul_loans.csv", "inforce/actuarigo_ul_loans.yaml", "ul_loans_participating.yaml"},
	{"fda", "modelpoints_fda_chargebacks.csv", "inforce/actuarigo_fda_chargebacks.yaml", "chargebacks_fda.yaml"},
	{"ul", "modelpoints_ul.csv", "inforce/actuarigo_ul.yaml", "chargebacks_ul.yaml"},
	{"term", "modelpoints_term.csv", "inforce/actuarigo_standard.yaml", "chargebacks_term.yaml"},
	{"term", "inforce_attributes.csv", "inforce_attributes_layout.yaml", "liability_assumptions_attributes.yaml"},
	{"term", "inforce_attributes.csv", "inforce_attributes_layout.yaml", "liability_assumptions_attributes_values.yaml"},
	{"term", "modelpoints_term_plt.csv", "inforce/actuarigo_term_plt.yaml", "liability_assumptions_term_plt.yaml"},
	{"term", "modelpoints_term_plt_every_jump.csv", "inforce/actuarigo_term_plt.yaml", "liability_assumptions_term_plt_every_jump.yaml"},
	{"ul", "modelpoints_ul.csv", "inforce/actuarigo_ul.yaml", "liability_assumptions_ul_guaranteed.yaml"},
	{"iul", "modelpoints_iul.csv", "inforce/actuarigo_iul.yaml", "iul_guaranteed.yaml"},
	{"term", "modelpoints_term_rates.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term_rates.yaml"},
	// The load report's bad rows (loadreport_test.go): every rejection
	// and its reason.
	{"preneed", "modelpoints_bad_rows.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions.yaml"},
	// Every other in-force file under testdata, on the layout and basis its
	// own test or check script reads it with (inforce/fia_glwb_columns.csv
	// has no layout: it is the layout wizard's input).
	{"fda", "inforce/fda_e2e.csv", "inforce/actuarigo_fda.yaml", "liability_assumptions_fda.yaml"},
	{"fda", "inforce/keep_records.csv", "inforce/keep_records.yaml", "liability_assumptions_fda.yaml"},
	{"endowment", "modelpoints_endowment_loans.csv", "inforce/actuarigo_endowment_loans.yaml", "endowment_loans.yaml"},
	{"fda", "modelpoints_fda_rates.csv", "inforce/actuarigo_fda_rates.yaml", "liability_assumptions_fda.yaml"},
	{"term", "modelpoints_riders_two_apart.csv", "inforce/actuarigo_riders.yaml", "riders_term_two_apart.yaml"},
	{"spia", "modelpoints_spia_lumps.csv", "inforce/actuarigo_spia_lumps.yaml", "liability_assumptions_spia.yaml"},
	{"fia", "modelpoints_starter_fia.csv", "inforce/starter_fia.yaml", "starter_fia.yaml"},
	{"term", "modelpoints_term_recent.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term.yaml"},
	{"ul", "modelpoints_ul_review.csv", "inforce/actuarigo_ul_review.yaml", "liability_assumptions_ul.yaml"},
	{"term", "reporting/ebs/fixtures/positive_pooled/term.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term.yaml"},
	{"whole_life", "reporting/ebs/fixtures/positive_pooled/wl.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_wl.yaml"},
	{"term", "reporting/units/term_new_issues.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term.yaml"},
	{"term", "reporting/units/term_next_period.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term.yaml"},
	{"iul", "rolled/modelpoints_iul_nosg.csv", "inforce/actuarigo_iul.yaml", "rolled/iul_nosg.yaml"},
	{"iul", "rolled/modelpoints_iul_nosg_loans.csv", "rolled/iul_loans_layout.yaml", "rolled/iul_nosg_loans.yaml"},
	{"term", "rolled/modelpoints_riders_term_pairs.csv", "rolled/riders_pairs_layout.yaml", "riders_term.yaml"},
	{"ul", "rolled/modelpoints_ul_pw.csv", "rolled/ul_pw_layout.yaml", "ul_bases_after_premium.yaml"},
	{"whole_life", "wl_par_example/inforce_par_pua.csv", "wl_par_example/layout.yaml", "wl_par_example/par.yaml"},
	{"whole_life", "wl_par_example/inforce_par_pua_2006.csv", "wl_par_example/layout.yaml", "wl_par_example/par.yaml"},
	{"term", "gui_messages/inforce_missing_column.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions_term.yaml"},
}

// TestGroupingPairsUnchanged reads every in-force line of every projection
// file under testdata, every line tools/run_outputs.sh projects and every
// other in-force file under testdata (groupingRunLines), as a
// run's first read makes it (the run's reader set-up with rows rejected,
// then grouping), and compares what it gave with the recording from main
// (groupingPairsFile): which model point each record went into, the model
// points in order with their representative record's id, every rejected
// row and its reason, and every error. A refactor of the reader or of
// grouping must leave it unchanged.
func TestGroupingPairsUnchanged(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	var projections []string
	err = filepath.WalkDir(td, func(p string, d os.DirEntry, err error) error {
		// testdata/docs holds the product overviews' worked examples, added
		// after main's recording; internal/docscheck runs them. So does
		// testdata/examples_legacy, the old starter examples frozen (SM4);
		// TestLegacyExamplesRun runs them.
		if err == nil && d.IsDir() && (p == filepath.Join(td, "docs") || p == filepath.Join(td, "examples_legacy")) {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), "\nlines_of_business:") {
			projections = append(projections, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(projections)
	var out strings.Builder
	var legacyCopy string
	for _, p := range projections {
		rel, _ := filepath.Rel(td, p)
		if strings.HasPrefix(filepath.ToSlash(rel), "legacy_scenarios/") {
			// actuarigo upgrade's input, in the shape no run reads now (a
			// product file names no scenario file, TD1b): read as the
			// upgrade writes it, in a copy.
			if legacyCopy == "" {
				legacyCopy = filepath.Join(copyTree(t), "testdata")
			}
			p = filepath.Join(legacyCopy, rel)
			upgradeTree(t, p, "")
		}
		groupingPairsOf(t, &out, filepath.ToSlash(rel), p)
	}
	dir := t.TempDir()
	for i, l := range groupingRunLines {
		proj := filepath.Join(dir, fmt.Sprintf("run_%02d.yaml", i))
		scen := ""
		if l[3] == "starter_fia.yaml" { // its own index path, as check/independent_fia.py names it
			scen = "scenarios:\n  index: " + filepath.Join(td, "index_scenarios_starter.yaml") + "\n  run: 1\n"
		}
		body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n" + scen + "lines_of_business:\n" +
			fmt.Sprintf("  - name: line\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
				l[0], filepath.Join(td, l[1]), filepath.Join(td, l[2]), filepath.Join(td, l[3]))
		if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if scen == "" {
			withFixtureScenarios(t, proj) // the scenario files its basis reads, as run_outputs.sh's projection names them
		}
		groupingPairsOf(t, &out, "run_outputs "+strings.Join(l[:], " "), proj)
	}
	got := strings.ReplaceAll(out.String(), td, "<testdata>")
	if legacyCopy != "" {
		got = strings.ReplaceAll(got, legacyCopy, "<testdata>")
	}
	if rec := os.Getenv("GROUPING_PAIRS_RECORD"); rec != "" {
		if err := os.WriteFile(rec, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(groupingPairsFile)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := range max(len(gl), len(wl)) {
			var g, w string
			if i < len(gl) {
				g = gl[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("first read differs from main's at line %d of %s:\n got  %s\n want %s", i+1, groupingPairsFile, g, w)
			}
		}
	}
}

// groupingPairsOf writes what the first read of every in-force line of
// the projection file proj gives, under the heading name.
func groupingPairsOf(t *testing.T, out *strings.Builder, name, proj string) {
	t.Helper()
	fmt.Fprintf(out, "== %s\n", name)
	// The bases tools/run_outputs.sh runs on; the projection's own
	// financials.yaml when its folder has one, else the run's. Financials
	// naming the old single asset file (actuarigo upgrade's inputs,
	// testdata/upgrade_assets) are not read now (TD1c): the run's, which
	// group the same records.
	td := filepath.Dir(groupingPairsFile)
	td = filepath.Dir(td)
	fin := filepath.Join(filepath.Dir(proj), "financials.yaml")
	if raw, err := os.ReadFile(fin); err != nil || upgrade.HasLegacyAssets(raw) {
		fin = filepath.Join(td, "financials.yaml")
	}
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, proj)), Nonforfeiture: filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml"),
		Financials: fin, Log: io.Discard}
	sh, lines, err := load(o, newRunInputs())
	if err != nil {
		fmt.Fprintf(out, "load: %v\n", err)
		return
	}
	for _, line := range lines {
		fmt.Fprintf(out, "-- line %s %s %s %s\n", line.Name, line.Product, line.Inforce, line.InforceLayout)
		pl, err := prepareLine(line, sh)
		if err != nil {
			fmt.Fprintf(out, "prepare: %v\n", err)
			continue
		}
		if pl.plan != nil {
			fmt.Fprintf(out, "new business\n")
			continue
		}
		src, f, err := pl.openInforce(sh)
		if err != nil {
			fmt.Fprintf(out, "open: %v\n", err)
			continue
		}
		src.SetUnitCheck(pl.engine)
		src.Reject = func(r projection.Rejection) {
			fmt.Fprintf(out, "rejected row %d: %s [%s]\n", r.Line, r.Reason, strings.Join(r.Fields, ","))
		}
		grouped, err := pl.engine.Group(src, nil, func(record, mp string) error {
			fmt.Fprintf(out, "%s -> %s\n", record, mp)
			return nil
		})
		if err != nil {
			fmt.Fprintf(out, "group: %v\n", err)
			f.Close()
			continue
		}
		for {
			mp, err := grouped.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				fmt.Fprintf(out, "next: %v\n", err)
				break
			}
			fmt.Fprintf(out, "model point %s records %d policies %s av %s premium %s\n", mp.ID, mp.Records,
				strconv.FormatFloat(mp.PolicyCount, 'g', -1, 64), strconv.FormatFloat(mp.AccountValue.Value, 'g', -1, 64),
				strconv.FormatFloat(mp.ModalPremium, 'g', -1, 64))
		}
		st := grouped.Stats()
		fmt.Fprintf(out, "stats %+v read %+v\n", st, src.Stats())
		f.Close()
	}
}
