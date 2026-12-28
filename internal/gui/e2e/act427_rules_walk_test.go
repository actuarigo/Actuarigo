//go:build e2e

package e2e

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	yaml "github.com/goccy/go-yaml"
)

// doorsJS are the page's inputs that offer a table page (a table key with a
// page), by their place among its source fields: "n key".
const doorsJS = `(async () => {
	const kit = await import("./kit.js");
	return [...document.querySelectorAll("#main .num[data-source]")].map((n, i) => [n, i]).filter(([n]) => !n.closest(".kmenu, dialog") && n.querySelector("button.src:not(:disabled)") && kit.tableHrefFor(n, ""))
		.map(([n, i]) => i + " " + kit.tableKeyOf(n));
})()`

// cards427 opens the items drawn as cards of a list (the secondary
// guarantees), whose inputs are drawn once they are open.
func (e *env) cards427() {
	e.t.Helper()
	var opened int
	e.js(`(async () => { let n = 0; for (; n < 20; n++) { const c = [...document.querySelectorAll("#main .item > .ihead")].find((x) => !x.parentNode.querySelector(":scope > .ibody")); if (!c) break; c.click(); await new Promise((r) => setTimeout(r, 30)); } return n; })()`, &opened)
	if opened > 0 {
		e.quietPage()
	}
}

// itemPlaces are the places of items in a key.
var itemPlaces = regexp.MustCompile(`\[\d+\]`)

const act427Main = `[...document.querySelectorAll("#main .num[data-source]")]`

// sameProduct are the lines whose product another line is too: one key is
// tried once for each product, and once for a sensitivity on any line.
var sameProduct = map[string]string{"fiag": "fia", "fdag": "fda", "ulsg": "ul"}

func walkRuleDoors(t *testing.T, name string, tried *sync.Map, only *regexp.Regexp) (report []string, clicked int) {
	line, sens := strings.CutSuffix(name, "+")
	var e *env
	var born time.Time // (a browser lives four minutes)
	fresh := func() {
		born = time.Now()
		if _, items := itemSrcBases[line]; items {
			e = newItemSrcEnv(t)
		} else {
			e = newEnvWith(t, featuresProjection)
		}
		if sens {
			writeTo(t, filepath.Join(e.td, "sens", "act427r.yaml"), "format_version: 2\nextends: ../"+e.lineFile(line)+"\n")
			e.addSens("act427r", line, filepath.Join(e.td, "sens", "act427r.yaml"))
		}
	}
	fresh()
	root := "/product/" + line
	if sens {
		root = strings.TrimSuffix(sensRoute("act427r", line, ""), "/")
	}
	// The inputs with a table page, and the page each is on.
	type door struct{ page, key string }
	var doors []door
	todo, seen := []string{root + "/mortality"}, map[string]bool{}
	e.open(root + "/mortality")
	for i := 0; i < len(todo); i++ {
		page := todo[i]
		if seen[page] || !strings.HasPrefix(page, root+"/") || strings.Contains(page, "table:") || strings.Contains(page, "new_sales") || strings.Contains(page, "/reinsurance") {
			continue
		}
		if seen[page] = true; time.Since(born) > 150*time.Second {
			fresh()
			e.open(root + "/mortality")
		}
		e.walkRoute(page)
		e.quietPage()
		var links, keys []string
		e.js(`[...new Set([...document.querySelectorAll('#rail a[href^="#"], #main a[href^="#"]')].map(a => a.getAttribute("href").slice(1).split("?")[0]))]`, &links)
		todo = append(todo, links...)
		e.cards427()
		e.js(doorsJS, &keys)
		for _, k := range keys {
			_, key, _ := strings.Cut(k, " ")
			doors = append(doors, door{page, key})
		}
	}
	// The first and the last of each list.
	at := map[string][]door{}
	for _, d := range doors {
		k := itemPlaces.ReplaceAllString(d.key, "[]")
		switch ds := at[k]; {
		case len(ds) == 0 || len(ds) == 1 && ds[0] != d:
			at[k] = append(ds, d)
		case len(ds) == 2:
			ds[1] = d
		}
	}
	base := e.lineFile(line)
	text := e.readFile(base)
	for _, k := range slices.Sorted(maps.Keys(at)) {
		if !only.MatchString(k) {
			continue
		}
		for _, d := range at[k] {
			for _, n := range []int{2, 3, twoFields427} {
				if n > 2 && d != at[k][0] {
					continue // (three rules on the first item alone)
				}
				for form, body := range ruleForms(e, base, text, d.key, n) {
					// Lines of one product share their inputs.
					place := fmt.Sprint(cmp.Or(sameProduct[line], line), sens, k, d == at[k][0], n, form)
					if _, done := tried.LoadOrStore(place, true); done {
						continue
					}
					if time.Since(born) > 90*time.Second {
						fresh()
						e.open(root + "/mortality")
					}
					start := time.Now()
					did, c := e.tryRules(line, base, body, d.page, d.key, form, n, sens)
					clicked += c
					report = append(report, fmt.Sprintf("%s | %s | %s | %d rules on %s | %s", name, strings.TrimPrefix(d.page, root+"/"), d.key, n, form, did))
					t.Logf("%s by %d rules on %s: %s (%.1fs)", d.key, n, form, did, time.Since(start).Seconds())
				}
			}
		}
	}
	e.noErrors(name)
	return report, clicked
}

// twoFields427 stands for three rules of two fields, sex and issue age: the
// page draws the arrows of a table's rules so, not of a number's, which it
// shows in the rules editor.
const twoFields427 = 4

var ruleSteps = regexp.MustCompile(`\[(\d+)\]|([^.\[\]]+)`)

// ruleForms are the assumptions file with key given by n rules, each on
// act427_r<i>.csv, in each form the loader takes: by what the rules are on.
func ruleForms(e *env, base, text, key string, n int) map[string]string {
	e.t.Helper()
	var steps []any
	for _, m := range ruleSteps.FindAllStringSubmatch(key, -1) {
		if m[1] != "" {
			i, _ := strconv.Atoi(m[1])
			steps = append(steps, i)
		} else {
			steps = append(steps, m[2])
		}
	}
	whens := []map[string]any{{"sex": "male"}, {}}
	switch n {
	case 3:
		whens = []map[string]any{{"sex": "male"}, {"sex": "female"}, {}}
	case twoFields427:
		whens = []map[string]any{{"sex": "male", "issue_age": []any{0, 40}}, {"sex": "male"}, {}}
	}
	// loads is what the loader says of a file read alone ("" nothing): a file
	// that needs its projection's rates says so as it is, too.
	loads := func(body string) string {
		p := filepath.Join(e.td, "act427_try.yaml")
		os.WriteFile(p, []byte(body), 0o644)
		defer os.Remove(p)
		if _, err := assumptions.LoadBasis(p); err != nil {
			return strings.ReplaceAll(err.Error(), p, "")
		}
		return ""
	}
	asIs := loads(text)
	out := map[string]string{}
	try := func(name string, on int, value func(old any, file string) (map[string]any, bool)) {
		var doc map[string]any
		if yaml.Unmarshal([]byte(text), &doc) != nil {
			return
		}
		var o any = doc
		for i, s := range steps[:on] {
			switch s := s.(type) {
			case int:
				l, _ := o.([]any)
				if s >= len(l) {
					return
				}
				o = l[s]
			case string:
				m, ok := o.(map[string]any)
				if !ok {
					return
				}
				if m[s] == nil {
					if i+1 < len(steps) {
						if _, item := steps[i+1].(int); item {
							return // the list is in the file this one extends
						}
					}
					m[s] = map[string]any{}
				}
				o = m[s]
			}
		}
		last, ok := steps[on].(string)
		m, isMap := o.(map[string]any)
		if !ok || !isMap {
			return
		}
		var rules []any
		for i, w := range whens {
			r, ok := value(m[last], fmt.Sprintf("act427_r%d.csv", i+1))
			if !ok {
				return
			}
			for k, v := range w {
				r[k] = v
			}
			rules = append(rules, r)
		}
		m[last] = rules
		raw, err := yaml.Marshal(doc)
		if err != nil {
			return
		}
		if said := loads(string(raw)); said == "" || said == asIs {
			out[name] = string(raw)
		}
	}
	e.ruleTables(text, key)
	end := len(steps) - 1
	if n != twoFields427 {
		try("the part, a number", end, func(_ any, f string) (map[string]any, bool) { return map[string]any{"from_table": f}, true })
	}
	try("the part, a file", end, func(_ any, f string) (map[string]any, bool) { return map[string]any{"value": f}, true })
	if part, ok := steps[end].(string); ok && end > 0 {
		in := func(old any, x any) (map[string]any, bool) {
			v := map[string]any{}
			if m, ok := old.(map[string]any); ok {
				maps.Copy(v, m)
			} else if old != nil {
				return nil, false
			}
			v[part] = x
			return map[string]any{"value": v}, true
		}
		if n != twoFields427 {
			try("its block, a number", end-1, func(old any, f string) (map[string]any, bool) { return in(old, map[string]any{"from_table": f}) })
		}
		try("its block, a file", end-1, func(old any, f string) (map[string]any, bool) { return in(old, f) })
	}
	return out
}

// wholeKey427 are the inputs that take whole numbers.
var wholeKey427 = regexp.MustCompile(`(age|years?|months|base_year)$`)

// typed427 is the value to type in a rule's table: the first the loader takes
// there, so that a limit on an input (a strategy's term is a multiple of 12)
// is not read as a fault of the page. skipped says what it refused before
// that. When it takes none, the first is typed and its save fails the walk.
func (e *env) typed427(body, key string) (typed, skipped string) {
	e.t.Helper()
	try := []string{"0.0123"}
	if wholeKey427.MatchString(key) {
		try = []string{"61", "72"}
	}
	own := filepath.Join(e.td, "act427_r1.csv")
	was, err := os.ReadFile(own)
	if err != nil {
		e.t.Fatal(err)
	}
	if !oneValue427.Match(was) {
		return try[0], ""
	}
	p := filepath.Join(e.td, "act427_try.yaml")
	writeTo(e.t, p, body)
	defer os.Remove(p)
	defer writeTo(e.t, own, string(was))
	loads := func(table string) string {
		writeTo(e.t, own, table)
		if _, err := loadBasis(p); err != nil {
			return err.Error()
		}
		return ""
	}
	asIs := loads(string(was))
	for _, v := range try {
		said := loads("value\n" + v + "\n")
		if said == "" || said == asIs {
			return v, skipped
		}
		skipped += fmt.Sprintf("; %s is refused: %s", v, strings.ReplaceAll(said, e.td, ""))
	}
	return try[0], skipped
}

// oneValue427 is a table of one value alone.
var oneValue427 = regexp.MustCompile(`^value\n[^\n,]+\n$`)

// ruleTables writes the rules' tables: copies of the part's own, or one value.
func (e *env) ruleTables(text, key string) {
	e.t.Helper()
	body := "value\n0.02\n"
	if wholeKey427.MatchString(key) {
		body = "value\n60\n"
	}
	var doc any
	yaml.Unmarshal([]byte(text), &doc)
	for _, m := range ruleSteps.FindAllStringSubmatch(key, -1) {
		if i, err := strconv.Atoi(m[1]); err == nil {
			if l, _ := doc.([]any); i < len(l) {
				doc = l[i]
			} else {
				doc = nil
			}
		} else {
			o, _ := doc.(map[string]any)
			doc = o[m[2]]
		}
	}
	if p, ok := doc.(string); ok && strings.HasSuffix(p, ".csv") {
		if raw, err := os.ReadFile(filepath.Join(e.td, p)); err == nil {
			body = string(raw)
		}
	} else if strings.HasSuffix(key, "table") {
		body = string(mustRead(e.t, filepath.Join(e.td, "riders", "adb_q.csv")))
	}
	for i := 1; i <= 3; i++ {
		writeTo(e.t, filepath.Join(e.td, fmt.Sprintf("act427_r%d.csv", i)), body)
	}
}

// unfold427 opens the inputs that show their rules folded ("Varies by Sex · 2
// rules"), so that each rule's row is drawn.
func (e *env) unfold427() {
	e.t.Helper()
	e.cards427()
	e.js(`(async () => { for (let n = 0; n < 40; n++) { // (one opened draws the others again)
		const b = [...document.querySelectorAll("#main [data-varied-toggle][aria-expanded=false]")].find((x) => x.getClientRects().length && !x.disabled); if (!b) break; b.click(); await new Promise((r) => setTimeout(r, 30)); } return true; })()`, nil)
	e.quietPage()
}

// again427 opens the model again, as its files are now: nothing unsaved asks.
func (e *env) again427() {
	e.t.Helper()
	e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); window.addEventListener("beforeunload", (x) => x.stopImmediatePropagation(), true); return true; })`, nil)
	e.walkRoute("/projection")
	e.reload()
}

// arrows427 are the page's arrows beside a rule's table.
const arrows427 = `[...document.querySelectorAll("#main a[data-table-page], #main a[data-table-open]")].filter((a) => a.getClientRects().length && (/act427_r\d/.test(decodeURIComponent(a.getAttribute("href") || "")) || /act427_r\d/.test((a.closest(".tsrc, .num") || a).querySelector?.("input")?.title || "") || /act427_r\d/.test((a.closest(".tsrc, .num") || a).querySelector?.("input")?.value || "")))`

// leaves427 are the values under a file's top key, by their place, a table by
// its name alone; top "": the whole file's.
func leaves427(text, top string) map[string]string {
	var doc map[string]any
	yaml.Unmarshal([]byte(text), &doc)
	out := map[string]string{}
	var walk func(at string, v any)
	walk = func(at string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				walk(at+"."+k, y)
			}
		case []any:
			for i, y := range x {
				walk(fmt.Sprintf("%s[%d]", at, i), y)
			}
		default:
			if x != nil {
				out[at] = filepath.Base(fmt.Sprint(x))
			}
		}
	}
	if top == "" {
		walk("", doc)
		return out
	}
	walk(top, doc[top])
	return out
}

// listsByName427 is now with each list it gives as changes by name made the
// whole list it runs with: base's items, each with the fields its change gives
// (a block's key by key, ~ none). A second answer names a list of named items
// that now holds whole, though was did not hold it so.
func listsByName427(base, was, now string) (string, string) {
	parse := func(text string) (m map[string]any) {
		yaml.Unmarshal([]byte(text), &m)
		return m
	}
	var over func(item, change map[string]any) map[string]any
	over = func(item, change map[string]any) map[string]any {
		out := maps.Clone(item)
		for k, v := range change {
			block, ok := v.(map[string]any)
			of, had := item[k].(map[string]any)
			source := slices.ContainsFunc([]string{"from_table", "from_inforce", "codes", "times", "plus"}, func(s string) bool { return block[s] != nil || of[s] != nil })
			switch {
			case v == nil:
				delete(out, k)
			case ok && had && !source:
				out[k] = over(of, block)
			default:
				out[k] = v
			}
		}
		return out
	}
	whole := ""
	var walk func(at string, base, was, now any) any
	walk = func(at string, base, was, now any) any {
		if items, ok := now.([]any); ok {
			names := len(items) > 0
			for _, it := range items {
				m, _ := it.(map[string]any)
				names = names && m["name"] != nil
			}
			if b, ok := base.([]any); ok && names && len(b) == len(items) && fmt.Sprint(was) != fmt.Sprint(now) {
				whole = at
			}
			return now
		}
		m, ok := now.(map[string]any)
		if !ok {
			return now
		}
		if changes, ok := m["change_by_name"].([]any); ok {
			items, _ := base.([]any)
			items = slices.Clone(items)
			for _, c := range changes {
				change, _ := c.(map[string]any)
				i := slices.IndexFunc(items, func(it any) bool { x, _ := it.(map[string]any); return x["name"] == change["name"] })
				if i < 0 {
					return now
				}
				items[i] = over(items[i].(map[string]any), change)
			}
			return items
		}
		b, _ := base.(map[string]any)
		w, _ := was.(map[string]any)
		for k := range m {
			m[k] = walk(at+"."+k, b[k], w[k], m[k])
		}
		return m
	}
	out, _ := yaml.Marshal(walk("", parse(base), parse(was), parse(now)))
	return string(out), strings.TrimPrefix(whole, ".")
}

// oneRuleMoved is what differs between a setting as it was and as it is now on
// a sensitivity, beyond one rule's table being the sensitivity's copy of it (""
// nothing). Both ways: a value changed or added, and one lost. base is the
// setting in the file the sensitivity extends: of a block it writes only what
// differs from that, of a list of named items too (listsByName427). A rule left as the base has it can be
// written from_base, for its sex.
func oneRuleMoved(base, was, now map[string]string) string {
	list := ""
	for k, v := range was {
		if strings.HasPrefix(v, "act427_r") {
			list = k[:strings.LastIndex(k, "[")]
		}
	}
	if list == "" {
		return "no rules to compare"
	}
	var wrong []string
	in := func(k string) bool { return strings.HasPrefix(k, list+"[") }
	for _, k := range slices.Sorted(maps.Keys(now)) {
		if !in(k) && was[k] != now[k] {
			wrong = append(wrong, k+": "+was[k]+" → "+now[k])
		}
	}
	for _, k := range slices.Sorted(maps.Keys(was)) {
		if _, ok := now[k]; ok || in(k) {
			continue
		}
		at, _, listed := strings.Cut(k, "[")
		whole := listed && slices.ContainsFunc(slices.Collect(maps.Keys(now)), func(x string) bool { return strings.HasPrefix(x, at+"[") })
		if whole || base[k] != was[k] {
			wrong = append(wrong, k+": "+was[k]+" lost")
		}
	}
	// The rules, each by what it holds beside its table.
	rules := func(m map[string]string) (out []map[string]string) {
		at := map[int]map[string]string{}
		for k, v := range m {
			if !in(k) {
				continue
			}
			n, rest, _ := strings.Cut(k[len(list)+1:], "]")
			i, _ := strconv.Atoi(n)
			if at[i] == nil {
				at[i] = map[string]string{}
			}
			if strings.HasPrefix(v, "act427_r") {
				rest = "table"
			}
			at[i][rest] = v
		}
		for _, i := range slices.Sorted(maps.Keys(at)) {
			out = append(out, at[i])
		}
		return out
	}
	copies := 0
	left := rules(now)
	for _, r := range rules(was) {
		stem := strings.TrimSuffix(r["table"], ".csv")
		i := slices.IndexFunc(left, func(x map[string]string) bool {
			if !(x["table"] == r["table"] || strings.HasPrefix(x["table"], stem+"_") && strings.Contains(x["table"], "_act427r")) || len(x) != len(r) {
				return false
			}
			for k, v := range r {
				if k != "table" && x[k] != v {
					return false
				}
			}
			return true
		})
		if i >= 0 {
			if left[i]["table"] != r["table"] {
				copies++
			}
			left = slices.Delete(slices.Clone(left), i, i+1)
			continue
		}
		if !slices.ContainsFunc(left, func(x map[string]string) bool { return x[".from_base"] != "" && x[".sex"] == r[".sex"] }) {
			wrong = append(wrong, fmt.Sprintf("the rule %v lost", r))
		}
	}
	for _, x := range left {
		if x[".from_base"] == "" {
			wrong = append(wrong, fmt.Sprintf("the rule %v added", x))
		}
	}
	if copies != 1 || len(wrong) > 0 {
		return fmt.Sprintf("%d rules on a copy, and %v", copies, wrong)
	}
	return ""
}

// baseRules427 opens the arrow of the base's last rule on a sensitivity,
// changes it there and saves: the base's files are as they were, and the
// sensitivity has the same rules, that one on its own copy. "" when so.
func (e *env) baseRules427(base, body, page, key, typed string) string {
	e.t.Helper()
	sens := filepath.Join(e.td, "sens", "act427r.yaml")
	was, sensWas := e.readFile(base), e.readFile("sens/act427r.yaml")
	writeTo(e.t, filepath.Join(e.td, base), body)
	defer func() {
		writeTo(e.t, filepath.Join(e.td, base), was)
		writeTo(e.t, sens, sensWas)
		os.RemoveAll(filepath.Join(e.td, "sens", "tables"))
		e.again427()
	}()
	e.again427()
	had := moreFiles(e.td)
	e.walkRoute(page)
	e.quietPage()
	e.unfold427()
	var went string
	e.js(`(async () => { const a = `+arrows427+`.at(-1); if (!a) return "none"; a.click();
		const ready = async () => { for (let i = 0; i < 150 && !document.querySelector(".ktablepage table.tsheet, .ktablepage [data-table-err]"); i++) await new Promise((r) => setTimeout(r, 20)); };
		await ready(); const c = document.querySelector("[data-sens-copy]"); if (!c) return "read only"; c.click();
		for (let i = 0; i < 150 && document.querySelector("[data-sens-copy]"); i++) await new Promise((r) => setTimeout(r, 20));
		await ready(); const x = [...document.querySelectorAll(".ktablepage table.tsheet input[data-row][data-col]:not([data-index-cell])")].find((x) => x.getClientRects().length && !x.readOnly);
		return x ? "[data-row='" + x.dataset.row + "'][data-col='" + x.dataset.col + "']" : "no cell: " + location.hash + document.querySelector(".ktablepage")?.innerText.slice(0, 300); })()`, &went)
	if went == "none" {
		return ""
	}
	if !strings.HasPrefix(went, "[data-row") {
		return went
	}
	e.typeIn(".ktablepage table.tsheet input"+went+":not([data-index-cell])", typed)
	if msg := e.isSave(); msg != "" {
		return "Save: " + msg
	}
	now := moreFiles(e.td)
	for p, b := range had {
		if now[p] != b && filepath.ToSlash(p) != "sens/act427r.yaml" {
			return "changed " + p
		}
	}
	top := ruleSteps.FindString(key)
	got := now[filepath.FromSlash("sens/act427r.yaml")]
	if _, err := assumptions.LoadBasis(sens); err != nil && !strings.Contains(err.Error(), "give projection.scenarios") {
		return "the sensitivity does not load: " + err.Error() + "\n" + got
	}
	runs, whole := listsByName427(body, sensWas, got)
	if whole != "" {
		return whole + " is copied whole\n" + got
	}
	if d := oneRuleMoved(leaves427(body, top), leaves427(body, top), leaves427(runs, top)); d != "" {
		return d + "\n" + got
	}
	return ""
}

// tildes427 is v with each rule that is a blank list alone, {value: []}, blank.
func tildes427(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if l, ok := x["value"].([]any); ok && len(l) == 0 && len(x) == 1 {
			return map[string]any{"value": nil}
		}
		for k := range x {
			x[k] = tildes427(x[k])
		}
	case []any:
		for i := range x {
			x[i] = tildes427(x[i])
		}
	}
	return v
}

// tryRules opens page with body as the line's file (or a sensitivity's over
// it), and edits each rule's table by its arrow.
func (e *env) tryRules(line, base, body, page, key, form string, n int, sens bool) (string, int) {
	t := e.t
	t.Helper()
	baseWas := e.readFile(base)
	e.ruleTables(baseWas, key)
	typed, skipped := e.typed427(body, key)
	file, own := base, "act427_r"
	if sens {
		// The base's rules, seen on a sensitivity: read only, and nothing there
		// writes over them.
		if said := e.baseRules427(base, body, page, key, typed); said != "" {
			t.Errorf("%s › %s by %d rules of the base: %s", page, key, n, said)
		}
		// The sensitivity's own: the setting as body has it, in its folder.
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatal(err)
		}
		top := ruleSteps.FindString(key)
		// (A rule's blank list is written ~: a sensitivity saved untouched writes
		// [] so, TestBlankListOnASensitivityIsWrittenTilde.)
		raw, _ := yaml.Marshal(map[string]any{top: tildes427(doc[top])})
		raw = []byte(strings.ReplaceAll(string(raw), "value: null\n", "value: ~\n"))
		body = "format_version: 2\nextends: ../" + base + "\n" + regexp.MustCompile(`[\w./]+\.csv`).ReplaceAllStringFunc(string(raw), func(p string) string {
			if strings.HasPrefix(p, own) {
				return p
			}
			return "../" + p
		})
		file, own = "sens/act427r.yaml", "sens/act427_r"
		for i := 1; i <= 3; i++ {
			f := fmt.Sprintf("act427_r%d.csv", i)
			writeTo(t, filepath.Join(e.td, "sens", f), e.readFile(f))
		}
	}
	was := e.readFile(file)
	put := func(b string) { writeTo(t, filepath.Join(e.td, file), b) }
	put(body)
	defer func() {
		put(was)
		e.again427()
	}()
	e.again427()
	e.walkRoute(page)
	e.quietPage()
	e.unfold427()
	where := fmt.Sprintf("%s › %s by %d rules", page, key, n)
	// The page saves as it is, the file's text unchanged.
	inner := false
	if msg := e.isSave(); msg != "" {
		// Rules inside a block, which no page writes (Varies by… on a part
		// varies the whole block): the save is refused, nothing written
		// (ACT-444, of files written by hand).
		if strings.Contains(msg, "is not supported") && e.readFile(file) == body {
			return "does not go with the fixture's other settings", 0
		}
		if inner = strings.HasSuffix(form, "the part, a number") && strings.Contains(msg, "is not a number"); !inner || e.readFile(file) != body {
			t.Errorf("%s: an untouched save is refused: %.300s", where, msg)
		}
	} else if got := e.readFile(file); got != body {
		t.Errorf("%s: an untouched save changed the file:\n%s\nwas\n%s", where, got, body)
		put(body)
	}
	var count int
	e.js(arrows427+`.length`, &count)
	if inner {
		return fmt.Sprintf("refused untouched, written by hand (ACT-444); %d arrows", count), 0
	}
	if count == 0 {
		return "no arrow", 0
	}
	hit := map[string]bool{}
	for i := range count {
		had := moreFiles(e.td)
		e.walkRoute(page)
		e.quietPage()
		e.unfold427()
		var href string
		e.js(`(() => { const a = `+arrows427+`[`+strconv.Itoa(i)+`]; if (!a) return ""; const h = a.getAttribute("href"); a.click(); return h; })()`, &href)
		if href == "" {
			t.Errorf("%s: arrow %d went away: %.600s\n%s", where, i+1, e.textOfSel("#main"), e.readFile(file))
			continue
		}
		var cell string
		e.js(`(async () => { for (let i = 0; i < 150 && !document.querySelector(".ktablepage table.tsheet, .ktablepage [data-table-err]"); i++) await new Promise((r) => setTimeout(r, 20));
			const c = [...document.querySelectorAll(".ktablepage table.tsheet input[data-row][data-col]:not([data-index-cell])")].find((x) => x.getClientRects().length && !x.readOnly); return c ? "[data-row='" + c.dataset.row + "'][data-col='" + c.dataset.col + "']" : ""; })()`, &cell)
		if cell == "" {
			t.Errorf("%s: arrow %d leads to %s, with no cell to type in: %q", where, i+1, href, e.textOfSel(".ktablepage"))
			continue
		}
		e.typeIn(".ktablepage table.tsheet input"+cell+":not([data-index-cell])", typed)
		if msg := e.isSave(); msg != "" {
			t.Errorf("%s: arrow %d, Save: %.200s", where, i+1, msg)
		}
		var wrote []string
		now := moreFiles(e.td)
		for p, b := range now {
			if had[p] != b {
				wrote = append(wrote, p)
			}
		}
		if sens && len(wrote) == 2 { // its own copy, the rule on it
			top, wasText, nowText := ruleSteps.FindString(key), had[filepath.FromSlash(file)], now[filepath.FromSlash(file)]
			runs, whole := listsByName427(baseWas, wasText, nowText)
			if whole != "" {
				t.Errorf("%s: arrow %d (%s): %s is still whole\n%s", where, i+1, href, whole, nowText)
			}
			if d := oneRuleMoved(leaves427(baseWas, top), leaves427(wasText, top), leaves427(runs, top)); d != "" {
				t.Errorf("%s: arrow %d (%s): %s\n%s", where, i+1, href, d, now[filepath.FromSlash(file)])
			}
			hit[href] = true
			put(body)
			e.again427()
			continue
		}
		if len(wrote) != 1 || !strings.HasPrefix(filepath.ToSlash(wrote[0]), own) || len(now) != len(had) {
			t.Errorf("%s: arrow %d (%s) wrote %v, not its own table alone", where, i+1, href, wrote)
			put(body)
			continue
		}
		hit[wrote[0]] = true
	}
	if len(hit) != count {
		t.Errorf("%s: %d arrows wrote %d tables", where, count, len(hit))
	}
	return fmt.Sprintf("%d arrows, each its own table%s", len(hit), skipped), count
}

// A rule's own table by its arrow, on two products and a sensitivity: the walk
// of TestRuleTableDoorsKeepTheRest (sweep tag, every input) on the riders' and
// the expenses' numbers and tables, by two and three rules, the first and the
// last item.
func TestRuleTableArrows(t *testing.T) {
	var tried sync.Map
	for _, c := range []struct {
		name, only string
		arrows     int
	}{
		{"rterm", `^riders\[\]\.(claim_rate\.table|commission_pct_of_premium)$`, 15},
		{"endowment", `^expenses\.items\[\]\.rate$`, 7},
		{"rterm+", `^riders\[\]\.(claim_rate\.table|commission_pct_of_premium)$`, 15},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, n := walkRuleDoors(t, c.name, &tried, regexp.MustCompile(c.only)); n < c.arrows {
				t.Errorf("%d arrows, want at least %d", n, c.arrows)
			}
		})
	}
}

// A sensitivity saved untouched writes a rule's blank list, [], as ~, the same
// numbers: the one change of an untouched save the walk knows. (Since ACT-426,
// KeptRules in docapi.go; seen on feature/0.3.1 at 4fc2bb155, without ACT-427.)
func TestBlankListOnASensitivityIsWrittenTilde(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	const base, head = "liability_assumptions_endowment.yaml", "format_version: 2\nextends: ../liability_assumptions_endowment.yaml\nlapse:\n  skew_by_policy_year:\n    - {plan: MB20, value: [0, 0.5]}\n"
	e.writeTable("sens/act427b.yaml", head+"    - {value: []}\n")
	e.addSens("act427b", "endowment", filepath.Join(e.td, "sens", "act427b.yaml"))
	before := e.act427Numbers("endowment", base, "sens/act427b.yaml")
	e.open(sensRoute("act427b", "endowment", "lapse"))
	e.quietPage()
	for range 2 {
		if msg := e.isSave(); msg != "" {
			t.Fatalf("Save: %s", msg)
		}
		if got := e.readFile("sens/act427b.yaml"); got != head+"    - {value: ~}\n" {
			t.Fatalf("saved untouched:\n%s", got)
		}
	}
	act258Same(t, "the blank list as ~", before, e.act427Numbers("endowment", base, "sens/act427b.yaml"))
}
