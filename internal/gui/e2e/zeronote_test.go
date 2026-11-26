//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// zeroNote is the product page's zero note (SPEC_E1b): its text, "" while
// hidden or absent.
func (e *env) zeroNote() string {
	e.t.Helper()
	// The note is the product's first section's, once (UI02_2b): go there.
	var from string
	e.js(`(() => { const m = location.hash.match(/^#\/product\/[^/?]+\/([^?]*)/); return m && m[1] !== "" && m[1] !== "policies" ? decodeURIComponent(m[1]) : ""; })()`, &from)
	if from != "" {
		e.toSection("policies")
	}
	got := e.zeroNoteHere()
	if from != "" {
		e.toSection(from)
	}
	return got
}

// zeroNoteHere is the note as the open section shows it.
func (e *env) zeroNoteHere() string {
	e.t.Helper()
	var text string
	e.js(`(async () => { await new Promise(r => setTimeout(r, 100)); const n = document.getElementById("zero-note");
		return n && !n.classList.contains("hidden") ? n.textContent : ""; })()`, &text)
	return text
}

// noRequiredTags fails when anything on the page is tagged Required or the
// Still needed banner is there (SPEC_E1b: they are gone).
func (e *env) noRequiredTags(where string) {
	e.t.Helper()
	var n int
	e.js(`document.querySelectorAll("#main .tag.need, #still-needed").length +
		[...document.querySelectorAll("#main .tag")].filter(t => t.textContent.trim() === "Required").length`, &n)
	if n != 0 {
		e.t.Errorf("%s: %d Required tags or a Still needed banner", where, n)
	}
}

// A new UL (SPEC_E1b) leaves its mortality table, lapse rates and share of
// policies paying blank: the zero note at the top of the page names the
// first two (a blank share is every premium paid, PP_1), no field is
// tagged Required, and each block's read-back says what blank means. A
// mortality table chosen takes "no deaths" out of the note; lapse rates of
// 0 are said as 0.
func TestZeroNoteNewUL(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	dir := filepath.Dir(e.td)
	e.newProduct("ul", "u1")
	e.wait(`!!document.getElementById("zero-note")`)
	const all = "This product projects no deaths and no lapses: the mortality table and lapse rates are blank."
	if got := e.zeroNote(); got != all {
		t.Errorf("the note says %q, want %q", got, all)
	}
	var muted bool
	e.js(`(() => { const n = document.getElementById("zero-note"); return !!n.closest("#page-notes") && n.classList.contains("muted") && !n.classList.contains("err") && !n.classList.contains("warn") && !n.querySelector("a, ul, li, button"); })()`, &muted)
	if !muted {
		t.Error("the note is not one muted note among the page's notes")
	}
	// Once per product: on its first section, not on the others.
	e.toSection("mortality")
	if got := e.zeroNoteHere(); got != "" {
		t.Errorf("the note is repeated on the Mortality section: %q", got)
	}
	e.toSection("policies")
	e.noRequiredTags("a new UL")
	// Each section's read-back says what blank means.
	var rb []string
	for _, x := range [][2]string{{"mortality", "mortality"}, {"lapse", "lapse.rates_by_policy_year"}, {"premiums", "universal_life.premium_persistency_by_policy_year"}, {"premiums", "premium_paid"}} {
		e.toSection(x[0])
		e.wait(`!!document.querySelector("[data-readback-for='` + x[1] + `']:not(.pending)")`)
		var text string
		e.js(`document.querySelector("[data-readback-for='`+x[1]+`']").textContent`, &text)
		rb = append(rb, text)
	}
	// UL's lapse block says dynamic lapse is off after it; Premiums'
	// read-back (UI01_2) the premium tax and loads after it; the Premium
	// paid lines (PP_1) no scheduled premium given (no column mapped) and
	// every policy paying.
	if want := []string{"No deaths are projected.", "No policy lapses or surrenders.", "Each policy pays its scheduled premium from the in-force file.",
		"Scheduled premium: 0 (no scheduled premium given) · Change: none (× 1) · Share paying: blank, every policy (× 1)"}; len(rb) != 4 || rb[0] != want[0] ||
		!strings.HasPrefix(rb[1], want[1]) || !strings.HasPrefix(rb[2], want[2]) || !strings.HasPrefix(rb[3], want[3]) {
		t.Errorf("the read-backs %q, want %q", rb, want)
	}
	// Nothing red for the experience items.
	var ready string
	e.js(`document.getElementById("readiness").textContent`, &ready)
	if ready != "" {
		t.Errorf("the red line says %q for a blank product", ready)
	}
	e.screenshot("zero_note_new_ul")

	// A table chosen: no deaths leaves the note.
	e.toSection("mortality")
	e.chooseTable("[id='field-mortality.table']", filepath.Join(dir, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	e.wait(`document.querySelector("[id='field-mortality.table'] input[type=text]").title.endsWith("2015_preneed_basic_alb.csv")`)
	e.toSection("policies")
	const two = "This product projects no lapses: the lapse rates are blank."
	if got := e.zeroNote(); got != two {
		t.Errorf("a table chosen, the note says %q, want %q", got, two)
	}
	// Lapse rates of 0 are 0, not blank.
	e.toSection("lapse")
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0, 0")
	e.toSection("policies")
	const zero = "This product projects no lapses: the lapse rates are 0."
	if got := e.zeroNote(); got != zero {
		t.Errorf("lapse rates of 0, the note says %q, want %q", got, zero)
	}
	e.noRequiredTags("values entered")
	e.noErrors("zero note")
}

// A UL whose file leaves out the mortality table, the lapse rates, the
// share of policies paying and the partial withdrawals (SPEC_E1b)
// is complete once its contractual terms are in: Home runs it, and its
// page says what the run treats as none. The products list's card carries
// no chip. With modal_premium mapped and nothing else given for the
// premium (no premium block, the share paying blank: a reported 5b test
// case, PP_1), the run's premiums are above 0.
func TestBlankExperienceRuns(t *testing.T) {
	e := newEnv(t)
	basis := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	raw, err := os.ReadFile(basis)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, re := range []string{`(?m)^lapse:\n(  .*\n)+`, `(?m)^mortality:\n(  .*\n)+`,
		`(?m)^  partial_withdrawal_by_policy_year:\n(    .*\n)+`, `(?m)^  premium_persistency_by_policy_year:\n(    .*\n)+`} {
		cut := regexp.MustCompile(re).ReplaceAllString(s, "")
		if cut == s {
			t.Fatalf("the UL fixture has no %s", re)
		}
		s = cut
	}
	os.WriteFile(basis, []byte(s), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out_blank")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nlines: [ul]\nout: "+out+"\n"), 0o644)

	e.open("/product/ul")
	e.wait(`!!document.getElementById("zero-note") && !!document.getElementById("readiness")`)
	const all = "This product projects no deaths and no lapses: the mortality table and lapse rates are blank."
	if got := e.zeroNote(); got != all {
		t.Errorf("the note says %q, want %q", got, all)
	}
	e.noRequiredTags("the UL page")

	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-line='ul'] .meta") && document.querySelector("[data-line='ul'] .meta").textContent !== ""`)
	var card string
	e.js(`document.querySelector("[data-line='ul']").textContent`, &card)
	if regexp.MustCompile(`No mortality|No lapses|incomplete`).MatchString(card) {
		t.Errorf("the products list's card carries a chip: %q", card)
	}

	e.open("/home")
	e.wait(`!!document.querySelector("[data-run='e2e_run']") && !document.querySelector("[data-run='e2e_run']").disabled`)
	e.js(`document.querySelector("[data-run='e2e_run']").click()`, nil)
	e.wait(`/^Up to date · ran /.test(document.querySelector("article[data-projection='e2e_run'] .hstatus").textContent)`)
	if _, err := os.Stat(filepath.Join(out, "aggregate_summary.csv")); err != nil {
		t.Errorf("the run wrote no summary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "RUN_INCOMPLETE.txt")); err == nil {
		t.Error("the run did not finish")
	}
	if regexp.MustCompile(`(?m)^premium:`).MatchString(s) {
		t.Fatal("the UL fixture has a premium block: not the reported case")
	}
	if paid := columnTotal(t, filepath.Join(out, "aggregate_cashflows.csv"), "premiums"); !(paid > 0) {
		t.Errorf("modal_premium mapped and the share paying blank: premiums %v, want above 0", paid)
	}
	e.noErrors("blank experience run")
}

// columnTotal is the sum of a CSV file's column, by header.
func columnTotal(t *testing.T, path, column string) float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := yamlx.NewCSVReader(f).ReadAll()
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s: %v", path, err)
	}
	col := slices.Index(rows[0], column)
	if col < 0 {
		t.Fatalf("%s has no %s column", path, column)
	}
	total := 0.0
	for _, r := range rows[1:] {
		if x, err := yamlx.ParseFinite(r[col]); err == nil {
			total += x
		}
	}
	return total
}
