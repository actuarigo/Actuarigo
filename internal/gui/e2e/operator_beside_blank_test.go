//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On every product, an input typed and cleared, and a Scale on another
// input of its block: Save, and the file and the reopened page hold the
// Scale and the blank. The file was the block switched off
// (universal_life: ~) with the Scale lost, or, with the Scale on the input
// written first, the save was refused.
func TestScaleBesideClearedInput(t *testing.T) {
	const cleared = "universal_life.charges.per_premium_charge"
	for _, tc := range []struct{ name, key, want string }{
		{"after", "universal_life.charges.policy_fee_monthly", "format_version: 2|universal_life:|charges:|per_premium_charge: ~|policy_fee_monthly: {times: 1.5}"},
		{"before", "universal_life.coi.scalar", "format_version: 2|universal_life:|coi:|scalar: {times: 1.5}|charges:|per_premium_charge: ~"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWith(t, act176Projection)
			os.Remove(filepath.Join(e.td, "sensitivities.yaml")) // the fixture's, of lines not here
			file := e.sensFile("beside", "")
			e.openSens("beside", "", file, "charges")
			blank, row := "[id='field-"+cleared+"']", "[id='field-"+tc.key+"']"
			e.clearInput(blank)
			e.sensPick(row, "scale")
			e.wait(`!!document.querySelector("` + row + ` input[data-operand]")`)
			e.typeIn(row+" input[data-operand]", "1.5")
			e.saveSens("Scale beside a cleared input")
			if got := sensKeys(t, file); got != tc.want {
				t.Fatalf("saved %s\nwant  %s", got, tc.want)
			}
			e.coldOpen(sensRoute("beside", "", "charges"))
			e.wait(`!!document.querySelector("` + row + ` .src")`)
			var operand string
			e.js(`document.querySelector("`+row+` input[data-operand=scale]")?.value || ""`, &operand)
			if operand != "1.5" {
				t.Errorf("reopened, the row shows %q, not Scale 1.5", e.fieldText(row))
			}
			if text := e.fieldText(blank); !strings.Contains(text, "Default") {
				t.Errorf("reopened, the cleared input shows %q", text)
			}
			e.noErrors("Scale beside a cleared input")
		})
	}
}

// reopenedRow is a row's text on a page loaded afresh.
func (e *env) reopenedRow(name, section, key string) string {
	e.t.Helper()
	row := "[id='field-" + key + "']"
	e.coldOpen(sensRoute(name, "", section))
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	return e.fieldText(row)
}

// clearInput gives an input a value and empties its box.
func (e *env) clearInput(row string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	e.sensPick(row, "value")
	e.wait(`!!document.querySelector("` + row + ` input")`)
	e.typeIn(row+" input", "7")
	e.typeIn(row+" input", "")
}

// An input typed and cleared alone is its own blank, or the base's again
// where a product may not have its block; the page after the save says what
// it says reopened (ACT-450).
func TestClearedInputAlone(t *testing.T) {
	for _, tc := range []struct{ name, section, key, want, shows string }{
		{"own block", "charges", "universal_life.charges.per_premium_charge", "format_version: 2|universal_life:|charges:|per_premium_charge: ~", "Default"},
		{"optional block", "features/post_level_term", "post_level_term.art_policy_fee_annual", "format_version: 2", "Base"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWith(t, act176Projection)
			os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
			file, row := e.sensFile("cleared", ""), "[id='field-"+tc.key+"']"
			e.openSens("cleared", "", file, tc.section)
			e.clearInput(row)
			e.saveSens("a cleared input")
			if got := sensKeys(t, file); got != tc.want {
				t.Fatalf("saved %s\nwant  %s", got, tc.want)
			}
			if text := e.fieldText(row); !strings.Contains(text, tc.shows) {
				t.Errorf("saved, the row shows %q, not %s", text, tc.shows)
			}
			if text := e.reopenedRow("cleared", tc.section, tc.key); !strings.Contains(text, tc.shows) {
				t.Errorf("reopened, the row shows %q, not %s", text, tc.shows)
			}
			e.noErrors("a cleared input")
		})
	}
}

// The same input beside a Scale on another of its block is its own blank:
// Default after the save and reopened.
func TestClearedOptionalBesideScale(t *testing.T) {
	const cleared, scaled = "post_level_term.art_policy_fee_annual", "post_level_term.deterioration_effectiveness"
	row, other := "[id='field-"+cleared+"']", "[id='field-"+scaled+"']"
	e := newEnvWith(t, act176Projection)
	os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
	file := e.sensFile("both", "")
	e.openSens("both", "", file, "features/post_level_term")
	e.clearInput(row)
	e.sensPick(other, "scale")
	e.wait(`!!document.querySelector("` + other + ` input[data-operand]")`)
	e.typeIn(other+" input[data-operand]", "0.5")
	e.saveSens("cleared beside a Scale")
	if got := sensKeys(t, file); !strings.Contains(got, "art_policy_fee_annual: ~") || !strings.Contains(got, "deterioration_effectiveness: {times: 0.5}") {
		t.Fatalf("saved %s", got)
	}
	if text := e.fieldText(row); !strings.Contains(text, "Default") {
		t.Errorf("saved, the row shows %q, not Default", text)
	}
	if text := e.reopenedRow("both", "features/post_level_term", cleared); !strings.Contains(text, "Default") {
		t.Errorf("reopened, the row shows %q, not Default", text)
	}
}

// Premium load at target switched Off on every product, alone and beside a
// Scale: only its own inputs are written, and the lines run: an indexed
// universal life with a secondary guarantee did not, its block written ~
// (ACT-450). A Scale on an input of a feature then switched Off is not
// saved.
func TestSwitchedOffBesideScale(t *testing.T) {
	const load = "premium_load_up_to_target_by_policy_year: ~|premium_load_excess_by_policy_year: ~"
	const fee = "[id='field-universal_life.charges.policy_fee_monthly']"
	e := newEnv(t)
	file := e.sensFile("load", "")
	e.openSens("load", "", file, "charges")
	e.pickSwitch("premium_load_at_target", "off")
	check := func(want string) {
		t.Helper()
		e.saveSens("Premium load at target Off")
		if got := sensKeys(t, file); got != want {
			t.Fatalf("saved %s\nwant  %s", got, want)
		}
		var said string
		e.js(`[...document.querySelectorAll("#banners .banner")].map((b) => b.textContent).join(" ")`, &said)
		if strings.Contains(said, "will not run") {
			t.Errorf("the save says %q", said)
		}
	}
	check("format_version: 2|universal_life:|charges:|" + load + "|indexed_universal_life:|charges:|" + load)
	e.sensPick(fee, "scale")
	e.wait(`!!document.querySelector("` + fee + ` input[data-operand]")`)
	e.typeIn(fee+" input[data-operand]", "1.5")
	check("format_version: 2|universal_life:|charges:|" + load + "|policy_fee_monthly: {times: 1.5}|indexed_universal_life:|charges:|" + load)
	e.noErrors("Premium load at target Off")

	p := newEnvWith(t, act176Projection)
	file = p.sensFile("off", "")
	p.openSens("off", "", file, "features/post_level_term")
	row := "[id='field-post_level_term.deterioration_effectiveness']"
	p.wait(`!!document.querySelector("` + row + ` .src")`)
	p.sensPick(row, "scale")
	p.wait(`!!document.querySelector("` + row + ` input[data-operand]")`)
	p.typeIn(row+" input[data-operand]", "0.5")
	p.pickSwitch("post_level_term", "off")
	p.saveSens("Scale, then Off")
	if got := sensKeys(t, file); got != "format_version: 2|post_level_term: ~" {
		t.Errorf("Scale, then Off, saved %s", got)
	}
}

// A file 0.3.0 saved with a product's block switched off opens with every
// input of the block at Default. Scaling one, or putting one back to Base,
// and saving puts the file right, the page with it, and a second save in
// the same visit keeps it right (ACT-450).
func TestReleasedBlockOffRepaired(t *testing.T) {
	const fee, other = "universal_life.charges.policy_fee_monthly", "[id='field-universal_life.charges.pct_of_av_annual']"
	row := "[id='field-" + fee + "']"
	for _, tc := range []struct{ pick, want string }{
		{"scale", "format_version: 2|universal_life:|charges:|policy_fee_monthly: {times: 1.5}"},
		{"base", "format_version: 2"},
	} {
		t.Run(tc.pick, func(t *testing.T) {
			e := newEnvWith(t, act176Projection)
			os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
			file := e.sensFile("released", "")
			writeTo(t, file, "format_version: 2\nuniversal_life: ~\n")
			e.openSens("released", "", file, "charges")
			e.wait(`!!document.querySelector("` + row + ` .src")`)
			for _, r := range []string{row, other} {
				if text := e.fieldText(r); !strings.Contains(text, "Default") {
					t.Fatalf("a block set to ~ opens as %q, not Default", text)
				}
			}
			e.sensPick(row, tc.pick)
			if tc.pick == "scale" {
				e.wait(`!!document.querySelector("` + row + ` input[data-operand]")`)
				e.typeIn(row+" input[data-operand]", "1.5")
			}
			e.saveSens("repaired")
			if got := sensKeys(t, file); got != tc.want {
				t.Fatalf("saved %s\nwant  %s", got, tc.want)
			}
			if text := e.fieldText(other); !strings.Contains(text, "Base") {
				t.Errorf("repaired, another input of the block shows %q, not Base", text)
			}
			e.sensPick(row, "add")
			e.wait(`!!document.querySelector("` + row + ` input[data-operand]")`)
			e.typeIn(row+" input[data-operand]", "2")
			e.saveSens("a second save")
			if got, want := sensKeys(t, file), "format_version: 2|universal_life:|charges:|policy_fee_monthly: {plus: 2}"; got != want {
				t.Errorf("the second save wrote %s\nwant %s", got, want)
			}
			e.noErrors("a released file repaired")
		})
	}
}

// Minimum cash value, whose Off goes its own way in the page, switched Off
// on one product: the block, not the inputs the base gives it, is ~.
func TestMinimumCashValueOff(t *testing.T) {
	e := newEnv(t)
	file := e.sensFile("floor", "liability_assumptions_fia.yaml")
	e.openSens("floor", "fia", file, "features/minimum_cash_value")
	e.pickSwitch("minimum_cash_value", "off")
	e.saveSens("Minimum cash value Off")
	if got, want := sensKeys(t, file), "format_version: 2|extends: ../liability_assumptions_fia.yaml|fixed_indexed_annuity:|contract:|minimum_cash_value: ~"; got != want {
		t.Errorf("saved %s\nwant  %s", got, want)
	}
	e.coldOpen(sensRoute("floor", "fia", "features/minimum_cash_value"))
	if state, _ := e.switchState("minimum_cash_value"); state != "off" {
		t.Errorf("reopened, the switch is %s", state)
	}
}

// Secondary guarantees switched Off on every product: the list, the block's
// own key, is ~, though the page sends none of its settings.
func TestSecondaryGuaranteesOffEveryProduct(t *testing.T) {
	e := newEnvWith(t, act176Projection)
	os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
	file := e.sensFile("guarantees", "")
	e.openSens("guarantees", "", file, "features/secondary_guarantees")
	e.pickSwitch("secondary_guarantees", "off")
	e.saveSens("Secondary guarantees Off")
	if got := sensKeys(t, file); !strings.Contains(got, "universal_life:|secondary_guarantees: ~") {
		t.Errorf("saved %s", got)
	}
	e.coldOpen(sensRoute("guarantees", "", "features/secondary_guarantees"))
	if state, _ := e.switchState("secondary_guarantees"); state != "off" {
		t.Errorf("reopened, the switch is %s", state)
	}
}

// The one input the base gives the bonuses, typed and cleared: its own
// blank, Default on the page, and the bonuses stay on.
func TestOnlyBonusInputCleared(t *testing.T) {
	const key = "dividends.bonus.first_bonus_year"
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 20
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: wl, product: whole_life, inforce: modelpoints_bonus_wl.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: one_bonus.yaml, reserve_method: pv_cash_flows}
`)
	os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
	writeTo(t, filepath.Join(e.td, "one_bonus.yaml"), "format_version: 2\nextends: liability_assumptions_wl.yaml\ndividends:\n  method: reversionary_bonus\n  bonus: {first_bonus_year: 3}\n")
	file, row := e.sensFile("bonus", "one_bonus.yaml"), "[id='field-"+key+"']"
	e.openSens("bonus", "wl", file, "dividends")
	e.clearInput(row)
	e.saveSens("the one bonus input cleared")
	if got, want := sensKeys(t, file), "format_version: 2|extends: ../one_bonus.yaml|dividends:|bonus:|first_bonus_year: ~"; got != want {
		t.Errorf("saved %s\nwant  %s", got, want)
	}
	e.coldOpen(sensRoute("bonus", "wl", "dividends"))
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	if text := e.fieldText(row); !strings.Contains(text, "Default") {
		t.Errorf("reopened, the row shows %q, not Default", text)
	}
}
