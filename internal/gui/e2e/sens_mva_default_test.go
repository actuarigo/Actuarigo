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

func mvaDefaultEnv(t *testing.T) *env {
	t.Helper()
	proj := strings.NewReplacer(
		"modelpoints_iswl.csv", "modelpoints_iswl_mva.csv",
		"assumptions: liability_assumptions_iswl.yaml", "assumptions: adjusted_iswl.yaml",
		"assumptions: liability_assumptions_fda.yaml", "assumptions: adjusted_fda.yaml",
	).Replace(e2eProjection)
	e := newEnvWith(t, proj)
	const terms = "{market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}\n"
	writeTo(t, filepath.Join(e.td, "adjusted_fda.yaml"), "format_version: 2\nextends: liability_assumptions_fda.yaml\naccount_value:\n  contract:\n    market_value_adjustment: "+terms)
	writeTo(t, filepath.Join(e.td, "adjusted_iswl.yaml"), "format_version: 2\nextends: iswl_mva.yaml\ninterest_sensitive_whole_life:\n  market_value_adjustment: "+terms)
	return e
}

// A row's Default turns off just that adjustment. The shared feature
// can still be on for other products whose terms come from Base.
func TestEveryProductMVADefault(t *testing.T) {
	for _, tc := range []struct{ line, section, key, block string }{
		{"fda", "features/mva", "account_value.contract.market_value_adjustment", "account_value:\n  contract:\n    market_value_adjustment: "},
		{"iswl", "features/surrender", "interest_sensitive_whole_life.market_value_adjustment", "interest_sensitive_whole_life:\n  market_value_adjustment: "},
	} {
		t.Run(tc.line, func(t *testing.T) {
			e := mvaDefaultEnv(t)
			file := e.sensFile("adjustment", "")
			row := "[id='field-" + tc.key + "']"
			e.openSens("adjustment", "", file, tc.section)
			e.wait(`!!document.querySelector("` + row + ` .src")`)
			e.sensPick(row, "default")
			check := func(stage string) {
				t.Helper()
				text := e.fieldText(row)
				if !strings.Contains(text, "Default") || !strings.Contains(text, "no adjustment") {
					t.Fatalf("%s: want Default with no adjustment, got %q", stage, text)
				}
				if !slices.Contains(e.sensMenu(row), "Default✓") {
					t.Fatalf("%s: Default is not selected", stage)
				}
			}
			check("preview")
			e.saveSens("MVA Default")
			off := e.sensFile("off", "")
			writeTo(t, off, "format_version: 2\n"+tc.block+"~\n")
			if got, want := ownKeys(t, file), ownKeys(t, off); !slices.Equal(got, want) {
				t.Fatalf("saved %q, want only %q", got, want)
			}
			first := readText(t, file)
			base := e.mvaResults(tc.line, e.sensFile("inherited", ""))
			disabled := e.mvaResults(tc.line, off)
			// The FDA's first summary row is unchanged. Its second row
			// and the ISWL's first row both have a binding adjustment.
			record := 1
			if tc.line == "fda" {
				record = 2
			}
			reserve := func(results map[string][]byte) string {
				t.Helper()
				rows := csvRows(t, results[filepath.Join(tc.line, "aggregate_summary.csv")])
				if len(rows) <= record {
					t.Fatalf("missing aggregate summary record %d", record)
				}
				i := slices.Index(rows[0], "opening_reserve")
				if i < 0 || len(rows[record]) <= i {
					t.Fatal("missing opening reserve")
				}
				return rows[record][i]
			}
			inherited, offReserve := reserve(base), reserve(disabled)
			t.Logf("opening reserve, record %d: inherited %s, Off %s", record, inherited, offReserve)
			if inherited == offReserve {
				t.Fatal("inherited and Off opening reserves agree")
			}
			compare := func() {
				t.Helper()
				if diff := differing(disabled, e.mvaResults(tc.line, file)); len(diff) > 0 {
					t.Fatalf("Default differs from Off in %v", diff)
				}
			}
			compare()
			e.coldOpen(sensRoute("adjustment", "", tc.section))
			e.wait(`!!document.querySelector("` + row + `")`)
			check("reopen")
			e.saveSens("untouched MVA Default")
			if got := readText(t, file); got != first {
				t.Fatalf("second save changed %q to %q", first, got)
			}
			compare()
			e.sensPick(row, "base")
			e.saveSens("MVA Base")
			if got := sensKeys(t, file); got != "format_version: 2" {
				t.Fatalf("Base left overrides: %s", got)
			}
			if diff := differing(base, e.mvaResults(tc.line, file)); len(diff) > 0 {
				t.Fatalf("Base differs from inherited in %v", diff)
			}

			// An unrelated lapse rule survives an MVA edit.
			writeTo(t, file, "format_version: 2\nlapse:\n  scalar: {times: 1.1}\n")
			e.coldOpen(sensRoute("adjustment", "", tc.section))
			e.wait(`!!document.querySelector("` + row + ` .src")`)
			e.sensPick(row, "default")
			e.saveSens("MVA with lapse scale")
			if got := sensKeys(t, file); !strings.Contains(got, "lapse:|scalar: {times: 1.1}") || !strings.Contains(got, "market_value_adjustment: ~") {
				t.Fatalf("want lapse scale and MVA Default, got %s", got)
			}
		})
	}
}

func (e *env) mvaResults(lines, file string) map[string][]byte {
	t := e.t
	t.Helper()
	dir := t.TempDir()
	sens := filepath.Join(dir, "sensitivities.yaml")
	writeTo(t, sens, "format_version: 2\nsensitivities:\n  - name: adjustment\n    all_lines: "+file+"\n")
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Lines, o.Sensitivities = filepath.Join(dir, "out"), lines, sens
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return unsigned(t, filepath.Join(o.Out, "sensitivities", "adjustment"))
}

// The three row Defaults and the shared Off switch write the same file.
// Both must leave the individual choices accessible on both pages.
func TestEveryProductMVAAllDefaults(t *testing.T) {
	e := mvaDefaultEnv(t)
	file := e.sensFile("allmva", "")
	const (
		fda       = "[id='field-account_value.contract.market_value_adjustment']"
		iswl      = "[id='field-interest_sensitive_whole_life.market_value_adjustment']"
		fia       = "[id='field-fixed_indexed_annuity.contract.market_value_adjustment']"
		annuities = "features/mva"
		life      = "features/surrender"
	)
	open := func(section string) {
		t.Helper()
		e.coldOpen(sensRoute("allmva", "", section))
		e.wait(`!!document.querySelector("#feature-mva [data-sens-switch]")`)
	}
	check := func(state string, rows ...string) {
		t.Helper()
		if got, _ := e.switchState("mva"); got != state {
			t.Fatalf("switch = %s, want %s", got, state)
		}
		for _, row := range rows {
			var visible bool
			e.js(`!!document.querySelector("`+row+` .src")?.getClientRects().length`, &visible)
			if !visible {
				t.Fatalf("%s hidden with switch %s", row, state)
			}
			if !strings.Contains(e.fieldText(row), "no adjustment") || !slices.Contains(e.sensMenu(row), "Default✓") {
				t.Fatalf("%s missing Default: %s", row, e.fieldText(row))
			}
		}
	}
	e.openSens("allmva", "", file, annuities)
	e.sensPick(fda, "default")
	check("on", fda)
	e.saveSens("FDA Default")
	open(life)
	e.sensPick(iswl, "default")
	check("on", iswl)
	e.saveSens("ISWL Default")
	open(annuities)
	e.sensPick(fia, "default")
	check("off", fda, fia)
	e.saveSens("all MVA Defaults")
	first := readText(t, file)
	if strings.Count(first, "market_value_adjustment: ~") != 3 {
		t.Fatalf("want three explicit nulls: %s", first)
	}
	const lines = "fda,iswl,fia"
	defaults := e.mvaResults(lines, file)
	open(life)
	check("off", iswl)
	e.saveSens("untouched all Defaults")
	if readText(t, file) != first {
		t.Fatal("untouched save changed all Defaults")
	}
	open(annuities)
	check("off", fda, fia)
	e.sensPick(fda, "base")
	check("on", fia)
	e.saveSens("restore only FDA")
	if got := sensKeys(t, file); strings.Contains(got, "account_value:") || strings.Count(got, "market_value_adjustment: ~") != 2 {
		t.Fatalf("restoring FDA changed other settings: %s", got)
	}
	e.pickSwitch("mva", "off")
	check("off", fda, fia)
	e.saveSens("shared Off")
	if got := readText(t, file); got != first {
		t.Fatalf("Off differs from all Defaults: %s", got)
	}
	if diff := differing(defaults, e.mvaResults(lines, file)); len(diff) != 0 {
		t.Fatalf("all Defaults and shared Off differ in %v", diff)
	}
	open(annuities)
	check("off", fda, fia)
	e.pickSwitch("mva", "base")
	e.saveSens("shared Base")
	if got := sensKeys(t, file); got != "format_version: 2" {
		t.Fatalf("shared Base left %s", got)
	}
}
