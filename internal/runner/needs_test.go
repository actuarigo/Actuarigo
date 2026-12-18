package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// annuityExtractRun runs one line of product on the in-force rows given
// (header first) through the layout text given, and returns its output
// files by path under the run's folder, with the projection file's hash
// (which the summaries record; it names the run's own folder) written as
// <projection>.
func annuityExtractRun(t *testing.T, product, basis, layout string, rows []string) map[string][]byte {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	inforce := write("inforce.csv", strings.Join(rows, "\n")+"\n")
	lp := write("layout.yaml", layout)
	projText := "valuation_date: 2026-01-31\nhorizon_years: 40\ntime_step: monthly\n" + fixtureBlock(t, filepath.Join(td, basis)) + "lines_of_business:\n  - name: annuities\n    product: " + product +
		"\n    inforce: " + inforce + "\n    inforce_layout: " + lp + "\n    assumptions: " + filepath.Join(td, basis) + "\n"
	proj := write("projection.yaml", projText)
	out := filepath.Join(dir, "out")
	o := Options{Projection: proj, Nonforfeiture: "none", Financials: filepath.Join(td, "financials.yaml"), Out: out, PolicySummary: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	sum := sha256.Sum256([]byte(projText))
	hash := hex.EncodeToString(sum[:])
	err = filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(out, p)
		files[rel] = bytes.ReplaceAll(b, []byte(hash), []byte("<projection>"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// withoutFields is a shipped layout's text without the lines mapping the
// given fields.
func withoutFields(t *testing.T, path string, fields ...string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, line := range strings.Split(string(raw), "\n") {
		drop := false
		for _, f := range fields {
			drop = drop || strings.HasPrefix(line, "  "+f+":")
		}
		if !drop {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

// sameRuns compares two runs' output files, byte for byte, but those
// named in skip (the policy summary, which echoes each record's inputs).
func sameRuns(t *testing.T, what string, a, b map[string][]byte, skip ...string) {
	t.Helper()
	if len(a) != len(b) || len(a) == 0 {
		t.Errorf("%s: %d files, %d files", what, len(a), len(b))
	}
	for name, x := range a {
		if slices.Contains(skip, filepath.Base(name)) || filepath.Base(name) == "run_inputs.csv" || filepath.Base(name) == ManifestFile { // run_inputs.csv: which files each run read
			continue
		}
		if !bytes.Equal(x, b[name]) {
			t.Errorf("%s: %s differs", what, name)
		}
	}
}

// singlePremiumRows are the single premium rows of an in-force CSV, each
// with its policy_count set to 1 (header first), edited by set when given
// (col: each header's index), which drops the row by returning false.
func singlePremiumRows(t *testing.T, path string, set func(col map[string]int, c []string) bool) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	col := map[string]int{}
	for i, h := range strings.Split(lines[0], ",") {
		col[h] = i
	}
	out := []string{lines[0]}
	for _, line := range lines[1:] {
		c := strings.Split(line, ",")
		if c[col["premium_mode"]] != "single" || c[col["pay_years"]] != "1" {
			continue
		}
		c[col["policy_count"]] = "1"
		if set != nil && !set(col, c) {
			continue
		}
		out = append(out, strings.Join(c, ","))
	}
	if len(out) < 3 {
		t.Fatalf("%s: %d single premium rows", path, len(out)-1)
	}
	return out
}

// An FDA or FIA layout that maps no count, mode or paying period (1 policy,
// single premium, 1 year) projects its line exactly as the shipped layout
// that maps them on the same data; and, the minimum cash value given, one
// that maps no premium either.
func TestAnnuityLayoutDefaultsByteIdentical(t *testing.T) {
	td := "../../testdata"
	for _, c := range []struct {
		product, inforce, layout, basis string
	}{
		{"fda", "inforce/fda_e2e.csv", "inforce/actuarigo_fda.yaml", "liability_assumptions_fda.yaml"},
		{"fia", "modelpoints_fia.csv", "inforce/actuarigo_fia.yaml", "liability_assumptions_fia.yaml"},
	} {
		t.Run(c.product, func(t *testing.T) {
			layout := filepath.Join(td, c.layout)
			full, err := os.ReadFile(layout)
			if err != nil {
				t.Fatal(err)
			}
			rows := singlePremiumRows(t, filepath.Join(td, c.inforce), nil)
			base := annuityExtractRun(t, c.product, c.basis, string(full), rows)
			sameRuns(t, "no count, mode or pay years", base,
				annuityExtractRun(t, c.product, c.basis, withoutFields(t, layout, "policy_count", "premium_mode", "pay_years"), rows))
			// The minimum cash value given on every row: no premium needed,
			// but by a contract issued in the valuation month (it pays it in
			// month 1, so it is left out). The policy summary echoes the
			// premium read (0), so differs.
			withMin := singlePremiumRows(t, filepath.Join(td, c.inforce), func(col map[string]int, r []string) bool {
				r[col["minimum_cash_value"]] = r[col["modal_premium"]]
				return !strings.HasPrefix(r[col["issue_date"]], "2026-01")
			})
			sameRuns(t, "no premium either", annuityExtractRun(t, c.product, c.basis, string(full), withMin),
				annuityExtractRun(t, c.product, c.basis, withoutFields(t, layout, "policy_count", "premium_mode", "pay_years", "modal_premium"), withMin), "policy_summary.csv")
		})
	}
}
