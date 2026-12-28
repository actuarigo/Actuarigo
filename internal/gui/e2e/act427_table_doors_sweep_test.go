//go:build e2e && sweep

package e2e

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// sectionOn turns on the page's own switch, and no other: a switch inside a
// section can replace another input (UL's load split at target).
func (e *env) sectionOn() {
	e.t.Helper()
	e.js(`(async () => { for (let i = 0; i < 5; i++) { const s = document.querySelector("#main [data-master] .switch input:not(:checked)"); if (!s) break; s.click(); await new Promise(r => setTimeout(r, 60)); } return true; })()`, nil)
	e.quietPage()
	e.cards427()
}

// noTable427 are the inputs whose source menu has no Table where the walk
// meets them: a text or a date, and on a sensitivity an input its base leaves
// to the in-force file.
var noTable427 = regexp.MustCompile(`^(basis_name|discount_rate|mortality\.toward\.\w+|premium\.pct_by_policy_year)$`)

var extends427 = regexp.MustCompile(`(?m)^extends: *(\S+)`)

// Every table page an input of the products leads to, by New table… and then
// by the arrow: a value typed and saved there changes only that input, or the
// save is refused and leaves the files as they were (ACT-427). On products
// and on a sensitivity over each. ACT427_LINES names lines (rterm, rterm+ the
// sensitivity); ACT427_REPORT a file for the inputs walked.
func TestTableDoorsKeepTheRest(t *testing.T) {
	lines := []string{"endowment", "fia", "fiag", "fdag", "rpre", "rterm", "rwl", "ul", "ulsg", "iul", "iswl", "spia", "fda"}
	all := slices.Clone(lines)
	for _, l := range lines {
		all = append(all, l+"+")
	}
	if s := os.Getenv("ACT427_LINES"); s != "" {
		all = strings.Split(s, ",")
	}
	report := make([][]string, len(all))
	var tried sync.Map
	t.Run("walk", func(t *testing.T) {
		for i, name := range all {
			t.Run(name, func(t *testing.T) { report[i] = walkDoors(t, name, &tried) })
		}
	})
	if n := len(slices.Concat(report...)); os.Getenv("ACT427_LINES") == "" && n < 750 { // (787 on 2026-12-24)
		t.Errorf("the walk tried %d table pages", n)
	}
	if p := os.Getenv("ACT427_REPORT"); p != "" {
		os.WriteFile(p, []byte(strings.Join(slices.Concat(report...), "\n")+"\n"), 0o644)
	}
}

func walkDoors(t *testing.T, name string, tried *sync.Map) (report []string) {
	line, sens := strings.CutSuffix(name, "+")
	_, items := itemSrcBases[line]
	var e *env
	var file, root string
	fresh := func() {
		if items {
			e = newItemSrcEnv(t)
		} else {
			e = newEnvWith(t, featuresProjection)
		}
		file, root = e.lineFile(line), "/product/"+line
		if sens {
			base := file
			file, root = "sens/act427.yaml", sensRoute("act427", line, "")
			if err := os.WriteFile(filepath.Join(e.td, file), []byte("format_version: 2\nextends: ../"+base+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			e.addSens("act427", line, filepath.Join(e.td, file))
		}
		e.open(root + "/mortality")
	}
	fresh()
	todo, seen := []string{root + "/mortality"}, map[string]bool{}
	group := cmp.Or(sameProduct[line], line)
	if sens {
		group = "a sensitivity"
	}
	steps := 0
	for i := 0; i < len(todo); i++ {
		page := todo[i]
		if seen[page] || !strings.HasPrefix(page, root+"/") || strings.Contains(page, "table:") || strings.Contains(page, "new_sales") || strings.Contains(page, "/reinsurance") {
			continue
		}
		seen[page] = true
		e.walkRoute(page)
		e.sectionOn()
		var links, doors []string
		e.js(`[...new Set([...document.querySelectorAll('#rail a[href^="#"], #main a[href^="#"]')].map(a => a.getAttribute("href").slice(1).split("?")[0]))]`, &links)
		todo = append(todo, links...)
		e.js(doorsJS, &doors)
		for _, d := range doors {
			at, key, _ := strings.Cut(d, " ")
			// The first item of each list and one after it, one place of each key.
			place := itemPlaces.ReplaceAllStringFunc(key, func(i string) string {
				if i == "[0]" {
					return i
				}
				return "[later]"
			})
			if _, done := tried.LoadOrStore(group+" "+place, true); done {
				continue
			}
			if steps++; steps%12 == 0 {
				fresh()
			}
			said := e.tryDoor(page, at, key, file)
			report = append(report, name+" | "+strings.TrimPrefix(page, root+"/")+" | "+key+" | "+said)
		}
	}
	e.noErrors(name)
	t.Logf("%s: %d pages, %d table pages", name, len(seen), len(report))
	if len(seen) < 5 {
		t.Errorf("the walk opened %d pages", len(seen))
	}
	return report
}

// changes427 is a place in an entry of a sensitivity's changes to a list's
// named items: the list, the entry, and the field with a dot before it.
var changes427 = regexp.MustCompile(`^\.(.+)\.change_by_name\[(\d+)\](.*)$`)

// byPlace427 are a file's values (values427) with each change by name at its
// item's place in the base's list, where the page and base have it, and the
// places written so. A name the base does not have stays where it is written.
func byPlace427(vals, base map[string]string) (out map[string]string, byName map[string]bool) {
	out, byName = map[string]string{}, map[string]bool{}
	for k, v := range vals {
		if m := changes427.FindStringSubmatch(k); m != nil {
			name := vals["."+m[1]+".change_by_name["+m[2]+"].name"]
			for i := 0; ; i++ {
				item := fmt.Sprintf(".%s[%d]", m[1], i)
				if was, ok := base[item+".name"]; !ok {
					break
				} else if was == name {
					k = item + m[3]
					byName[k] = true
					break
				}
			}
		}
		out[k] = v
	}
	return out, byName
}

// heldWith427 reports whether a change by name writes field k beside the
// input own: the item's name, or a field held with own: a number and what
// gives it its meaning (a commission's rate and charged_on). Any other field
// stays the base's, not copied.
func heldWith427(k, own string) bool {
	list, field, _ := strings.Cut(strings.TrimPrefix(own, "."), "[")
	_, field, _ = strings.Cut(field, "].")
	beside, ok := strings.CutPrefix(k, strings.TrimSuffix(own, field))
	if !ok || beside == "name" {
		return ok
	}
	in := func(x string, fields []string) bool {
		return slices.ContainsFunc(fields, func(f string) bool {
			return x == f || strings.HasPrefix(x, f+".") || strings.HasPrefix(x, f+"[")
		})
	}
	for number, keys := range assumptions.ItemKeys(list) {
		if held := append([]string{number}, keys.All()...); in(field, held) && in(beside, held) {
			return true
		}
	}
	return false
}

// blankBlock427 reports whether k is in the same block as the part own, and
// nothing of that block was in the file.
func blankBlock427(was map[string]string, k, own string) bool {
	i := strings.LastIndex(own, ".")
	if i <= 0 || !strings.HasPrefix(k, own[:i]+".") {
		return false
	}
	for x := range was {
		if strings.HasPrefix(x, own[:i]+".") {
			return false
		}
	}
	return true
}

// tryDoor puts input at of page on a new table of its own page, then edits it
// there by the arrow; the files are put back after.
func (e *env) tryDoor(page, at, key, file string) string {
	t := e.t
	t.Helper()
	e.walkRoute(page)
	e.sectionOn()
	text, had := e.readFile(file), e.act427Files()
	orig := text
	base := map[string]string{} // what the file has from those it extends
	for from := text; ; {
		m := extends427.FindStringSubmatch(from)
		if m == nil {
			break
		}
		from = e.readFile(filepath.Base(m[1]))
		for k, v := range e.values427(filepath.Base(m[1])) {
			if k = strings.ReplaceAll(k, "[0].value", ""); base[k] == "" {
				base[k] = v
			}
		}
	}
	var byName map[string]bool // the places a sensitivity changes by name
	values := func() map[string]string {
		// One rule for every policy ([0].value) is the setting's own place.
		var vals map[string]string
		vals, byName = byPlace427(e.values427(file), base)
		out := map[string]string{}
		for k, v := range vals {
			if v == "<nil>" || v == "none" {
				continue // left blank, either way it is written
			}
			out[strings.ReplaceAll(k, "[0].value", "")] = v
		}
		return out
	}
	was := values()
	restore := func() {
		os.WriteFile(filepath.Join(e.td, file), []byte(orig), 0o644)
		now := e.act427Files()
		for p := range now {
			if _, ok := had[p]; !ok {
				os.Remove(p)
			}
		}
		e.walkRoute("/projection")
		e.reload()
	}
	defer restore()
	// (The page's switch turned on writes its feature's own defaults: saved
	// first, they are not the table's doing.)
	var dirty bool
	if e.js(`import("./shell.js").then((m) => m.shell.dirty)`, &dirty); dirty {
		e.isSave()
		was, text = values(), e.readFile(file)
		e.quietPage()
		e.cards427() // (drawn again, closed)
	}
	var opened string
	e.js(`(async () => {
		const until = async (f) => { for (let i = 0; i < 300; i++) { const x = f(); if (x) return x; await new Promise(r => setTimeout(r, 20)); } return null; };
		const kit = await import("./kit.js"), all = `+act427Main+`;
		const n0 = kit.tableKeyOf(all[`+at+`] || document.body) === `+jsString(key)+` ? all[`+at+`] : all.find((n) => kit.tableKeyOf(n) === `+jsString(key)+`);
		if (!n0) return "no field; the page has " + all.map((n) => kit.tableKeyOf(n)).join(", ") + "; cards open " + document.querySelectorAll("#main .ibody").length;
		n0.querySelector(".src").click();
		const d = await until(() => document.querySelector(".kmenu:not(.kflyout)"));
		const b = d && d.querySelector("button[data-value=drawer]");
		if (!b || b.disabled) { document.querySelectorAll(".kmenu").forEach((m) => m.remove()); return "no table"; }
		b.click();
		if (!await until(() => document.querySelector(".kbrowser [data-place]"))) return "no drawer";
		const n = document.querySelector("[data-browser-new]");
		if (!n) { document.querySelectorAll(".kbrowser").forEach((x) => x.close ? x.close(null) : x.remove()); return "not offered"; }
		n.click();
		return await until(() => document.querySelector("[data-table-page-of] table.tsheet") && document.querySelector("[data-table-page-of]").dataset.tablePageOf) || "no page";
	})()`, &opened)
	if opened == "no table" && noTable427.MatchString(key) {
		return opened // its sources have no Table
	}
	if opened != key {
		t.Errorf("%s › %s: New table… opens %q", page, key, opened)
		return opened
	}
	if e.has("[data-table-page-of] [data-sens-copy]") {
		e.clickSel("[data-table-page-of] [data-sens-copy]")
		e.wait(`!document.querySelector("[data-sens-copy]") && !!document.querySelector("[data-table-page-of] table.tsheet")`)
	}
	where := page + " › " + key
	check := func(step string) bool {
		now := values()
		own := "." + key
		if strings.HasPrefix(own, ".cash_values[") {
			// (A rule's value; the first's, values() writes with no place.)
			own = strings.Replace(strings.Replace(own, "[0].", ".", 1), "].", "].value.", 1)
		}
		// A rate given as its number alone, a part of it set beside.
		alone := func(k string) bool { return k+".rate" == own || k+".floor" == own && now[k+".rate"] == was[k] }
		if strings.HasPrefix(file, "sens/") && strings.HasPrefix(key, "cash_values[") {
			own = ".cash_values" // (the rule alone, the base's others from_base)
		}
		mine := func(k string) bool { return k == own || strings.HasPrefix(k, own+".") || strings.HasPrefix(k, own+"[") }
		var moved []string
		for _, k := range slices.Sorted(maps.Keys(was)) {
			if x, ok := now[k]; !mine(k) && !alone(k) && (!ok || x != was[k]) {
				moved = append(moved, fmt.Sprintf("%s: %s → %s", k, was[k], x))
			}
		}
		set := false
		for k, x := range now {
			if y, ok := was[k]; mine(k) && (!ok || x != y) {
				set = true
			}
		}
		for k := range was {
			if _, ok := now[k]; mine(k) && !ok {
				set = true // a list made shorter
			}
		}
		// Nothing is added beside the part either, but the defaults of a block
		// that had no value (its page draws them; of an item changed by name,
		// a block the base's item has none in), and on a sensitivity the
		// rest of the base's block or list, as it is there (of an item it
		// changes by name, only what is held with the part).
		for _, k := range slices.Sorted(maps.Keys(now)) {
			if strings.HasSuffix(k, ".from_base") || strings.HasSuffix(k, ".rate") && alone(strings.TrimSuffix(k, ".rate")) {
				continue // a rule as the base has it; the rate alone, now with its floor
			}
			if _, ok := was[k]; ok || mine(k) || blankBlock427(was, k, own) && (!byName[k] || blankBlock427(base, k, own)) || base[k] == strings.TrimPrefix(now[k], "../") && (!byName[k] || heldWith427(k, own)) {
				continue
			}
			moved = append(moved, k+" added: "+now[k])
		}
		if !set {
			t.Errorf("%s: %s is not in the file, though Save said saved", where, step)
		}
		if len(moved) > 0 {
			t.Errorf("%s: %s changed the rest of the file: %v", where, step, moved)
			return false
		}
		return true
	}
	// A list by year or age is one once its rows are chosen.
	list := e.has("[data-table-format=list]")
	if list {
		rows := "policy_year"
		if strings.Contains(key, "_by_age") || strings.HasSuffix(key, "art_premium_per_1000") {
			rows = "attained_age"
		}
		e.typeIn("[data-table-page-of] select[data-shape-rows]", rows)
	}
	said, saved := "", false
	for _, x := range []string{"0.02", "2", "24", "70", "annual"} {
		e.typeIn(`[data-table-page-of] input[data-row='0'][data-col='0']`, x)
		if said = e.isSave(); said == "" {
			saved = true
			break
		}
		if e.readFile(file) != text {
			break // written, and what it lacks said
		}
	}
	if !saved && e.readFile(file) == text {
		var left []string
		for p := range e.act427Files() {
			if _, ok := had[p]; !ok {
				left = append(left, strings.TrimPrefix(p, e.td))
			}
		}
		return fmt.Sprintf("refused: %.90s; left %v", said, left)
	}
	check("a new table")
	if _, err := assumptions.LoadBasis(filepath.Join(e.td, file)); err != nil && (strings.Contains(err.Error(), "from_table") || strings.Contains(err.Error(), "not a block of keys") || strings.Contains(err.Error(), "unknown key")) {
		t.Errorf("%s: the file saved is refused: %v", where, err)
	}
	if e.readFile(file) == text {
		t.Errorf("%s: Save said saved and changed nothing in the file", where)
		return "nothing saved"
	}
	// The arrow, once the input names the table.
	e.walkRoute(page)
	e.quietPage()
	e.cards427()
	var again string
	e.js(`(async () => { const kit = await import("./kit.js"); const n = `+act427Main+`.find((n) => kit.tableKeyOf(n) === `+jsString(key)+`); if (!n) return "gone";
		const box = n.closest(".tsrc") || n, a = box.querySelector("a[data-table-page], a[data-table-open]"); if (!a) return "no arrow"; const h = a.getAttribute("href"); a.click(); return h; })()`, &again)
	if again == "no arrow" && list {
		return "New table saved; one value for every year has no arrow"
	}
	if !strings.HasPrefix(again, "#") {
		t.Errorf("%s: on its new table, the input has %s", where, again)
		return "New table saved; " + again
	}
	own := again == "#"+page+"/table" || strings.HasSuffix(key, "coi.table") && strings.HasSuffix(again, "/coi_table") ||
		strings.HasSuffix(key, "coi.guaranteed_table") && strings.HasSuffix(again, "/guaranteed_coi_table") || strings.HasSuffix(key, "dividends.scale.table") && strings.HasSuffix(again, "/scale_table") || strings.HasSuffix(key, "lapse.rates_table") && strings.HasSuffix(again, "/rates_table")
	if !strings.HasSuffix(strings.Split(again, "?")[0], "/table:"+key) && !own {
		t.Errorf("%s: the arrow leads to %s", where, again)
		return again
	}
	e.wait(`!!document.querySelector("[data-table-page-of] table.tsheet")`)
	before := e.readFile(file)
	e.typeIn(`[data-table-page-of] input[data-row='0'][data-col='0']`, "1")
	said = e.isSave()
	check("the arrow's table")
	// (A sensitivity's table is edited as its own copy, the input then naming it.)
	if !strings.HasPrefix(file, "sens/") && e.readFile(file) != before {
		t.Errorf("%s: a value typed in the input's own table changed the assumptions file", where)
	}
	return "both doors; " + said
}
