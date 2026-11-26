//go:build e2e

package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// SN4 §3 (P8): Scale end to end. On a copy of testdata/examples_legacy/alm with the
// repo's tables/ beside it, for each number source (a value, a list by year,
// Varies by rules, an in-force column, a table, a table read at the
// anniversary) on one liability input and one class input: Scale × 1.1
// through the page, and the sensitivity's results equal a run of a
// hand-written base with that input's values multiplied by 1.1. §4 (P9):
// the files the base run reads are byte-identical after.

// sn4Num is x × m as the engine computes it, written so that it reads back
// as the same number.
func sn4Num(x, m float64) string { return strconv.FormatFloat(x*m, 'g', -1, 64) }

func sn4List(xs []float64, m float64) string {
	var out []string
	for _, x := range xs {
		out = append(out, sn4Num(x, m))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// sn4Edit replaces old with new in a model's file, failing when old is not
// there.
func sn4Edit(t *testing.T, model, file, old, new string) {
	t.Helper()
	p := filepath.Join(model, file)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s has no %q", file, old)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(raw), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sn4Column adds a column to a CSV file: each record's value f(i).
func sn4Column(t *testing.T, model, file, name string, f func(i int) string) {
	t.Helper()
	p := filepath.Join(model, file)
	raw, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	lines[0] += "," + name
	for i := 1; i < len(lines); i++ {
		lines[i] += "," + f(i-1)
	}
	os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func sn4Write(t *testing.T, model, file, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(model, file), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The ALM starter's lapse rates (the rule every other plan reads) and its
// bonds' default rates by rating, as shipped.
var (
	sn4Lapse      = []float64{0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08}
	sn4Lapse5     = []float64{0.02, 0.03, 0.035, 0.04, 0.05, 0.20, 0.08}
	sn4Ratings    = []string{"AAA", "AA", "A", "BBB", "BB"}
	sn4RatingRate = []float64{0.0001, 0.0002, 0.0005, 0.0015, 0.0060}
)

const sn4ShippedLapse = "  rates_by_policy_year:\n    - {plan: SPDA5, value: [0.02, 0.03, 0.035, 0.04, 0.05, 0.20, 0.08]}\n    - {value: [0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08]}\n"

const sn4ShippedRate = "  rate:                      # annual, by rating; the last row is every other holding\n    - {rating: AAA, value: 0.0001}\n    - {rating: AA, value: 0.0002}\n    - {rating: A, value: 0.0005}\n    - {rating: BBB, value: 0.0015}\n    - {rating: BB, value: 0.0060}\n    - {value: 0.0020}\n"

// sn4ScaleCase is one source on one input: base writes the base's form of
// it with its values × m (1 the base, 1.1 the hand-written scaled base).
type sn4ScaleCase struct {
	source, key string
	asset       bool
	base        func(t *testing.T, model string, m float64)
}

var sn4ScaleCases = []sn4ScaleCase{
	{"a value", "expenses.per_policy_annual", false, func(t *testing.T, model string, m float64) {
		sn4Edit(t, model, "liability_assumptions.yaml", "  per_policy_annual: 75.00", "  per_policy_annual: "+sn4Num(75, m))
	}},
	{"a list by year", "lapse.rates_by_policy_year", false, func(t *testing.T, model string, m float64) {
		sn4Edit(t, model, "liability_assumptions.yaml", sn4ShippedLapse, "  rates_by_policy_year: "+sn4List(sn4Lapse, m)+"\n")
	}},
	{"Varies by rules", "lapse.rates_by_policy_year", false, func(t *testing.T, model string, m float64) {
		sn4Edit(t, model, "liability_assumptions.yaml", sn4ShippedLapse, "  rates_by_policy_year:\n    - {plan: SPDA5, value: "+sn4List(sn4Lapse5, m)+"}\n    - {value: "+sn4List(sn4Lapse, m)+"}\n")
	}},
	{"an in-force column", "expenses.per_policy_annual", false, func(t *testing.T, model string, m float64) {
		sn4Column(t, model, "inforce.csv", "my_expense", func(i int) string { return sn4Num(float64(60+10*i), m) })
		raw, _ := os.ReadFile(filepath.Join(model, "inforce_layout.yaml"))
		sn4Write(t, model, "inforce_layout.yaml", string(raw)+"\nattributes:\n  my_expense: {column: my_expense}\n")
		sn4Edit(t, model, "liability_assumptions.yaml", "  per_policy_annual: 75.00", "  per_policy_annual: {from_inforce: my_expense, default: "+sn4Num(75, m)+"}")
	}},
	{"a table", "lapse.rates_by_policy_year", false, func(t *testing.T, model string, m float64) {
		var b strings.Builder
		b.WriteString("policy_year,rate\n")
		for i, x := range sn4Lapse {
			fmt.Fprintf(&b, "%d,%s\n", i+1, sn4Num(x, m))
		}
		sn4Write(t, model, "lapse_by_year.csv", b.String())
		sn4Edit(t, model, "liability_assumptions.yaml", sn4ShippedLapse, "  rates_by_policy_year: {from_table: lapse_by_year.csv}\n")
	}},
	{"a table at the anniversary", "lapse.rates_by_policy_year", false, func(t *testing.T, model string, m float64) {
		var b strings.Builder
		b.WriteString("attained_age,rate\n")
		for age := 40; age <= 120; age += 5 {
			fmt.Fprintf(&b, "%d,%s\n", age, sn4Num(0.02+0.001*float64(age-40), m))
		}
		sn4Write(t, model, "lapse_by_age.csv", b.String())
		sn4Edit(t, model, "liability_assumptions.yaml", sn4ShippedLapse, "  rates_by_policy_year: {from_table: lapse_by_age.csv}\n")
	}},
	{"a value", "defaults.rate", true, func(t *testing.T, model string, m float64) {
		sn4Edit(t, model, "assets/bonds_assumptions.yaml", sn4ShippedRate, "  rate: "+sn4Num(0.002, m)+"\n")
	}},
	{"a list by year", "defaults.scalar_by_projection_year", true, func(t *testing.T, model string, m float64) {
		raw, _ := os.ReadFile(filepath.Join(model, "assets/bonds_assumptions.yaml"))
		sn4Write(t, model, "assets/bonds_assumptions.yaml", strings.Replace(string(raw), sn4ShippedRate, sn4ShippedRate+"  scalar_by_projection_year: "+sn4List([]float64{1, 1.2, 1.5, 2}, m)+"\n", 1))
	}},
	{"Varies by rules", "defaults.rate", true, func(t *testing.T, model string, m float64) {
		var b strings.Builder
		b.WriteString("  rate:\n")
		for i, r := range sn4Ratings {
			fmt.Fprintf(&b, "    - {rating: %s, value: %s}\n", r, sn4Num(sn4RatingRate[i], m))
		}
		fmt.Fprintf(&b, "    - {value: %s}\n", sn4Num(0.002, m))
		sn4Edit(t, model, "assets/bonds_assumptions.yaml", sn4ShippedRate, b.String())
	}},
	{"an in-force column", "defaults.rate", true, func(t *testing.T, model string, m float64) {
		sn4Column(t, model, "assets/holdings.csv", "my_default", func(i int) string { return sn4Num(0.001*float64(i+1), m) })
		raw, _ := os.ReadFile(filepath.Join(model, "formats/assets/starter_bonds.yaml"))
		sn4Write(t, model, "formats/assets/starter_bonds.yaml", string(raw)+"attributes:\n  my_default: {column: my_default}\n")
		sn4Edit(t, model, "assets/bonds_assumptions.yaml", sn4ShippedRate, "  rate: {from_holdings: my_default, default: "+sn4Num(0.002, m)+"}\n")
	}},
	{"a table", "defaults.rate", true, func(t *testing.T, model string, m float64) {
		var b strings.Builder
		b.WriteString("rating,value\n")
		for i, r := range sn4Ratings {
			fmt.Fprintf(&b, "%s,%s\n", r, sn4Num(sn4RatingRate[i], m))
		}
		sn4Write(t, model, "assets/default_by_rating.csv", b.String())
		sn4Edit(t, model, "assets/bonds_assumptions.yaml", sn4ShippedRate, "  rate: {from_table: default_by_rating.csv}\n")
	}},
	{"a table at the anniversary", "defaults.rate", true, func(t *testing.T, model string, m float64) {
		var b strings.Builder
		b.WriteString("years_to_maturity,value\n")
		for y := 0; y <= 30; y += 2 {
			fmt.Fprintf(&b, "%d,%s\n", y, sn4Num(0.0005+0.0002*float64(y), m))
		}
		sn4Write(t, model, "assets/default_by_term.csv", b.String())
		sn4Edit(t, model, "assets/bonds_assumptions.yaml", sn4ShippedRate, "  rate: {from_table: default_by_term.csv}\n")
	}},
}

// sn4Sums are a folder's files' checksums (but the sensitivities').
func sn4Sums(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.IsDir() && d.Name() == "sens" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "sensitivities.yaml" {
			return nil
		}
		raw, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[rel] = fmt.Sprintf("%x", sha256.Sum256(raw))
		return nil
	})
	return out
}

// sn4RunTo runs a model's e2e run file into out (sens: the sensitivities to
// run; none, the base alone).
func sn4RunTo(t *testing.T, model, out string, sens ...string) {
	t.Helper()
	if err := sn4TryRun(t, model, out, sens...); err != nil {
		t.Fatalf("the run: %v", err)
	}
}

// sn4TryRun is sn4RunTo, the run's error returned.
func sn4TryRun(t *testing.T, model, out string, sens ...string) error {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = out
	if len(sens) == 0 {
		o.Sensitivities = ""
	}
	o.SensitivitiesRun = sens
	return runner.Run(context.Background(), o)
}

// sn4CompareCSV compares every CSV a sensitivity wrote (under its folder,
// got) with the same file of a base run (want): the same shape, each
// number within 1e-12 of it relatively. The load reports name the input
// files, which differ: left out. Returns the largest relative difference.
func sn4CompareCSV(t *testing.T, got, want string) float64 {
	t.Helper()
	worst, files := 0.0, 0
	filepath.WalkDir(got, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") || strings.Contains(d.Name(), "load_report") {
			return nil
		}
		rel, _ := filepath.Rel(got, p)
		a, b := sn4ReadCSV(p), sn4ReadCSV(filepath.Join(want, rel))
		if b == nil {
			t.Errorf("%s: the hand-written base wrote no such file", rel)
			return nil
		}
		files++
		if len(a) != len(b) {
			t.Errorf("%s: %d rows, the hand-written base's %d", rel, len(a), len(b))
			return nil
		}
		for i := range a {
			if len(a[i]) != len(b[i]) {
				t.Errorf("%s row %d: %d cells, the base's %d", rel, i, len(a[i]), len(b[i]))
				continue
			}
			for j := range a[i] {
				if strings.HasPrefix(b[0][j], "attr_") {
					continue // an in-force attribute's value as the file has it
				}
				x, e1 := strconv.ParseFloat(a[i][j], 64)
				y, e2 := strconv.ParseFloat(b[i][j], 64)
				if e1 != nil || e2 != nil {
					continue
				}
				d := math.Abs(x - y)
				if s := math.Max(math.Abs(x), math.Abs(y)); s > 1 {
					d /= s
				}
				worst = math.Max(worst, d)
				if d > 1e-12 {
					t.Errorf("%s row %d %s: %s, the hand-written base's %s", rel, i, b[0][j], a[i][j], b[i][j])
					return nil
				}
			}
		}
		return nil
	})
	if files == 0 {
		t.Errorf("the sensitivity wrote no CSV under %s", got)
	}
	return worst
}

func sn4ReadCSV(p string) [][]string {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	return rows
}

// sn4ScaleOpen are the cases that fail today, each with why: reported for
// review, not fixed in SN4.
var sn4ScaleOpen = map[string]string{}

func TestSN4ScaleEveryNumberSource(t *testing.T) {
	for _, c := range sn4ScaleCases {
		side := "liability"
		if c.asset {
			side = "class"
		}
		t.Run(side+" "+c.key+" "+c.source, func(t *testing.T) {
			// The base: the starter with the input on that source.
			_, model := newStarterEnv(t, "alm")
			c.base(t, model, 1)
			run := filepath.Join(model, "e2e_run.yaml")
			raw, _ := os.ReadFile(run)
			os.WriteFile(run, append(raw, []byte("sensitivities: sensitivities.yaml\n")...), 0o644)
			// The hand-written base, its values × 1.1, beside it.
			root := t.TempDir()
			scaled := filepath.Join(root, "testdata", "examples_legacy", "alm")
			copyExcept(t, filepath.Join("../../..", "testdata", "examples_legacy", "alm"), scaled, "")
			copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(root, "tables"), "")
			c.base(t, scaled, 1.1)
			raw, _ = os.ReadFile(filepath.Join(scaled, "run.yaml"))
			os.WriteFile(filepath.Join(scaled, "e2e_run.yaml"), []byte(strings.Replace(string(raw), "out: ../../../output/starter_alm", "out: "+filepath.Join(root, "out"), 1)), 0o644)

			e := startStarter(t, model)
			before := sn4Sums(model)
			sel := "[id='field-" + c.key + "']"
			if c.asset {
				e.sn4Create(`{name: "x", portfolios: ["starter"]}`)
				e.open(stressRoute("x", "starter", "") + "?field=" + c.key)
			} else {
				e.sn4Create(`{name: "x", lines: ["fda"]}`)
				e.open(sensRoute("x", "fda", "") + "?field=" + c.key)
			}
			e.wait(`!!document.querySelector("` + sel + ` .num[data-source=base]")`)
			e.sensPick(sel, "scale")
			e.wait(`!!document.querySelector("` + sel + ` input[data-operand]")`)
			e.typeIn(sel+" input[data-operand]", "1.1")
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("not saved")
			}
			var file string
			e.js(`(async () => { const { model } = await import("./model.js"); const { sensFile } = await import("./pages/sensitivities.js"); const { api } = await import("./api.js");
				const m = await model(true); const { path } = await sensFile(m.st); const d = await api.doc("sensitivities", path, "", true);
				const s = d.values.sensitivities.find((x) => x.name === "x"); const f = (s.lines || s.portfolios || [])[0][1];
				return path.replace(/[\\/][^\\/]*$/, "") + "/" + f; })()`, &file)
			got := sensKeys(t, file)
			if !regexp.MustCompile(`(^|\|)` + regexp.QuoteMeta(c.key[strings.LastIndex(c.key, ".")+1:]) + `: \{times: 1\.1\}($|\|)`).MatchString(got) {
				t.Fatalf("the sensitivity's file: %s", got)
			}
			out := filepath.Join(t.TempDir(), "out")
			err := sn4TryRun(t, model, out, "x")
			sn4SameSums(t, "a base file", before, sn4Sums(model))
			if why, listed := sn4ScaleOpen[side+" "+c.key+" "+c.source]; listed {
				// On the exceptions list: reported, not fixed.
				if err == nil {
					t.Errorf("listed (%s), but the run now passes: take it off sn4ScaleOpen", why)
				} else {
					t.Logf("SN4 exception (%s): %v", why, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("the run: %v", err)
			}
			want := filepath.Join(t.TempDir(), "out")
			sn4RunTo(t, scaled, want)
			worst := sn4CompareCSV(t, filepath.Join(out, "sensitivities", "x"), want)
			// The scale moved the results (the case is not a no-op).
			if moved := sn4Moved(t, filepath.Join(out, "sensitivities", "x"), out); !moved {
				t.Errorf("Scale × 1.1 on %s moved no result", c.key)
			}
			t.Logf("%s on %s: the sensitivity's results equal the hand-written base's (largest relative difference %.3g)", c.source, c.key, worst)
			e.noErrors("SN4 §3 " + c.source)
		})
	}
}

// sn4Moved: some CSV the sensitivity wrote differs from the base run's.
func sn4Moved(t *testing.T, sens, base string) bool {
	moved := false
	filepath.WalkDir(sens, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") || strings.Contains(d.Name(), "load_report") {
			return nil
		}
		rel, _ := filepath.Rel(sens, p)
		a, b := sn4ReadCSV(p), sn4ReadCSV(filepath.Join(base, rel))
		if !slices.EqualFunc(a, b, func(x, y []string) bool { return slices.Equal(x, y) }) {
			moved = true
		}
		return nil
	})
	return moved
}

// sn4Create makes sensitivities through New sensitivity's request
// (POST /api/sensitivities/create), each JSON.
func (e *env) sn4Create(reqs ...string) {
	e.t.Helper()
	e.open("/sensitivities/all")
	for _, r := range reqs {
		var res struct {
			Ok     bool
			Errors []string
		}
		e.js(`(async () => { const { api } = await import("./api.js"); return await api.createSensitivity(`+r+`); })()`, &res)
		if !res.Ok {
			e.t.Fatalf("create %s: %v", r, res.Errors)
		}
	}
}

func sn4SameSums(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for _, k := range slices.Sorted(maps.Keys(before)) {
		if after[k] != before[k] {
			t.Errorf("%s: %s changed (P9)", what, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(after)) {
		if _, ok := before[k]; !ok {
			t.Errorf("%s: %s is new (P9)", what, k)
		}
	}
}
