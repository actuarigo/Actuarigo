//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// The projection page's Runs menu (ST3b): everything, an entity, a block
// or Custom, on the VB01 thin slice with two blocks of one entity.

// scopeThinSlice is the thin slice (term, wl) with Reinsurer A's blocks
// life (term) and wl_block (wl), and a run file beside it (run.yaml,
// writing to out there) the server opens; it returns the env, the run
// file and the output folder.
func scopeThinSlice(t *testing.T) (*env, string, string) {
	t.Helper()
	seed := newEnv(t)
	root := filepath.Dir(seed.td)
	repo, _ := filepath.Abs("../../..")
	if err := os.CopyFS(filepath.Join(root, "regimes"), os.DirFS(filepath.Join(repo, "regimes"))); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(seed.td, "reporting", "thin_slice")
	p := filepath.Join(dir, "projection.yaml")
	raw, _ := os.ReadFile(p)
	run := filepath.Join(dir, "run.yaml")
	for name, text := range map[string]string{
		"projection.yaml": string(raw) + "structure: {entities: entities.yaml, blocks: blocks.yaml}\n",
		"entities.yaml":   "entities:\n  - {name: bermuda, label: Reinsurer A}\n",
		"blocks.yaml":     "blocks:\n  - {name: life, entity: bermuda, fungibility: pooled, lines: [term]}\n  - {name: wl_block, entity: bermuda, fungibility: pooled, lines: [wl]}\n",
		"run.yaml":        "projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := startServer(t, chrome(), seed.td, userDirs{config: filepath.Join(root, "config_scope"), home: root}, nil, func(s *gui.Server) { s.OpenRunFile(run) })
	t.Cleanup(func() {
		if t.Failed() {
			var body string
			e.js(`document.querySelector("#main")?.textContent || ""`, &body)
			rf, _ := os.ReadFile(run)
			bl, _ := os.ReadFile(filepath.Join(dir, "blocks.yaml"))
			t.Logf("page: %s\nrun file:\n%s\nblocks.yaml:\n%s\nbrowser errors: %v", body, rf, bl, e.errors)
		}
	})
	return e, run, filepath.Join(dir, "out")
}

// openRuns opens the Runs menu (the kit's menuAt) and gives its entries:
// value, label, the right-hand text, and whether it is ticked ("rule"
// for a divider).
func (e *env) openRuns() []runsEntry {
	e.t.Helper()
	e.projOn("liabilities", "scope-menu")
	e.wait(`!!document.querySelector("#scope-menu") && ` + quiet)
	e.clickSel("#scope-menu")
	e.wait(`!!document.querySelector('.kmenu[data-menu="runs"]')`)
	var out []runsEntry
	e.js(`[...document.querySelector('.kmenu[data-menu="runs"]').querySelectorAll("button, hr")].map(b => b.tagName === "HR" ? { Value: "rule" } : {
		Value: b.dataset.value, Label: b.querySelector(".kml").textContent, Small: b.querySelector("small")?.textContent || "",
		On: b.classList.contains("on"), Tick: getComputedStyle(b.querySelector(".kml"), "::before").content })`, &out)
	return out
}

type runsEntry struct {
	Value, Label, Small, Tick string
	On                        bool
}

// closeRuns closes the open menu, as a click elsewhere does.
func (e *env) closeRuns() {
	e.act(`(() => { document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })); return true; })()`)
	e.wait(`!document.querySelector('.kmenu[data-menu="runs"]')`)
}

// pickRuns picks the Runs menu's item by its value ("all", "custom",
// "entity:<name>", "block:<name>").
func (e *env) pickRuns(value string) {
	e.t.Helper()
	e.openRuns()
	e.clickSel(`.kmenu[data-menu="runs"] button[data-value="` + value + `"]`)
	e.wait(`!document.querySelector('.kmenu[data-menu="runs"]') && document.querySelector("#scope-menu")?.dataset.value === ` + jsString(value))
}

// runsLine is a JS test that the projection page runs line: its row
// under Everything, an entity or a block, or its box ticked under Custom….
func runsLine(line string) string {
	return `(!!document.querySelector("#scope-lines [data-scope-line='` + line + `']") || !!document.querySelector("input[aria-label='Include ` + line + `']:checked"))`
}

// scopeState is what the Products card shows.
type scopeState struct {
	Value, Closed, Readback, Note string
	Rows                          []string // the read-only rows' products
	Ticked                        []string // the tick list's ticked products
	Boxes                         int
	Options                       []string // the menu's items' values, but the rules
}

func (e *env) scopeState() scopeState {
	var s scopeState
	e.js(`(() => { const s = document.querySelector("#scope-menu"); return {
		Value: s.dataset.value, Closed: s.textContent,
		Readback: document.getElementById("scope-readback").textContent,
		Note: document.getElementById("scope-note").classList.contains("hidden") ? "" : document.getElementById("scope-note").textContent,
		Rows: [...document.querySelectorAll("#scope-lines [data-scope-line]")].map(r => r.dataset.scopeLine),
		Ticked: [...document.querySelectorAll("#scope-lines input[aria-label^='Include ']")].filter(b => b.checked).map(b => b.getAttribute("aria-label").slice(8)),
		Boxes: document.querySelectorAll("#scope-lines input[type=checkbox]").length,
	}; })()`, &s)
	for _, it := range e.openRuns() {
		if it.Value != "rule" {
			s.Options = append(s.Options, it.Value)
		}
	}
	e.closeRuns()
	return s
}

// waitScope waits until the read-back under the menu reads text.
func (e *env) waitScope(text string) scopeState {
	e.t.Helper()
	e.wait(`document.getElementById("scope-readback")?.textContent === ` + jsString(text) + ` && ` + quiet)
	return e.scopeState()
}

// savedScope saves the page and reads the run file's four lists.
func (e *env) savedScope(run string) runner.RunFile {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.t.Fatal("the projection page did not save")
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	return rf
}

const (
	everythingSentence = "Runs every product in the model: 2 products."
	wlBlockSentence    = "Runs everything in wl_block: 1 product and no portfolios. A product added to wl_block later is included without changing this projection."
	bermudaSentence    = "Runs everything in Reinsurer A: 2 products and no portfolios. A product added to Reinsurer A later is included without changing this projection."
	customOneSentence  = "Runs 1 product. A product added to the model later is not included until it is ticked here."
)

// Each pick writes its key and clears the other three; Custom… starts
// with the previous pick's products ticked; the read-back for each; the
// UI02 rule on the card.
func TestProjectionScopeMenu(t *testing.T) {
	e, run, _ := scopeThinSlice(t)
	e.open("/projection?s=liabilities")
	s := e.waitScope(everythingSentence)
	if s.Closed != "Everything in the model" || !slices.Equal(s.Rows, []string{"term", "wl"}) || s.Boxes != 0 ||
		!slices.Equal(s.Options, []string{"all", "entity:bermuda", "block:life", "block:wl_block", "custom"}) {
		t.Errorf("everything: %+v", s)
	}
	e.ruleCheck("projection page, Runs menu")

	e.pickRuns("block:wl_block")
	s = e.waitScope(wlBlockSentence)
	if s.Closed != "Reinsurer A › wl_block" || !slices.Equal(s.Rows, []string{"wl"}) || s.Boxes != 0 {
		t.Errorf("block: %+v", s)
	}
	e.screenshot("ST3b_projection_block")
	if rf := e.savedScope(run); !slices.Equal(rf.Blocks, []string{"wl_block"}) || len(rf.Entities)+len(rf.Lines)+len(rf.Portfolios) != 0 {
		t.Errorf("block saved: entities %v blocks %v lines %v portfolios %v", rf.Entities, rf.Blocks, rf.Lines, rf.Portfolios)
	}
	e.ruleCheck("projection page on a block")

	// The open menu: the pick ticked, each count on the right, the blocks
	// indented under their entity, dividers between the groups.
	got := e.openRuns()
	e.screenshot("ST3b_projection_menu_open")
	want := []runsEntry{
		{Value: "all", Label: "Everything in the model", Small: "2 products"}, {Value: "rule"},
		{Value: "entity:bermuda", Label: "Reinsurer A", Small: "2 products"},
		{Value: "block:life", Label: "\u2003life", Small: "1 product"},
		{Value: "block:wl_block", Label: "\u2003wl_block", Small: "1 product", On: true}, {Value: "rule"},
		{Value: "custom", Label: "Custom…", Small: "Tick them yourself"},
	}
	if len(got) != len(want) {
		t.Fatalf("the open menu: %+v", got)
	}
	for i, w := range want {
		g := got[i]
		tick := g.Tick == `"✓"`
		if w.Value == "rule" {
			tick, g.Tick = false, ""
		}
		g.Tick = ""
		if g != w || tick != w.On {
			t.Errorf("menu entry %d: %+v (tick %v), want %+v", i, got[i], tick, w)
		}
	}
	e.closeRuns()

	// Custom… from the block: its product ticked; Save writes lines:.
	e.pickRuns("custom")
	s = e.waitScope(customOneSentence)
	if s.Closed != "Custom (1 product)" || s.Boxes != 2 || !slices.Equal(s.Ticked, []string{"wl"}) || len(s.Rows) != 0 {
		t.Errorf("custom: %+v", s)
	}
	if rf := e.savedScope(run); !slices.Equal(rf.Lines, []string{"wl"}) || len(rf.Entities)+len(rf.Blocks) != 0 {
		t.Errorf("custom saved: entities %v blocks %v lines %v", rf.Entities, rf.Blocks, rf.Lines)
	}

	e.pickRuns("entity:bermuda")
	s = e.waitScope(bermudaSentence)
	if s.Closed != "Reinsurer A" || !slices.Equal(s.Rows, []string{"term", "wl"}) {
		t.Errorf("entity: %+v", s)
	}
	if rf := e.savedScope(run); !slices.Equal(rf.Entities, []string{"bermuda"}) || len(rf.Blocks)+len(rf.Lines)+len(rf.Portfolios) != 0 {
		t.Errorf("entity saved: entities %v blocks %v lines %v portfolios %v", rf.Entities, rf.Blocks, rf.Lines, rf.Portfolios)
	}

	e.pickRuns("all")
	e.waitScope(everythingSentence)
	if rf := e.savedScope(run); len(rf.Entities)+len(rf.Blocks)+len(rf.Lines)+len(rf.Portfolios) != 0 {
		t.Errorf("everything saved: entities %v blocks %v lines %v portfolios %v", rf.Entities, rf.Blocks, rf.Lines, rf.Portfolios)
	}
	e.noErrors("the Runs menu")
}

// lineFiles are the CSV files a run wrote under its line's folder.
func lineFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".csv") {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[rel] = b
		}
		return nil
	})
	if len(out) == 0 {
		t.Fatalf("no files under %s", dir)
	}
	return out
}

// A projection on a block runs exactly what the same products ticked
// under Custom run; Home names the block; moving a product into the
// block on Mapping makes Home show it out of date, and the next run
// includes the product.
func TestProjectionScopeRunsAndFollowsMapping(t *testing.T) {
	e, _, out := scopeThinSlice(t)
	e.open("/projection?s=liabilities")
	e.waitScope(everythingSentence)
	e.pickRuns("block:wl_block")
	e.waitScope(wlBlockSentence)
	e.projGo("summary")
	e.pressRun()
	byBlock := lineFiles(t, filepath.Join(out, "wl"))
	if _, err := os.Stat(filepath.Join(out, "term")); err == nil {
		t.Error("the block's run wrote term")
	}

	e.open("/home")
	e.wait(`!!document.querySelector("[data-projection='run'] [data-scope='wl_block']")`)
	var homeText string
	e.js(`document.querySelector("[data-projection='run'] [data-scope='wl_block']").textContent`, &homeText)
	if homeText != "wl_block1 product" {
		t.Errorf("Home's products column: %q", homeText)
	}
	e.screenshot("ST3b_home_block")
	e.wait(`document.querySelector("[data-projection='run'] .hfresh")?.dataset.state === "up_to_date"`)

	e.open("/projection?s=liabilities")
	e.waitScope(wlBlockSentence)
	e.pickRuns("custom")
	e.waitScope(customOneSentence)
	e.projGo("summary")
	e.pressRun()
	byList := lineFiles(t, filepath.Join(out, "wl"))
	for f, b := range byBlock {
		if !bytes.Equal(b, byList[f]) {
			t.Errorf("wl/%s differs between the block and the products ticked", f)
		}
	}
	if len(byBlock) != len(byList) {
		t.Errorf("the block wrote %d line files, the list %d", len(byBlock), len(byList))
	}

	// Back on the block, run; then Mapping moves term into it.
	e.open("/projection?s=liabilities")
	e.waitScope(customOneSentence)
	e.pickRuns("block:wl_block")
	e.waitScope(wlBlockSentence)
	e.projGo("summary")
	e.pressRun()
	os.RemoveAll(filepath.Join(out, "term"))
	e.open("/home")
	e.wait(`document.querySelector("[data-projection='run'] .hfresh")?.dataset.state === "up_to_date"`)
	e.open("/structure/mapping")
	e.pickMapping("block", "term", "wl_block")
	e.saveMapping()
	e.open("/home")
	e.wait(`document.querySelector("[data-projection='run'] .hfresh")?.dataset.state === "out_of_date"`)
	var fresh string
	e.js(`document.querySelector("[data-projection='run'] .hfresh").textContent`, &fresh)
	// The structure files are inputs of the run (run_inputs.csv), so the
	// usual count of what they make out of date follows the reason.
	if fresh != "Out of date · the products in wl_block changed (1 of 1 line and the company statements)" {
		t.Errorf("Home's freshness: %q", fresh)
	}
	e.open("/projection?s=liabilities")
	s := e.waitScope("Runs everything in wl_block: 2 products and no portfolios. A product added to wl_block later is included without changing this projection.")
	if !slices.Equal(s.Rows, []string{"term", "wl"}) {
		t.Errorf("after Mapping: %+v", s)
	}
	e.projGo("summary")
	e.pressRun()
	if _, err := os.Stat(filepath.Join(out, "term")); err != nil {
		t.Errorf("the run after Mapping did not write term: %v", err)
	}
	e.open("/home")
	e.wait(`document.querySelector("[data-projection='run'] .hfresh")?.dataset.state === "up_to_date"`)
	e.noErrors("a projection on a block")
}

// A run file the menu cannot express (two blocks) reads Custom with its
// products read only and one quiet line; the file is left as it is until
// something is picked.
func TestProjectionScopeHandWritten(t *testing.T) {
	e, run, _ := scopeThinSlice(t)
	text := "projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\nblocks: [life, wl_block]\n"
	if err := os.WriteFile(run, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/projection?s=liabilities")
	s := e.waitScope("Runs 2 products and no portfolios.")
	if s.Closed != "Custom" || s.Value != "file" || !slices.Equal(s.Rows, []string{"term", "wl"}) || s.Boxes != 0 ||
		s.Note != "This projection's file selects life and wl_block. Picking anything here replaces that." {
		t.Errorf("hand-written: %+v", s)
	}
	var dirty bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &dirty)
	if raw, _ := os.ReadFile(run); dirty || string(raw) != text {
		t.Errorf("the page changed the file before a pick (dirty %v):\n%s", dirty, raw)
	}
	e.ruleCheck("projection page, hand-written selection")
	e.screenshot("ST3b_projection_handwritten")
	e.pickRuns("block:life")
	e.waitScope("Runs everything in life: 1 product and no portfolios. A product added to life later is included without changing this projection.")
	if rf := e.savedScope(run); !slices.Equal(rf.Blocks, []string{"life"}) {
		t.Errorf("after a pick: blocks %v", rf.Blocks)
	}
	e.noErrors("a hand-written selection")
}

// A model of one entity and no structure files: the menu has two items,
// and Custom… is today's tick list (unticking writes lines:).
func TestProjectionScopeNoStructure(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	e.open("/projection?s=liabilities")
	e.wait(`!!document.querySelector("#scope-menu") && /^Runs every product in the model: \d+ products\.$/.test(document.getElementById("scope-readback").textContent)`)
	s := e.scopeState()
	if !slices.Equal(s.Options, []string{"all", "custom"}) || s.Closed != "Everything in the model" || s.Boxes != 0 || len(s.Rows) == 0 {
		t.Errorf("no structure: %+v", s)
	}
	e.ruleCheck("projection page, no structure")
	e.screenshot("ST3b_projection_no_structure")
	e.pickRuns("custom")
	e.wait(`!!document.querySelector("input[aria-label='Include term']")`)
	e.js(`(() => { document.querySelector("input[aria-label='Include term']").click(); return true; })()`, nil)
	e.wait(`/^Runs \d+ products\. A product added/.test(document.getElementById("scope-readback").textContent) && document.querySelector("#scope-menu").textContent.startsWith("Custom (")`)
	rf := e.savedScope(run)
	if len(rf.Lines) == 0 || slices.Contains(rf.Lines, "term") || len(rf.Entities)+len(rf.Blocks) != 0 {
		t.Errorf("custom saved: %v %v %v", rf.Lines, rf.Entities, rf.Blocks)
	}
	e.noErrors("no structure")
}
