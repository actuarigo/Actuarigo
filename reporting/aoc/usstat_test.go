package aoc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestUSStatLadderReportsUnavailableAfterAG38MethodII(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, dir := range []string{"tables", "testdata"} {
		if err := os.Symlink(filepath.Join(repo, dir), filepath.Join(root, dir)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "basis.yaml"), `label: {valuation_basis: "US statutory UL, Method II fixture", regulatory_regime: "US statutory (NAIC), unvetted"}
products:
  ul:
    bands:
      - {name: A, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: tables/USA_Mortality/2017_cso_loaded_anb.csv,
         valuation_rate: {fixed: 0.0375}, options: {method: crvm, table_age_basis: anb, policy_age_basis: anb, ag38_method: method_ii}}
`)
	raw, err := os.ReadFile(filepath.Join(root, "testdata/us_stat/fixture_ul.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(string(raw), "\n")
	write(t, filepath.Join(root, "guaranteed.csv"), rows[0]+"\n"+rows[2]+"\n")
	write(t, filepath.Join(root, "plain.csv"), rows[0]+"\n"+rows[4]+"\n")
	write(t, filepath.Join(root, "valuation.yaml"), "format_version: 1\nbasis: us_stat\nhorizon_years: 3\ncloses: closes\n")
	proj := write(t, filepath.Join(root, "projection.yaml"), `valuation_date: 2026-01-31
horizon_years: 3
time_step: monthly
scenarios: {interest: testdata/interest_scenarios.yaml, run: 1}
valuations: [{name: stat, file: valuation.yaml}]
lines_of_business:
  - {name: guaranteed, product: ul, inforce: guaranteed.csv, inforce_layout: testdata/inforce/actuarigo_ul.yaml, assumptions: testdata/us_stat/fixture_ulsg.yaml, reserve_method: us_stat, statutory_basis: basis.yaml}
  - {name: plain, product: ul, inforce: plain.csv, inforce_layout: testdata/inforce/actuarigo_ul.yaml, assumptions: testdata/liability_assumptions_ul_guaranteed.yaml, reserve_method: us_stat, statutory_basis: basis.yaml}
`)
	model := period.Model{Projection: proj, Nonforfeiture: "none", Financials: "none"}
	ctx := context.Background()
	f := ladderFolder(t, &chain{model: model})
	first, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := first.Run(ctx); err != nil || len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("first close: %+v %v", res, err)
	}
	if err := first.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	next, err := f.New(model, "2026-02-28", first.Date)
	if err != nil {
		t.Fatal(err)
	}
	res, err := next.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Open, "\n"), "The analysis of change is unavailable:") ||
		!strings.Contains(strings.Join(res.Open, "\n"), "ag38_method method_ii") {
		t.Errorf("second close did not report the Method II limitation: open %v, failed %v", res.Open, res.Failed)
	}
	for _, node := range res.Report.Nodes {
		if strings.HasPrefix(node.ID, "us_stat/legacy.reserve/block=") && node.State == rungraph.Done {
			return
		}
	}
	t.Error("the second close did not value its legacy reserve")
}

// US2b §6: the legacy chapter end to end. A US stat valuation of the
// fixture's us_legacy entity (every record legacy) closes, writes its
// reserves as balances, signs, and rolls forward; the next close's
// analysis of change runs on the basis's movements, with no defect.
func TestUSStatLegacyRollForward(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	dir := filepath.Join(root, "testdata/reporting/us_stat")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/us_stat"))); err != nil {
		t.Fatal(err)
	}
	// The FIA fixture record's term clock is pinned to the model's date
	// (term_months_elapsed): a later close cannot project it, so the roll
	// forward runs without the line.
	for name, cut := range map[string][2]string{
		"projection.yaml": {"  - name: us_fia\n", ""},
		"blocks.yaml":     {"us_spia, us_fda, us_fia]", "us_spia, us_fda]"},
	} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if name == "projection.yaml" {
			i := strings.Index(text, cut[0])
			if i < 0 {
				t.Fatal("no us_fia line")
			}
			text = text[:i]
		} else {
			text = strings.Replace(text, cut[0], cut[1], 1)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "valuations/us_stat.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(raw, "entities: [us_legacy]\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	model := period.Model{Projection: proj, Nonforfeiture: "none", Financials: "none"}
	ctx := context.Background()
	first, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := first.Run(ctx); err != nil || len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("first close: %+v %v", res, err)
	}
	if err := first.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	if v, err := f.Verify(ctx, "2026-01-31"); err != nil {
		t.Fatalf("verify: %v (%+v)", err, v)
	}
	bal, err := os.ReadFile(filepath.Join(dir, "valuations/closes/2026-01-31", "balances.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{",us_legacy,annuity,,reserve,", ",us_legacy,annuity,,legacy_reserve,", ",us_legacy,preneed,,legacy_reserve,"} {
		if !strings.Contains(string(bal), want) {
			t.Errorf("balances.csv has no %q:\n%s", want, bal)
		}
	}
	next, err := f.New(model, "2026-02-28", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	res, err := next.Run(ctx)
	if err != nil || len(res.Failed) != 0 {
		t.Fatalf("second close: %+v %v", res, err)
	}
	if len(res.Open) != 0 {
		req, _ := os.ReadFile(filepath.Join(next.Dir, "requirements.yaml"))
		t.Fatalf("second close open: %v\n%s", res.Open, req)
	}
	mv, err := os.ReadFile(filepath.Join(next.Dir, period.MovementsFile))
	if err != nil {
		t.Fatal(err)
	}
	// Nothing but the date changed and the projection file is the first
	// close's: model set-up is valued at the first close's date, and moves
	// by 0 on every component (CL6).
	for _, row := range strings.Split(string(mv), "\n") {
		if f := strings.Split(row, ","); len(f) > 7 && f[5] == ModelSetup && f[7] != "0" {
			t.Errorf("model set-up moved: %s", row)
		}
	}
	if !strings.Contains(string(mv), "Expected run-off") || !strings.Contains(string(mv), "reserve") {
		t.Errorf("movements.csv:\n%s", mv)
	}
}
