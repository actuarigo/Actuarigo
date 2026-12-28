//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A product's own rows put on Default on its page, on the fields whose blank
// is another setting's: the policies on Any other run as with the field left
// out, the others at the value typed.
func TestProductDefaultRowsRunAsLeftOut(t *testing.T) {
	for _, c := range []struct {
		name, line, page, file, points string
		keys                           []string
		at                             string // the block as typed, before the page
		after                          string // the line it goes after
		table                          bool   // a rules table: Default is Everyone else's box cleared
	}{
		{"level policy fee", "term", "features/post_level_term", "liability_assumptions_term_plt.yaml", "modelpoints_term_plt.csv", []string{"post_level_term.level_policy_fee_annual"},
			"  level_policy_fee_annual: [{sex: male, value: 10}, {value: 20}]\n", "\npost_level_term:\n", true},
		{"grade-off ages", "spia", "mortality", "liability_assumptions_spia.yaml", "modelpoints_spia.csv", []string{"mortality.rated_age_grade_off.start_age", "mortality.rated_age_grade_off.end_age"},
			"  rated_age_grade_off:\n    start_age: [{sex: male, value: 70}, {value: 75}]\n    end_age: [{sex: male, value: 90}, {value: 95}]\n", "\nmortality:\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, strings.NewReplacer(
				"modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml",
				"modelpoints_term_plt.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: liability_assumptions_term_plt.yaml").Replace(e2eProjection))
			layout := filepath.Join(e.td, "inforce", "actuarigo_spia.yaml")
			writeTo(t, layout, strings.Replace(kb8Read(t, layout), "\nfields:\n", "\nfields:\n  rated_years: {value: 5}\n", 1))
			path := filepath.Join(e.td, c.file)
			plain := kb8Read(t, path)
			if strings.Count(plain, c.after) != 1 {
				t.Fatal("fixture moved")
			}
			leftOut := e.policySummary(c.line)
			writeTo(t, path, strings.Replace(plain, c.after, c.after+c.at, 1))
			typed := e.policySummary(c.line)

			e.coldOpen("/product/" + c.line + "/" + c.page)
			for _, key := range c.keys {
				if rest := `[id="field-` + key + `"] table.rules tr:last-child input`; c.table {
					e.wait(`(document.querySelector(` + jsString(rest) + `) || {}).value === "20"`)
					e.typeIn(rest, "")
					continue
				}
				sel := `[data-varied="` + key + `"]`
				e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-summary]") + `)`)
				e.clickSel(sel + " [data-varied-summary]")
				e.sensPick(sel+" [data-branch-rest]", "default")
			}
			e.saveSens(c.name)
			saved := e.policySummary(c.line)
			moved := map[string]bool{}
			for id, p := range saved {
				if p[0] == "F" && p[1] != leftOut[id][1] {
					t.Errorf("%s, on Default, runs otherwise than with the field left out", id)
				}
				if p[0] == "M" && p[1] != typed[id][1] {
					t.Errorf("%s, on its own row, runs otherwise than before the save", id)
				}
				moved[p[0]] = moved[p[0]] || typed[id][1] != leftOut[id][1]
			}
			if !moved["F"] || !moved["M"] {
				t.Errorf("the values typed move only %v: the comparison shows nothing", moved)
			}
			e.noErrors(c.name)
		})
	}
}

// policySummary runs one line and gives each policy's sex and its results.
func (e *env) policySummary(line string) map[string][2]string {
	e.t.Helper()
	path := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(path)
	o.Out, o.Lines, o.PolicySummary, o.Seriatim, o.Sensitivities, o.Log = filepath.Join(e.t.TempDir(), "out"), line, true, true, "", io.Discard
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run: %v", err)
	}
	f, err := os.Open(filepath.Join(o.Out, line, "policy_summary.csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 3 {
		e.t.Fatalf("%d policies (%v)", len(rows)-1, err)
	}
	id, sex := slices.Index(rows[0], "id"), slices.Index(rows[0], "sex")
	if id < 0 || sex < 0 {
		e.t.Fatalf("no id or sex in %v", rows[0])
	}
	out := map[string][2]string{}
	for _, r := range rows[1:] {
		out[r[id]] = [2]string{r[sex], strings.Join(r, ",")}
	}
	return out
}
