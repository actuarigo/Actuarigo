package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// backslashModel writes a small model whose files name each other in
// folders, with sep between a path's folders (mixed: the last one is /).
func backslashModel(t *testing.T, sep string, mixed bool) string {
	t.Helper()
	dir := t.TempDir()
	put := func(rel, text string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(p string) string {
		i := strings.LastIndex(p, "/")
		if mixed && strings.Count(p, "/") > 1 {
			return strings.ReplaceAll(p[:i], "/", sep) + p[i:]
		}
		return strings.ReplaceAll(p, "/", sep)
	}
	read := func(rel string) string {
		raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	mortality, err := os.ReadFile("../../tables/USA_Mortality/2015_preneed_basic_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	put("tables/deep/mortality.csv", string(mortality))
	put("inforce/term.csv", read("modelpoints_term.csv"))
	put("inforce/format.yaml", read("inforce/actuarigo_standard.yaml"))
	put("scenarios/rates.yaml", strings.ReplaceAll(read("interest_scenarios_3.yaml"), "interest_scenarios_3.csv", link("csv/rates.csv")))
	put("scenarios/csv/rates.csv", read("interest_scenarios_3.csv"))
	basis := strings.Replace(read("liability_assumptions_term.yaml"), "../tables/USA_Mortality/2015_preneed_basic_alb.csv", link("../../tables/deep/mortality.csv"), 1)
	put("assumptions/base/term.yaml", basis)
	put("assumptions/base/lapse/t10.csv", read("tableindex/lapse_rule_t10.csv"))
	put("assumptions/term.yaml", "extends: "+link("base/term.yaml")+`
lapse:
  rates_by_policy_year:
    - {plan: [T10, T20], from_table: `+link("base/lapse/t10.csv")+`}
    - {value: [0.08, 0.06, 0.05, 0.04, 0.035, 0.03]}
`)
	put("projection.yaml", `valuation_date: 2026-01-31
horizon_years: 30
time_step: monthly
scenarios: {interest: `+link("scenarios/rates.yaml")+`, run: 1}
lines_of_business:
  - name: term
    product: term
    reserve_method: pv_cash_flows
    inforce: `+link("inforce/term.csv")+`
    inforce_layout: `+link("inforce/format.yaml")+`
    assumptions: `+link("assumptions/term.yaml")+`
  - name: term_slash # the same files, always written with /
    product: term
    reserve_method: pv_cash_flows
    inforce: inforce/term.csv
    inforce_layout: inforce/format.yaml
    assumptions: assumptions/term.yaml
`)
	return dir
}

// A model saved with \ in its relative paths runs, on every system, to the
// numbers of the same model written with / (ACT-386); loading it changes no
// file. The recorded hashes of the input files differ: their text does.
func TestRunBackslashPaths(t *testing.T) {
	hash := regexp.MustCompile(`\b[0-9a-f]{64}\b`)
	run := func(sep string, mixed bool) map[string]string {
		t.Helper()
		dir := backslashModel(t, sep, mixed)
		before := filesUnder(t, dir)
		out := t.TempDir()
		if err := Run(context.Background(), Options{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none", Out: out, Workers: 2, Detail: "all"}); err != nil {
			t.Fatalf("paths with %s: %v", sep, err)
		}
		for name, text := range filesUnder(t, dir) {
			if !bytes.Equal(before[name], text) {
				t.Errorf("the run changed %s", name)
			}
		}
		got := map[string]string{}
		for name, raw := range filesUnder(t, out) {
			text := string(raw)
			switch filepath.Base(name) {
			case ManifestFile:
				continue // when it ran
			case "run_inputs.csv": // the files it read, without size, time and hash
				var b strings.Builder
				for _, l := range strings.Split(text, "\n") {
					if f := strings.Split(l, ","); len(f) > 1 && strings.Contains(f[1], dir) {
						b.WriteString(f[0] + " " + strings.TrimPrefix(f[1], dir) + "\n")
					}
				}
				text = b.String()
				if !strings.Contains(text, filepath.FromSlash("base/lapse/t10.csv")) || strings.Contains(filepath.ToSlash(text), `\`) {
					t.Errorf("paths with %s: the run's inputs\n%s", sep, text)
				}
			}
			got[name] = hash.ReplaceAllString(strings.ReplaceAll(text, dir, "MODEL"), "HASH")
		}
		return got
	}
	want := run("/", false)
	if len(want) < 4 {
		t.Fatalf("the run wrote %d files", len(want))
	}
	for _, mixed := range []bool{false, true} {
		got := run(`\`, mixed)
		if len(got) != len(want) {
			t.Errorf("mixed %v: %d files, want %d", mixed, len(got), len(want))
		}
		for name := range want {
			if got[name] != want[name] {
				t.Errorf("mixed %v: %s differs from the run of the model with /", mixed, name)
			}
		}
	}
}
