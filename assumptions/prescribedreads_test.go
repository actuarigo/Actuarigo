package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// XL2a item 2: PrescribedTablesRead says which of VM-20's prescribed tables
// a run reads for a liability file, and agrees with what build reads: the
// Grading Table when the built block grades (not the industry table alone),
// the margin tables when it applies margins.
func TestPrescribedTablesRead(t *testing.T) {
	dir := t.TempDir()
	vbt, err := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "w.csv"), []byte("policy_year,rate\n1,1\n2,0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	grading := []string{vm20GradingFile}
	margins := []string{vm20BuhlmannFile, vm20LimitedFluct, vm20IndustryMargin}
	for _, c := range []struct {
		toward string
		want   []string
	}{
		{"", nil},
		{"    credibility: 0.5\n", nil}, // no industry table: the company table as given
		{"    table: VBT\n", margins},   // credibility blank (0): the industry table alone, with its margin
		{"    table: VBT\n    credibility: 0.19\n", margins},
		{"    table: VBT\n    credibility: 0.5\n", append(slices.Clone(grading), margins...)},
		{"    table: VBT\n    credibility: 0.5\n    margins: none\n", grading},
		{"    table: VBT\n    credibility: 0.5\n    weights: w.csv\n", nil},
		{"    table: VBT\n    credibility: 0.5\n    weights: w.csv\n    margins: vm20\n", margins},
		{"    table: VBT\n    credibility: 0.96\n    credibility_method: limited_fluctuation\n", append(slices.Clone(grading), margins...)},
	} {
		body := "basis_name: t\nmortality:\n"
		if c.toward != "" {
			body += "  toward:\n" + c.toward
		}
		body = strings.ReplaceAll(body, "VBT", vbt)
		p := filepath.Join(dir, "basis.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		got := PrescribedTablesRead(p)
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.toward, got, c.want)
		}
		// What build reads, for the same block.
		var f liabilityFile
		if _, err := yamlx.LoadWith(p, Options(nil), &f); err != nil {
			t.Fatal(err)
		}
		if f.Mortality == nil || f.Mortality.Toward == nil {
			continue
		}
		tw, err := f.Mortality.Toward.build(p)
		if err != nil {
			t.Fatal(err)
		}
		var read []string
		if tw != nil && tw.grading != nil && !tw.grading.industryOnly {
			read = append(read, grading...)
		}
		if tw != nil && tw.cm != nil {
			read = append(read, margins...)
		}
		if !slices.Equal(read, c.want) {
			t.Errorf("%q: build reads %v, the declaration says %v", c.toward, read, c.want)
		}
	}
	if got := PrescribedTablesRead(filepath.Join(dir, "missing.yaml")); got != nil {
		t.Errorf("a missing file: %v", got)
	}
}
