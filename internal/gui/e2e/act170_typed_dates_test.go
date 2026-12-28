//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-170 and ACT-182: the asset class pages' date fields take dates as a
// Value, in Varies by… and from a Table, in Chromium on a copy of the
// holdings mappings fixture. Each is saved, reopened by a fresh server and
// run, against a control whose holdings file has the same dates typed in
// a column; a value that is not a date is refused and writes nothing.

// dateModel is a copy of the fixture, edit (when not nil) made to it.
func dateModel(t *testing.T, edit func(dir string)) string {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "holdings_mappings")
	if err := os.CopyFS(model, os.DirFS("../../../testdata/holdings_mappings")); err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(model)
	}
	if err := os.WriteFile(filepath.Join(model, "e2e_run.yaml"), []byte("projection: projection.yaml\nout: "+filepath.Join(dir, "out")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return model
}

// inFile replaces old, which file holds once, with new.
func inFile(t *testing.T, file, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil || strings.Count(string(raw), old) != 1 {
		t.Fatalf("%s: %v, want one %q", file, err, old)
	}
	os.WriteFile(file, []byte(strings.Replace(string(raw), old, new, 1)), 0o644)
}

// dateColumn puts each holding's date (at: its row, from 0) in the column
// field of a holdings file, added when the file has none, and maps it.
func dateColumn(t *testing.T, model, file, format, field string, at func(i int, row map[string]string) string) {
	t.Helper()
	p := filepath.Join(model, file)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	head := strings.Split(lines[0], ",")
	col := len(head)
	for i, h := range head {
		if h == field {
			col = i
		}
	}
	if col == len(head) {
		lines[0] += "," + field
		f := filepath.Join(model, format)
		y, _ := os.ReadFile(f)
		os.WriteFile(f, []byte(strings.TrimRight(string(y), "\n")+"\n  "+field+": {column: "+field+"}\n"), 0o644)
	}
	for i, l := range lines[1:] {
		cells := strings.Split(l, ",")
		row := map[string]string{}
		for j, h := range head {
			row[h] = cells[j]
		}
		if col == len(cells) {
			cells = append(cells, "")
		}
		cells[col] = at(i, row)
		lines[i+1] = strings.Join(cells, ",")
	}
	os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// dateRun runs the model with a payout annuity line beside its assets (the
// fixture has no line, and a run writes the assets' cash flows only where a
// line's statements use them) and gives each output file's numbers.
func dateRun(t *testing.T, model string) map[string]string {
	t.Helper()
	td, err := filepath.Abs("../../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(model, "with_line.yaml")
	raw, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	line := "lines_of_business:\n  - {name: spia, product: spia, inforce: " + filepath.Join(td, "modelpoints_spia.csv") + ", inforce_layout: " + filepath.Join(td, "inforce/actuarigo_spia.yaml") +
		", assumptions: " + filepath.Join(td, "liability_assumptions_spia.yaml") + ", reserve_method: pv_cash_flows}\n"
	os.WriteFile(proj, []byte(strings.Replace(string(raw), "lines_of_business: []\n", line, 1)), 0o644)
	defer os.Remove(proj)
	out := t.TempDir()
	if err := runner.Run(context.Background(), runner.Options{Projection: proj, Portfolios: "mapped", Nonforfeiture: "none", Financials: filepath.Join(td, "financials_pool.yaml"), Out: out, Workers: 2, Batch: 100}); err != nil {
		t.Fatalf("run %s: %v", model, err)
	}
	if _, err := os.Stat(filepath.Join(out, "asset_cashflows.csv")); err != nil {
		t.Fatalf("the run wrote no asset cash flows: %v", err)
	}
	got := map[string]string{}
	filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		// (These two record the inputs' paths and hashes: not numbers.)
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".csv") && info.Name() != "run_inputs.csv" && info.Name() != "asset_load_report.csv" {
			raw, _ := os.ReadFile(path)
			rel, _ := filepath.Rel(out, path)
			got[rel] = string(raw)
		}
		return nil
	})
	return act258Numbers(t, got)
}

// dateType picks Value on field's row and types text in its box, leaving
// the box as a user does.
func (e *env) dateType(field, text string) {
	e.t.Helper()
	if e.hmSource(field) != "value" {
		e.openMenu("#inforce-" + field)
		e.clickSel(`.kmenu button[data-value="value"]`)
	}
	e.wait(`!!document.querySelector('#inforce-` + field + ` [data-inforce-source=value] input')`)
	e.js(`(() => { const i = document.querySelector('#inforce-`+field+` input'); i.focus(); i.value = `+jsString(text)+`; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
}

// dateValue types a date and waits for it saved in the format.
func (e *env) dateValue(field, date, format string) {
	e.t.Helper()
	e.dateType(field, date)
	e.waitFile(format, field, date)
}

// waitFile waits for the format's line of field to hold want.
func (e *env) waitFile(format, field, want string) {
	e.t.Helper()
	var line string
	for range 100 {
		raw, _ := os.ReadFile(format)
		for _, l := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(l, "  "+field+":") {
				line = l
			}
		}
		if strings.Contains(line, want) {
			e.quietPage()
			return
		}
		e.js(`new Promise((r) => setTimeout(() => r(true), 50))`, nil)
	}
	var said string
	e.js(`[...document.querySelectorAll(".banner, .errtext")].map((x) => x.textContent.trim()).filter(Boolean).join(" | ")`, &said)
	e.t.Fatalf("%s holds %q, want %q; the page says %q", filepath.Base(format), line, want, said)
}

// dateRules opens field's Varies by… › by and types vals ("" Everyone
// else), then Save in the dialog; it returns the dialog's refusal, "" when
// it closed.
func (e *env) dateRules(field, by string, vals map[string]string) string {
	e.t.Helper()
	e.openMenu("#inforce-" + field)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="` + by + `"]:not(:disabled)')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="` + by + `"]`)
	e.wait(`!!document.querySelector('dialog [data-vary-by="` + by + `"] [data-vary-value=""]')`)
	var why string
	e.js(`(async () => { const want = `+jsMap(vals)+`;
		for (const [k, v] of Object.entries(want)) { const i = document.querySelector('dialog [data-vary-value="' + k + '"]'); if (!i) return "no box for " + k; i.value = v; }
		document.querySelector("dialog .dfoot .primary").click();
		await new Promise((r) => setTimeout(r, 100));
		return (document.querySelector("dialog [data-vary-err]") || { textContent: "" }).textContent; })()`, &why)
	return why
}

// shownRules reads the Varies by… dialog of field back, then cancels.
func (e *env) shownRules(field, by string) map[string]string {
	e.t.Helper()
	e.openMenu("#inforce-" + field)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="` + by + `"]')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="` + by + `"]`)
	e.wait(`!!document.querySelector('dialog [data-vary-value=""]')`)
	var got map[string]string
	e.js(`Object.fromEntries([...document.querySelectorAll('dialog [data-vary-value]')].map((i) => [i.dataset.varyValue, i.value]))`, &got)
	e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click(), true)`, nil)
	e.wait(`!document.querySelector('dialog [data-vary-by]')`)
	return got
}

// The bond call date from each source: refused when not a date (typed, in
// a rule, in a table), saved, reopened and run when it is.
func TestCallDateSources(t *testing.T) {
	parallel(t)
	needChrome(t)
	// A call price below the bonds' value, so that they are called.
	cheap := func(dir string) {
		inFile(t, filepath.Join(dir, "formats/bonds.yaml"), "call_price: {column: call_price}", "call_price: {value: 0.9}")
	}
	model := dateModel(t, cheap)
	format := filepath.Join(model, "formats", "bonds.yaml")
	first, _ := os.ReadFile(format)
	base := dateRun(t, model)
	e := hmStart(t, model)
	e.hmSection("Bonds", "calls")
	kept := func(what string) {
		t.Helper()
		if now, _ := os.ReadFile(format); string(now) != string(first) {
			t.Fatalf("%s wrote the format:\n%s", what, now)
		}
	}
	// Refused: another form, a day the calendar lacks, a number.
	for _, bad := range []string{"12/31/2030", "2030-02-30", "2030"} {
		e.dateType("call_date", bad)
		var said string
		e.js(`document.querySelector("#inforce-call_date .errtext").textContent`, &said)
		if said != "Must be a date, YYYY-MM-DD — you typed "+bad {
			t.Errorf("%s typed: the field says %q", bad, said)
		}
		var saved bool
		e.js(saveClick, &saved)
		if saved {
			t.Errorf("%s typed: Save and check reports a save", bad)
		}
		kept(bad + " typed")
	}
	e = hmStart(t, model)
	e.hmSection("Bonds", "calls")
	ratings := map[string]string{"AAA": "2028-06-30", "AA": "2029-06-30", "A": "2031-06-30", "BBB": "2032-06-30", "": "2033-06-30"}
	if why := e.dateRules("call_date", "rating", map[string]string{"AAA": "12/31/2030"}); why != "AAA: Must be a date, YYYY-MM-DD — you typed 12/31/2030" {
		t.Errorf("the rules' refusal %q", why)
	}
	e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click(), true)`, nil)
	kept("a rule refused")
	tables := filepath.Join(model, "formats", "tables")
	os.MkdirAll(tables, 0o755)
	os.WriteFile(filepath.Join(tables, "bad.csv"), []byte("rating,value\nAAA,soon\nAA,2029-06-30\n"), 0o644)
	os.WriteFile(filepath.Join(tables, "dates.csv"), []byte("rating,value\nAAA,2028-06-30\nAA,2029-06-30\nA,2031-06-30\nBBB,2032-06-30\nBB,2033-06-30\n"), 0o644)
	e.chooseTable("#inforce-call_date", filepath.Join(tables, "bad.csv"))
	e.wait(`[...document.querySelectorAll(".banner")].some((b) => b.textContent.includes('date "soon" must be YYYY-MM-DD'))`)
	kept("a table refused")

	// Saved, reopened and run, each against the dates typed in a column.
	control := func(at func(i int, row map[string]string) string) map[string]string {
		m := dateModel(t, cheap)
		dateColumn(t, m, "bonds.csv", "formats/bonds.yaml", "call_date", at)
		return dateRun(t, m)
	}
	byRating := control(func(_ int, row map[string]string) string {
		if d := ratings[row["rating"]]; d != "" {
			return d
		}
		return ratings[""]
	})
	for _, c := range []struct {
		source string
		set    func()
		want   map[string]string
	}{
		{"value", func() { e.dateValue("call_date", "2030-12-31", format) }, control(func(int, map[string]string) string { return "2030-12-31" })},
		{"varies", func() {
			if why := e.dateRules("call_date", "rating", ratings); why != "" {
				t.Fatalf("the rules are refused: %s", why)
			}
			e.waitFile(format, "call_date", "2033-06-30")
		}, byRating},
		{"table", func() {
			e.chooseTable("#inforce-call_date", filepath.Join(tables, "dates.csv"))
			e.waitFile(format, "call_date", "dates.csv")
		}, byRating},
	} {
		e = hmStart(t, model)
		e.hmSection("Bonds", "calls")
		c.set()
		e.hmSaveCheck()
		e.noErrors("call date from " + c.source)
		e = hmStart(t, model)
		e.hmSection("Bonds", "calls")
		if s := e.hmSource("call_date"); s != c.source {
			t.Errorf("reopened, the call date reads from %q, want %q", s, c.source)
		}
		switch c.source {
		case "value":
			var v string
			e.js(`document.querySelector("#inforce-call_date input").value`, &v)
			if v != "2030-12-31" {
				t.Errorf("reopened, the call date reads %q", v)
			}
		case "varies":
			got := e.shownRules("call_date", "rating")
			for k, w := range ratings {
				if got[k] != w {
					t.Errorf("reopened, %q reads %q, want %s", k, got[k], w)
				}
			}
		}
		hmAccepts(t, "call date from "+c.source, e.hmHoldings(), "bonds.csv", "15 bonds")
		got := dateRun(t, model)
		act258Same(t, "call date from "+c.source, got, c.want)
		if act258Same(nil, "", got, base) {
			t.Errorf("call date from %s: the run is the one without it", c.source)
		}
	}
	// No other line of the format moved.
	now, _ := os.ReadFile(format)
	was := map[string]bool{}
	for _, l := range strings.Split(string(first), "\n") {
		was[l] = true
	}
	for _, l := range strings.Split(string(now), "\n") {
		if !was[l] && !strings.Contains(l, "call_date") {
			t.Errorf("the format also changed: %q", l)
		}
	}
}

// Every other date field ACT-170 names, as a value and in rules by the
// group column: saved, reopened, and run as the same dates in a column.
func TestAssetDateFields(t *testing.T) {
	clo := func(dir string) { // the ABS tranches as a CLO's
		f := filepath.Join(dir, "formats/abs.yaml")
		inFile(t, f, "structure: {column: structure}", "structure: {value: clo}")
		inFile(t, f, "  collateral: {column: collateral}\n", "")
		inFile(t, f, "  asset_class: {column: asset_class}\n", "")
		inFile(t, f, "  window_start_date: {column: window_start_date}\n", "")
		inFile(t, filepath.Join(dir, "projection.yaml"), "type: abs", "type: clo")
		inFile(t, filepath.Join(dir, "formats/abs.yaml"), "  legal_final_date: {column: legal_final_date}\n", "  legal_final_date: {column: legal_final_date}\n  reinvestment_end_date: {value: 2026-04-30}\n")
	}
	type dateField struct {
		section, field, value string
		rules                 [5]string
	}
	for _, c := range []struct {
		name, class, file, format string
		edit                      func(string)
		fields                    []dateField
	}{
		{"bonds", "Bonds", "bonds.csv", "formats/bonds.yaml", nil, []dateField{
			{"principal", "maturity_date", "2036-12-31", [5]string{"2033-06-30", "2034-06-30", "2035-06-30", "2037-06-30", "2038-06-30"}},
			{"principal", "sink_start_date", "2028-12-31", [5]string{"2027-06-30", "2029-06-30", "2030-06-30", "2031-06-30", "2032-06-30"}},
		}},
		{"abs", "ABS", "abs.csv", "formats/abs.yaml", nil, []dateField{
			{"principal", "window_start_date", "2026-12-31", [5]string{"2026-07-31", "2027-04-30", "2027-07-31", "2027-10-31", "2027-11-30"}},
			{"principal", "legal_final_date", "2032-12-31", [5]string{"2033-01-31", "2034-01-31", "2035-01-31", "2036-01-31", "2037-01-31"}},
			{"principal", "window_end_date", "2029-12-31", [5]string{"2028-01-31", "2028-07-31", "2029-07-31", "2030-01-31", "2030-07-31"}},
			{"calls", "expected_call_date", "2027-12-31", [5]string{"2027-07-31", "2027-08-31", "2027-09-30", "2027-10-31", "2027-12-31"}},
		}},
		{"clo", "ABS", "abs.csv", "formats/abs.yaml", clo, []dateField{
			{"principal", "reinvestment_end_date", "2027-12-31", [5]string{"2026-07-31", "2027-01-31", "2027-07-31", "2028-01-31", "2028-07-31"}},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			parallel(t)
			needChrome(t)
			model := dateModel(t, c.edit)
			format := filepath.Join(model, c.format)
			last := dateRun(t, model)
			// The values, then the rules over them: one run each.
			for _, ruled := range []bool{false, true} {
				e := hmStart(t, model)
				for _, f := range c.fields {
					e.hmSection(c.class, f.section)
					if !ruled {
						e.dateValue(f.field, f.value, format)
						continue
					}
					vals := map[string]string{"": f.rules[4]}
					for g := range 4 {
						vals[fmt.Sprintf("G%d", g+1)] = f.rules[g]
					}
					if why := e.dateRules(f.field, "grp", vals); why != "" {
						t.Fatalf("%s: the rules are refused: %s", f.field, why)
					}
					e.waitFile(format, f.field, f.rules[4])
				}
				e.hmSaveCheck()
				e.noErrors(c.name + " dates")
				e = hmStart(t, model)
				for _, f := range c.fields {
					e.hmSection(c.class, f.section)
					if want := map[bool]string{false: "value", true: "varies"}[ruled]; e.hmSource(f.field) != want {
						t.Errorf("reopened, %s reads from %q, want %s", f.field, e.hmSource(f.field), want)
					}
					if ruled {
						hmWantRules(t, f.field, e.shownRules(f.field, "grp"), [5]string{f.rules[0], f.rules[1], f.rules[2], f.rules[3], ""}, f.rules[4])
					}
				}
				ctl := dateModel(t, func(dir string) {
					if c.edit != nil {
						c.edit(dir)
						inFile(t, filepath.Join(dir, c.format), "  reinvestment_end_date: {value: 2026-04-30}\n", "")
					}
				})
				for _, f := range c.fields {
					dateColumn(t, ctl, c.file, c.format, f.field, func(i int, _ map[string]string) string {
						if ruled {
							return f.rules[hmGroupOf(i)]
						}
						return f.value
					})
				}
				got := dateRun(t, model)
				act258Same(t, fmt.Sprintf("%s, rules %v", c.name, ruled), got, dateRun(t, ctl))
				if act258Same(nil, "", got, last) {
					t.Errorf("rules %v: the dates did not move the run", ruled)
				}
				last = got
			}
		})
	}
}
