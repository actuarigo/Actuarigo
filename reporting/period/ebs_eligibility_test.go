package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ebsHoldingsCategories rewrites the copied EBS fixture's holdings file,
// giving each holding the SBA category category returns for its asset ID.
func ebsHoldingsCategories(t *testing.T, dir string, category func(id string) string) {
	t.Helper()
	file := filepath.Join(dir, "assets/holdings.csv")
	lines := strings.Split(strings.TrimRight(readText(t, file), "\n"), "\n")
	if !strings.HasSuffix(lines[0], ",sba_category") {
		t.Fatalf("the fixture's last holdings column is not the SBA category: %s", lines[0])
	}
	for i := 1; i < len(lines); i++ {
		cut := strings.LastIndex(lines[i], ",")
		id, _, _ := strings.Cut(lines[i], ",")
		lines[i] = lines[i][:cut+1] + category(id)
	}
	write(t, file, strings.Join(lines, "\n")+"\n")
}

// The benchmark (EF1d): a block whose holdings file has no SBA category
// column solves to the same best estimate liability as the same file with
// every holding marked acceptable. A blank category counts as eligible, so
// a file with no column is a file of eligible holdings; before EF1d it was
// a solve with no assets.
func TestEBSBlankSBACategoryCounts(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	noColumn, _, info := ebsSBARun(t, func(dir string) {
		file := filepath.Join(dir, "assets/holdings.csv")
		lines := strings.Split(strings.TrimRight(readText(t, file), "\n"), "\n")
		for i := range lines {
			lines[i] = lines[i][:strings.LastIndex(lines[i], ",")]
		}
		if strings.Contains(lines[0], "sba_category") {
			t.Fatal("the holdings file keeps its SBA category column")
		}
		write(t, file, strings.Join(lines, "\n")+"\n")
		layout := filepath.Join(dir, "assets/layout.yaml")
		raw := readText(t, layout)
		without := strings.Replace(raw, "  sba_category: {column: sba_category}\n", "", 1)
		if without == raw {
			t.Fatal("the fixture's layout does not read the SBA category")
		}
		write(t, layout, without)
	})
	acceptable, _, _ := ebsSBARun(t, func(dir string) {
		ebsHoldingsCategories(t, dir, func(string) string { return "acceptable" })
	})
	bel := slices.Max(noColumn)
	if bel <= 0 {
		t.Fatalf("no SBA category column: best estimate liability %g", bel)
	}
	if bel != slices.Max(acceptable) || !slices.Equal(noColumn, acceptable) {
		t.Fatalf("no SBA category column: required values %v; every holding acceptable: %v", noColumn, acceptable)
	}
	if strings.Contains(info, "SBA category") {
		t.Fatalf("a file with no SBA category column is disclosed as leaving holdings out:\n%s", info)
	}
}

// Two holdings marked not eligible (EF1d): both are left out, their count
// and market value are disclosed on the close's information and beside the
// result the pages read, and the rest are held: the solve is the solve of
// a file holding only the rest. A blank category is not disclosed.
func TestEBSNotEligibleHoldingsLeftOut(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	left := []string{"b", "excluded"}
	model, _, dir := ebsFixture(t)
	ebsHoldingsCategories(t, dir, func(id string) string {
		switch {
		case slices.Contains(left, id):
			return "not_eligible"
		case id == "a":
			return "limited"
		}
		return ""
	})
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	id := "ebs/bel_sba/block=deal_7"
	info := readText(t, filepath.Join(p.Dir, RequirementsFile))
	if !strings.Contains(info, "2 holdings in segment fw_7 have SBA category not eligible: left out (market value 125,000,000); block deal_7") || strings.Contains(info, "no SBA category") {
		t.Fatalf("information:\n%s", info)
	}
	if !strings.Contains(info, yamlx.UnvettedNote) {
		t.Fatalf("the notice is gone:\n%s", info)
	}
	if excluded := scalar(t, p.Dir, id+"/excluded_assets"); excluded != 125_000_000 {
		t.Fatalf("left out %g", excluded)
	}
	notes := nodeOut(t, p.Dir, id+"/excluded_assets").Notes
	if !slices.Contains(notes, "2 holdings left out: SBA category not eligible (market value 125,000,000)") {
		t.Fatalf("the left-out part's notes: %v", notes)
	}
	rest, _, _ := ebsSBARun(t, func(dir string) {
		file := filepath.Join(dir, "assets/holdings.csv")
		var kept []string
		for i, line := range strings.Split(strings.TrimRight(readText(t, file), "\n"), "\n") {
			if id, _, _ := strings.Cut(line, ","); i == 0 || !slices.Contains(left, id) {
				kept = append(kept, line)
			}
		}
		write(t, file, strings.Join(kept, "\n")+"\n")
	})
	if bel := scalar(t, p.Dir, id); bel != slices.Max(rest) {
		t.Fatalf("best estimate liability %.17g; with only the rest in the file %.17g", bel, slices.Max(rest))
	}
}

// A valuation file that still lists eligible SBA categories is refused like
// any setting the basis does not have (EF1d: the list is removed).
func TestEBSCategoryListRefused(t *testing.T) {
	model, _, dir := ebsFixture(t)
	file := filepath.Join(dir, "reporting/setup.yaml")
	raw := readText(t, file)
	with := strings.Replace(raw, "  sba_curve: rf\n", "  sba_curve: rf\n  sba_categories: [acceptable, approval]\n", 1)
	if with == raw {
		t.Fatal("the fixture's valuation file has no risk-free curve line to add the list after")
	}
	write(t, file, with)
	set, err := projection.LoadSettings(model.Projection)
	if err == nil {
		var setupErr error
		setup, setupErr := LoadValuation(set, "")
		if err = setupErr; err == nil {
			p, newErr := open(t, setup, model).New(model, "2026-01-31", "")
			if err = newErr; err == nil {
				_, err = p.Run(context.Background())
			}
		}
	}
	if err == nil || !strings.Contains(err.Error(), `"sba_categories" is not a setting of`) {
		t.Fatalf("a valuation file listing eligible SBA categories: %v", err)
	}
}

// recordExpected regenerates the EBS fixture's frozen values when the
// environment variable EBS_RECORD is set, and does nothing otherwise: it
// rewrites the given names' lines of testdata/reporting/ebs/expected.yaml
// (and of the test's copy in dir, so the run that records also passes)
// with the values this build computed. Only for a change that is meant to
// move the fixture; the command is in the fixture's README.
func recordExpected(t *testing.T, dir string, got map[string]float64) {
	t.Helper()
	if os.Getenv("EBS_RECORD") == "" {
		return
	}
	frozen, err := filepath.Abs("../../testdata/reporting/ebs/expected.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(readText(t, frozen), "\n")
	for name, value := range got {
		found := false
		for i, ln := range lines {
			if strings.HasPrefix(ln, name+":") {
				lines[i], found = name+": "+strconv.FormatFloat(value, 'g', 17, 64), true
			}
		}
		if !found {
			t.Fatalf("expected.yaml has no line for %s", name)
		}
	}
	for _, file := range []string{frozen, filepath.Join(dir, "expected.yaml")} {
		write(t, file, strings.Join(lines, "\n"))
	}
}
