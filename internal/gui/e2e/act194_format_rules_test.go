//go:build e2e

package e2e

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ACT-194 (K31): an in-force field given by rules the product page's
// values by one field cannot show whole (two fields crossed, a list, an
// age range: a file format written as text) opens the rules editor on the
// saved rules. It opened blank values, and Save on them, nothing typed,
// took the rules out of the format.

// act194Projection is one line per file format (a format two lines read
// asks which to change).
const act194Projection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml}
  - {name: fiag, product: fia, inforce: modelpoints_fia_glwb.csv, inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: fia_glwb.yaml}
  - {name: iswl, product: iswl, inforce: modelpoints_iswl.csv, inforce_layout: inforce/actuarigo_iswl.yaml, assumptions: liability_assumptions_iswl.yaml}
  - {name: par, product: PRODUCT, inforce: modelpoints_wl_par.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: liability_assumptions_wl_par.yaml}
`

// act194Edit writes edit's change to each record of an in-force CSV, by
// column name.
func act194Edit(t *testing.T, path string, edit func(i int, set func(col, v string))) {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(string(mustRead(t, path)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range recs[1:] {
		edit(i, func(col, v string) {
			at := slices.Index(recs[0], col)
			if at < 0 {
				t.Fatalf("%s has no column %s", path, col)
			}
			r[at] = v
		})
	}
	var b bytes.Buffer
	csv.NewWriter(&b).WriteAll(recs)
	writeTo(t, path, b.String())
}

// act194Read are the field's values as the engine reads the file, each with
// its record's sex, cohort and issue age.
func act194Read(t *testing.T, format, inforce, field string) (out [][4]string) {
	t.Helper()
	l, err := projection.LoadInforceLayout(format)
	if err != nil {
		t.Fatal(err)
	}
	r, err := projection.NewInforceReader(strings.NewReader(string(mustRead(t, inforce))), l)
	if err != nil {
		t.Fatal(err)
	}
	for {
		mp, err := r.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		// deref is a pointer's value, "blank" with none.
		deref := func(p *float64) any {
			if p == nil {
				return "blank"
			}
			return *p
		}
		v := map[string]func() any{
			"target_premium":    func() any { return mp.UniversalLife.TargetPremium },
			"glwb_benefit_base": func() any { return deref(mp.AccountValue.GLWB.BenefitBase) },
			"guaranteed_fund":   func() any { return deref(mp.ISWL.GuaranteedFund) },
			"premium_credit":    func() any { return mp.Participating.PremiumCredit },
			"pua_face":          func() any { return mp.Participating.PUAFace },
			"dividend_option":   func() any { return mp.Participating.DividendOption },
		}[field]
		out = append(out, [4]string{map[bool]string{true: "F", false: "M"}[mp.Sex == assumptions.Female], mp.Cohort, fmt.Sprint(mp.IssueAge), fmt.Sprint(v())})
	}
}

// act194Open opens the field's Varies by… and waits for its rules.
func (e *env) act194Open(field string) {
	e.t.Helper()
	sel := `[data-inforce-key="` + field + `"][data-inforce-source="varies"]`
	e.wait(`!!document.querySelector('` + sel + `')`)
	e.clickSel(sel + " .src")
	e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('dialog [data-format-rules]')`)
}

// act194Rows are the rules shown in the dialog: each row's cells.
func (e *env) act194Rows() []string {
	e.t.Helper()
	var rows []string
	e.js(`[...document.querySelectorAll('dialog [data-format-rules] table.rules tr')].slice(1).map((r) => [...r.children].map((c) => {
		const i = [...c.querySelectorAll("select, input")]; return i.length ? i.map((x) => x.value).join("") : [...c.childNodes].filter((n) => n.nodeType === 3).map((n) => n.data).join(""); }).filter((x, k, xs) => k < xs.length - 1 || x).join(" | "))`, &rows)
	return rows
}

func (e *env) act194Foot(label string) {
	e.t.Helper()
	if !e.act(`(() => { const b = [...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === ` + jsString(label) + `); if (!b) return false; b.click(); return true; })()`) {
		e.t.Fatalf("no %s in the dialog", label)
	}
}

// act194Written waits, for at most 20 s, until the format no longer reads
// was, then for the page to be quiet. The dialog's Save asks for several
// things in turn before it writes (the formats, this one opened, the file's
// columns), and between two of them, an answer still being read, the page
// has no request in flight: quietPage alone can end there, before the write.
func (e *env) act194Written(format, was string) {
	e.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); string(mustRead(e.t, format)) == was; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			var said string
			e.js(`[...document.querySelectorAll(".banner, .toast")].map((x) => x.textContent.trim()).join(" | ")`, &said)
			e.t.Fatalf("Save has not written the format; the page says %q:\n%s", said, was)
		}
	}
	e.quietPage()
}

func TestFormatRulesReopen(t *testing.T) {
	crossed := func(a, b, c, d string) string {
		return fmt.Sprintf("[{sex: M, cohort: C1, value: %s}, {sex: F, cohort: C1, value: %s}, {sex: M, cohort: C2, value: %s}, {value: %s}]", a, b, c, d)
	}
	for _, c := range []struct {
		name, line, product, route, field string
		rules                             string
		shown                             []string // each row as the editor shows it
		first, last                       string   // the first rule's value, then what it is changed to
		want                              func(sex, cohort, age, first string) string
	}{
		{"universal life target premium", "ul", "whole_life", "ul/premiums", "target_premium", crossed("1111", "2222", "3333", "500"), nil, "1111", "1234", nil},
		{"universal life lists and ages", "ul", "whole_life", "ul/premiums", "target_premium", "[{cohort: [C1, C2], issue_age: [40, 59], value: 1111}, {sex: F, value: 2222}, {value: 500}]",
			[]string{" | 40-59 | C1, C2 | 1111", "F |  |  | 2222", " |  |  | 500"}, "1111", "1234",
			func(sex, _, age, first string) string {
				if age >= "40" && age <= "59" {
					return first
				}
				return map[string]string{"F": "2222", "M": "500"}[sex]
			}},
		{"fixed indexed annuity GLWB benefit base", "fiag", "whole_life", "fiag/riders", "glwb_benefit_base", crossed("111000", "122000", "133000", "144000"), nil, "111000", "115000", nil},
		{"ISWL guaranteed fund", "iswl", "whole_life", "iswl/crediting", "guaranteed_fund", crossed("1000", "2000", "3000", "4000"), nil, "1000", "1500", nil},
		{"whole life premium credit", "par", "whole_life", "par/premiums", "premium_credit", crossed("11", "12", "13", "14"), nil, "11", "15", nil},
		{"preneed paid-up additions face", "par", "preneed", "par/dividends", "pua_face", crossed("1100", "1200", "1300", "1400"), nil, "1100", "1500", nil},
		{"preneed dividend option", "par", "preneed", "par/dividends", "dividend_option", crossed("cash", "accumulate", "pua", "cash"), nil, "cash", "accumulate", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(act194Projection, "PRODUCT", c.product, 1))
			files := map[string][2]string{"ul": {"modelpoints_ul.csv", "actuarigo_ul.yaml"}, "fiag": {"modelpoints_fia_glwb.csv", "actuarigo_fia_glwb.yaml"},
				"iswl": {"modelpoints_iswl.csv", "actuarigo_iswl.yaml"}, "par": {"modelpoints_wl_par.csv", "actuarigo_par.yaml"}}[c.line]
			inforce, format := filepath.Join(e.td, files[0]), filepath.Join(e.td, "inforce", files[1])
			act194Edit(t, inforce, func(i int, set func(col, v string)) { set("cohort", []string{"C1", "C1", "C2"}[i%3]) })
			lines := strings.Split(string(mustRead(t, format)), "\n")
			at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), c.field+":") })
			if at < 0 {
				t.Fatalf("%s maps no %s", format, c.field)
			}
			lines[at] = "  " + c.field + ": " + c.rules
			text := strings.Join(lines, "\n")
			writeTo(t, format, text)
			shown := c.shown
			if shown == nil {
				v := strings.Split(strings.NewReplacer("value: ", "", "}", "", "]", "", " ", "").Replace(c.rules), ",")
				shown = []string{"C1 | M | " + v[2], "C1 | F | " + v[5], "C2 | M | " + v[8], "Everyone else | " + strings.TrimPrefix(v[9], "{")}
			}
			want := c.want
			if want == nil {
				vals := map[string]string{}
				for _, s := range shown[1:] {
					p := strings.Split(s, " | ")
					vals[strings.Join(p[:len(p)-1], "")] = p[len(p)-1]
				}
				want = func(sex, cohort, _, first string) string {
					if cohort+sex == "C1M" {
						return first
					}
					if v, ok := vals[cohort+sex]; ok {
						return v
					}
					return vals["Everyone else"]
				}
			}
			reads := func(first string) {
				t.Helper()
				recs := act194Read(t, format, inforce, c.field)
				hit := false
				for _, r := range recs {
					if w := want(r[0], r[1], r[2], first); r[3] != w {
						t.Errorf("record %v reads %s, want %s", r[:3], r[3], w)
					} else if w == first {
						hit = true
					}
				}
				if !hit {
					t.Errorf("no record takes the first rule: %v", recs)
				}
			}
			reads(c.first)

			e.open("/product/" + c.route)
			// Cancel, then Save with nothing changed: the format as it was.
			for _, press := range []string{"Cancel", "Save"} {
				e.act194Open(c.field)
				if got := e.act194Rows(); !slices.Equal(got, shown) {
					t.Fatalf("the saved rules show as\n%q, want\n%q", got, shown)
				}
				e.screenshot("act194_" + strings.ReplaceAll(c.name, " ", "_"))
				e.act194Foot(press)
				e.wait(`!document.querySelector("dialog")`)
				e.quietPage()
				if got := string(mustRead(t, format)); got != text {
					t.Fatalf("%s with nothing changed wrote the format:\n%s", press, got)
				}
			}
			// The first rule's value changed: saved, reopened from disk, read.
			e.act194Open(c.field)
			e.typeIn(`dialog [data-format-rules] table.rules tr:nth-child(2) td:nth-last-child(2) :is(input, select)`, c.last)
			e.act194Foot("Save")
			e.wait(`!document.querySelector("dialog")`)
			e.wait(`[...document.querySelectorAll(".toast")].some((x) => x.textContent.includes("Saved"))`)
			e.quietPage()
			reads(c.last)
			after := strings.Split(string(mustRead(t, format)), "\n")
			if len(after) != len(lines) {
				t.Fatalf("the save changed more than the field:\n%s", strings.Join(after, "\n"))
			}
			for i := range after {
				if i != at && after[i] != lines[i] {
					t.Errorf("line %d changed too: %q, was %q", i+1, after[i], lines[i])
				}
			}
			e.reload()
			e.act194Open(c.field)
			shown[0] = strings.Replace(shown[0], c.first, c.last, 1)
			if got := e.act194Rows(); !slices.Equal(got, shown) {
				t.Errorf("reopened, the rules show as\n%q, want\n%q", got, shown)
			}
			// A rule left blank is saved as one, blank for its records, and
			// Save with it there and nothing changed writes nothing.
			e.typeIn(`dialog [data-format-rules] table.rules tr:nth-child(2) td:nth-last-child(2) :is(input, select)`, "")
			before := string(mustRead(t, format))
			e.act194Foot("Save")
			e.wait(`!document.querySelector("dialog")`)
			e.act194Written(format, before)
			saved := string(mustRead(t, format))
			writeTo(t, format, strings.Replace(text, "value: "+c.first+"}", "value: ~}", 1))
			byHand := act194Read(t, format, inforce, c.field)
			writeTo(t, format, saved)
			if got := act194Read(t, format, inforce, c.field); !slices.Equal(got, byHand) {
				t.Errorf("the first rule blank reads\n%v, want\n%v", got, byHand)
			}
			e.reload()
			e.act194Open(c.field)
			shown[0] = strings.TrimSuffix(shown[0], c.last)
			if got := e.act194Rows(); !slices.Equal(got, shown) {
				t.Errorf("a blank rule shows as\n%q, want\n%q", got, shown)
			}
			e.act194Foot("Save")
			e.wait(`!document.querySelector("dialog")`)
			e.quietPage()
			if string(mustRead(t, format)) != saved {
				t.Error("Save with nothing changed wrote a format with a blank rule")
			}
			e.noErrors("the format's rules")
		})
	}
}

// Rules reading a table cannot be edited on the page: shown as the format
// has them, never as blank values, and left alone.
func TestFormatRulesReadingATable(t *testing.T) {
	e := newEnvWith(t, strings.Replace(act194Projection, "PRODUCT", "whole_life", 1))
	writeTo(t, filepath.Join(e.td, "inforce", "targets.csv"), "plan,value\nUL1,1800\n")
	format := filepath.Join(e.td, "inforce", "actuarigo_ul.yaml")
	text := strings.Replace(string(mustRead(t, format)), "  target_premium:        {column: target_premium}", "  target_premium: [{sex: M, from_table: targets.csv}, {value: 500}]", 1)
	writeTo(t, format, text)
	e.open("/product/ul/premiums")
	e.act194Open("target_premium")
	if got, want := e.act194Rows(), []string{"Sex: M | Table targets.csv", "Everyone else | 500"}; !slices.Equal(got, want) {
		t.Errorf("the rules show as %q, want %q", got, want)
	}
	e.act194Foot("Close")
	e.quietPage()
	if string(mustRead(t, format)) != text {
		t.Error("closing the rules changed the format")
	}
	e.noErrors("rules reading a table")
}

// Rules taken away or left blank in the editor are Default: the field
// leaves the format, which still loads (an empty rule list does not). A
// blank rule written as text is no reason to refuse a Save.
func TestFormatRulesRemovedOrBlank(t *testing.T) {
	const value = `dialog [data-format-rules] table.rules tr:nth-child(%d) td:nth-last-child(2) :is(input, select)`
	remove := func(e *env) { e.clickSel(`dialog [data-format-rules] table.rules tr:nth-child(2) button.x`) }
	for _, c := range []struct {
		name, rules string
		edit        func(e *env)
		same        bool   // the format is left as it was
		as          string // the rules by hand that read the same ("": Default)
	}{
		{"the one rule removed", "[{plan: ZZZ, value: 5}]", remove, false, ""},
		{"every rule removed", "[{sex: M, cohort: C1, value: 5}, {sex: F, value: 6}]", func(e *env) { remove(e); remove(e) }, false, ""},
		{"the one rule blanked", "[{plan: ZZZ, value: 5}]", func(e *env) { e.typeIn(fmt.Sprintf(value, 2), "") }, false, ""},
		{"a blank rule, nothing changed", "[{plan: ZZZ, value: ~}]", func(*env) {}, true, "[{plan: ZZZ, value: ~}]"},
		{"a blank rule, another changed", "[{sex: M, value: ~}, {plan: ZZZ, value: 5}, {value: 7}]", func(e *env) { e.typeIn(fmt.Sprintf(value, 4), "8") }, false, "[{sex: M, value: ~}, {plan: ZZZ, value: 5}, {value: 8}]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(act194Projection, "PRODUCT", "whole_life", 1))
			inforce, format := filepath.Join(e.td, "modelpoints_ul.csv"), filepath.Join(e.td, "inforce", "actuarigo_ul.yaml")
			act194Edit(t, inforce, func(i int, set func(col, v string)) { set("cohort", []string{"C1", "C1", "C2"}[i%3]) })
			const field = "  target_premium:        {column: target_premium}"
			start := string(mustRead(t, format))
			if !strings.Contains(start, field+"\n") {
				t.Fatalf("%s does not map target_premium as expected", format)
			}
			with := func(rules string) string {
				if rules == "" {
					return strings.Replace(start, field+"\n", "", 1)
				}
				return strings.Replace(start, field, "  target_premium: "+rules, 1)
			}
			writeTo(t, format, with(c.as))
			want := act194Read(t, format, inforce, "target_premium")
			writeTo(t, format, with(c.rules))
			e.open("/product/ul/premiums")
			e.act194Open("target_premium")
			c.edit(e)
			e.act194Foot("Save")
			e.wait(`!document.querySelector("dialog")`)
			if c.same {
				e.quietPage()
			} else {
				e.act194Written(format, with(c.rules))
			}
			got := string(mustRead(t, format))
			if c.same && got != with(c.rules) {
				t.Errorf("Save with nothing changed wrote\n%s", got)
			}
			if c.as == "" && strings.Contains(got, "target_premium:") {
				t.Errorf("the field is still in the format:\n%s", got)
			}
			if read := act194Read(t, format, inforce, "target_premium"); !slices.Equal(read, want) {
				t.Errorf("the format reads\n%v, want\n%v", read, want)
			}
			e.reload()
			source := "varies"
			if c.as == "" {
				source = "default"
			}
			e.wait(`!!document.querySelector('[data-inforce-key="target_premium"][data-inforce-source="` + source + `"]')`)
			e.noErrors("rules removed or blank")
		})
	}
}

// Rules giving dates (a list of ratings: more than the values dialog
// shows) open as dates, and take only a date.
func TestFormatRulesDates(t *testing.T) {
	parallel(t)
	needChrome(t)
	const date = `dialog [data-format-rules] table.rules tr:nth-child(2) td:nth-last-child(2) input`
	model := dateModel(t, func(dir string) {
		inFile(t, filepath.Join(dir, "formats/bonds.yaml"), "call_date: {column: call_date}", "call_date: [{rating: [AAA, AA], value: 2028-06-30}, {value: 2033-06-30}]")
	})
	format := filepath.Join(model, "formats", "bonds.yaml")
	text := string(mustRead(t, format))
	e := hmStart(t, model)
	e.hmSection("Bonds", "calls")
	open := func(first string) {
		t.Helper()
		e.openMenu("#inforce-call_date")
		e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
		e.wait(`!!document.querySelector('` + date + `')`)
		var got string
		e.js(`document.querySelector('`+date+`').value`, &got)
		if got != first {
			t.Fatalf("the first rule shows %q, want %q", got, first)
		}
	}
	open("2028-06-30")
	e.act194Foot("Save")
	e.wait(`!document.querySelector("dialog")`)
	e.quietPage()
	open("2028-06-30")
	e.typeIn(date, "2028-02-30")
	e.act194Foot("Save")
	e.wait(`!!document.querySelector("dialog [data-vary-err]")?.textContent.includes("Must be a date, YYYY-MM-DD — you typed 2028-02-30")`)
	if got := string(mustRead(t, format)); got != text {
		t.Fatalf("nothing changed and a refused date wrote\n%s", got)
	}
	e.typeIn(date, "2029-01-31")
	e.act194Foot("Save")
	e.wait(`!document.querySelector("dialog")`)
	e.waitFile(format, "call_date", "2029-01-31")
	if got := string(mustRead(t, format)); !strings.Contains(got, "2033-06-30") || strings.Contains(got, "2028-06-30") {
		t.Errorf("saved\n%s", got)
	}
	e = hmStart(t, model)
	e.hmSection("Bonds", "calls")
	open("2029-01-31")
	dateRun(t, model)
}
