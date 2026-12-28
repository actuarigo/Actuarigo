//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Give each rider a newly issued policy eligible for income immediately.
func resetRiders(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, e2eProjection+`  - {name: fiag, product: fia, inforce: modelpoints_fia_glwb.csv, inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: fia_glwb.yaml, reserve_method: pv_cash_flows}
`)
	layout := filepath.Join(e.td, "inforce", "actuarigo_fia_glwb.yaml")
	writeTo(t, layout, readText(t, layout)+"\n  glwb_rider: {column: glwb_rider}\n")
	path := filepath.Join(e.td, "modelpoints_fia_glwb.csv")
	lines := strings.Split(readText(t, path), "\n")
	var policy string
	for _, line := range lines {
		if strings.HasPrefix(line, "NEW_F60,") {
			policy = strings.TrimSpace(line)
		}
	}
	if policy == "" {
		t.Fatal("missing new FIA policy")
	}
	writeTo(t, path, strings.TrimSpace(lines[0])+",glwb_rider\n"+policy+",Age\n"+strings.Replace(policy, "NEW_F60", "SECOND_F60", 1)+",Year\n")
	writeTo(t, filepath.Join(e.td, "fia_glwb.yaml"), `format_version: 2
extends: liability_assumptions_fia.yaml
fixed_indexed_annuity:
  contract:
    glwb:
      - name: Age
        withdrawal_pct_by_age: [{age: 60, value: 0.045}]
        utilization_by_age: [{age: 60, value: 0.10}]
        fee_pct: 0.0095
        lives: single
      - name: Year
        withdrawal_pct_by_age: [{age: 60, value: 0.05}]
        utilization_by_policy_year: [0.10, 0.35, 0.65]
        fee_pct: 0.01
        lives: single
`)
	return e
}

func TestACT118ResetRiderTable(t *testing.T) {
	for _, tc := range []struct{ key, from, to, later string }{
		{"glwb[0].utilization_by_age", "0.1", "0.12", "0.15"},
		{"glwb[1].utilization_by_policy_year", "0.1", "0.12", "0.15"},
		{"glwb[0].withdrawal_pct_by_age", "0.045", "0.047", "0.055"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			e := resetRiders(t)
			base := filepath.Join(e.td, "fia_glwb.yaml")
			original := readText(t, base)
			file := e.sensFile("named", "fia_glwb.yaml")
			writeTo(t, file, readText(t, file)+"discount_rate: 0.03\n")
			control := e.sensFile("control", "fia_glwb.yaml")
			writeTo(t, control, readText(t, file))
			run := func(path string) map[string][]byte { return e.resetRun("fiag", path, false) }
			before := run(control)
			section := "riders/table:fixed_indexed_annuity.contract." + tc.key
			route := sensRoute("named", "fiag", section)
			e.openSens("named", "fiag", file, section)
			cell := func(value string) bool {
				var found bool
				e.js(`[...document.querySelectorAll("#main input.cell")].some(i=>i.value===`+jsString(value)+`)`, &found)
				return found
			}
			if !e.act(`(() => {const i=[...document.querySelectorAll("#main input.cell")].find(i=>i.value===` + jsString(tc.from) + `);if(!i)return false;i.id="edit-rate";return true})()`) {
				t.Fatal("missing rate", tc.from)
			}
			e.typeIn("#edit-rate", tc.to)
			e.saveSens("rider table")
			e.coldOpen(route)
			if !cell(tc.to) {
				t.Fatal("edit missing on reopen")
			}
			edited := run(file)
			if len(differing(before, edited)) == 0 {
				t.Fatal("table edit did not affect the run")
			}
			// Read the synchronous reset message in the click's browser turn,
			// before the toast expires while waiting for the page to settle.
			var toast string
			e.js(`(() => {
				document.querySelector("#reset-base").click()
				return document.querySelector(".toast:last-child")?.textContent || ""
			})()`, &toast)
			e.quietPage()
			if !cell(tc.from) || !strings.Contains(toast, "Reset to Base") {
				t.Errorf("table did not indicate reset to Base: %q", toast)
			}
			e.saveSens("table reset")
			e.coldOpen(route)
			if !cell(tc.from) {
				t.Error("stale value on reopen")
			}
			if saved := readText(t, file); strings.Contains(saved, "glwb:") || !strings.Contains(saved, "discount_rate: 0.03") {
				t.Errorf("expected only unrelated edit over base, got %s", saved)
			}
			if diff := differing(before, run(file)); len(diff) > 0 {
				t.Errorf("reset differs from original in %v", diff)
			}
			if original != readText(t, base) {
				t.Fatal("base changed during sensitivity saves")
			}
			field := strings.Split(tc.key, ".")[1] + ":"
			prefix, tail, ok := strings.Cut(original, field)
			if !ok {
				t.Fatal("missing table", field)
			}
			later := replaceFirstNumber(tail, tc.from, tc.later)
			if later == tail {
				t.Fatal("missing table value", tc.from)
			}
			writeTo(t, base, prefix+field+later)
			e.coldOpen(route)
			if !cell(tc.later) {
				t.Error("later base edit missing on reopen")
			}
			want := run(control)
			deathPV := func(out map[string][]byte) string {
				rows := csvRows(t, out["aggregate_summary.csv"])
				if len(rows) < 2 || !slices.Contains(rows[0], "pv_death_benefits") {
					t.Fatal("missing PV death benefits")
				}
				return rows[1][slices.Index(rows[0], "pv_death_benefits")]
			}
			t.Logf("PV death benefits: base %s, edited %s, later %s", deathPV(before), deathPV(edited), deathPV(want))
			if len(differing(before, want)) == 0 {
				t.Fatal("later edit did not affect the run")
			}
			if diff := differing(want, run(file)); len(diff) > 0 {
				t.Errorf("later base edit not inherited in %v", diff)
			}
		})
	}
}

// Put a different utilization source in the saved child. The oracle
// never visits the form and inherits both schedules directly.
func TestACT118ResetUtilizationSource(t *testing.T) {
	const age = "utilization_by_age: [{age: 60, value: 0.10}]"
	const year = "utilization_by_policy_year: [0.10, 0.35, 0.65]"
	for _, tc := range []struct{ index, from, to string }{
		{"0", age, "utilization_by_policy_year: [0.23, 0.55]"},
		{"1", year, "utilization_by_age: [{age: 60, value: 0.23}]"},
	} {
		t.Run(tc.index, func(t *testing.T) {
			e := resetRiders(t)
			base := filepath.Join(e.td, "fia_glwb.yaml")
			original := readText(t, base)
			file := e.sensFile("named", "fia_glwb.yaml")
			control := e.sensFile("control", "fia_glwb.yaml")
			header := readText(t, file) + "discount_rate: 0.03\n"
			writeTo(t, control, header)
			_, designs, ok := strings.Cut(original, "fixed_indexed_annuity:")
			if !ok {
				t.Fatal("missing designs")
			}
			writeTo(t, file, header+"fixed_indexed_annuity:"+strings.Replace(designs, tc.from, tc.to, 1))
			run := func(path string) map[string][]byte { return e.resetRun("fiag", path, false) }
			before := run(control)
			edited := run(file)
			if len(differing(before, edited)) == 0 {
				t.Fatal("source switch had no effect")
			}
			section := func(field string) string {
				key, _, _ := strings.Cut(field, ":")
				return "riders/table:fixed_indexed_annuity.contract.glwb[" + tc.index + "]." + key
			}
			e.openSens("named", "fiag", file, section(tc.to))
			if cells := e.gridCells(); len(cells) == 0 || cells[0] != "0.23" {
				t.Fatalf("wrong source: %v", cells)
			}
			e.clickSel("#reset-base")
			e.quietPage()
			e.saveSens("source reset")
			e.coldOpen(sensRoute("named", "fiag", section(tc.from)))
			if cells := e.gridCells(); len(cells) == 0 || cells[0] != "0.1" {
				t.Errorf("wrong reset grid: %v", cells)
			}
			if got := readText(t, file); strings.Contains(got, "glwb:") || !strings.Contains(got, "discount_rate: 0.03") {
				t.Errorf("source reset saved %s", got)
			}
			if diff := differing(before, run(file)); len(diff) > 0 {
				t.Errorf("source reset differs in %v", diff)
			}
			if readText(t, base) != original {
				t.Fatal("changed rider base")
			}
		})
	}
}

// replaceFirstNumber replaces the first number in s that equals from as
// a number (0.10 for 0.1, never 0.15 or 10) with to; s when none does.
func replaceFirstNumber(s, from, to string) string {
	norm := func(x string) string {
		if strings.Contains(x, ".") {
			x = strings.TrimRight(strings.TrimRight(x, "0"), ".")
		}
		return x
	}
	for _, loc := range regexp.MustCompile(`[0-9]+(\.[0-9]+)?`).FindAllStringIndex(s, -1) {
		if norm(s[loc[0]:loc[1]]) == norm(from) {
			return s[:loc[0]] + to + s[loc[1]:]
		}
	}
	return s
}
