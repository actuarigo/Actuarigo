//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-182: a commercial mortgage loan's lockout end date by rating rules,
// on loans that prepay: refused when not a date, else saved, reopened and
// run as the same dates typed in a column of the holdings file.
func TestLockoutDateRules(t *testing.T) {
	parallel(t)
	needChrome(t)
	prepaid := func(dir string) {
		raw, err := os.ReadFile(filepath.Join(dir, "class_assumptions.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "loans.yaml"), append(raw, "prepayment: {cpr: 0.10}\n"...), 0o644)
		inFile(t, filepath.Join(dir, "projection.yaml"), "layout: formats/mortgages.yaml\n        assumptions: class_assumptions.yaml", "layout: formats/mortgages.yaml\n        assumptions: loans.yaml")
	}
	const class, field = "Commercial mortgage loans", "lockout_end_date"
	model := dateModel(t, prepaid)
	format := filepath.Join(model, "formats", "mortgages.yaml")
	first, _ := os.ReadFile(format)
	base := dateRun(t, model)
	e := hmStart(t, model)
	e.hmSection(class, "prepayments")
	if why := e.dateRules(field, "rating", map[string]string{"CM1": "2027-05-31", "CM2": "soon"}); why != "CM2: Must be a date, YYYY-MM-DD — you typed soon" {
		t.Errorf("the rules' refusal %q", why)
	}
	e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click(), true)`, nil)
	if now, _ := os.ReadFile(format); string(now) != string(first) {
		t.Fatalf("a refused rule wrote the format:\n%s", now)
	}
	rules := map[string]string{"CM1": "2027-05-31", "CM2": "2028-06-30", "": "2030-05-31"}
	if why := e.dateRules(field, "rating", rules); why != "" {
		t.Fatalf("the rules are refused: %s", why)
	}
	e.waitFile(format, field, "2030-05-31")
	e.hmSaveCheck()
	e.noErrors("lockout dates by rating")

	e = hmStart(t, model)
	if rb := e.hmReadback(class, "prepayments"); !strings.Contains(rb, "15 loans have a lockout, the latest ending 2030-05-31") {
		t.Errorf("the read-back %q", rb)
	}
	got := e.shownRules(field, "rating")
	for k, w := range rules {
		if got[k] != w {
			t.Errorf("reopened, %q reads %q, want %s", k, got[k], w)
		}
	}
	hmAccepts(t, "lockout by rating", e.hmHoldings(), "mortgages.csv", "15 ")
	ctl := dateModel(t, prepaid)
	dateColumn(t, ctl, "mortgages.csv", "formats/mortgages.yaml", field, func(_ int, row map[string]string) string {
		if d := rules[row["rating"]]; d != "" {
			return d
		}
		return rules[""]
	})
	run := dateRun(t, model)
	act258Same(t, "lockout by rating", run, dateRun(t, ctl))
	if act258Same(nil, "", run, base) {
		t.Error("the lockout did not move the run")
	}
}
