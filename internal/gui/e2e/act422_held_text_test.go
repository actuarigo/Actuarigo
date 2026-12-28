//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// ACT-422: text a file holds where a number goes, which the run refuses, is
// never saved away: Save is refused, naming it, until it is corrected.

const act422Lapse = "policy_year,rate\n1,0.1\n2,0.08\n3,0.05\n4,5%\n"

func act422Cell(row, col int) string {
	return "[data-table-page-of] input[data-row='" + itoa(row) + "'][data-col='" + itoa(col) + "']"
}

// act422Sub replaces text in a model's file.
func (e *env) act422Sub(file, old, now string) {
	e.t.Helper()
	raw := e.readFile(file)
	if !strings.Contains(raw, old) {
		e.t.Fatalf("%s has no %q", file, old)
	}
	writeTo(e.t, filepath.Join(e.td, file), strings.Replace(raw, old, now, 1))
}

// act422OneBanner checks the page says one thing at its top, with words.
func (e *env) act422OneBanner(words string) {
	e.t.Helper()
	if b := e.banners(); strings.Count(b, "Not saved:") != 1 || !strings.Contains(b, words) {
		e.t.Errorf("want one banner with %q, the page says %q", words, b)
	}
}

// Text in two cells: one named at a time, the page's other edits kept, and
// corrected the run takes four years, as the same table written by hand.
func TestHeldTextInTwoCells(t *testing.T) {
	e := termLapseCSV(t)
	csv := filepath.Join(e.td, "lapse.csv")
	writeTo(t, csv, strings.Replace(act422Lapse, "3,0.05", "3,n/a", 1))
	refused := e.act383RunErr("term")
	e.open(lapsePage)
	e.wait(`(document.querySelector(` + jsString(act422Cell(3, 0)) + `) || {}).value === "5%"`)
	files := moreFiles(e.td)
	// Nothing typed: Save writes nothing.
	e.js(saveClick, new(bool))
	if d := act350Texts(files, moreFiles(e.td)); d != "" {
		t.Fatalf("saved with nothing typed:\n%s", d)
	}
	e.act350Type(act422Cell(1, 0), "0.09")
	e.act383Refused("n/a", "Policy year 3", files)
	e.act350Type(act422Cell(2, 0), "0.05")
	e.act383Refused("5%", "Policy year 4", files)
	e.act422OneBanner("“5%” in Policy year 4 is not a number: the table already held it. Correct it, then save again.")
	if got := e.act383RunErr("term"); got != refused || refused == "" {
		t.Errorf("after the refused saves the run says %q, before %q", got, refused)
	}
	for i, want := range []string{"0.1", "0.09", "0.05", "5%"} {
		if got := e.appFixValue(act422Cell(i, 0)); got != want {
			t.Errorf("after the refused save, row %d holds %q, want %q", i+1, got, want)
		}
	}
	// Discard and leave: the file as it was, opened again.
	e.js(`(location.hash = "#/liabilities/products", true)`, new(bool))
	e.wait(`!!document.querySelector("dialog .dfoot")`)
	e.click("dialog .dfoot", "Discard")
	e.wait(`location.hash === "#/liabilities/products" && !document.querySelector("[data-table-page-of]")`)
	e.open(lapsePage)
	e.wait(`(document.querySelector(` + jsString(act422Cell(1, 0)) + `) || {}).value === "0.08"`)
	e.act350Type(act422Cell(1, 0), "0.09")
	e.act350Type(act422Cell(2, 0), "0.05")
	e.act350Type(act422Cell(3, 0), "0.04")
	e.saveNow("corrected")
	if b := e.banners(); b != "" {
		t.Errorf("saved, the page says %q", b)
	}
	e.open("/liabilities/products")
	e.open(lapsePage)
	e.wait(`(document.querySelector(` + jsString(act422Cell(3, 0)) + `) || {}).value === "0.04"`)
	got := e.act383Run("term")
	writeTo(t, csv, "policy_year,rate\n1,0.1\n2,0.09\n3,0.05\n4,0.04\n")
	if got != e.act383Run("term") {
		t.Error("the run of the saved table is not that of the four years written by hand")
	}
	writeTo(t, csv, "policy_year,rate\n1,0.1\n2,0.09\n3,0.05\n")
	if got == e.act383Run("term") {
		t.Error("the run does not read the fourth year")
	}
}

// Text in the part of a table not on screen (another plan's) is refused,
// the plan named; text in one table leaves the product's other tables free.
func TestHeldTextElsewhere(t *testing.T) {
	e := termLapseCSV(t)
	csv := filepath.Join(e.td, "lapse.csv")
	writeTo(t, csv, "plan_code,policy_year,rate\nT10,1,0.1\nT10,2,0.08\nT20,1,0.06\nT20,2,5%\n")
	e.open(lapsePage)
	e.wait(`(document.querySelector(` + jsString(act422Cell(1, 0)) + `) || {}).value === "0.08"`)
	files := moreFiles(e.td)
	e.act350Type(act422Cell(1, 0), "0.09")
	e.act383Refused("5%", "Policy year 2 (T20)", files)

	e = termLapseCSV(t)
	csv = filepath.Join(e.td, "lapse.csv")
	writeTo(t, csv, act422Lapse)
	refused := e.act383RunErr("term")
	e.open("/product/term/mortality/table:mortality.table")
	e.wait(`!!document.querySelector(` + jsString(act422Cell(0, 0)) + `)`)
	mort := filepath.Join(filepath.Dir(e.td), "tables", "USA_Mortality", "2015_preneed_basic_alb.csv")
	was := string(mustRead(t, mort))
	e.act350Type(act422Cell(0, 0), "0.0123")
	e.js(saveClick, new(bool))
	if now := string(mustRead(t, mort)); now == was || strings.Count(now, "\n") != strings.Count(was, "\n") || !strings.Contains(now, "0.0123") {
		t.Errorf("the mortality table was not saved whole (%s)", e.banners())
	}
	if got := e.readFile("lapse.csv"); got != act422Lapse {
		t.Errorf("lapse.csv changed:\n%s", got)
	}
	if got := e.act383RunErr("term"); got != refused {
		t.Errorf("the run says %q, before %q", got, refused)
	}
}

// Tables that hold text by right: ratings down the rows, a sex, a smoker
// status or a rating class the rates vary by. Opened and saved they are
// byte for byte as they were; one cell edited, one rate changes.
func TestTablesOfCodesSave(t *testing.T) {
	check := func(t *testing.T, e *env, page, csv, cell, code string) {
		t.Helper()
		was := string(mustRead(t, csv))
		if !strings.Contains(was, code) {
			t.Fatalf("%s has no %q", csv, code)
		}
		e.open(page)
		e.wait(`!!document.querySelector(` + jsString(cell) + `)`)
		if e.has("[data-table-page-of] .bad") {
			t.Error("a cell is marked")
		}
		e.js(saveClick, new(bool))
		if string(mustRead(t, csv)) != was {
			t.Fatal("an untouched save changed the file")
		}
		e.act350Type(cell, "0.0123")
		e.js(saveClick, new(bool))
		if b := e.banners(); b != "" {
			t.Errorf("the page says %q", b)
		}
		rows := func(s string) (out []string) {
			for _, l := range strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n") {
				if l != "" && l[0] != '#' {
					out = append(out, l)
				}
			}
			return out
		}
		a, b := rows(was), rows(string(mustRead(t, csv)))
		if len(a) != len(b) {
			t.Fatalf("%d rows, now %d", len(a), len(b))
		}
		old := map[string]bool{}
		for _, l := range a {
			old[act422Norm(l)] = true
		}
		var changed []string
		for _, l := range b {
			if !old[act422Norm(l)] {
				changed = append(changed, l)
			}
		}
		if len(changed) != 1 || !strings.HasSuffix(changed[0], "0.0123") {
			t.Errorf("rows changed: %q", changed)
		}
	}
	t.Run("sex", func(t *testing.T) {
		e := newEnv(t)
		check(t, e, "/product/term/mortality/table:mortality.table", filepath.Join(filepath.Dir(e.td), "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"), act422Cell(0, 0), "F,")
	})
	t.Run("sex and smoker", func(t *testing.T) {
		e := newEnv(t)
		vbt := filepath.Join(filepath.Dir(e.td), "tables", "USA_Mortality", "2015_vbt_anb.csv")
		e.act422Sub("liability_assumptions_term.yaml", "2015_preneed_basic_alb.csv", "2015_vbt_anb.csv")
		check(t, e, "/product/term/mortality/table:mortality.table", vbt, act422Cell(0, 0), "smoker,")
	})
	t.Run("rating", func(t *testing.T) {
		starter := starterFolder(t)
		e := starter.env
		check(t, e, starter.page(e, "default_costs.csv"), starter.path, act422Cell(0, 0), "PBR1,")
	})
}

// act422Norm is a row with its last cell as a number is written (0.10 and
// 0.1 the same).
func act422Norm(row string) string {
	i := strings.LastIndexByte(row, ',')
	v := row[i+1:]
	if strings.Contains(v, ".") {
		v = strings.TrimRight(strings.TrimRight(v, "0"), ".")
	}
	return row[:i+1] + v
}

type act422Starter struct {
	env  *env
	path string
}

// starterFolder is a copy of the shipped starter model, open.
func starterFolder(t *testing.T) *act422Starter {
	t.Helper()
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", "", []string{model}) })
	e.open("/home")
	e.wait(`!!document.querySelector('[data-start="starter"]')`)
	e.clickSel(`[data-start="starter"]`)
	e.wait(`!document.getElementById("home-start")`)
	return &act422Starter{env: e}
}

// page is the table page of the model's table file name, as the Tables
// view opens it.
func (s *act422Starter) page(e *env, name string) string {
	e.t.Helper()
	var at []string
	e.js(`(async () => { const { api } = await import(new URL("api.js", document.querySelector("script[type=module][src]").src).href);
		const t = (await api.tables({ view: 1 })).places[0].tables.find((x) => x.path.endsWith(`+jsString(name)+`));
		return [t.path, (await api.tableGrid(t.path, "")).used_by.find((u) => u.table_href).table_href]; })()`, &at)
	s.path = at[0]
	return strings.TrimPrefix(at[1], "#") + "?file=" + enc(at[0])
}

// A rate or a year emptied inside a list is refused, naming the row (owner,
// 2026-12-24: the year took the rate of the year before); a repeated year is
// left out, and the page's quiet line says so. A table file the loader refuses
// without the row (it wants every year) is not saved, as any other it refuses.
func TestEmptiedAndRepeatedCellsAreLeftOut(t *testing.T) {
	const line = "[data-table-left-out]"
	const year = "[data-table-page-of] input[data-index-cell][data-row='1']"
	for _, c := range []struct{ name, box, text, refused string }{
		{"a rate emptied", act422Cell(1, 0), "", "Policy year 2 (T10) is blank."},
		{"a year emptied", year, "", "Policy year, row 2 (T10) is blank."},
		{"a year repeated", year, "1", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := termLapseCSV(t)
			e.open(lapsePage)
			e.wait(`!!document.querySelector(` + jsString(c.box) + `)`)
			e.act350Type(c.box, c.text)
			e.wait(`!!document.querySelector("` + line + `")`)
			files := moreFiles(e.td)
			var saved bool
			e.js(saveClick, &saved)
			if d := act350Texts(files, moreFiles(e.td)); saved || d != "" || !strings.Contains(e.banners(), "policy_year 2 is missing") {
				t.Errorf("saved %v, the page says %q, the files changed:\n%s", saved, e.banners(), d)
			}
			e = newEnv(t)
			e.open(lapsePage)
			e.wait(`!!document.querySelector(` + jsString(c.box) + `)`)
			before := e.readFile("liability_assumptions_term.yaml")
			e.act350Type(c.box, c.text)
			if c.refused != "" {
				e.js(saveClick, &saved)
				if b := e.banners(); saved || !strings.Contains(b, c.refused+" Type its value or remove the row, then save again.") || e.readFile("liability_assumptions_term.yaml") != before {
					t.Errorf("a list: saved %v, the page says %q", saved, b)
				}
				return
			}
			e.wait(`!!document.querySelector("` + line + `")`)
			e.saveNow("a list")
			if got := e.readFile("liability_assumptions_term.yaml"); !strings.Contains(got, "value: [0.10, 0.1, 0.06, 0.05]") {
				t.Errorf("the list:\n%s", got)
			}
			if b := e.banners(); b != "" {
				t.Errorf("the page says %q", b)
			}
		})
	}
}

// A table file that loads without the row: its last year emptied is left out,
// the quiet line says so, and the product loads.
func TestLastYearEmptiedInATableFile(t *testing.T) {
	for _, box := range []string{act422Cell(2, 0), "[data-table-page-of] input[data-index-cell][data-row='2']"} {
		e := termLapseCSV(t)
		writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.1\n2,0.08\n3,0.05\n")
		e.open(lapsePage)
		e.wait(`!!document.querySelector(` + jsString(box) + `)`)
		e.act350Type(box, "")
		e.wait(`!!document.querySelector("[data-table-left-out]")`)
		e.saveNow(box)
		if got := e.readFile("lapse.csv"); got != "policy_year,rate\n1,0.1\n2,0.08\n" {
			t.Errorf("%s emptied, the file:\n%s", box, got)
		}
		if got := e.act383RunErr("term"); got != "" {
			t.Errorf("%s emptied, the run says %q", box, got)
		}
	}
}

// The other editors of numbers in a list, text already in the file: the
// save of another edit is refused, the file as it was; corrected, it saves
// and loads. Survival benefits and an income rider's lists were written and
// said saved; a list by year opened as an empty table, saved over the list.
func TestHeldTextInOtherLists(t *testing.T) {
	glwb := strings.Replace(e2eProjection, "assumptions: liability_assumptions_fia.yaml", "assumptions: fia_glwb.yaml", 1)
	plt := strings.Replace(e2eProjection, "assumptions: liability_assumptions_term.yaml,", "assumptions: liability_assumptions_term_plt.yaml,", 1)
	for _, c := range []struct {
		name, projection, line, file, old, now string
		page, edit                             string
		editN                                  int
		text, said, box                        string
		boxN                                   int
		good                                   string
	}{
		{"a list by year", e2eProjection, "term", "liability_assumptions_term.yaml", "{plan: T10, value: [0.10, 0.08,", "{plan: T10, value: [0.10, 5%,",
			lapsePage, act422Cell(0, 0), 0, "0.11", "“5%” in Policy year 2 (T10) is not a number: the table already held it.", act422Cell(1, 0), 0, "0.05"},
		{"surrenders by moneyness", glwb, "fia", "fia_glwb.yaml", "{moneyness: 1.5, value: 0.5}", "{moneyness: 1.5, value: 5%}",
			"/product/fia/riders/0", `[data-points="lapse_factor_by_moneyness"] [data-point="2"] input`, 1, "0.21",
			"Surrenders by moneyness: “5%” is not a number: the file already held it.", `[data-points="lapse_factor_by_moneyness"] [data-point="1"] input`, 1, "0.4"},
		{"survival benefits", e2eProjection, "endowment", "liability_assumptions_endowment.yaml", "{policy_year: 10, pct_of_face: 0.20}", "{policy_year: 10, pct_of_face: 20%}",
			"/product/endowment/features", `[data-sb-row="0"] .sb-share input`, 0, "0.21",
			"Survival benefits, Share of face: “20%” is not a number: the file already held it.", `[data-sb-row="1"] .sb-share input`, 0, "0.2"},
		{"shock lapse by jump ratio", plt, "term", "liability_assumptions_term_plt.yaml", "[2.5, 0.306]", "[2.5, 30%]",
			"/product/term/features/post_level_term", `[data-key="post_level_term.shock_lapse_by_jump_ratio"] input[aria-label="shock lapse"]`, 0, "0.17",
			"30% is not a number", `[data-key="post_level_term.shock_lapse_by_jump_ratio"] input[aria-label="shock lapse"]`, 1, "0.31"},
		{"limited death benefit", e2eProjection, "preneed", "liability_assumptions.yaml", "{to_month: 24, face_share: 0.30}", "{to_month: 24, face_share: 30%}",
			"/product/preneed/features/limited_death_benefit", "#main input.rto", 0, "9",
			"30% is not a number", `#main input[aria-label^="Share of face, policy months"]`, 1, "0.3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, c.projection)
			e.act422Sub(c.file, c.old, c.now)
			refused := e.act383RunErr(c.line)
			if refused == "" {
				t.Fatal("the run takes the file as it was")
			}
			e.open(c.page)
			files := moreFiles(e.td)
			e.act383Put(c.edit, c.editN, c.text)
			var saved, unsaved bool
			for range 2 { // pressed again, it says the same once
				e.js(saveClick, &saved)
				e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
				if saved || !unsaved {
					t.Fatalf("saved %v, unsaved changes %v (%s)", saved, unsaved, e.banners())
				}
				e.act422OneBanner(c.said)
			}
			if d := act350Texts(files, moreFiles(e.td)); d != "" {
				t.Fatalf("the refused save changed the files:\n%s", d)
			}
			if got := e.act383RunErr(c.line); got != refused {
				t.Errorf("the run says %q, before %q", got, refused)
			}
			e.act383Put(c.box, c.boxN, c.good)
			e.saveNow("corrected")
			if got := e.act383RunErr(c.line); got != "" {
				t.Errorf("corrected, the run says %q", got)
			}
			if !strings.Contains(e.readFile(c.file), c.text) || !strings.Contains(e.readFile(c.file), c.good) {
				t.Errorf("corrected, the file:\n%s", e.readFile(c.file))
			}
		})
	}
}

// An edit elsewhere in a file that holds such text still saves, the text
// where it was and the run refusing it as before.
func TestHeldTextLeavesOtherFieldsFree(t *testing.T) {
	const file = "liability_assumptions_endowment.yaml"
	e := newEnv(t)
	e.act422Sub(file, "{policy_year: 10, pct_of_face: 0.20}", "{policy_year: 10, pct_of_face: 20%}")
	refused := e.act383RunErr("endowment")
	e.open("/product/endowment/lapse")
	e.act383Put(aria("Scale"), 0, "1.1")
	e.js(saveClick, new(bool))
	if got := e.readFile(file); !strings.Contains(got, "scalar: 1.1") || !strings.Contains(got, "pct_of_face: 20%") {
		t.Errorf("the file:\n%s", got)
	}
	text := func(s string) string { _, x, _ := strings.Cut(s, " takes a number"); return x }
	if got := e.act383RunErr("endowment"); text(got) != text(refused) || text(got) == "" {
		t.Errorf("the run says %q, before %q", got, refused)
	}
}

// A sales plan that holds text does not load: the page says so in place of
// its grids, so nothing on it can be saved over the plan.
func TestHeldTextInASalesPlan(t *testing.T) {
	for _, c := range []struct{ issues, old, now string }{
		{act383Years, "policies_per_year: 200", "policies_per_year: 20o"},
		{act383Periods, "growth_per_year: 0.05", "growth_per_year: 5%"},
	} {
		e, _ := act383Sales(t, c.issues)
		e.act422Sub("plan.yaml", c.old, c.now)
		files := moreFiles(e.td)
		e.open("/liabilities/products")
		e.open("/product/fda/policies/new_sales")
		_, text, _ := strings.Cut(c.now, ": ")
		e.wait(`document.getElementById("main").textContent.includes(` + jsString(`takes a number, not "`+text+`"`) + `)`)
		if e.has("#ns-sales [data-sheet]") {
			t.Errorf("%s: the grids are drawn", c.now)
		}
		e.js(saveClick, new(bool))
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%s: Save changed the files:\n%s", c.now, d)
		}
	}
}

// The mix of a strategy and the prepayment rates of an asset class, held
// text in one of their numbers.
func TestHeldTextInAssetLists(t *testing.T) {
	refused := func(e *env, page, box string, n int, text, said string) {
		t.Helper()
		files := moreFiles(e.td)
		e.open(page)
		e.act383Put(box, n, text)
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); saved || !strings.Contains(b, said) {
			t.Errorf("saved %v, the page says %q", saved, b)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("the files changed:\n%s", d)
		}
	}
	e := newCoverageEnv(t)
	e.act422Sub(filepath.Join("assets_scheduled", "class_assumptions.yaml"), "value: [0, 0.02, 0.05]", "value: [0, 2%, 0.05]")
	refused(e, "/doc/asset_class/"+enc(filepath.Join(e.td, "assets_scheduled", "class_assumptions.yaml")), `[id="field-prepayment.cpr"] input[aria-label*="loan years 3 on"]`, 0, "0.06", "2%")
	e, _ = strategyModel(t, "later", strings.Replace(laterStrategy, "corp_a_10y: 0.5", "corp_a_10y: 50%", 1))
	refused(e, "/strategy/later", aria("corp_bbb_5y from change 1"), 0, "0.25", "50%")
}
