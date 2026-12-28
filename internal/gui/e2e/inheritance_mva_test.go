//go:build e2e

package e2e

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// Run the saved file, independent of any open page or registered sensitivities.
func (e *env) resetRun(line, file string, every bool) map[string][]byte {
	e.t.Helper()
	return unsigned(e.t, filepath.Join(e.resetOutput(line, file, every), line))
}

func (e *env) resetOutput(line, file string, every bool) string {
	e.t.Helper()
	dir := e.t.TempDir()
	sens := filepath.Join(dir, "sensitivities.yaml")
	target := "lines:\n      " + line + ": " + file
	if every {
		target = "all_lines: " + file
	}
	writeTo(e.t, sens, "format_version: 2\nsensitivities:\n  - name: compare\n    "+target+"\n")
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Lines, o.Sensitivities = filepath.Join(dir, "out"), line, sens
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatal(err)
	}
	return filepath.Join(o.Out, "sensitivities", "compare")
}

func TestACT120MarketValueAdjustmentDefault(t *testing.T) {
	const fda, iswl, fia = 0, 1, 2
	for _, sequence := range []struct {
		name  string
		steps []int
	}{
		{"fda", []int{fda, fda}},
		{"iswl", []int{iswl, iswl}},
		{"fia", []int{fia, fia}},
		{"together", []int{fia, fda, iswl, fia}},
	} {
		t.Run(sequence.name, func(t *testing.T) {
			products := []struct{ line, section, key, parent, block, terms string }{
				{"fda", "features/mva", "account_value.contract", "liability_assumptions_fda.yaml", "account_value:\n  contract:\n    ", "period_months: 12, renews: true, "},
				{"iswl", "features/surrender", "interest_sensitive_whole_life", "iswl_mva.yaml", "interest_sensitive_whole_life:\n  ", ""},
				{"fia", "features/mva", "fixed_indexed_annuity.contract", "liability_assumptions_fia.yaml", "fixed_indexed_annuity:\n  contract:\n    ", "period_months: 84, reference_rate: 0.03, "},
			}
			projection := strings.Replace(e2eProjection, "modelpoints_iswl.csv", "modelpoints_iswl_mva.csv", 1)
			for _, p := range products {
				projection = strings.Replace(projection, "assumptions: liability_assumptions_"+p.line+".yaml", "assumptions: adjusted_"+p.line+".yaml", 1)
			}
			e := newEnvWith(t, projection)
			file := e.sensFile("adjustment", "")
			const unrelated = "discount_rate: 0.03\n"
			writeTo(t, file, readText(t, file)+unrelated)
			control := e.sensFile("control", "")
			writeTo(t, control, readText(t, file))
			type results = map[string][]byte
			on, off := map[string]results{}, map[string]results{}
			for _, p := range products {
				base := filepath.Join(e.td, "adjusted_"+p.line+".yaml")
				body := "format_version: 2\nextends: " + p.parent + "\n" + p.block + "market_value_adjustment: {" + p.terms + "market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}\n"
				writeTo(t, base, body)
				defer func() {
					if readText(t, base) != body {
						t.Error("changed base", base)
					}
				}()
			}
			for _, tc := range products {
				disabledFile := e.sensFile("off_"+tc.line, "")
				writeTo(t, disabledFile, readText(t, control)+tc.block+"market_value_adjustment: ~\n")
				inherited := e.resetRun(tc.line, control, true)
				disabled := e.resetRun(tc.line, disabledFile, true)
				on[tc.line], off[tc.line] = inherited, disabled
				reserve := func(out map[string][]byte) string {
					rows := csvRows(t, out["aggregate_summary.csv"])
					if len(rows) < 2 || !slices.Contains(rows[0], "opening_reserve") {
						t.Fatal("missing opening reserve")
					}
					return rows[1][slices.Index(rows[0], "opening_reserve")]
				}
				if reserve(inherited) == reserve(disabled) {
					t.Error("adjustment did not move the opening reserve")
				}
				t.Logf("%s inherited %s, Off %s", tc.line, reserve(inherited), reserve(disabled))
			}
			e.openSens("adjustment", "", file, products[0].section)
			row := func(i int) string { return "[id='field-" + products[i].key + ".market_value_adjustment']" }
			open := func(i int) { e.coldOpen(sensRoute("adjustment", "", products[i].section)) }
			check := func(i int, mask int) {
				t.Helper()
				state := "on"
				if mask == (1<<len(products))-1 {
					state = "off"
				} else if mask == 0 {
					state = "base"
				}
				if got, _ := e.switchState("mva"); got != state {
					t.Errorf("mask %d switch %s, want %s", mask, got, state)
				}
				if mask&(1<<i) != 0 {
					text := e.fieldText(row(i))
					if !strings.Contains(text, "no adjustment") || !strings.Contains(text, "Default") || !slices.Contains(e.sensMenu(row(i)), "Default✓") {
						t.Errorf("%s Default missing: %q", products[i].line, text)
					}
				} else if !slices.Contains(e.sensMenu(row(i)), "Base✓") {
					t.Errorf("%s Base missing", products[i].line)
				}
			}
			// Cycle through single Defaults, all Defaults and a partial restore.
			mask := 0
			for _, i := range sequence.steps {
				open(i)
				mode := "default"
				if mask&(1<<i) != 0 {
					mode = "base"
				}
				mask ^= 1 << i
				e.sensPick(row(i), mode)
				e.quietPage()
				check(i, mask)
				e.saveSens(mode)
				saved := readText(t, file)
				if !strings.Contains(saved, unrelated) {
					t.Errorf("lost unrelated rate: %s", saved)
				}
				// Validate the complete file against every targeted product.
				// The load report also records keys belonging to other products.
				// Generate those warnings independently from the expected set.
				manual := e.sensFile("manual", "")
				body := readText(t, control)
				// notApplied emits warnings in YAML order. Follow the
				// assumption schema order, independent of click order.
				for _, j := range []int{fda, fia, iswl} {
					p := products[j]
					if mask&(1<<j) != 0 {
						body += p.block + "market_value_adjustment: ~\n"
					}
				}
				writeTo(t, manual, body)
				reports := e.resetOutput("fda,iswl,fia", manual, true)
				dir := e.resetOutput("fda,iswl,fia", file, true)
				count := 0
				for j, p := range products {
					selected := mask&(1<<j) != 0
					if selected {
						count++
					}
					if strings.Contains(saved, p.block+"market_value_adjustment: ~") != selected {
						t.Errorf("wrong %s ownership: %s", p.line, saved)
					}

					open(j)
					check(j, mask)
					want := on[p.line]
					if selected {
						want = off[p.line]
					}
					expected := unsigned(t, filepath.Join(reports, p.line))
					// Require the same numerical output as the isolated line,
					// plus the complete multi-product load report.
					for name, data := range want {
						if name != "load_report.csv" && !slices.Equal(data, expected[name]) {
							t.Errorf("manual %s differs from isolated control in %s", p.line, name)
						}
					}
					if diff := differing(expected, unsigned(t, filepath.Join(dir, p.line))); len(diff) > 0 {
						t.Errorf("mask %d %s differs in %v", mask, p.line, diff)
					}
				}
				if strings.Count(saved, "market_value_adjustment:") != count {
					t.Errorf("stale terms: %s", saved)
				}
				e.saveSens("untouched")
				if readText(t, file) != saved {
					t.Error("untouched save changed file")
				}
			}
		})
	}
}
