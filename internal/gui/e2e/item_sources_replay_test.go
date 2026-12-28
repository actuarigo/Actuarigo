//go:build e2e

package e2e

// The every-field replay of a named item's sources through the page's own
// save path (the browser half of TestEveryFieldSaveReplay, which drives
// the server: internal/gui/every_field_replay_test.go). On every named
// item's page (commission and expense items, riders, income riders,
// treaties, index and fixed strategies), on the product and on a
// sensitivity over it, each field that offers a table, an in-force column
// and Varies by is set from each in turn as a user does (the source menu,
// the table drawer, the rules typed in), saved with the page's Save,
// reopened, and must read back as chosen: a table, a column, three rules
// (by sex) and five rules (by band). Then the field is put back as it
// opened (its value, Default, or Base on a sensitivity) and saved: the file
// must be its starting bytes, and a sensitivity never writes its base.
//
// By default the first such field of each page is replayed (the fast
// subset); with the sweep build tag (tools/pre_merge.sh --full), every
// field. Set ITEM_REPLAY_REPORT to a file to write the counts and every
// failure there. Its held list (itemReplayHeld) starts empty and may only
// shrink.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// itemReplayAll replays every field of every page (the sweep build tag
// sets it: item_sources_replay_sweep_test.go).
var itemReplayAll = false

// itemReplayHeld are the cases known to fail, by case name: none. A case
// that fails off this list fails the test.
var itemReplayHeld = map[string]string{}

// isPage is one named item's page of the replay.
type isPage struct {
	name  string // kind of item, for the report
	line  string
	route string // the page under /product/<line>/; treaty:<name> for a treaty
	scope string // the item page's box
	file  string // the file the product's page saves (in the test's model folder)
}

// itemReplayPages are the pages replayed: every named item of each kind in
// the model (each rider kind, each treaty form, an index strategy of each
// method, both fixed strategies).
var itemReplayPages = []isPage{
	{"commission item", "endowment", "commissions/0", ".kcostitem", "liability_assumptions_endowment.yaml"},
	{"commission item", "fia", "commissions/1", ".kcostitem", "liability_assumptions_fia.yaml"},
	{"expense item", "endowment", "expenses/3", ".kcostitem", "liability_assumptions_endowment.yaml"},
	{"expense item", "fia", "expenses/2", ".kcostitem", "liability_assumptions_fia.yaml"},
	{"expense item", "fia", "expenses/3", ".kcostitem", "liability_assumptions_fia.yaml"},
	{"rider", "rpre", "riders/0", ".krider", "riders_preneed.yaml"},
	{"rider", "rpre", "riders/1", ".krider", "riders_preneed.yaml"},
	{"income rider", "fiag", "riders/0", ".kincome", "fia_glwb.yaml"},
	{"income rider", "fiagc", "riders/0", ".kincome", "is_glwb_credited.yaml"},
	{"income rider", "fdag", "riders/0", ".kincome", "fda_glwb.yaml"},
	{"treaty", "rpre", "treaty:yrt_xs_600", "#treaty-page", "reinsurance_preneed.yaml"},
	{"treaty", "rpre", "treaty:coins_mp5_50", "#treaty-page", "reinsurance_preneed.yaml"},
	{"index strategy", "fia", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/2", "[data-strategy=SP500_SPREAD]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/3", "[data-strategy=SP500_TRIGGER]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/5", "[data-strategy=NDX_CAP]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/1", "[data-strategy=SP500_PAR]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/4", "[data-strategy=NDX_PAR_2Y]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/6", "[data-strategy=STATIC_CAP]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/7", "[data-strategy=SPEC_3Y]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/8", "[data-strategy=SP500_AVG]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/9", "[data-strategy=SP500_SUM]", "liability_assumptions_fia.yaml"},
	{"index strategy", "fia", "strategies/10", "[data-strategy=SP500_PAR_SPREAD]", "liability_assumptions_fia.yaml"},
	{"fixed strategy", "fia", "fixed", "[data-fixed-account] [data-strategy]", "liability_assumptions_fia.yaml"},
	{"fixed strategy", "fia", "fixed/12", "[data-fixed-account] [data-strategy=FIXED_MKT]", "liability_assumptions_fia.yaml"},
	{"rider", "rterm", "riders/0", ".krider", "riders_term.yaml"},
	{"rider", "rterm", "riders/1", ".krider", "riders_term.yaml"},
	{"rider", "rterm", "riders/2", ".krider", "riders_term.yaml"},
	{"rider", "rwl", "riders/0", ".krider", "riders_wl.yaml"},
	{"rider", "rwl", "riders/1", ".krider", "riders_wl.yaml"},
	{"rider", "rwl", "riders/2", ".krider", "riders_wl.yaml"},
	{"treaty", "fdare", "treaty:modco_spda_80", "#treaty-page", "reinsurance_fda.yaml"},
}

// itemReplaySources are the sources each field is set from.
var itemReplaySources = []string{"table", "column", "rules3", "rules5"}

// srcKindOf is the numbers a field takes by its key: a list by policy
// year (its table by policy year), whole years, ages, a crediting term,
// amounts, else a rate.
func srcKindOf(key string) itemSrcValues {
	if strings.HasSuffix(key, "_by_policy_year") {
		return srcOfList
	}
	switch key {
	case "term_months":
		return srcOfTerm
	case "from_policy_year", "to_policy_year", "premium_years", "term_years", "roll_up.years", "income_available.after_policy_years", "fee_years",
		"recapture_after_policy_year", "benefit_base_bonus_months":
		return srcOfYear
	case "to_age", "income_available.min_age":
		return srcOfAge
	case "excess_of_retention", "layer_limit", "recapture_fee", "per_policy_annual", "initial_ceding_commission":
		return srcOfAmt
	}
	return srcOfRate
}

// itemReplay is one run's counts and failures.
type itemReplay struct {
	mu       sync.Mutex
	counts   map[string]int // area/kind/source: cases run
	fails    []string
	notRun   []string
	restores int
}

func (r *itemReplay) ran(area, kind, source string) {
	r.mu.Lock()
	r.counts[area+"|"+kind+"|"+source]++
	r.mu.Unlock()
}

func (r *itemReplay) fail(t *testing.T, name, what string) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if why, ok := itemReplayHeld[name]; ok {
		r.notRun = append(r.notRun, name+": held: "+why)
		return
	}
	r.fails = append(r.fails, name+": "+what)
	t.Errorf("%s: %s", name, what)
}

// isOpen opens the page (sens: on the sensitivity), read afresh, and
// waits for its box.
func (e *env) isOpen(p isPage, sens bool) {
	e.t.Helper()
	// Every open reads the page afresh from the files: opening another
	// route draws it from the server; the route the page is on already is
	// reloaded (opened again, it would keep the page as drawn), and so is a
	// page under it (the fixed account's own, …/fixed/11, opened from its
	// list at …/fixed). A table page under it is left for the route.
	goTo := func(route string) {
		var hash string
		e.js(`location.hash.split("?")[0]`, &hash)
		if hash == "#"+route || strings.HasPrefix(p.route, "fixed") && strings.HasPrefix(hash, "#"+route+"/") && !strings.Contains(hash, "/table:") {
			e.reload()
			return
		}
		e.open(route)
	}
	if name, ok := strings.CutPrefix(p.route, "treaty:"); ok {
		goTo("/product/" + p.line + "/reinsurance")
		e.reinsOn()
		e.treatyRow(name)
		return
	}
	if sens {
		goTo("/sensitivity/" + itemSrcSens + "/product/" + p.line + "/" + p.route)
	} else {
		goTo("/product/" + p.line + "/" + p.route)
	}
	if strings.HasPrefix(p.route, "fixed") {
		e.wait(`!!document.querySelector("[data-fixed-account]")`)
		if e.has(`[data-fixed-account] .klist`) {
			e.clickSel(`[data-fixed-account] .klist a.row`)
		}
	}
	e.wait(`!!document.querySelector(` + jsString(p.scope+" [data-row] [data-varied]") + `)`)
}

// isRows are the page's fields that offer a table, an in-force column and
// Varies by, in page order.
func (e *env) isRows(p isPage) []string {
	e.t.Helper()
	var keys []string
	e.js(`[...document.querySelectorAll(`+jsString(p.scope+" [data-row]")+`)].filter(r => r.querySelector(":scope > [data-varied], :scope > .krowset > [data-varied]") || r.matches(".krowset") && r.querySelector("[data-varied]")).map(r => r.dataset.row)`, &keys)
	var out []string
	for _, k := range keys {
		if slices.Contains(out, k) {
			continue
		}
		got := e.sourcesOf(p.scope + ` [data-row="` + k + `"]`)
		if slices.Contains(got, "Table") && slices.Contains(got, "In-force") && slices.Contains(got, "Varies by") {
			out = append(out, k)
		}
	}
	return out
}

// isSave saves the page as its Save button does: "" when saved, else the
// page's message.
func (e *env) isSave() string {
	e.t.Helper()
	return e.saveDocument("")
}

func (e *env) saveDocument(path string) string {
	e.t.Helper()
	return e.saveWithTable(path, "")
}

func (e *env) saveWithTable(path, table string) string {
	e.t.Helper()
	var ok bool
	e.js(saveButton+"("+jsString(filepath.ToSlash(path))+","+jsString(filepath.ToSlash(table))+")", &ok)
	if ok {
		return ""
	}
	var msg string
	e.js(`window.__saveError || (document.querySelector(".banner.bad") || document.querySelector(".toast") || {}).textContent || "not saved"`, &msg)
	return msg
}

func readBytes(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// replayPage replays every field (or the first) of page p, on the product
// or on the sensitivity.
func (r *itemReplay) replayPage(t *testing.T, p isPage, sens bool) {
	area := "product"
	if sens {
		area = "sensitivity"
	}
	e := newItemSrcEnv(t)
	// This replay varies participation and spread together. The original
	// strategy has no order until the user chooses one.
	if p.line == "fia" && (p.route == "strategies/2" || p.route == "strategies/5") {
		e.isOpen(p, false)
		e.segIn(p.scope, "Spread applies", "Before participation")
		if msg := e.saveDocument(filepath.Join(e.td, p.file)); msg != "" {
			t.Fatal(msg)
		}
	}
	e.isOpen(p, sens)
	keys := e.isRows(p)
	if len(keys) == 0 {
		t.Fatalf("%s %s: no field offers a table, a column and Varies by", area, p.route)
	}
	if !itemReplayAll && os.Getenv("ITEM_REPLAY_ONLY") == "" {
		keys = keys[:1]
	}
	e.noErrors(area + " " + p.route)
	if only := os.Getenv("ITEM_REPLAY_ONLY"); only != "" {
		var kept []string
		for _, key := range keys {
			if regexp.MustCompile(only).MatchString(area + " " + p.line + "/" + p.route + " " + key) {
				kept = append(kept, key)
			}
		}
		if keys = kept; len(keys) == 0 {
			return
		}
	}
	// Every field of the page at once: each source set on all, one save,
	// reopened, each checked (pageTrip); then rows left blank on the
	// product (such a rule runs as the field left at Default:
	// TestItemBlankRuleRunsAsDefault), the cases over a base on the
	// sensitivity.
	obsOf := func(part string) func(key string) tripObs {
		return func(key string) tripObs {
			name := func(what string) string {
				return fmt.Sprintf("%s › %s %s/%s › %s › %s", area, p.name, p.line, p.route, key, what)
			}
			return tripObs{
				ran:  func(source string) { r.ran(area, p.name, source) },
				fail: func(what, why string) { r.fail(t, name(what), why) },
				notRun: func(why string) {
					r.mu.Lock()
					r.notRun = append(r.notRun, name(part)+": "+why)
					r.mu.Unlock()
				},
				restored: func() { r.mu.Lock(); r.restores++; r.mu.Unlock() },
			}
		}
	}
	e.pageTrip(p, sens, keys, itemReplaySources, obsOf("restore"))
	if !sens {
		e.blankRowsPage(p, keys, obsOf("blank"))
	} else {
		e.overBasePage(p, keys, obsOf("over a base"))
	}
	e.noErrors(area + " " + p.route)
}

// tripObs is what a field's round trip (fieldTrip) tells: each source
// run, each failure (the source or "restore", and why), a restore not
// exercised (why) and a restore done.
type tripObs struct {
	ran      func(source string)
	fail     func(what, why string)
	notRun   func(why string)
	restored func()
}

// fieldTrip sets the field key of page p (sens: on the sensitivity) from
// each of sources in turn as a user does, saving with the page's Save and
// reopening: it must read back as chosen, and a sensitivity's save never
// writes its base file. Then the field is put back as it opened and saved:
// the file is its starting bytes as the app writes it (a source set and
// put back once first: a list item's save writes its list in the app's
// form). The file is left as it started.
func (e *env) fieldTrip(p isPage, sens bool, key string, sources []string, o tripObs) {
	t := e.t
	t.Helper()
	own := filepath.Join(e.td, p.file)
	if sens {
		own = filepath.Join(e.td, "sens", "is_"+p.line+".yaml")
	}
	base := filepath.Join(e.td, p.file)
	baseStart := readBytes(t, base)
	sel := p.scope + ` [data-row="` + key + `"]`
	e.isOpen(p, sens)
	origSrc, origText := e.srcShown(sel)
	orig := e.origField(p, sens, key)
	start := readBytes(t, own)
	defer func() {
		if err := os.WriteFile(own, start, 0o644); err != nil {
			t.Fatal(err)
		}
	}()
	v := srcKindOf(key)
	canRestore := e.isCanRestore(p, sel, sens, origSrc, orig)
	if canRestore {
		e.isOpen(p, sens)
		e.srcSet(sel, "rules3", v)
		msg := e.saveDocument(own)
		if msg == "" {
			e.isOpen(p, sens)
			e.isRestore(p, sel, sens, origSrc, origText, orig, key)
			msg = e.saveDocument(own)
		}
		if msg != "" {
			o.fail("restore", "not saved: "+msg)
		}
		start = readBytes(t, own)
	}
	for _, source := range sources {
		o.ran(source)
		e.isOpen(p, sens)
		e.srcSet(sel, source, v)
		if msg := e.saveDocument(own); msg != "" {
			o.fail(source, "not saved: "+msg)
			continue
		}
		if sens && !bytes.Equal(readBytes(t, base), baseStart) {
			o.fail(source, "the save wrote the base file")
		}
		e.isOpen(p, sens)
		if why := e.srcWant(sel, source, v); why != "" {
			o.fail(source, why)
		}
	}
	if !canRestore {
		o.notRun("opened on " + origSrc + " (" + origText + "), not a value to type back")
		return
	}
	e.isOpen(p, sens)
	e.isRestore(p, sel, sens, origSrc, origText, orig, key)
	o.restored()
	if msg := e.saveDocument(own); msg != "" {
		o.fail("restore", "not saved: "+msg)
	} else if got := readBytes(t, own); !bytes.Equal(got, start) {
		o.fail("restore", "the file is not its starting bytes:\n"+strings.Join(lineDiff(start, got), "\n"))
	}
	if sens && !bytes.Equal(readBytes(t, base), baseStart) {
		o.fail("restore", "the restore wrote the base file")
	}
}

// strictTrip is a tripObs failing t on every failure and on a restore not
// exercised.
func strictTrip(t *testing.T, where string) tripObs {
	return tripObs{
		ran:      func(string) {},
		fail:     func(what, why string) { t.Helper(); t.Errorf("%s › %s: %s", where, what, why) },
		notRun:   func(why string) { t.Errorf("%s › restore: %s", where, why) },
		restored: func() {},
	}
}

// TestItemSourcesReplay is the replay (above).
func TestItemSourcesReplay(t *testing.T) {
	r := &itemReplay{counts: map[string]int{}}
	t.Run("pages", func(t *testing.T) {
		for _, p := range itemReplayPages {
			for _, sens := range []bool{false, true} {
				if sens && strings.HasPrefix(p.route, "treaty:") {
					continue // a sensitivity has no Reinsurance section
				}
				area := map[bool]string{false: "product", true: "sensitivity"}[sens]
				t.Run(area+"/"+p.line+"/"+strings.ReplaceAll(p.route, "/", "_"), func(t *testing.T) { r.replayPage(t, p, sens) })
			}
		}
	})
	var lines []string
	total := 0
	keys := make([]string, 0, len(r.counts))
	for k := range r.counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		lines = append(lines, fmt.Sprintf("%s: %d", k, r.counts[k]))
		total += r.counts[k]
	}
	lines = append(lines, fmt.Sprintf("cases %d, restores %d, failing %d, held %d", total, r.restores, len(r.fails), len(itemReplayHeld)))
	lines = append(lines, "not exercised:")
	lines = append(lines, r.notRun...)
	lines = append(lines, "failing:")
	lines = append(lines, r.fails...)
	t.Log(strings.Join(lines, "\n"))
	if p := os.Getenv("ITEM_REPLAY_REPORT"); p != "" {
		os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
}
