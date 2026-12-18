//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// Choosing another in-force file for a product that has a format keeps the
// format: only which file is read changes (owner's decision, 2026-12-15).
// Building a format from the headings again is the format wizard's.

// chooseInforce chooses file on line's Policies › In-force file page, by
// its File row, and waits for the page to show it read.
func (e *env) chooseInforce(line, file string) {
	e.t.Helper()
	e.open("/product/" + line + "/policies/inforce")
	e.wait(`!!document.getElementById("inforce-file")`)
	e.quietPage()
	e.js(`document.getElementById("inforce-file").click()`, nil)
	e.pickPath(file)
	e.wait(`/[?&]attached=/.test(location.hash) && !!document.getElementById("inforce-file") && document.getElementById("inforce-file").textContent.includes(` +
		jsString(filepath.Base(file)) + `) && !!document.getElementById("unused-columns")`)
	e.quietPage()
}

// inforcePageState is what the In-force file page shows after a choice:
// the green note on what was matched, the quiet note on inputs with no
// column (its labels), the columns not used.
type inforcePageState struct {
	Attached bool
	NoColumn []string
	Notes    int
	Unused   []string
}

func (e *env) inforcePageNow() inforcePageState {
	e.t.Helper()
	var st inforcePageState
	e.js(`(() => { const n = document.querySelectorAll("#no-column-note");
		return { Attached: !!document.getElementById("attached-note"), Notes: n.length,
			NoColumn: n.length ? n[0].dataset.noColumn.split("|") : [],
			Unused: [...document.querySelectorAll("#unused-columns [data-unused]")].map((x) => x.dataset.unused) }; })()`, &st)
	return st
}

// On the starter's three Bermuda products: choose the March file, then the
// December file. After each step every format file is byte for byte the
// shipped one; after pointing back the projection file is too, so the
// projection runs on exactly the shipped inputs. The payout annuity's
// premium is read from the March file's modal_premium column (its format
// reads single_premium, which the March file lacks): no input reads blank,
// so no note; its premium mode, paying years and the first payment date's
// format stay in its format. bm_fia lists the March file's added column as
// not used yet.
func TestStarterInforceKeepsFormat(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	shipped := filepath.Join("../../..", "examples", "starter", "model")
	copyExcept(t, shipped, model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", model, nil) })
	cfg := filepath.Join(model, "config")
	formats := []string{"myga_layout.yaml", "indexed_annuity_layout.yaml", "payout_annuity_layout.yaml",
		"indexed_annuity_layout_2026-03-31.yaml", "payout_annuity_layout_2026-03-31.yaml"}
	same := func(step string) {
		t.Helper()
		for _, f := range formats {
			want, _ := os.ReadFile(filepath.Join(shipped, "config", "inforce", f))
			got, err := os.ReadFile(filepath.Join(cfg, "inforce", f))
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: %s is not the shipped format (%v):\n%s", step, f, err, got)
			}
		}
	}
	products := [][2]string{{"bm_myga", "bermuda_myga"}, {"bm_fia", "bermuda_fia"}, {"bm_spia", "bermuda_spia"}}
	for _, p := range products {
		e.chooseInforce(p[0], filepath.Join(cfg, "inforce", p[1]+"_2026-03-31.csv"))
		st := e.inforcePageNow()
		if st.Attached || st.Notes != 0 {
			t.Errorf("%s, March: a note after choosing the file: %+v", p[0], st)
		}
		switch p[0] {
		case "bm_fia":
			if strings.Join(st.Unused, ",") != "strategy_premium_allocation" {
				t.Errorf("bm_fia, March: not used %v", st.Unused)
			}
		default:
			if len(st.Unused) != 0 {
				t.Errorf("%s, March: not used %v", p[0], st.Unused)
			}
		}
		same(p[0] + ", March")
	}
	proj, _ := os.ReadFile(filepath.Join(cfg, "projection.yaml"))
	for _, p := range products {
		if !strings.Contains(string(proj), "inforce: inforce/"+p[1]+"_2026-03-31.csv") {
			t.Errorf("the projection does not read %s's March file:\n%s", p[0], proj)
		}
	}
	for _, p := range products {
		e.chooseInforce(p[0], filepath.Join(cfg, "inforce", p[1]+".csv"))
		if st := e.inforcePageNow(); st.Attached || st.Notes != 0 || len(st.Unused) != 0 {
			t.Errorf("%s, December: %+v", p[0], st)
		}
		same(p[0] + ", December")
	}
	want, _ := os.ReadFile(filepath.Join(shipped, "config", "projection.yaml"))
	if got, _ := os.ReadFile(filepath.Join(cfg, "projection.yaml")); !bytes.Equal(got, want) {
		t.Errorf("pointed back, the projection file is not the shipped one:\n%s", got)
	}
	e.noErrors("choosing the starter's March and December files")
}

// termFormat is a term product's own format kept by hand: a comment, a
// fixed value with its own comment, and a column under a heading that is
// no input's name (BLOCK_TAG, the cohort).
const termFormat = `# Term model points, mapped by hand: keep this comment.
name: term by hand
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  plan_code: {column: plan_code}
  sex: {column: sex}
  issue_age: {column: issue_age}
  issue_date: {column: issue_date, date_format: YYYY-MM-DD}
  face: {column: face}
  policy_count: {column: policy_count}
  premium_mode: {value: annual}   # every policy pays yearly
  pay_years: {column: pay_years}
  modal_premium: {column: modal_premium}
  coverage_years: {column: coverage_years}
  uw_class: {column: uw_class}
  smoker: {column: smoker}
  cohort: {column: BLOCK_TAG}
`

// termFile writes the e2e term model points under the columns cols
// (smoker's cells blank when blankSmoker), cohort headed BLOCK_TAG, plus
// extra columns, to name in td; its path.
func termFile(t *testing.T, td, name string, drop string, blankSmoker bool, extra ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_term.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	head := strings.Split(lines[0], ",")
	at := map[string]int{}
	for i, h := range head {
		at[h] = i
	}
	cols := []string{"id", "plan_code", "sex", "issue_age", "issue_date", "face", "policy_count", "pay_years", "modal_premium", "coverage_years", "uw_class", "smoker", "cohort"}
	var b strings.Builder
	for i, l := range lines {
		cells := strings.Split(l, ",")
		var out []string
		for _, c := range cols {
			if c == drop {
				continue
			}
			v := cells[at[c]]
			switch {
			case i == 0 && c == "cohort":
				v = "BLOCK_TAG"
			case i > 0 && c == "smoker" && blankSmoker:
				v = ""
			}
			out = append(out, v)
		}
		for _, x := range extra {
			if i == 0 {
				out = append(out, x)
			} else {
				out = append(out, "x")
			}
		}
		b.WriteString(strings.Join(out, ",") + "\n")
	}
	p := filepath.Join(td, name)
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A term product with its own format, kept by hand (a fixed value, a
// column under a heading that is no input's name, comments): choosing
// another quarter's file keeps it byte for byte, and the file's columns it
// does not read are listed as not used yet. A file that lacks a column the
// format reads (smoker) still saves and reads: the page names that input
// once, in its one quiet note, and a run reads it as blank, as it reads a
// file whose smoker cells are blank.
func TestInforceKeepsOwnFormat(t *testing.T) {
	proj := strings.Replace(e2eProjection, "{name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml,",
		"{name: term, product: term, inforce: term_q4.csv, inforce_layout: inforce/term_own.yaml,", 1)
	e := newEnvWith(t, proj)
	lay := filepath.Join(e.td, "inforce", "term_own.yaml")
	if err := os.WriteFile(lay, []byte(termFormat), 0o644); err != nil {
		t.Fatal(err)
	}
	termFile(t, e.td, "term_q4.csv", "", false)
	q1 := termFile(t, e.td, "term_q1.csv", "", false, "NOTES")
	e.chooseInforce("term", q1)
	st := e.inforcePageNow()
	if st.Attached || st.Notes != 0 || strings.Join(st.Unused, ",") != "NOTES" {
		t.Errorf("another quarter's file: %+v", st)
	}
	if got, _ := os.ReadFile(lay); string(got) != termFormat {
		t.Errorf("the format changed:\n%s", got)
	}
	var cohort string
	e.js(`(document.querySelector('[data-column="BLOCK_TAG"]') || {}).dataset ? "BLOCK_TAG" : document.body.textContent.includes("BLOCK_TAG") ? "text" : ""`, &cohort)
	if cohort == "" {
		t.Error("the page does not show the cohort read from BLOCK_TAG")
	}

	// A file without the smoker column: saved, one quiet note naming the
	// input, the format unchanged.
	q2 := termFile(t, e.td, "term_q2.csv", "smoker", false)
	e.chooseInforce("term", q2)
	st = e.inforcePageNow()
	var label, text string
	e.js(`(() => { const f = document.getElementById("no-column-note"); return f ? f.textContent : ""; })()`, &text)
	if st.Notes != 1 || len(st.NoColumn) != 1 {
		t.Fatalf("the page after a file without the smoker column: %+v", st)
	}
	label = st.NoColumn[0]
	if strings.Count(text, label) != 1 || !strings.Contains(text, "has no column in this file, so it reads as blank.") || strings.Contains(text, "smoker:") {
		t.Errorf("the note %q (label %q)", text, label)
	}
	var red int
	e.js(`document.querySelectorAll("#main .banner.bad, #main [data-file-error]").length`, &red)
	if red != 0 {
		t.Errorf("%d red notes", red)
	}
	// Liabilities › In-force files: the card says it once too.
	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('section.ifile[data-file="term_q2.csv"]')`)
	var cardNote string
	e.js(`[...document.querySelectorAll('section.ifile[data-file="term_q2.csv"] [data-no-column]')].map((n) => n.dataset.noColumn).join(";")`, &cardNote)
	if cardNote != label {
		t.Errorf("the In-force files card's note names %q, want %q once", cardNote, label)
	}
	saved, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !strings.Contains(string(saved), "inforce: term_q2.csv") || !strings.Contains(string(saved), "inforce_layout: inforce/term_own.yaml") {
		t.Errorf("the line as saved:\n%s", saved)
	}
	if got, _ := os.ReadFile(lay); string(got) != termFormat {
		t.Errorf("the format changed:\n%s", got)
	}
	// The run reads smoker as blank: as a file whose smoker cells are blank.
	projPath := filepath.Join(e.td, "e2e_projection.yaml")
	outMissing := filepath.Join(e.td, "out_missing")
	e.runLine(projPath, "term", outMissing)
	termFile(t, e.td, "term_q2b.csv", "", true)
	blankProj := filepath.Join(e.td, "e2e_projection_blank.yaml")
	os.WriteFile(blankProj, bytes.Replace(saved, []byte("inforce: term_q2.csv"), []byte("inforce: term_q2b.csv"), 1), 0o644)
	outBlank := filepath.Join(e.td, "out_blank")
	e.runLine(blankProj, "term", outBlank)
	// (The summaries differ only in the projection file's SHA-256.)
	for _, f := range []string{"aggregate_cashflows.csv"} {
		a, errA := os.ReadFile(filepath.Join(outMissing, f))
		b, errB := os.ReadFile(filepath.Join(outBlank, f))
		if errA != nil || errB != nil || !bytes.Equal(a, b) {
			t.Errorf("%s: the run without the column is not the run with blank cells (%v, %v)", f, errA, errB)
		}
	}
	e.noErrors("choosing files for a product with its own format")
}

// A new product's first file builds its format from the headings (owner's
// decision 2): the line then reads a format of its own, matching the
// file's columns.
func TestNewProductFirstFileBuildsFormat(t *testing.T) {
	e := newEnv(t)
	q := termFile(t, e.td, "term_new.csv", "", false)
	e.newProduct("term", "term_new")
	e.toSection("policies/inforce")
	e.js(`document.getElementById("inforce-file").click()`, nil)
	e.pickPath(q)
	e.wait(`/[?&]attached=1/.test(location.hash) && !!document.getElementById("attached-note")`)
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	i := strings.Index(string(proj), "name: term_new")
	if i < 0 || !strings.Contains(string(proj)[i:], "inforce_layout: inforce/term_new_format.yaml") {
		t.Fatalf("the new line's format:\n%s", proj)
	}
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "term_new_format.yaml"))
	if err != nil || !strings.Contains(string(raw), "issue_age:") || !strings.Contains(string(raw), "{column: issue_age}") {
		t.Errorf("the format built (%v):\n%s", err, raw)
	}
	e.noErrors("a new product's first file")
}

// An asset class that has a format keeps it when another holdings file is
// chosen on its Holdings page (decision 6): the format byte for byte, the
// class's format path unchanged. A file without a column the format reads
// (ltv) is the class's all the same, its page naming that input in one
// quiet note.
func TestClassHoldingsKeepsFormat(t *testing.T) {
	e, model := newClassesEnv(t)
	lay := filepath.Join(model, "formats", "assets", "coverage_mortgages.yaml")
	before, err := os.ReadFile(lay)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(model, "assets", "mortgages.csv"))
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	drop := -1
	for i, h := range strings.Split(lines[0], ",") {
		if h == "ltv" {
			drop = i
		}
	}
	var b strings.Builder
	for _, l := range lines {
		cells := strings.Split(l, ",")
		b.WriteString(strings.Join(append(cells[:drop:drop], cells[drop+1:]...), ",") + "\n")
	}
	q1 := filepath.Join(model, "assets", "mortgages_q1.csv")
	os.WriteFile(q1, []byte(b.String()), 0o644)
	e.open("/asset/Commercial%20mortgage%20loans/holdings")
	e.wait(`!!document.getElementById("class-file")`)
	e.quietPage()
	e.js(`document.getElementById("class-file").click()`, nil)
	e.pickPath(q1)
	e.wait(`!!document.getElementById("class-file") && document.getElementById("class-file").textContent.includes("mortgages_q1.csv") && !!document.getElementById("no-column-note")`)
	e.quietPage()
	if got, _ := os.ReadFile(lay); !bytes.Equal(got, before) {
		t.Errorf("the class's format changed:\n%s", got)
	}
	proj, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	if !strings.Contains(string(proj), "file: assets/mortgages_q1.csv\n        layout: formats/assets/coverage_mortgages.yaml") {
		t.Errorf("the class as saved:\n%s", proj)
	}
	var notes int
	var text string
	e.js(`document.querySelectorAll("#no-column-note").length`, &notes)
	e.js(`document.getElementById("no-column-note").textContent`, &text)
	if notes != 1 || !strings.HasSuffix(text, "has no column in this file, so it reads as blank.") || strings.Contains(text, "ltv") {
		t.Errorf("%d notes: %q", notes, text)
	}
	e.noErrors("choosing a class's holdings file")
}

// The same through Liabilities › In-force files: each Bermuda product's
// card's Use another file…, March then December. The choice saves at once
// (no "How is it written?" question: rebuilding a format is the wizard's),
// every format file stays the shipped one, no card names an input reading
// blank (bm_spia's premium is read from the March file's modal_premium
// column), and pointed back the projection file is the shipped one.
func TestStarterInforceFilesPageKeepsFormat(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	shipped := filepath.Join("../../..", "examples", "starter", "model")
	copyExcept(t, shipped, model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", model, nil) })
	cfg := filepath.Join(model, "config")
	formats := []string{"myga_layout.yaml", "indexed_annuity_layout.yaml", "payout_annuity_layout.yaml",
		"indexed_annuity_layout_2026-03-31.yaml", "payout_annuity_layout_2026-03-31.yaml"}
	same := func(step string) {
		t.Helper()
		for _, f := range formats {
			want, _ := os.ReadFile(filepath.Join(shipped, "config", "inforce", f))
			got, err := os.ReadFile(filepath.Join(cfg, "inforce", f))
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: %s is not the shipped format (%v):\n%s", step, f, err, got)
			}
		}
	}
	choose := func(from, to string) {
		t.Helper()
		e.open("/liabilities/inforce")
		card := `document.querySelector('section.ifile[data-file="` + from + `"]')`
		e.wait(`!!` + card)
		e.quietPage()
		e.js(`[...`+card+`.querySelectorAll("button")].find((b) => b.textContent === "Use another file…").click()`, nil)
		e.pickPath(filepath.Join(cfg, "inforce", to))
		e.wait(`!!document.querySelector('section.ifile[data-file="` + to + `"]') || !!document.querySelector("dialog .dfoot")`)
		e.quietPage()
		var asked string
		e.js(`(() => { const d = document.querySelector("dialog"); return d ? d.textContent : ""; })()`, &asked)
		if asked != "" {
			t.Fatalf("choosing %s for the %s card asked: %q", to, from, asked)
		}
	}
	products := []string{"bermuda_myga", "bermuda_fia", "bermuda_spia"}
	for _, p := range products {
		choose(p+".csv", p+"_2026-03-31.csv")
		same(p + ", March")
	}
	var notes int
	e.js(`document.querySelectorAll("[data-no-column]").length`, &notes)
	if notes != 0 {
		t.Errorf("%d notes on inputs reading blank, on the March files", notes)
	}
	for _, p := range products {
		choose(p+"_2026-03-31.csv", p+".csv")
		same(p + ", December")
	}
	want, _ := os.ReadFile(filepath.Join(shipped, "config", "projection.yaml"))
	if got, _ := os.ReadFile(filepath.Join(cfg, "projection.yaml")); !bytes.Equal(got, want) {
		t.Errorf("pointed back, the projection file is not the shipped one:\n%s", got)
	}
	e.noErrors("choosing the starter's files on In-force files")
}

// A kept format's column the file lacks, where the format gives a value for
// a blank (PREM_Q4, blank: 500): no note names the premium as reading
// blank; its row keeps its column and says, in plain words, that every
// policy reads 500, the format's value for a blank.
func TestInforceAbsentColumnFormatValue(t *testing.T) {
	proj := strings.Replace(e2eProjection, "{name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml,",
		"{name: term, product: term, inforce: term_q1.csv, inforce_layout: inforce/term_own.yaml,", 1)
	e := newEnvWith(t, proj)
	format := strings.Replace(termFormat, "modal_premium: {column: modal_premium}", "modal_premium: {column: PREM_Q4, blank: 500}", 1)
	if format == termFormat {
		t.Fatal("not the term format the test knows")
	}
	os.WriteFile(filepath.Join(e.td, "inforce", "term_own.yaml"), []byte(format), 0o644)
	termFile(t, e.td, "term_q1.csv", "modal_premium", false)
	e.open("/product/term/policies/inforce")
	e.wait(`!!document.querySelector('[data-absent="modal_premium"]')`)
	var st struct {
		Notes int
		Text  string
		Row   string
	}
	e.js(`({ Notes: document.querySelectorAll("#no-column-note").length, Text: document.querySelector('[data-absent="modal_premium"]').textContent,
		Row: (document.querySelector('[data-absent="modal_premium"]').closest(".row") || {}).textContent || "" })`, &st)
	if st.Notes != 0 || !strings.Contains(st.Text, "Column PREM_Q4 isn't in this file, so every policy reads 500, the format's value for a blank.") || !strings.Contains(st.Row, "PREM_Q4") {
		t.Errorf("the page: %+v", st)
	}
	e.noErrors("a kept format's value for a blank")
}

// A class format's attributes whose columns the holdings file lacks, on
// the Classification page: one with a default keeps its column and says
// every holding reads the default; one without is shown as not mapped (it
// reads blank) and named in the Holdings page's one quiet note.
func TestClassClassificationAbsentAttributes(t *testing.T) {
	e, model := newClassesEnv(t)
	lay := filepath.Join(model, "formats", "assets", "coverage_mortgages.yaml")
	raw, err := os.ReadFile(lay)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(lay, append(raw, []byte("attributes:\n  region: {column: REG_Q4, default: south}\n  zone: {column: ZONE_Q4}\n")...), 0o644)
	e.open("/asset/Commercial%20mortgage%20loans/classification")
	e.wait(`!!document.querySelector('[data-absent="region"]') && !!document.querySelector('[data-inforce-key="zone"]')`)
	var st struct{ Region, Zone string }
	e.js(`({ Region: document.querySelector('[data-absent="region"]').textContent, Zone: document.querySelector('[data-inforce-key="zone"]').dataset.inforceSource })`, &st)
	if st.Region != "Column REG_Q4 isn't in this file, so every holding reads south, the format's value for a blank." || st.Zone != "default" {
		t.Errorf("the Classification page: %+v", st)
	}
	e.open("/asset/Commercial%20mortgage%20loans/holdings")
	e.wait(`!!document.getElementById("no-column-note")`)
	var note string
	e.js(`document.getElementById("no-column-note").textContent`, &note)
	if note != "zone has no column in this file, so it reads as blank." {
		t.Errorf("the Holdings page's note %q", note)
	}
	e.noErrors("a class's attributes with no column")
}

// The format wizard on a format naming columns its sample lacks: never an
// error. Step 6 has no red banner, Save is enabled, and one quiet note
// names the inputs that read blank (an attribute read from its own-name
// column, or reading its default, is not in it). Step 5 shows the
// attribute read from its own-name column as that column's, and the one
// reading its default with the value.
func TestWizardAbsentColumnsQuiet(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.td, "formats", "assets"), 0o755)
	lay := filepath.Join(e.td, "formats", "assets", "kept_bonds.yaml")
	os.WriteFile(lay, []byte("name: Kept bonds\nrecord: bond_holdings\nfile: {type: delimited, delimiter: \",\", header: true}\n"+
		"attributes:\n  description: {column: DESC_Q4}\n  desk: {column: DESK_Q4, default: N}\n  region: {column: REG_Q4}\n"+
		"fields:\n  asset_id: {column: CUSIP}\n  coupon_type: {value: fixed}\n  par: {column: Face}\n  book_value: {column: BV}\n  market_value: {column: MV}\n  coupon_rate: {column: Coupon, scale: 0.01}\n"+
		"  maturity_date: {column: Maturity, date_format: MM/DD/YYYY}\n  frequency: {column: Pay Freq}\n"), 0o644)
	e.open("/assets/formats/edit?layout=" + enc(lay) + "&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	e.wait(`!!document.querySelector('#step-3 [data-from="asset_id"]')`)
	e.quietPage()
	// Through the steps, as a user does: each step's primary button.
	var dbg string
	e.js(`(async () => { `+wizJS+`
		for (let n = 1; n <= 5; n++) { const b = q("#step-" + n + " button.primary"); if (b) { b.click(); await sleep(500); } }
		return ""; })()`, &dbg)
	e.wait(`!!document.getElementById("w-counts") && !!document.getElementById("w-save") && !!document.querySelector('[data-attr-absent="desk"]')`)
	e.quietPage()
	var st struct {
		Red, Note, Desk, Region, DescName string
		Saveable, DescTicked              bool
		Notes                             int
	}
	e.js(`(() => { const row = document.querySelector('#step-5 tr[data-column="Description"]');
		return { Red: [...document.querySelectorAll("#step-6 .banner.bad")].map((x) => x.textContent).join("|"),
		Note: (document.getElementById("w-no-column-note") || {}).textContent || "", Notes: document.querySelectorAll("#w-no-column-note").length,
		Saveable: !document.getElementById("w-save").disabled,
		Desk: document.querySelector('[data-attr-absent="desk"]').textContent,
		Region: (document.querySelector('[data-attr-absent="region"]') || {}).textContent || "",
		DescTicked: !!(row && row.querySelector("input[type=checkbox]").checked),
		DescName: row && row.querySelector('input[type=text]') ? row.querySelector('input[type=text]').value : "" }; })()`, &st)
	if st.Red != "" || !st.Saveable || st.Notes != 1 || st.Note != "region has no column in this file, so it reads as blank." {
		t.Errorf("step 6: %+v", st)
	}
	if st.Desk != "desk — its column DESK_Q4 isn't in this file, so every holding reads N, the format's value for a blank" ||
		st.Region != "region — its column is not in this file, so it reads as blank" || !st.DescTicked || st.DescName != "description" {
		t.Errorf("step 5: %+v", st)
	}
	e.noErrors("the wizard on a format with absent columns")
}

// A list read from several columns, one of which the file lacks, with a
// value for a blank: the In-force file page says that entry reads it.
func TestInforceListEntryBlankValue(t *testing.T) {
	proj := strings.Replace(e2eProjection, "{name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml,",
		"{name: fia, product: fia, inforce: fia_q1.csv, inforce_layout: inforce/fia_kept.yaml,", 1)
	e := newEnvWith(t, proj)
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fia.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lay := strings.Replace(string(raw), "strategy_current_rates: {column: strategy_current_rates}", `strategy_current_rates: {columns: [CR_INDEX, CR_FIXED_Q4], blank: "0.02"}`, 1)
	if lay == string(raw) {
		t.Fatal("not the FIA format the test knows")
	}
	os.WriteFile(filepath.Join(e.td, "inforce", "fia_kept.yaml"), []byte(lay), 0o644)
	data, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_fia.csv"))
	head, rest, _ := strings.Cut(string(data), "\n")
	os.WriteFile(filepath.Join(e.td, "fia_q1.csv"), []byte(strings.Replace(head, "strategy_current_rates", "CR_INDEX", 1)+"\n"+rest), 0o644)
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.querySelector('[data-entry-value="strategy_current_rates"]')`)
	var text string
	e.js(`document.querySelector('[data-entry-value="strategy_current_rates"]').textContent`, &text)
	if !strings.HasPrefix(text, "Column CR_FIXED_Q4 of ") || !strings.HasSuffix(text, " isn't in this file, so that entry reads 0.02, the format's value for a blank.") {
		t.Errorf("the page: %q", text)
	}
	e.noErrors("a list entry's value for a blank")
}

// A format reading one column per strategy, some of whose columns the
// file lacks: File columns shows each mapped column, the missing ones
// with what the entry reads, never red, and an unrelated edit saves with
// the missing mappings kept.
func TestFileColumnsKeepsAbsentEntries(t *testing.T) {
	e := fiaEnv(t)
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fia.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lay := string(raw)
	for _, r := range [][2]string{
		{"strategies:             {column: strategies}", "strategies:             {value: [SP500_CAP, FIXED]}"},
		{"strategy_values:        {column: strategy_values}", "strategy_values:        {columns: [SV_CAP, SV_FIXED_Q4]}"},
		{"strategy_current_rates: {column: strategy_current_rates}", `strategy_current_rates: {columns: [CR_CAP, CR_FIXED_Q4], blank: "0.02"}`},
		{"strategy_term_returns_to_date: {column: strategy_term_returns_to_date}", "strategy_term_returns_to_date: {columns: [TR_CAP, TR_FIXED_Q4]}"},
	} {
		if !strings.Contains(lay, r[0]) {
			t.Fatalf("not the FIA format the test knows: %s", r[0])
		}
		lay = strings.Replace(lay, r[0], r[1], 1)
	}
	format := filepath.Join(e.td, "inforce", "actuarigo_fia.yaml")
	os.WriteFile(format, []byte(lay), 0o644)
	os.WriteFile(filepath.Join(e.td, "modelpoints_fia.csv"), []byte(
		"id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,SV_CAP,CR_CAP,CR_CAP2,TR_CAP,term_months_elapsed,cohort\n"+
			"ONE_M60,FIA7,M,60,2024-03-15,40,single,1,100000.00,104500.00,,104500.00,0.08,0.09,,,test\n"), 0o644)
	e.open("/product/fia/policies/inforce")
	e.wait(`!!document.getElementById("src-strategies")`)
	e.fileColumns()
	e.wait(`!!document.getElementById("strat-per-strategy")`)
	e.quietPage()
	var st struct {
		Absent map[string]string
		Kept   []string
		Red    string
	}
	e.js(`(() => ({
		Absent: Object.fromEntries([...document.querySelectorAll("#strategies-body [data-entry-absent]")].map((n) => [n.dataset.entryAbsent, n.textContent])),
		Kept: [...document.querySelectorAll("#strat-per-strategy select")].map((s) => s.getAttribute("aria-label") + "=" + s.value),
		Red: [...document.querySelectorAll("dialog#file-columns .bad, dialog#file-columns .banner.bad")].map((x) => x.textContent).join("|") }))()`, &st)
	want := map[string]string{
		"SV_FIXED_Q4": "isn't in this file, so that entry reads as blank",
		"CR_FIXED_Q4": "isn't in this file, so that entry reads 0.02, the format's value for a blank",
		"TR_FIXED_Q4": "isn't in this file, so that entry reads as blank",
	}
	for k, v := range want {
		if st.Absent[k] != v {
			t.Errorf("File columns, %s: %q", k, st.Absent[k])
		}
	}
	if len(st.Absent) != len(want) || st.Red != "" {
		t.Errorf("File columns: %+v", st)
	}
	for _, k := range []string{"=SV_CAP", "=CR_CAP", "=TR_CAP", "=SV_FIXED_Q4", "=CR_FIXED_Q4", "=TR_FIXED_Q4"} {
		if !slices.ContainsFunc(st.Kept, func(s string) bool { return strings.HasSuffix(s, k) }) {
			t.Errorf("File columns doesn't show %s: %v", k, st.Kept)
		}
	}
	// An unrelated edit: SP500_CAP's rate from CR_CAP2. Save columns saves,
	// the missing columns kept.
	e.js(`(() => { const s = [...document.querySelectorAll("#strat-per-strategy select")].find((x) => x.value === "CR_CAP"); s.value = "CR_CAP2"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.clickSel("#strat-save-columns")
	for i := 0; i < 100; i++ {
		if b, _ := os.ReadFile(format); bytes.Contains(b, []byte("CR_CAP2")) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var errText string
	e.js(`(document.getElementById("strat-error") || {}).textContent || ""`, &errText)
	got, _ := os.ReadFile(format)
	if errText != "" || !strings.Contains(string(got), "SV_FIXED_Q4") || !strings.Contains(string(got), "TR_FIXED_Q4") ||
		!regexp.MustCompile(`strategy_current_rates: \{columns: \[CR_CAP2, CR_FIXED_Q4\], blank: "?0\.02"?\}`).Match(got) {
		t.Errorf("saved (%q):\n%s", errText, got)
	}
	if strings.Replace(string(got), "CR_CAP2", "CR_CAP", 1) != lay {
		t.Errorf("the format changed beyond the edit:\n%s", got)
	}
	e.noErrors("File columns with absent entries")
}

// Step 3 of the wizard, on a format whose columns the sample lacks: a
// field whose column is missing but whose own name heads one shows that
// column; one with a value for a blank says every holding reads it; one
// with neither says it reads as blank. Saved untouched, the format is
// byte-identical.
func TestWizardStep3AbsentColumns(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.td, "formats", "assets"), 0o755)
	lay := filepath.Join(e.td, "formats", "assets", "kept_mortgages.yaml")
	format := "name: Kept mortgages\nrecord: mortgage_holdings\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n" +
		"  asset_id: {column: asset_id}\n  coupon_type: {column: coupon_type}\n  par: {column: par}\n  book_value: {column: book_value}\n" +
		"  market_value: {column: market_value}\n  coupon_rate: {column: coupon_rate}\n  payment_frequency: {column: payment_frequency}\n" +
		"  origination_date: {column: origination_date}\n  maturity_date: {column: maturity_date}\n  amortization_months: {column: amortization_months}\n" +
		"  io_months: {column: io_months}\n  rating: {column: rating}\n  property_type: {column: PT_Q4}\n  ltv: {column: LTV_Q4}\n" +
		"  dscr: {column: DSCR_Q4, blank: 1.5}\n  penalty_type: {column: penalty_type}\n"
	os.WriteFile(lay, []byte(format), 0o644)
	sample := filepath.Join(e.td, "mortgages_q1.csv")
	os.WriteFile(sample, []byte("asset_id,coupon_type,par,book_value,market_value,coupon_rate,payment_frequency,origination_date,maturity_date,amortization_months,io_months,rating,property_type,penalty_type\n"+
		"M01,fixed,2000000,1990000,1980000,0.055,12,2025-01-31,2035-01-31,360,0,CM1,office,none\n"+
		"M02,fixed,2010000,2000000,1990000,0.055,12,2025-01-31,2035-01-31,360,0,CM1,retail,none\n"), 0o644)
	e.open("/assets/formats/edit?layout=" + enc(lay) + "&sample=" + enc(sample))
	e.wait(`!!document.querySelector('#step-3 [data-from="asset_id"]') && !!document.querySelector('[data-field-absent="dscr"]')`)
	e.quietPage()
	var st struct {
		PT, LTV, DSCR          string
		PTFrom, LTVFrom, DSCRF string
		Red                    string
	}
	e.js(`(() => { const t = (n) => (document.querySelector('[data-field-absent="' + n + '"]') || {}).textContent || "";
		const sel = (n) => { const s = document.querySelector('#step-3 select[data-from="' + n + '"]'); return s.options[s.selectedIndex].text; };
		return { PT: t("property_type"), LTV: t("ltv"), DSCR: t("dscr"), PTFrom: sel("property_type"), LTVFrom: sel("ltv"), DSCRF: sel("dscr"),
			Red: [...document.querySelectorAll("#step-3 .banner.bad, #step-3 .werr:not(:empty)")].map((x) => x.textContent).join("|") }; })()`, &st)
	if st.PT != "Column PT_Q4 isn't in this file, so it reads property_type, the column headed with its name." || !strings.HasPrefix(st.PTFrom, "property_type") {
		t.Errorf("own name: %+v", st)
	}
	if st.DSCR != "Column DSCR_Q4 isn't in this file, so every holding reads 1.5, the format's value for a blank." || st.DSCRF != "DSCR_Q4 (not in this file)" {
		t.Errorf("value for a blank: %+v", st)
	}
	if st.LTV != "Column LTV_Q4 isn't in this file, so it reads as blank." || st.LTVFrom != "LTV_Q4 (not in this file)" {
		t.Errorf("blank: %+v", st)
	}
	if st.Red != "" {
		t.Errorf("red on step 3: %q", st.Red)
	}
	// Saved untouched, through the steps.
	e.js(`(async () => { `+wizJS+`
		for (let n = 1; n <= 5; n++) { const b = q("#step-" + n + " button.primary"); if (b) { b.click(); await sleep(500); } }
		await until(() => q("#w-save") && !q("#w-save").disabled, "save");
		q("#w-save").click(); return ""; })()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)
	if got, _ := os.ReadFile(lay); string(got) != format {
		t.Errorf("saved untouched, the format changed:\n%s", got)
	}
	e.noErrors("step 3 on a format with absent columns")
}
