//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// act351Column adds a column of one value, declared as the attribute of the
// same name, to a line's in-force file and layout.
func act351Column(t *testing.T, td, csvName, layout, name, value string) {
	t.Helper()
	p := filepath.Join(td, csvName)
	lines := strings.Split(strings.TrimRight(kb8Read(t, p), "\n"), "\n")
	lines[0] += "," + name
	for i := 1; i < len(lines); i++ {
		lines[i] += "," + value
	}
	writeTo(t, p, strings.Join(lines, "\n")+"\n")
	p = filepath.Join(td, "inforce", layout)
	text, attr := kb8Read(t, p), "  "+name+": {column: "+name+"}\n"
	if strings.Contains(text, "\nattributes:\n") {
		text = strings.Replace(text, "\nattributes:\n", "\nattributes:\n"+attr, 1)
	} else {
		text += "\nattributes:\n" + attr
	}
	writeTo(t, p, text)
}

// ACT-351: a file whose rules leave some policies blank (value: ~) loads
// and runs, so a save of another field of the product keeps the rules as
// they are and the results with them: beside a row reading a column, as
// 0.3.0's page wrote them, and beside a row with a value typed.
func TestACT351BlankRuleSavesUnchanged(t *testing.T) {
	for _, c := range []struct{ name, line, key, rules string }{
		{"collateral beside a column", "ul", "policy_loans.credited_rate_on_collateral", "[{sex: male, from_inforce: coll}, {value: ~}]"},
		{"collateral beside a value", "ul", "policy_loans.credited_rate_on_collateral", "[{sex: male, value: 0.034}, {value: ~}]"},
		{"maturity age beside a column", "fda", "maturity_age", "[{sex: male, from_inforce: mat_age}, {sex: female, value: ~}]"},
		{"maturity age beside a value", "fda", "maturity_age", "[{sex: male, value: 90}, {sex: female, value: ~}]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_"+c.line+".yaml")
			text := kb8Read(t, path)
			if c.line == "ul" {
				act163Balances(t, e.td, "modelpoints_ul.csv", "actuarigo_ul.yaml", "account_value", "1000")
				act351Column(t, e.td, "modelpoints_ul.csv", "actuarigo_ul.yaml", "coll", "0.034")
				text += "policy_loans:\n  loan_basis: account_value\n  charged_rate: 0.061\n  credited_rate_on_collateral: " + c.rules + "\n"
			} else {
				act351Column(t, e.td, "modelpoints_fda.csv", "actuarigo_fda.yaml", "mat_age", "90")
				text = strings.Replace(text, "\nmaturity_age: 0\n", "\nmaturity_age: "+c.rules+"\n", 1)
			}
			if strings.Count(text, "\nlapse:\n") != 1 || !strings.Contains(text, c.rules) {
				t.Fatal("fixture moved")
			}
			writeTo(t, path, strings.Replace(text, "\nlapse:\n", "\nlapse:\n  scalar: 0.9\n", 1))
			want := e.kb8Run(c.line, "")
			writeTo(t, path, text)
			e.coldOpen("/product/" + c.line + "/lapse")
			e.wait(`!!document.querySelector(` + jsString(act351Scale+" .src") + `)`)
			e.sensPick(act351Scale, "value")
			e.wait(`!!document.querySelector(` + jsString(act351Scale+" input:not([readonly])") + `)`)
			e.typeIn(act351Scale+" input", "0.9")
			e.saveSens(c.name)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), ": "+c.rules+"\n") {
				t.Errorf("the rules changed: %v", savedKey(t, path, c.key))
			}
			if d := kb8Differ(want, e.kb8Run(c.line, "")); len(d) > 0 {
				t.Errorf("the saved file runs otherwise than the one edited by hand: %v", d)
			}
			e.noErrors("lapse")
		})
	}
}

// ACT-351: Any other put on Default on a number whose default is not one
// number is written blank (value: ~), and the file runs as that default:
// the deemed maturity years, and no redetermination, which the loader
// refuses as a number (0) on a Model 805 rate.
func TestACT351AnyOtherDefaultInWords(t *testing.T) {
	const contract = "account_value.contract.minimum_cash_value."
	const minimum = "      rate: 0.01\n      annual_fee: 0.00\n"
	for _, c := range []struct{ name, key, with, typed, left string }{
		{"deemed maturity", "maturity_income.maturity_years",
			minimum + "      maturity_income: {rate: 0.015, maturity_years: %s}\n", "[{sex: male, value: 20}, {value: 12}]", "[{sex: male, value: 20}, {value: 0}]"},
		{"no redetermination", "redetermination.every_years",
			"      rate: {model805: {cmt: 0.04, floor: 0.0015}}\n      annual_fee: 0.00\n      redetermination: {cmt_series: cmt.csv, every_years: %s}\n", "[{sex: male, value: 5}, {value: 3}]", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_fda.yaml")
			plain := kb8Read(t, path)
			at := func(rules string) string {
				out := strings.Replace(plain, minimum, strings.Replace(c.with, "%s", rules, 1), 1)
				if out == plain {
					t.Fatal("fixture moved")
				}
				return out
			}
			var control map[string]string
			if c.left != "" {
				writeTo(t, path, at(c.left))
				control = e.kb8Run("fda", "")
			}
			writeTo(t, path, at(c.typed))
			sel := `[id="field-` + contract + c.key + `"]`
			e.coldOpen("/product/fda/features/minimum_cash_value")
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-summary]") + `)`)
			e.clickSel(sel + " [data-varied-summary]")
			e.sensPick(sel+" [data-branch-rest]", "default")
			e.saveSens(c.name)
			list, _ := savedKey(t, path, contract+c.key).([]any)
			if len(list) != 2 {
				t.Fatalf("saved %v", list)
			}
			if last, _ := list[1].(map[string]any); len(last) != 1 || last["value"] != nil {
				t.Errorf("Any other on Default is saved as %v, want a blank value", list[1])
			}
			e.coldOpen("/product/fda/features/minimum_cash_value")
			e.wait(`(document.querySelector(` + jsString(sel+" [data-varied-summary]") + `) || {}).textContent === "Sex · 2 rules"`)
			if control != nil {
				if d := kb8Differ(control, e.kb8Run("fda", "")); len(d) > 0 {
					t.Errorf("runs otherwise than at the deemed maturity: %v", d)
				}
			}
			e.noErrors("minimum cash value")
		})
	}
}

// ACT-351: Any other put on Default on a guaranteed maximum charge is no
// maximum, as the page says: the run is that of a file with no rule for them.
// Written as the number 0 it was a maximum of 0, and those policies paid no
// charge.
func TestACT351AnyOtherDefaultNoMaximum(t *testing.T) {
	for _, line := range []string{"ul", "iul"} {
		t.Run(line, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_"+line+".yaml")
			plain := kb8Read(t, path)
			at := func(rules string) string {
				out := strings.Replace(plain, "\n  charges:\n", "\n  charges:\n    guaranteed: {policy_fee_monthly: "+rules+"}\n", 1)
				if out == plain {
					t.Fatal("fixture moved")
				}
				return out
			}
			writeTo(t, path, at("[{sex: male, value: 1}, {value: 0}]"))
			none := e.kb8Run(line, "")
			writeTo(t, path, at("[{sex: male, value: 1}]")) // no rule: no maximum
			control := e.kb8Run(line, "")
			if d := kb8Differ(control, none); len(d) == 0 {
				t.Fatal("a maximum of 0 changes nothing: the fixture charges no policy fee")
			}
			block := map[string]string{"ul": "universal_life", "iul": "indexed_universal_life"}[line]
			key := block + ".charges.guaranteed.policy_fee_monthly"
			sel := `[data-varied="` + key + `"]`
			writeTo(t, path, at("[{sex: male, value: 1}, {value: 2}]"))
			e.coldOpen("/product/" + line + "/charges")
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-summary]") + `)`)
			e.clickSel(sel + " [data-varied-summary]")
			e.sensPick(sel+" [data-branch-rest]", "default")
			e.saveSens("Any other on Default")
			if d := kb8Differ(control, e.kb8Run(line, "")); len(d) > 0 {
				t.Errorf("Any other on Default runs otherwise than with no maximum: %v\n%v", d, savedKey(t, path, key))
			}
			e.noErrors("charges")
		})
	}
}
