//go:build e2e

package e2e

// Putting a named item's field back as it opened, whatever it opened on:
// its Default or value, Base on a sensitivity, and also rules (re-entered
// through the rules editor) and a list by policy year (typed back on its
// table page). The original is read from the file as it opened.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// itemPathOf is the place in its file of the item page p's item: the
// list and its index (commissions.items[0], riders[1], treaties[n]) or a
// block (an income rider's glwb).
func (e *env) itemPathOf(p isPage) string {
	e.t.Helper()
	n := func(r string) string { return r[strings.LastIndex(r, "/")+1:] }
	switch {
	case strings.HasPrefix(p.route, "commissions/"):
		return "commissions.items[" + n(p.route) + "]"
	case strings.HasPrefix(p.route, "expenses/"):
		return "expenses.items[" + n(p.route) + "]"
	case strings.HasPrefix(p.route, "riders/") && p.scope == ".kincome":
		if p.line == "fdag" {
			return "account_value.contract.glwb"
		}
		return "fixed_indexed_annuity.contract.glwb"
	case strings.HasPrefix(p.route, "riders/"):
		return "riders[" + n(p.route) + "]"
	case strings.HasPrefix(p.route, "strategies/"), strings.HasPrefix(p.route, "fixed/"):
		return "fixed_indexed_annuity.strategies[" + n(p.route) + "]"
	case p.route == "fixed":
		return "fixed_indexed_annuity.strategies[11]"
	case strings.HasPrefix(p.route, "treaty:"):
		name := strings.TrimPrefix(p.route, "treaty:")
		var doc map[string]any
		raw, _ := os.ReadFile(filepath.Join(e.td, p.file))
		yaml.Unmarshal(raw, &doc)
		ts, _ := doc["treaties"].([]any)
		for i, x := range ts {
			if m, _ := x.(map[string]any); m != nil && m["name"] == name {
				return fmt.Sprintf("treaties[%d]", i)
			}
		}
	}
	e.t.Fatalf("no item place for %s %s", p.line, p.route)
	return ""
}

// fieldPathOf is the place in its file of the field key of page p: the
// item's (itemPathOf) key, but for the fixed account's allocation, a
// share by strategy name in the product's default premium allocation.
func (e *env) fieldPathOf(p isPage, key string) string {
	e.t.Helper()
	if key == "default_premium_allocation" {
		name := map[string]string{"fixed": "FIXED", "fixed/12": "FIXED_MKT"}[p.route]
		return "fixed_indexed_annuity.default_premium_allocation." + name
	}
	return e.itemPathOf(p) + "." + key
}

var pathPart = regexp.MustCompile(`^([^\[]+)(?:\[(\d+)\])?$`)

// yamlAt is the value at a dotted path (a part name[i] an item of a list)
// in a decoded YAML document, and whether it is there.
func yamlAt(doc any, path string) (any, bool) {
	cur := doc
	for _, part := range strings.Split(path, ".") {
		m := pathPart.FindStringSubmatch(part)
		if m == nil {
			return nil, false
		}
		mp, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mp[m[1]]; !ok {
			return nil, false
		}
		if m[2] != "" {
			i, _ := strconv.Atoi(m[2])
			l, ok := cur.([]any)
			if !ok || i >= len(l) {
				return nil, false
			}
			cur = l[i]
		}
	}
	return cur, true
}

// fileField is the item field key of page p as the file name holds it
// (decoded YAML), and whether it gives one.
func (e *env) fileField(name string, p isPage, key string) (any, bool) {
	e.t.Helper()
	raw, err := os.ReadFile(filepath.Join(e.td, name))
	if err != nil {
		return nil, false
	}
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil {
		return nil, false
	}
	path := e.fieldPathOf(p, key)
	if v, ok := yamlAt(doc, path); ok {
		return v, true
	}
	return e.namedField(doc, p, path)
}

// mergedField is an item's field as a sensitivity's file runs: over the
// product, its rows left on Base the product's.
func (e *env) mergedField(rel string, p isPage, key string) any {
	e.t.Helper()
	doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(e.td, rel), assumptions.Options(nil))
	if err != nil {
		e.t.Fatal(err)
	}
	text, _ := doc.Canonical()
	var all map[string]any
	if err := yaml.Unmarshal(text, &all); err != nil {
		e.t.Fatal(err)
	}
	v, _ := yamlAt(all, e.fieldPathOf(p, key))
	return v
}

// namedField is an item's field a sensitivity gives by name
// (change_by_name): the item the base has at that place, found in the
// sensitivity's changes by its name.
func (e *env) namedField(doc map[string]any, p isPage, path string) (any, bool) {
	m := regexp.MustCompile(`^(.+)\[(\d+)\]\.(.+)$`).FindStringSubmatch(path)
	if m == nil {
		return nil, false
	}
	repl, ok := yamlAt(doc, m[1]+".change_by_name")
	items, _ := repl.([]any)
	if !ok || len(items) == 0 {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(e.td, p.file))
	var base map[string]any
	if err != nil || yaml.Unmarshal(raw, &base) != nil {
		return nil, false
	}
	name, ok := yamlAt(base, m[1]+"["+m[2]+"].name")
	if !ok {
		return nil, false
	}
	for _, it := range items {
		if item, _ := it.(map[string]any); item != nil && fmt.Sprint(item["name"]) == fmt.Sprint(name) {
			return yamlAt(item, m[3])
		}
	}
	return nil, false
}

// origField is the field as the page opened it: the page's own file's
// (a sensitivity's, when it gives it), else the base's.
func (e *env) origField(p isPage, sens bool, key string) any {
	e.t.Helper()
	if sens {
		if v, ok := e.fileField("sens/is_"+p.line+".yaml", p, key); ok {
			return v
		}
	}
	v, _ := e.fileField(p.file, p, key)
	return v
}

// hasBase reports whether the field in row sel offers Base (a
// sensitivity's field drawn in sensitivity mode).
func (e *env) hasBase(sel string) bool {
	return slices.ContainsFunc(e.sensMenu(sel), func(x string) bool { return strings.HasPrefix(x, "Base") })
}

// isCanRestore reports whether the field can be put back as it opened
// from the page (isRestore): Base on a sensitivity where it offers it;
// else its Default, its value, its list by policy year or its rules.
func (e *env) isCanRestore(p isPage, sel string, sens bool, origSrc string, orig any) bool {
	e.t.Helper()
	if sens && e.hasBase(sel) {
		return true
	}
	if origSrc == "Default" || origSrc == "Value" {
		return true
	}
	o, _ := orig.([]any)
	return len(o) > 0
}

// isRestore puts the field in row sel back as it opened (isCanRestore):
// Base; Default; its value typed again; its list typed back on its table
// page; its rules entered again in the rules editor.
func (e *env) isRestore(p isPage, sel string, sens bool, origSrc, origText string, orig any, key string) {
	e.t.Helper()
	if sens && e.hasBase(sel) {
		e.srcPick(sel, "base")
		e.dialogNext("Back to the base?")
		e.wait(`!document.querySelector("dialog[open]")`)
		return
	}
	switch origSrc {
	case "Default":
		e.srcPick(sel, "default")
		return
	case "Value":
		e.srcPick(sel, "default")
		e.srcPick(sel, "value")
		e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied] input") + `)`)
		e.typeIn(sel+" [data-varied] input", origText)
		return
	}
	o, _ := orig.([]any)
	if len(o) == 0 {
		e.t.Fatal("nothing to put back")
	}
	if _, rules := o[0].(map[string]any); rules {
		e.srcRulesExact(sel, o)
		return
	}
	// A list by policy year: Default, then the list typed on its page.
	var xs []string
	for _, x := range o {
		xs = append(xs, numText(x))
	}
	tk := ""
	e.js(fieldBox(sel)+`?.dataset.tableKey || ""`, &tk)
	switch {
	case strings.HasPrefix(p.route, "treaty:"):
		// A treaty's table page is under the treaty's own route, by the
		// key's name in the treaty.
		var hash string
		e.js(`location.hash.split("?")[0]`, &hash)
		e.listTypedAt(hash, key, strings.Join(xs, ", "))
		return
	case tk == "":
		tk = e.fieldPathOf(p, key)
	}
	e.listTyped(sel, tk, strings.Join(xs, ", "))
}

// listTyped types a list by policy year into the field in row sel (its
// table page's key) as pasteList does (a new table on its page, a row per
// year, saved, back on the item's page), on a product's page or a
// sensitivity's.
func (e *env) listTyped(sel, key, list string) {
	e.t.Helper()
	var hash string
	e.js(`location.hash.split("?")[0]`, &hash)
	// The table page: under the product's route, or the sensitivity's.
	parts := strings.Split(hash, "/")
	at := strings.Join(parts[:4], "/")
	if strings.HasPrefix(hash, "#/sensitivity/") {
		at = strings.Join(parts[:6], "/")
	}
	e.listTypedAt(at, key, list)
}

// listTypedAt is listTyped on the table page at route at (#/…) of key.
func (e *env) listTypedAt(at, key, list string) {
	e.t.Helper()
	var hash string
	e.js(`location.hash.split("?")[0]`, &hash)
	e.js(`(location.hash = `+jsString(at+"/table:"+key+"?new=1")+`, true)`, nil)
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	var axis string
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const key = document.querySelector("[data-table-page-of]").dataset.tablePageOf;
		return (await api.tableInput(key, "")).list_index || "";
	})()`, &axis)
	if axis == "" {
		e.t.Fatalf("the table page of %s has no inline list axis", key)
	}
	e.typeIn("[data-shape-rows]", axis)
	for i, x := range strings.Split(list, ",") {
		if i > 0 {
			e.clickSel("[data-row-add]")
			e.wait(fmt.Sprintf(`document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === %d`, i+1))
		}
		e.typeIn(fmt.Sprintf(`[data-table-page-of] input[data-row='%d'][data-col='0']`, i), strings.TrimSpace(x))
	}
	e.save()
	e.wait(`!location.hash.includes("?new=1")`)
	e.js(`(location.hash = `+jsString(hash)+`, true)`, nil)
	e.wait(`!document.querySelector("[data-table-page-of]")`)
}

// numText is a decoded YAML number as typed.
func numText(x any) string {
	switch v := x.(type) {
	case []any:
		if len(v) == 1 {
			return numText(v[0])
		}
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case uint64:
		return strconv.FormatUint(v, 10)
	case int64:
		return strconv.FormatInt(v, 10)
	}
	return fmt.Sprint(x)
}

// srcRulesExact enters rules (decoded YAML, rules on one field and a last
// one for any other; a value one number or a one-year list) through the
// rules editor: one value first, Varies by… › More than one field…, the
// field ticked (a row per value of the file and one for everyone else),
// the rows the rules do not give removed, each value typed.
func (e *env) srcRulesExact(sel string, rules []any) {
	e.t.Helper()
	dim := ""
	var conds, vals []string // in the rules' order; a last cond "" for any other
	for _, r := range rules {
		m := r.(map[string]any)
		cond := ""
		for k := range m {
			if k != "value" {
				cond = k
			}
		}
		key := ""
		if cond != "" {
			dim, key = cond, numText(m[cond])
		}
		conds, vals = append(conds, key), append(vals, numText(m["value"]))
	}
	if dim == "" {
		e.t.Fatalf("rules with no field: %v", rules)
	}
	e.srcValueFirst(sel, vals[len(vals)-1])
	e.srcPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="more"]')`)
	e.clickSel(`.kmenu button[data-value="more"]`)
	e.wait(fieldBox(sel) + `?.dataset.view === "rules"`)
	e.clickSel(sel + " .varyby")
	e.wait(`!!document.querySelector(` + jsString(sel+` .vpanel input[data-dim="`+dim+`"]`) + `)`)
	e.clickSel(sel + ` .vpanel input[data-dim="` + dim + `"]`)
	e.wait(`!!document.querySelector(` + jsString(sel+` table.rules`) + `)`)
	// As many rules as the original, each its condition and value.
	var ok string
	e.js(`(async () => {
		const box = `+fieldBox(sel)+`, conds = `+jsonStrings(conds)+`, vals = `+jsonStrings(vals)+`;
		const sleep = () => new Promise((r) => setTimeout(r, 30));
		const rows = () => [...box.querySelectorAll("table.rules tr")].slice(1);
		for (let n = 0; n < 40 && rows().length < conds.length; n++) { [...box.querySelectorAll("button")].find((b) => b.textContent === "+ rule").click(); await sleep(); }
		for (let n = 0; n < 40 && rows().length > conds.length; n++) { rows().pop().querySelector('button[aria-label="remove rule"]').click(); await sleep(); }
		if (rows().length !== conds.length) return "rules " + rows().length;
		const set = (el, v) => { el.value = v; el.dispatchEvent(new Event("input")); el.dispatchEvent(new Event("change")); };
		for (let i = 0; i < conds.length; i++) {
			const tds = rows()[i].querySelectorAll("td");
			const c = tds[0].querySelector("select, input");
			if (!c) return "no condition in rule " + i;
			set(c, conds[i]);
			await sleep();
			const v = rows()[i].querySelectorAll("td")[tds.length - 2].querySelector("input");
			if (!v) return "no value in rule " + i;
			set(v, vals[i]);
			await sleep();
		}
		return ""; })()`, &ok)
	if ok != "" {
		e.t.Fatalf("could not enter the rules: %s", ok)
	}
}

func jsonStrings(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = jsString(x)
	}
	return "[" + strings.Join(q, ",") + "]"
}
