//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/csv"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-171 (K60): on an Every product sensitivity's Crediting rates, a
// changed crediting block (ISWL's accumulation rate, an FDA's crediting)
// keeps a Base, and a save the run would stop on is refused, the file as it
// was. Back on Base, after a cold reopen, the sensitivity runs as the base.

const (
	act171ISWL = "[id='field-interest_sensitive_whole_life.accumulation_rate']"
	act171FDA  = "[id='field-account_value.crediting']"
)

// act171Env opens the lines with an ISWL whose accumulation rate is one value
// for every policy: a part of one given by rules cannot be changed on every
// product (ACT-464).
func act171Env(t *testing.T, lines ...string) *env {
	t.Helper()
	e := newEnvWith(t, strings.Replace(linesOnly(lines...), "assumptions: liability_assumptions_iswl.yaml", "assumptions: act171_iswl.yaml", 1))
	e.over("act171_iswl.yaml", "liability_assumptions_iswl.yaml", "interest_sensitive_whole_life:\n  accumulation_rate: {guarantee_months: 12, stub: {rate: 0.025}, issue: {tenor: 10y, scalar: 1.0, spread: -0.020}, renewal: {tenor: 10y, scalar: 1.0, spread: -0.020}, floor: 0.015}\n")
	return e
}

// act171Run runs one line under the every-product file: the base run's
// outputs and the sensitivity's.
func act171Run(e *env, line, file string) (base, sens map[string][]byte, err error) {
	t := e.t
	t.Helper()
	dir := t.TempDir()
	sp := filepath.Join(dir, "sensitivities.yaml")
	writeTo(t, sp, "format_version: 2\nsensitivities:\n  - name: s\n    all_lines: "+file+"\n")
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Lines, o.Sensitivities = filepath.Join(dir, "out"), line, sp
	if err := runner.Run(context.Background(), o); err != nil {
		return nil, nil, err
	}
	return unsigned(t, filepath.Join(o.Out, line)), unsigned(t, filepath.Join(o.Out, "sensitivities", "s", line)), nil
}

// act171Moved are the result files of a run that differ from another's in
// any column but those naming what it read (basis_*, assumptions_*: a
// sensitivity adds its name and its file).
func act171Moved(t *testing.T, a, b map[string][]byte) []string {
	t.Helper()
	plain := func(raw []byte) [][]string {
		r := csv.NewReader(bytes.NewReader(raw))
		r.FieldsPerRecord = -1
		rows, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		for i, h := range rows[0] {
			if strings.HasPrefix(h, "basis_") || strings.HasPrefix(h, "assumptions_") {
				for _, row := range rows[1:] {
					row[i] = ""
				}
			}
		}
		return rows
	}
	n := 0
	var out []string
	for f, raw := range a {
		other, ok := b[f]
		if !ok || !strings.Contains(f, "summary") && !strings.Contains(f, "monthly") {
			continue
		}
		n++
		x, y := plain(raw), plain(other)
		same := len(x) == len(y)
		for i := 0; same && i < len(x); i++ {
			same = strings.Join(x[i], "\x00") == strings.Join(y[i], "\x00")
		}
		if !same {
			out = append(out, f)
		}
	}
	if n == 0 {
		t.Fatalf("no result file in both runs: %d and %d files", len(a), len(b))
	}
	return out
}

// act171Save presses Save: whether it saved, and what the page then says.
func (e *env) act171Save() (saved bool, said string) {
	e.t.Helper()
	e.js(saveClick, &saved)
	e.js(`[...document.querySelectorAll("#banners .banner, #main .errtext")].map((b) => b.textContent.trim()).filter(Boolean).join(" | ")`, &said)
	return saved, said
}

// act171Base picks the block's Base from its head row and answers the question.
func (e *env) act171Base(field string) {
	e.t.Helper()
	e.sensPick(field+" [data-sens-head=changed]", "base")
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.js(`[...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base").click()`, nil)
	e.wait(`!!document.querySelector("` + field + ` .num[data-source=base]") && !document.querySelector("` + field + ` [data-part=stub]")`)
}

func (e *env) act171Value(field, stub, renewal string) {
	e.t.Helper()
	e.sensPick(field, "value")
	e.wait(`!!document.querySelector("` + field + ` [data-part=stub] .src")`)
	e.sensPick(field+" [data-part=stub]", "value")
	e.typeIn(field+" [data-part=stub] .num input", stub)
	e.typeIn(field+" .num[data-field='Renewal rate'] input", renewal)
}

func TestEveryProductCreditingBase(t *testing.T) {
	const lapse = "lapse:\n  scalar: {times: 1.1}\n"
	for _, tc := range []struct{ name, line, field, key, floor, keep string }{
		{"iswl", "iswl", act171ISWL, "interest_sensitive_whole_life.accumulation_rate", "0.015", ""},
		{"iswl beside a lapse scale", "iswl", act171ISWL, "interest_sensitive_whole_life.accumulation_rate", "0.015", lapse},
		{"fda", "fda", act171FDA, "account_value.crediting", "", ""},
		{"fda beside a lapse scale", "fda", act171FDA, "account_value.crediting", "", lapse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := act171Env(t, "fda", "ul", "iswl")
			file := e.sensFile("cred", "")
			start := "format_version: 2\n" + tc.keep
			writeTo(t, file, start)
			control := e.sensFile("control", "")
			writeTo(t, control, start)
			base, want, err := act171Run(e, tc.line, control)
			if err != nil {
				t.Fatal(err)
			}
			if moved := act171Moved(t, base, want); (len(moved) > 0) != (tc.keep != "") {
				t.Fatalf("the control against the base run: %v", moved)
			}
			e.openSens("cred", "", file, "crediting")
			e.wait(`!!document.querySelector("` + tc.field + ` .src")`)
			e.act171Value(tc.field, "0.045", "0.04")

			if tc.floor != "" {
				// A guaranteed minimum other than ISWL's guaranteed fund
				// rate: the run would stop. Refused, said, the draft kept.
				// (Not typed, it is the product's own, which is that rate.)
				e.sensPick(tc.field+" [data-part=floor]", "value")
				e.typeIn(tc.field+" [data-part=floor] .num input", "0.02")
				saved, said := e.act171Save()
				t.Logf("the refusal: %s", said)
				if saved || !strings.Contains(said, "Not saved") || strings.Contains(said, "_") || !strings.Contains(said, "guaranteed minimum rate (0.02) must equal the guaranteed fund rate (0.015)") {
					t.Fatalf("a save the run stops on: saved %v, said %q", saved, said)
				}
				if got := readText(t, file); got != start {
					t.Fatalf("the refused save wrote %s", got)
				}
				var kept string
				e.js(`document.querySelector("`+tc.field+` [data-part=stub] .num input").value`, &kept)
				if kept != "0.045" {
					t.Fatalf("the draft after the refusal: %q", kept)
				}
				// The guaranteed fund rate reads the base's, not Default.
				if s := e.fieldText(tc.field + " [data-part=guaranteed_rate]"); !strings.Contains(s, "Base") || !strings.Contains(s, "1.5%") {
					t.Fatalf("the guaranteed fund rate reads %q", s)
				}
				e.typeIn(tc.field+" [data-part=floor] .num input", tc.floor)
			}
			e.saveSens("the crediting block")
			changed, ok := ownAt(t, file, tc.key)
			if !ok || changed == nil {
				t.Fatalf("saved %s", readText(t, file))
			}
			// Only what was typed is in the file: the rest is each product's.
			if text := readText(t, file); strings.Contains(text, "ceiling") || strings.Contains(text, "guarantee_months") || tc.floor == "" && strings.Contains(text, "floor") || strings.Contains(text, "- ") {
				t.Fatalf("the file holds parts not typed, or a rule: %s", text)
			}
			_, got, err := act171Run(e, tc.line, file)
			if err != nil {
				t.Fatalf("a saved sensitivity does not run: %v", err)
			}
			if len(act171Moved(t, want, got)) == 0 {
				t.Fatal("the changed crediting moved nothing")
			}

			// Reopened from disk: Base in the head row; picked, the file
			// holds what it did before.
			e.coldOpen(sensRoute("cred", "", "crediting"))
			e.wait(`!!document.querySelector("` + tc.field + ` [data-sens-head=changed] .src")`)
			e.act171Base(tc.field)
			e.saveSens("Base")
			if got, want := ownKeys(t, file), ownKeys(t, control); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("after Base the file sets %q, want %q", got, want)
			}
			e.coldOpen(sensRoute("cred", "", "crediting"))
			e.wait(`!!document.querySelector("` + tc.field + ` .num[data-source=base]")`)
			_, got, err = act171Run(e, tc.line, file)
			if err != nil {
				t.Fatal(err)
			}
			if moved := act171Moved(t, want, got); len(moved) > 0 {
				t.Fatalf("back on Base the results differ in %v", moved)
			}
		})
	}
}

// The guaranteed fund rate drawn in ISWL's block has its own Base, and the
// block's Base takes it back too.
func TestEveryProductISWLFundRateBase(t *testing.T) {
	e := act171Env(t, "iswl")
	file := e.sensFile("cred", "")
	e.openSens("cred", "", file, "crediting")
	e.wait(`!!document.querySelector("` + act171ISWL + ` .src")`)
	e.act171Value(act171ISWL, "0.045", "0.04")
	const fund = act171ISWL + " [data-part=guaranteed_rate]"
	setFund := func() {
		e.sensPick(fund, "value")
		e.typeIn(fund+" .num input", "0.02")
		e.typeIn(act171ISWL+" [data-part=floor] .num input", "0.02")
	}
	e.sensPick(act171ISWL+" [data-part=floor]", "value")
	setFund()
	e.saveSens("the fund rate and the minimum")
	const key = "interest_sensitive_whole_life.guaranteed_rate"
	if v, _ := ownAt(t, file, key); v == nil {
		t.Fatalf("saved %s", readText(t, file))
	}
	e.coldOpen(sensRoute("cred", "", "crediting"))
	e.wait(`!!document.querySelector("` + fund + ` .src")`)
	e.sensPick(fund, "base")
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.js(`[...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base").click()`, nil)
	e.wait(`!!document.querySelector("` + fund + ` .num[data-source=base]")`)
	// The minimum is still 2%: the base's fund rate is 1.5%.
	if saved, said := e.act171Save(); saved || !strings.Contains(said, "Not saved") {
		t.Fatalf("the fund rate alone on Base: saved %v, %q", saved, said)
	}
	setFund()
	e.saveSens("the fund rate again")
	e.act171Base(act171ISWL)
	e.saveSens("the block's Base")
	if got := sensKeys(t, file); got != "format_version: 2" {
		t.Fatalf("the block's Base left %s", got)
	}
}

// A file 0.3.0 saved and the run stops on (the block cleared to {value: {}})
// opens with Base, and a save of another field does not refuse what was
// already so; Base makes it run again.
func TestEveryProductCreditingRepair(t *testing.T) {
	e := act171Env(t, "iswl")
	file := e.sensFile("cred", "")
	writeTo(t, file, "format_version: 2\nlapse:\n  scalar: {times: 1.1}\ninterest_sensitive_whole_life:\n  accumulation_rate:\n    - {value: {}}\n")
	if _, _, err := act171Run(e, "iswl", file); err == nil || !strings.Contains(err.Error(), "must equal guaranteed_rate") {
		t.Fatalf("the cleared block's run: %v", err)
	}
	e.openSens("cred", "", file, "lapse")
	const scalar = "[id='field-lapse.scalar']"
	e.wait(`!!document.querySelector("` + scalar + ` .num input")`)
	e.typeIn(scalar+" .num input", "1.2")
	if _, said := e.act171Save(); !strings.Contains(said, "Saved, but") || !strings.Contains(said, "guaranteed minimum rate") {
		t.Fatalf("another field's save on a file that already stops: %q", said)
	}
	if got := readText(t, file); !strings.Contains(got, "times: 1.2") {
		t.Fatalf("the lapse scale was not saved: %s", got)
	}
	e.coldOpen(sensRoute("cred", "", "crediting"))
	e.wait(`!!document.querySelector("` + act171ISWL + ` [data-sens-head=changed] .src")`)
	e.act171Base(act171ISWL)
	e.saveSens("Base")
	if got := sensKeys(t, file); strings.Contains(got, "accumulation_rate") || !strings.Contains(got, "scalar: {times: 1.2}") {
		t.Fatalf("after Base: %s", got)
	}
	if _, _, err := act171Run(e, "iswl", file); err != nil {
		t.Fatalf("back on Base: %v", err)
	}
}

// A choice other than crediting that the run would stop on is saved, and
// said once, quietly, in the page's words; not at all when the projection
// does not run the product it stops. Nor is a save passed off as checked when
// the projection's statements cannot be read.
func TestEveryProductSaidNotRefused(t *testing.T) {
	const scalar = "[id='field-lapse.scalar']"
	for _, tc := range []struct{ name, lines, financials, title, want string }{
		{"every product run", "", "", "Saved, but this sensitivity will not run as it is:", "Product ul: this product type splits its commissions on premium at the target premium"},
		{"the FDA run alone", "fda", "", "", ""},
		{"statements that are not there", "fda", "gone.yaml", "Saved, but not checked against this projection's products, because the projection does not run as it is:", "gone.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := act171Env(t, "fda", "ul", "iswl")
			file := e.sensFile("comm", "")
			writeTo(t, file, "format_version: 2\nlapse:\n  scalar: {times: 1.1}\ncommissions:\n  items:\n    - {name: Sales, charged_on: premium, rate: 0.05}\n")
			if tc.lines != "" {
				run := filepath.Join(e.td, "e2e_run.yaml")
				rf, err := runner.LoadRunFile(run)
				if err != nil {
					t.Fatal(err)
				}
				rf.Lines = []string{tc.lines}
				if tc.financials != "" {
					rf.Financials = tc.financials
				}
				text, err := runner.RunFileText(run, rf)
				if err != nil {
					t.Fatal(err)
				}
				writeTo(t, run, string(text))
			}
			e.openSens("comm", "", file, "lapse")
			e.wait(`!!document.querySelector("` + scalar + ` .num input")`)
			e.typeIn(scalar+" .num input", "1.2")
			_, said := e.act171Save()
			if got := readText(t, file); !strings.Contains(got, "times: 1.2") {
				t.Fatalf("not saved: %s (%q)", got, said)
			}
			if tc.want == "" {
				if said != "" {
					t.Fatalf("said %q", said)
				}
				return
			}
			var quiet, times int
			e.js(`document.querySelectorAll("#banners .banner.warn").length`, &quiet)
			e.js(`document.querySelectorAll("#banners .banner").length`, &times)
			if !strings.Contains(said, tc.title) || !strings.Contains(said, tc.want) || strings.Contains(said, "_") || quiet != 1 || times != 1 {
				t.Fatalf("said %q (%d quiet of %d)", said, quiet, times)
			}
		})
	}
}
