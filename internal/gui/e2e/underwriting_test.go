//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Smoker and class on life products (SPEC_I4).

// ulInforceHeader is a UL in-force file's columns as an admin system
// writes them, with its class and smoker codes (RISK_CLASS, TOBACCO), or
// without them.
const ulInforceHeader = "POLICY_ID,PLAN_CODE,SEX,ISSUE_AGE,ISSUE_DATE,FACE,POLICY_COUNT,PREMIUM_MODE,PAY_YEARS,MODAL_PREMIUM,ACCOUNT_VALUE,DB_OPTION"

func writeULFile(t *testing.T, path string, codes bool) {
	t.Helper()
	head, rows := ulInforceHeader, []string{
		"UL1,UL1,M,35,2021-03-01,250000,1,annual,65,2400,9500,A",
		"UL2,UL1,F,40,2021-05-15,200000,1,monthly,60,180,9500,B",
		"UL3,UL1,M,50,2022-07-01,100000,1,annual,45,1800,4000,A",
	}
	if codes {
		head += ",RISK_CLASS,TOBACCO"
		for i, c := range []string{",SPF,N", ",PRF,S", ",STD,N"} {
			rows[i] += c
		}
	}
	if err := os.WriteFile(path, []byte(head+"\n"+strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// listed is the In-force file page's fields by name: their group, source
// kind and the row's check line (the identity grid's blank or odd values).
func (e *env) listed() map[string]struct{ Section, Kind, Check string } {
	e.t.Helper()
	var rows map[string]struct{ Section, Kind, Check string }
	e.js(`Object.fromEntries([...document.querySelectorAll("[data-src]")].map((r) => [r.dataset.src, {
		Section: r.closest("section.kgroup").querySelector(".gh").textContent, Kind: r.dataset.kind,
		Check: (r.querySelector("td.n") || r.querySelector("small") || {}).textContent || "" }]))`, &rows)
	return rows
}

// A UL with no assumptions entered: a file with RISK_CLASS and TOBACCO
// attached matches both (their headers are aliases); Smoker and Class are
// listed under Policy details with Column chips, the check lines name the
// codes not matched (SPEC_V0c's check: S reads as smoker, N alone), and the
// card has them to confirm. A file without those columns lists both as
// Not in file.
func TestUnderwrittenULAttach(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	file := filepath.Join(e.td, "inforce", "ul_admin.csv")
	writeULFile(t, file, true)
	e.newProduct("ul", "u1")
	e.clickSel("#inforce-file")
	e.pickPath(file)
	e.wait(`/attached=1/.test(location.hash) && !!document.querySelector("#identity-grid [data-first=issue_age]") && !!document.querySelector("[data-src=smoker]")`)
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "u1_format.yaml"))
	if err != nil {
		t.Fatalf("no format written: %v", err)
	}
	if !strings.Contains(string(raw), "{column: RISK_CLASS}") || !strings.Contains(string(raw), "{column: TOBACCO}") {
		t.Errorf("RISK_CLASS and TOBACCO not read:\n%s", raw)
	}
	rows := e.listed()
	for _, f := range []string{"smoker", "uw_class"} {
		if r := rows[f]; r.Section != "Record identity and dates" || r.Kind != "column" {
			t.Errorf("%s: %+v, want a column in the identity grid", f, r)
		}
	}
	// The codes are SPEC_V0c's coded field check: S reads as smoker, N is
	// not matched; none of the class codes is.
	if c := rows["smoker"].Check; !strings.Contains(c, "1 code not matched: N") {
		t.Errorf("smoker check: %q", c)
	}
	if c := rows["uw_class"].Check; !strings.Contains(c, "3 codes not matched: ") || !strings.Contains(c, "PRF") || !strings.Contains(c, "SPF") || !strings.Contains(c, "STD") {
		t.Errorf("class check: %q", c)
	}
	var unused []string
	e.js(`document.querySelector("[data-unused-list]").textContent === "Every column of the file is read." ? [] : document.querySelector("[data-unused-list]").textContent.split(", ")`, &unused)
	if len(unused) != 0 {
		t.Errorf("columns not used: %v", unused)
	}
	// The row's codes link opens the field's code table.
	e.js(`document.querySelector('[data-src=smoker] [data-codes] , [data-src=smoker] a').click()`, nil)
	e.wait(`!!document.querySelector("dialog [data-code-table=smoker] [data-code-row=N][data-unmatched='1']")`)
	e.js(`document.querySelector("dialog .dfoot button").click()`, nil)
	e.screenshot("i4_ul_attach")

	// The same product, a file without them: listed, Not in file.
	plain := filepath.Join(e.td, "inforce", "ul_plain.csv")
	writeULFile(t, plain, false)
	e.open("/product/u1/policies/inforce")
	e.wait(`!!document.getElementById("inforce-file") && !!document.querySelector("[data-src=smoker]")`)
	e.js(`document.getElementById("inforce-page").dataset.before = "1"`, nil)
	e.clickSel("#inforce-file")
	e.pickPath(plain)
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]") && !document.getElementById("inforce-page").dataset.before && !!document.querySelector("[data-src=smoker]") && document.querySelector("[data-src=smoker]").dataset.kind !== "column"`)
	rows = e.listed()
	for _, f := range []string{"smoker", "uw_class"} {
		if r := rows[f]; r.Section != "Record identity and dates" || r.Kind != "default" {
			t.Errorf("%s: %+v, want not mapped in the identity grid", f, r)
		}
	}
	if c := rows["smoker"].Check; c != "assumptions won't vary by smoker status" {
		t.Errorf("smoker not mapped: %q", c)
	}
	e.noErrors("underwritten UL attach")
}

// A FIA: Smoker and Class are not listed; another file with a SMOKER
// column keeps the format (SMOKER not used yet); a new FIA whose first
// file has it lists Smoker, its column read.
func TestUnderwritingOnFIA(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	src, err := os.ReadFile(filepath.Join(e.td, "inforce", "fia_glwb_columns.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(src), "\n"), "\n")
	plain := filepath.Join(e.td, "inforce", "fia_plain.csv")
	os.WriteFile(plain, src, 0o644)
	for i := range lines {
		if i == 0 {
			lines[i] += ",SMOKER"
		} else {
			lines[i] += ",nonsmoker"
		}
	}
	withSmoker := filepath.Join(e.td, "inforce", "fia_smoker.csv")
	os.WriteFile(withSmoker, []byte(strings.Join(lines, "\n")+"\n"), 0o644)

	e.newProduct("fia", "x1")
	e.clickSel("#inforce-file")
	e.pickPath(plain)
	e.wait(`/attached=1/.test(location.hash) && !!document.querySelector("#identity-grid [data-first=issue_age]") && document.querySelectorAll("[data-src]").length > 0`)
	rows := e.listed()
	for _, f := range []string{"smoker", "uw_class"} {
		if _, ok := rows[f]; ok {
			t.Errorf("%s is listed on a FIA", f)
		}
	}
	// Another file for x1, which has a format now: the format is kept
	// (owner's decision, 2026-12-15), so SMOKER is a column not used yet.
	e.js(`document.getElementById("inforce-page").dataset.before = "1"`, nil)
	e.clickSel("#inforce-file")
	e.pickPath(withSmoker)
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]") && !document.getElementById("inforce-page").dataset.before && !!document.querySelector('#unused-columns [data-unused="SMOKER"]')`)
	if _, ok := e.listed()["smoker"]; ok {
		t.Error("smoker is listed after a file was chosen for a FIA whose format does not read it")
	}
	// A new FIA whose first file has the column: its format reads it.
	e.newProduct("fia", "x2")
	e.clickSel("#inforce-file")
	e.pickPath(withSmoker)
	e.wait(`/attached=1/.test(location.hash) && !!document.querySelector("#identity-grid [data-first=issue_age]") && !!document.querySelector("[data-src=smoker]")`)
	rows = e.listed()
	if r := rows["smoker"]; r.Kind != "column" {
		t.Errorf("smoker: %+v, want its column", r)
	}
	if _, ok := rows["uw_class"]; ok {
		t.Error("class is listed on a FIA whose file has no class")
	}
	e.noErrors("underwriting on FIA")
}

// ulProjection is a projection of the UL line alone.
const ulProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios.yaml, run: 1}
lines_of_business:
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml}
`

// vbtUL is an env on ulProjection whose UL basis' mortality is the 2015
// VBT (smoker blocks and a composite for each sex) with no rule naming
// smoker, and whose format does not read smoker; with noCompositeCOI, its
// COI table has smoker blocks and no composite.
func vbtUL(t *testing.T, noCompositeCOI bool) *env {
	t.Helper()
	e := newEnvWith(t, ulProjection)
	edit := func(name string, f func(string) string) {
		t.Helper()
		p := filepath.Join(e.td, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := f(string(raw))
		if s == string(raw) {
			t.Fatalf("%s: not the fixture vbtUL knows", name)
		}
		os.WriteFile(p, []byte(s), 0o644)
	}
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, []byte(strings.Replace(string(raw), "sensitivities: sensitivities.yaml\n", "", 1)), 0o644)
	edit("liability_assumptions_ul.yaml", func(s string) string {
		s = strings.Replace(s, "table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv", "table: ../tables/USA_Mortality/2015_vbt_anb.csv", 1)
		s = strings.Replace(s, "    - {smoker: smoker, value: 1.60}\n", "", 1)
		s = strings.Replace(s, "      - {smoker: smoker, value: 1.75}\n", "", 1)
		if noCompositeCOI {
			s = strings.Replace(s, "table: ul_coi_select_ultimate.csv", "table: ul_current_coi_per_1000.csv", 1)
		}
		return s
	})
	edit(filepath.Join("inforce", "actuarigo_ul.yaml"), func(s string) string {
		return strings.Replace(s, "  smoker:                {column: smoker}\n", "", 1)
	})
	if noCompositeCOI {
		raw, err := os.ReadFile(filepath.Join(e.td, "ul_coi_select_ultimate.csv"))
		if err != nil {
			t.Fatal(err)
		}
		metadata, err := yamlx.ReadTableMetadata(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		ls := strings.Split(strings.TrimRight(tableBody(t, raw), "\n"), "\n")
		out := []string{"sex,smoker," + ls[0]}
		for _, k := range []string{"M,NS,", "M,SM,", "F,NS,", "F,SM,"} {
			for _, l := range ls[1:] {
				out = append(out, k+l)
			}
		}
		var file strings.Builder
		if _, err := metadata.WriteTo(&file); err != nil {
			t.Fatal(err)
		}
		file.WriteString(strings.Join(out, "\n") + "\n")
		if err := os.WriteFile(filepath.Join(e.td, "ul_current_coi_per_1000.csv"), []byte(file.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// The same with a COI table that has no composite block: every policy
// reads a blank smoker the table has no rates for, which the product's
// class note says (EM_2b), and Projections › Run refuses, opening the
// product at the smoker row.
func TestUnderwritingNoCompositeBlocksRun(t *testing.T) {
	e := vbtUL(t, true)
	e.open("/product/ul/policies/inforce")
	e.wait(`!!document.querySelector("[data-src=smoker]") && !document.getElementById("class-note").classList.contains("hidden")`)
	var text string
	e.js(`document.getElementById("class-note").textContent`, &text)
	if !strings.Contains(text, "no smoker status") || !strings.Contains(text, "Map the class on Policies › In-force file") {
		t.Errorf("class note: %q", text)
	}
	e.screenshot("i4_no_composite")
	e.open("/projection")
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Run")`)
	e.js(`(async () => { await new Promise((r) => setTimeout(r, 500)); [...document.querySelectorAll("button")].find((b) => b.textContent === "Run").click(); return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/product/ul/policies/inforce?src=smoker") && !!document.getElementById("src-smoker")`)
	var ran bool
	e.js(`!!document.getElementById("runpanel-bar")`, &ran)
	if ran {
		t.Error("the run started")
	}
	// The refusal is in the run panel, on the product page, with its set it.
	var refusal string
	e.js(`(() => { const n = document.querySelector("#runpanel-notice.bad #run-needs"); return n ? n.textContent + " | " + n.querySelector("a").getAttribute("href") : ""; })()`, &refusal)
	if !strings.HasPrefix(refusal, "Not run: ul's in-force file has") || !strings.Contains(refusal, "Set it | #/product/ul/policies/inforce?src=smoker") {
		t.Errorf("the refusal in the run panel: %q", refusal)
	}
	e.screenshot("run_needs_refused")
	e.noErrors("no composite blocks Run")
}

// An ISWL line (an underwritten product) whose file has no smoker or class
// column: the In-force file page's identity grid lists both, not mapped,
// saying what not mapping them means (UI01_6a); an FIA's lists neither.
func TestUnderwrittenIdentityFields(t *testing.T) {
	e := newEnv(t)
	plain := filepath.Join(e.td, "inforce", "ul_plain.csv")
	writeULFile(t, plain, false)
	setLineFile(t, e, "iswl", plain)
	e.open("/product/iswl/policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]")`)
	g := e.identityGrid()
	if g["smoker"].Column != "" || g["uw_class"].Column != "" || g["smoker"].Odd != "assumptions won't vary by smoker status" || g["uw_class"].Odd != "mortality won't vary by class" {
		t.Errorf("an ISWL's smoker and class: %+v", g)
	}
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]")`)
	g = e.identityGrid()
	if _, ok := g["smoker"]; ok {
		t.Errorf("an FIA lists smoker: %+v", g)
	}
	e.noErrors("underwritten identity fields")
}

// writeClassTable writes a mortality table keyed by sex and class with
// blocks for male standard and preferred and female standard, and makes
// it the UL basis' mortality table.
func writeClassTable(t *testing.T, e *env) {
	t.Helper()
	var tb strings.Builder
	tb.WriteString("sex,uw_class,attained_age,rate\n")
	for _, k := range []string{"M,standard", "M,preferred", "F,standard"} {
		for a := 0; a <= 120; a++ {
			fmt.Fprintf(&tb, "%s,%d,%g\n", k, a, 0.001+float64(a)/200)
		}
	}
	os.WriteFile(filepath.Join(e.td, "mort_class.csv"), []byte(tb.String()), 0o644)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	raw, _ := os.ReadFile(p)
	s := strings.Replace(string(raw), "table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv", "table: mort_class.csv", 1)
	if s == string(raw) {
		t.Fatal("the UL basis' mortality table moved")
	}
	os.WriteFile(p, []byte(s), 0o644)
}

// A file attached whose classes the product's mortality table has no
// rates for (EM_2b): one quiet note at the top of the product's page, with
// each combination and its policies, the table linked to its input; Home
// says the projection can't run. Mapping the classes on the In-force file
// page takes the note away.
func TestClassNoteOnAttach(t *testing.T) {
	e := newEnvWith(t, ulProjection)
	writeClassTable(t, e)
	raw, err := os.ReadFile(filepath.Join(e.td, "modelpoints_ul.csv"))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(raw), ",preferred,nonsmoker,", ",super_preferred,nonsmoker,", 1) // the one male preferred
	s = strings.Replace(s, ",standard,smoker,", ",standard_plus,smoker,", 1)                     // the one female smoker
	if strings.Count(s, "super_preferred") != 1 || strings.Count(s, "standard_plus") != 1 {
		t.Fatal("not the UL file the test knows")
	}
	file := filepath.Join(e.td, "inforce", "ul_classes.csv")
	os.WriteFile(file, []byte(s), 0o644)

	e.open("/product/ul/policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid")`)
	e.clickSel("#inforce-file")
	e.pickPath(file)
	e.wait(`/attached=/.test(location.hash) && !!document.getElementById("class-note") && !document.getElementById("class-note").classList.contains("hidden")`)
	var got struct {
		Text, Policies string
		Notes          int
		Links          []string
	}
	read := func() {
		e.js(`(() => { const n = document.getElementById("class-note"); return { Text: n.textContent, Policies: n.dataset.policies,
			Notes: [...document.querySelectorAll(".pframe .note")].filter((x) => !x.classList.contains("hidden") && x.offsetParent && x.closest(".stack")).length,
			Links: [...n.querySelectorAll("a")].map((a) => a.textContent + " " + a.getAttribute("href")) }; })()`, &got)
	}
	read()
	want := "2 policies have classes the Mortality table has no rates for: male super preferred (1), female standard plus (1). Map the class on Policies › In-force file, or choose another table."
	if got.Text != want || got.Policies != "2" || got.Notes != 1 {
		t.Errorf("class note: %+v\nwant %q, once", got, want)
	}
	if len(got.Links) != 2 || !strings.HasPrefix(got.Links[0], "Mortality table #/product/ul/mortality") || got.Links[1] != "Policies › In-force file #/product/ul/policies/inforce?src=uw_class" {
		t.Errorf("links: %q", got.Links)
	}
	e.screenshot("em2b_class_note")
	// Every section of the product shows it.
	e.open("/product/ul/lapse")
	e.wait(`!!document.getElementById("class-note") && !document.getElementById("class-note").classList.contains("hidden")`)

	// Home: the projection can't run.
	e.open("/home")
	e.wait(`[...document.querySelectorAll("[data-cant-run]")].some((n) => n.textContent.includes("classes the mortality table has no rates for"))`)

	// Map the classes on the In-force file page: super preferred reads as
	// preferred, standard plus as standard. The note goes.
	e.open("/product/ul/policies/inforce?src=uw_class")
	e.wait(`!!document.querySelector("dialog #code-table [data-code-row=super_preferred] select")`)
	e.js(`(() => { for (const [code, v] of [["super_preferred", "preferred"], ["standard_plus", "standard"]]) {
		const sel = document.querySelector("#code-table [data-code-row=" + code + "] select"); sel.value = v; sel.dispatchEvent(new Event("change", { bubbles: true })); }
		return true; })()`, nil)
	e.js(`[...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Save").click() || true`, nil)
	e.wait(`!document.querySelector("dialog #code-table") && !!document.getElementById("class-note") && document.getElementById("class-note").classList.contains("hidden")`)
	e.noErrors("class note on attach")
}
