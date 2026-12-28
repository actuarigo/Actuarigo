//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type act425Save struct {
	Toasts, Errors []string
	Banner, Any    string
}

// ACT-425: a value the loader refuses, given as one value for everyone, is
// refused at its field, the file kept: never "Saved" over a file that does
// not load.
func TestOutOfRangeValueRefused(t *testing.T) {
	const plt = "liability_assumptions_term_plt.yaml"
	for _, c := range []struct{ line, page, file, key, want string }{
		{"term", "mortality", plt, "mortality.additive", "5 is outside (-1, 1)"},
		{"term", "lapse", plt, "lapse.additive", "5 is outside (-1, 1)"},
		{"preneed", "lapse", "liability_assumptions.yaml", "paid_up_lapse.additive", "5 is outside (-1, 1)"},
		{"term", "features/post_level_term", plt, "post_level_term.shock_lapse_max", "5 is outside [0, 1)"},
	} {
		t.Run(c.key, func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(e2eProjection, "modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml",
				"modelpoints_term_plt.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: "+plt, 1))
			path := filepath.Join(e.td, c.file)
			text := kb8Read(t, path)
			if c.line == "preneed" {
				text = strings.Replace(text, "\nlapse:\n", "\neti_election: 1\n\nlapse:\n", 1)
			}
			text = strings.Replace(text, "  shock_lapse_by_jump_ratio: [[1.5, 0.166], [2.5, 0.306], [3.5, 0.42], [4.5, 0.52], [6, 0.62], [8.5, 0.72], [12.5, 0.8]]\n  shock_lapse_basis: total_year\n", "  shock_lapse_per_jump_ratio: 0.1\n", 1)
			writeTo(t, path, text)
			sel := `[id="field-` + c.key + `"]`
			e.coldOpen("/product/" + c.line + "/" + c.page)
			e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
			e.sensPick(sel, "value")
			e.wait(`!!document.querySelector(` + jsString(sel+" input:not([readonly])") + `)`)
			e.typeIn(sel+" input", "5")
			var got act425Save
			e.js(saveWatched, &got)
			if len(got.Errors) != 1 || !strings.Contains(got.Errors[0], c.want) || got.Banner != "" || slices.ContainsFunc(got.Toasts, func(s string) bool { return strings.HasPrefix(s, "Saved") }) {
				t.Errorf("toasts %q, errors %q, banner %q; want one refusal with %q", got.Toasts, got.Errors, got.Banner, c.want)
			}
			if after, _ := os.ReadFile(path); string(after) != text {
				t.Errorf("the refused save changed the file:\n%s", after)
			}
		})
	}
}

// A rate varied by sex with one row left blank, cleared or put on Default,
// saves as that row's blank and runs.
func TestBlankRateRuleSaves(t *testing.T) {
	const rate = `[data-rate="%s"] [data-rate-part=rate] .num .src`
	for _, c := range []struct{ line, page, file, key, open string }{
		{"ulloans", "loans", "liability_assumptions_ulsg_loans.yaml", "policy_loans.charged_rate", "[data-loan-rate] .num .src"},
		{"wl", "dividends/option", "liability_assumptions_wl_par.yaml", "dividends.accumulation_rate", strings.Replace(rate, "%s", "dividends.accumulation_rate", 1)},
		{"wl", "dividends/interest_adjustment", "liability_assumptions_wl_par.yaml", "dividends.interest_adjustment.dividend_rate", strings.Replace(rate, "%s", "dividends.interest_adjustment.dividend_rate", 1)},
	} {
		for _, how := range []string{"cleared", "default"} {
			t.Run(c.key+"/"+how, func(t *testing.T) {
				var e *env
				if c.line == "wl" {
					e = newParEnv(t)
				} else {
					e = newEnvWith(t, e2eProjection+"  - {name: ulloans, product: ul, inforce: modelpoints_ulsg_loans.csv, inforce_layout: inforce/actuarigo_ulsg.yaml, assumptions: liability_assumptions_ulsg_loans.yaml, reserve_method: pv_cash_flows}\n")
				}
				e.coldOpen("/product/" + c.line + "/" + c.page)
				if strings.HasSuffix(c.page, "adjustment") {
					e.wait(`!!document.querySelector("[data-master=dividend_interest_adjustment]")`)
					if !e.has("[data-master=dividend_interest_adjustment].on") {
						e.clickSel("[data-master=dividend_interest_adjustment] .switch")
					}
				}
				e.wait(`!!document.querySelector(` + jsString(c.open) + `)`)
				e.clickSel(c.open)
				e.wait(`!!document.querySelector('.kmenu button[data-value^="more:Varies by"]')`)
				e.clickSel(`.kmenu button[data-value^="more:Varies by"]`)
				e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
				e.clickSel(`.kmenu button[data-value="dim:sex"]`)
				const nums = `[...document.querySelectorAll('[data-rate-varied] .num[data-field="Rate"]')]`
				mark := func() {
					e.wait(nums + `.length === 2`)
					e.js(`(`+nums+`.forEach((n, i) => n.setAttribute("data-act425", i)), true)`, nil)
				}
				mark()
				if how == "default" {
					e.sensPick(`[data-act425="0"]`, "default")
					mark()
				} else {
					e.typeIn(`[data-act425="0"] input`, "")
				}
				e.typeIn(`[data-act425="1"] input`, "0.05")
				var got act425Save
				e.js(saveWatched, &got)
				if len(got.Errors) != 0 || got.Banner != "" {
					t.Fatalf("errors %q, banner %q", got.Errors, got.Banner)
				}
				if v := savedKey(t, filepath.Join(e.td, c.file), c.key); !strings.Contains(strings.ReplaceAll(jsonText(t, v), " ", ""), `{"sex":"female","value":null},{"sex":"male","value":0.05}`) {
					t.Errorf("the file holds %s", jsonText(t, v))
				}
				e.kb8Run(c.line, "")
				e.coldOpen("/product/" + c.line + "/" + c.page)
				e.noErrors("reopened")
			})
		}
	}
}

// A sensitivity's Add on a fee its product leaves out is saved as the Add
// and run: 0 + 5 is a fee of 5 (it was saved as a blank and run as none).
func TestAddOverAbsentFeeIsRun(t *testing.T) {
	e := newEnv(t)
	base := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	raw, _ := os.ReadFile(base)
	cut := regexp.MustCompile(`(?m)^    policy_fee_monthly:.*\n`).ReplaceAll(raw, nil)
	if bytes.Equal(cut, raw) {
		t.Fatal("fixture moved")
	}
	writeTo(t, base, string(cut))
	sens := e.sensFile("fee", "liability_assumptions_ul.yaml")
	e.addSens("fee", "ul", sens)
	e.coldOpen(sensRoute("fee", "ul", "charges"))
	sel := `[id="field-universal_life.charges.policy_fee_monthly"]`
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.sensPick(sel, "add")
	e.wait(`!!document.querySelector(` + jsString(sel+" input[data-operand]") + `)`)
	e.typeIn(sel+" input[data-operand]", "5")
	e.saveSens("Add over a fee the product leaves out")
	if text := kb8Read(t, sens); !strings.Contains(text, "policy_fee_monthly: {plus: 5}") {
		t.Errorf("the file holds\n%s", text)
	}
	five := e.sensFile("five", "liability_assumptions_ul.yaml")
	writeTo(t, five, kb8Read(t, five)+"universal_life:\n  charges:\n    policy_fee_monthly: 5\n")
	added, want := e.kb8Run("ul", sens), e.kb8Run("ul", five)
	if len(want) == 0 {
		t.Fatal("the run wrote nothing")
	}
	for k, v := range want {
		if added[k] != v {
			t.Fatalf("%s: %s with + 5, %s with a fee of 5", k, added[k], v)
		}
	}
}

// Over a base that holds the key blank, a Scale is refused for the loader's
// own reason, never for a rule with no value.
func TestScaleOverBlankSaysWhy(t *testing.T) {
	e := newParEnv(t)
	base := filepath.Join(e.td, "liability_assumptions_wl_par.yaml")
	text := kb8Read(t, base)
	blank := regexp.MustCompile(`(?m)^  terminal_dividend_from_year:.*$`).ReplaceAllString(text, "  terminal_dividend_from_year: ~")
	if blank == text {
		t.Fatal("fixture moved")
	}
	writeTo(t, base, blank)
	sens := e.sensFile("year", "liability_assumptions_wl_par.yaml")
	e.addSens("year", "wl", sens)
	e.coldOpen(sensRoute("year", "wl", "dividends/terminal"))
	sel := `[id="field-dividends.terminal_dividend_from_year"]`
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.sensPick(sel, "scale")
	e.wait(`!!document.querySelector(` + jsString(sel+" input[data-operand]") + `)`)
	e.typeIn(sel+" input[data-operand]", "1.1")
	var got act425Save
	e.js(saveWatched, &got)
	if len(got.Errors) != 1 || !strings.HasSuffix(got.Errors[0], "= 1.1 must be a whole number") {
		t.Errorf("refused as %q", got.Errors)
	}
}

// A block switched off in a sensitivity is off in its file, though the
// sensitivity scaled one of its numbers: the Scale does not keep it on.
func TestSwitchOffOverAScaleIsOff(t *testing.T) {
	e := switchOffEnv(t)
	sens := e.sensFile("plt", "liability_assumptions_term_plt.yaml")
	writeTo(t, sens, kb8Read(t, sens)+"post_level_term:\n  shock_lapse_max: {times: 0.5}\n")
	e.addSens("plt", "term", sens)
	e.coldOpen(sensRoute("plt", "term", "features/post_level_term"))
	e.pickSwitch("post_level_term", "off")
	e.saveSens("switched off")
	if text := kb8Read(t, sens); !strings.Contains(text, "post_level_term: ~") || strings.Contains(text, "{times: 0.5}") {
		t.Errorf("the file holds\n%s", text)
	}
	e.coldOpen(sensRoute("plt", "term", "features/post_level_term"))
	if state, _ := e.switchState("post_level_term"); state != "off" {
		t.Errorf("reopened: %s", state)
	}
	// It runs as the same file written by hand, not as the product.
	hand := e.sensFile("hand", "liability_assumptions_term_plt.yaml")
	writeTo(t, hand, kb8Read(t, hand)+"post_level_term: ~\n")
	off, want, on := e.kb8Run("term", sens), e.kb8Run("term", hand), e.kb8Run("term", "")
	if len(want) == 0 || maps.Equal(want, on) {
		t.Fatalf("switching the block off moves nothing: %d results", len(want))
	}
	if !maps.Equal(off, want) {
		t.Errorf("switched off over a Scale runs as\n%v\nwant\n%v", off, want)
	}
}

func jsonText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
