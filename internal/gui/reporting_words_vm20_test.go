package gui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// vm20CloseTexts runs a close of testdata/reporting/vm20 (in a temporary
// model folder) with the valuation file given and returns every text it
// says: its requirements, its information and each node's notes and
// reasons, with the plans it ran.
func vm20CloseTexts(t *testing.T, valuation string) ([]string, []*plan.Plan) {
	t.Helper()
	return closeTexts(t, "vm20", []string{"ebs", "market"}, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, "valuation.yaml"), []byte(valuation), 0o644); err != nil {
			t.Fatal(err)
		}
	}, "", func(root string) map[string][]string {
		return map[string][]string{"market": {filepath.Join(root, "testdata/reporting/market/goes_sets.yaml")}}
	})
}

// closeTexts runs a first close of the valuation name ("" the model's one)
// of testdata/reporting/<fixture> in a temporary model folder (the rest of
// testdata, the reporting fixtures named in links and the tables linked
// beside it), after edit has changed the copy (dir its folder), with the
// model's files of files(root), and returns every text it says: its
// requirements, its information and each node's notes and reasons, with
// the plans it ran.
func closeTexts(t *testing.T, fixture string, links []string, edit func(dir string), name string, files func(root string) map[string][]string) ([]string, []*plan.Plan) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	link := func(from, to string) {
		if err := os.Symlink(from, to); err != nil {
			t.Fatal(err)
		}
	}
	link(filepath.Join(repo, "tables"), filepath.Join(root, "tables"))
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			link(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name()))
		}
	}
	for _, d := range links {
		link(filepath.Join(repo, "testdata/reporting", d), filepath.Join(root, "testdata/reporting", d))
	}
	dir := filepath.Join(root, "testdata/reporting", fixture)
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting", fixture))); err != nil {
		t.Fatal(err)
	}
	edit(dir)
	proj := filepath.Join(dir, "projection.yaml")
	settings, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(settings, name)
	if err != nil {
		t.Fatal(err)
	}
	m := period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Files: files(root)}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	texts := append([]string(nil), run.Open...)
	raw, err := os.ReadFile(filepath.Join(p.Dir, "requirements.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if s, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			texts = append(texts, strings.Trim(s, `"`))
		}
	}
	for _, n := range run.Report.Nodes {
		if o, ok := run.Report.Output(n.ID); ok {
			if r, ok := o.(*compile.Result); ok {
				texts = append(append(texts, r.Notes...), r.Information...)
				if r.NotComputed != "" {
					texts = append(texts, r.NotComputed)
				}
			}
		}
	}
	reg := plan.NewRegistry()
	if err := compile.Register(reg); err != nil {
		t.Fatal(err)
	}
	pl, err := plan.LoadWith("../../regimes/us_stat/plan.yaml", reg)
	if err != nil {
		t.Fatal(err)
	}
	return texts, []*plan.Plan{pl}
}

// US4 kickback 1 (§6.9): what a real close of the VM-20 chapter says reads
// in the page's words: no engine key, step id, category key or solve
// argument name is left, whether the NPR's interest rates are blank (the
// first thing a user sees) or given.
func TestVM20CloseMessagesHaveNoKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	head := "format_version: 1\nbasis: us_stat\nhorizon_years: 5\ncloses: closes\nus_stat:\n  vm20:\n    prudent_estimate: pe.yaml\n    asset_rules: vm20_rules.yaml\n"
	full := head + "    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}\n" +
		"    elections: {set_certified: [ub/ulsg, ub/all_other, wb/all_other], det_certified: [ub/all_other, wb/all_other]}\n"
	key := regexp.MustCompile(`[a-z0-9]+_[a-z0-9_]+|[a-z0-9]+=[a-z0-9]|\bvm2[02]\b|\bfunction\b|\bsetting\.`)
	users := strings.NewReplacer("vm20_wl_u", "", "vm20_term", "", "vm20_ulsg", "", "vm20_wl", "", "vm20_rules.yaml", "", "pe.yaml", "", "goes_sets.yaml", "")
	file := regexp.MustCompile(`\S+\.(?:yaml|csv|txt)\b`)
	for name, valuation := range map[string]string{"blank rates": head, "rates given": full} {
		texts, plans := vm20CloseTexts(t, valuation)
		w := newReportingWords(plans)
		seen := map[string]bool{}
		for _, in := range texts {
			got := w.plain(in)
			if seen[got] {
				continue
			}
			seen[got] = true
			if k := key.FindString(file.ReplaceAllString(users.Replace(got), "")); k != "" {
				t.Errorf("%s: %q\n  reads %q, naming %s", name, in, got, k)
			}
		}
	}
}

// US4 kickback 2: a unit's words in a node title are the chapter's: an
// elected group by its name ("group g_ub, ULSG"), a blank one by its block
// and category, a category no chapter labels in plain words, with no
// category names written into the page's code.
func TestReportingNodeGroupWords(t *testing.T) {
	reg := plan.NewRegistry()
	if err := compile.Register(reg); err != nil {
		t.Fatal(err)
	}
	pl, err := plan.LoadWith("../../regimes/us_stat/plan.yaml", reg)
	if err != nil {
		t.Fatal(err)
	}
	w := newReportingWords([]*plan.Plan{pl})
	w.elected = []string{"g_ub"}
	for id, want := range map[string]string{
		"us_stat/vm20.dr_category/unit=g_ub/ulsg":       "for group g_ub, ULSG",
		"us_stat/vm20.dr/unit=ub/all_other/block=ub":    "for block ub, All Other, block ub",
		"us_stat/vm20.dr/unit=ub/payout_like":           "for block ub, payout like",
		"us_stat/vm20.minimum_gross/unit=g_ub/block=ub": "for group g_ub, block ub",
	} {
		if got := w.node(id); !strings.HasSuffix(got, want) {
			t.Errorf("node(%q) = %q, want it to end %q", id, got, want)
		}
	}
}
