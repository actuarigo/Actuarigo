//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// balanceRow is a guarantee's opening row on Product features (EM_3):
// "<guarantee>:<key>", key opening_value, premiums_paid or minimum_due.
func balanceRow(item string) string { return `[data-sg-balance='` + item + `']` }

// balanceSource is a balance row's source (default, value, inforce, ...)
// and the text its field shows.
func (e *env) balanceSource(item string) (string, string) {
	e.t.Helper()
	var r struct{ Source, Text string }
	e.js(`(() => { const n = document.querySelector(`+jsString(balanceRow(item)+" .num[data-source]")+`); return n ? { Source: n.dataset.source, Text: n.textContent } : { Source: "", Text: "" }; })()`, &r)
	return r.Source, r.Text
}

// freshUL is a new UL product, name, on an in-force file written with
// header and rows, landed on Policies › In-force file.
func (e *env) freshUL(name, header string, rows ...string) {
	e.t.Helper()
	os.WriteFile(filepath.Join(e.td, name+"_inforce.csv"), []byte(header+"\n"+strings.Join(rows, "\n")+"\n"), 0o644)
	e.newProductWith("ul", name, "", nil, name+"_inforce.csv")
}

// sgOn turns the Secondary guarantees sub-page on (the page open on it).
func (e *env) sgOn() {
	e.t.Helper()
	e.toSection("features/secondary_guarantees")
	e.wait(`!!document.querySelector("[data-master=secondary_guarantees] input[type=checkbox]")`)
	e.clickSel("[data-master=secondary_guarantees] .switch")
	e.wait(`!!document.querySelector(` + jsString(sgBlock) + `)`)
}

// The 5btest flow on a fresh UL product whose file holds
// shadow_account_value: before any guarantee Product features says so in
// one quiet note and has no row; a shadow account added and saved, its
// row is on Product features (back once, the page not drawn afresh) on
// In-force reading that column, the note gone; the file holds the
// guarantee's own opening read from the column, and a run opens each
// policy's shadow account at the file's value.
func TestGuaranteeBalanceFreshProduct(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.freshUL("g5", "id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,shadow_account_value",
		"P1,M,45,2016-03-01,250000,1,annual,30,2400,6000,1234.5",
		"P2,F,50,2020-07-01,200000,1,annual,30,2000,3000,-250")
	e.toSection("features")
	e.wait(`!!document.querySelector("#sg-balance-note")`)
	var page struct {
		Note, Href string
		Rows       int
	}
	e.js(`(() => { const n = document.querySelector("#sg-balance-note"); return { Note: n.textContent, Href: n.querySelector("a").getAttribute("href"), Rows: document.querySelectorAll("[data-sg-balance]").length }; })()`, &page)
	if !strings.HasPrefix(page.Note, "The in-force file has shadow account values, but this product has no shadow account guarantee.") ||
		page.Href != "#/product/g5/features/secondary_guarantees" || page.Rows != 0 {
		t.Errorf("before a guarantee: %+v", page)
	}
	e.screenshot("em3_note")

	e.sgOn()
	e.addGuarantee("Shadow account")
	e.save()
	// Back to Product features once: the row is there, already reading
	// the column.
	e.clickSel("#page-back")
	e.wait(`location.hash.split("?")[0] === "#/product/g5/features" && !!document.querySelector(` + jsString(balanceRow("sg_shadow:opening_value")) + `)`)
	var label string
	e.js(`document.querySelector(`+jsString(balanceRow("sg_shadow:opening_value")+" .lbl span")+`).textContent`, &label)
	src, text := e.balanceSource("sg_shadow:opening_value")
	if label != "Opening shadow account value · sg_shadow" || src != "inforce" || !strings.Contains(text, "shadow_account_value") {
		t.Errorf("the row: %q on %s %q", label, src, text)
	}
	var note bool
	e.js(`!!document.querySelector("#sg-balance-note")`, &note)
	if note {
		t.Error("the quiet note stays with a shadow account guarantee")
	}
	e.screenshot("em3_row")
	e.noErrors("guarantee balance on a fresh product")
	// The run below reads the file as saved; the guarantee removed and
	// saved afterwards takes its row with it and brings the note back.
	defer func() {
		e.toSection("features/secondary_guarantees")
		e.js(`[...document.querySelector(`+jsString(sgItem("sg_shadow"))+`).querySelectorAll("button")].find(b => b.textContent === "Remove").click()`, nil)
		e.wait(`!!document.querySelector("dialog")`)
		e.js(`[...document.querySelectorAll("dialog button")].find(b => b.textContent === "Remove").click()`, nil)
		e.wait(`!document.querySelector(` + jsString(sgItem("sg_shadow")) + `)`)
		e.save()
		e.clickSel("#page-back")
		e.wait(`location.hash.split("?")[0] === "#/product/g5/features" && !!document.querySelector("#sg-balance-note") && !document.querySelector("[data-sg-balance]")`)
	}()

	b, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_g5.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	g := b.UniversalLife.SecondaryGuarantees[0]
	if !g.OpeningValue.ReadsInforce() {
		t.Errorf("the guarantee's opening does not read the file: %+v", g.OpeningValue)
	}

	// The run opens each policy's shadow account at the file's value.
	out := filepath.Join(filepath.Dir(e.td), "out_g5")
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Projection, o.Lines, o.Out, o.Sensitivities, o.PolicySummary = filepath.Join(e.td, "e2e_projection.yaml"), "g5", out, "", true
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	opening := policySummaryColumn(t, out, "opening_shadow_values")
	for id, want := range map[string]float64{"P1": 1234.5, "P2": -250} {
		got, err := strconv.ParseFloat(opening[id], 64)
		if err != nil || got != want {
			t.Errorf("%s opens its shadow account at %q, want %v", id, opening[id], want)
		}
	}
}

// policySummaryColumn is a column of the one policy_summary.csv under
// out, by policy id.
func policySummaryColumn(t *testing.T, out, name string) map[string]string {
	t.Helper()
	var found []string
	filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "policy_summary.csv" {
			found = append(found, path)
		}
		return err
	})
	if len(found) != 1 {
		t.Fatalf("policy summaries %v", found)
	}
	f, err := os.Open(found[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range recs[0] {
		col[h] = i
	}
	if _, ok := col[name]; !ok {
		t.Fatalf("policy_summary.csv has no %s: %v", name, recs[0])
	}
	got := map[string]string{}
	for _, r := range recs[1:] {
		got[r[col["id"]]] = r[col[name]]
	}
	return got
}

// Two premium guarantees, min85 and spec, on a file with a column each
// for their premiums paid and due (and sg_specified_premium, an in-force
// field's own, never a guarantee's): saved, each row reads its own column.
func TestGuaranteeBalanceTwoPremiumGuarantees(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.freshUL("g2", "id,sex,issue_age,issue_date,face,policy_count,account_value,sg_specified_premium,MIN85_PAID,SPEC_PAID,MIN85_DUE,SPEC_DUE",
		"P1,M,45,2016-03-01,250000,1,6000,1200,1700,2100,1800,2200")
	e.sgOn()
	for _, g := range []struct{ kind, name, to string }{{"Minimum premiums", "sg_minimum", "min85"}, {"Specified premium", "sg_specified", "spec"}} {
		e.addGuarantee(g.kind)
		e.openGuarantee(g.name)
		e.setIn(sgItem(g.name)+" [data-part='name']", "input", g.to)
	}
	e.save()
	e.toSection("features")
	want := map[string]string{"min85:premiums_paid": "MIN85_PAID", "min85:minimum_due": "MIN85_DUE", "spec:premiums_paid": "SPEC_PAID", "spec:minimum_due": "SPEC_DUE"}
	for item, col := range want {
		e.wait(`!!document.querySelector(` + jsString(balanceRow(item)) + `)`)
		if src, text := e.balanceSource(item); src != "inforce" || !strings.Contains(text, col) {
			t.Errorf("%s: %s %q, want In-force %s", item, src, text, col)
		}
	}
	var none bool
	e.js(`!document.querySelector("[data-sg-balance$=':opening_value']")`, &none)
	if !none {
		t.Error("a row for a shadow account the product does not have")
	}
	e.noErrors("two premium guarantees")

	b, err := assumptions.LoadBasis(filepath.Join(e.td, "liability_assumptions_g2.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p := assumptions.Policy{IssueAge: 45, Attrs: map[string]string{}}
	for _, a := range b.Attributes() {
		p.Attrs[a] = map[string]string{"min85_paid": "1700", "spec_paid": "2100", "min85_due": "1800", "spec_due": "2200"}[strings.ToLower(a)]
	}
	got := map[string]float64{}
	for _, sg := range b.UniversalLife.SecondaryGuarantees {
		paid, err1 := sg.PremiumsPaid.Given(p)
		due, err2 := sg.MinimumDue.Given(p)
		if err1 != nil || err2 != nil || paid == nil || due == nil {
			t.Fatalf("%s: no openings read (attributes %v): %v %v", sg.Name, b.Attributes(), err1, err2)
		}
		got[sg.Name+":premiums_paid"], got[sg.Name+":minimum_due"] = *paid, *due
	}
	for k, v := range map[string]float64{"min85:premiums_paid": 1700, "min85:minimum_due": 1800, "spec:premiums_paid": 2100, "spec:minimum_due": 2200} {
		if got[k] != v {
			t.Errorf("%s reads %v, want %v (attributes %v)", k, got[k], v, b.Attributes())
		}
	}
}
