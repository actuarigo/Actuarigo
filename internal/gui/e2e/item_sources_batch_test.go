//go:build e2e

package e2e

// The replay's steps on every field of a page at once (fieldTrip's, field
// by field): each source set on every field, one save with the page's
// Save, the page reopened, every field checked. A page's thirty fields are
// then thirty checks of one save, not thirty saves: the whole sweep runs
// in the gate's time.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// fieldState is a field as the page opened it.
type fieldState struct {
	src, text string
	orig      any
	restore   bool
}

// pageFields are the page's fields' states as it opens.
func (e *env) pageFields(p isPage, sens bool, keys []string) map[string]fieldState {
	e.t.Helper()
	e.isOpen(p, sens)
	out := map[string]fieldState{}
	for _, key := range keys {
		sel := p.scope + ` [data-row="` + key + `"]`
		src, text := e.srcShown(sel)
		orig := e.origField(p, sens, key)
		out[key] = fieldState{src, text, orig, e.isCanRestore(p, sel, sens, src, orig)}
	}
	return out
}

// isList reports whether a field is put back as a list typed on its
// table page (a page of its own: one field at a time).
func isList(st fieldState) bool {
	o, ok := st.orig.([]any)
	if !ok || len(o) == 0 || st.src == "Value" || st.src == "Default" {
		return false
	}
	_, rules := o[0].(map[string]any)
	return !rules
}

// backWith are the page's other fields that Base picked for key puts back
// too (ACT-461: a number's settings that are not the product's, with the
// numbers given for them, a setting's own numbers, and on from each of
// those), read as the page shows them before the pick, from the settings
// the loader declares (assumptions.ItemKeys). No other field may move.
func (e *env) backWith(p isPage, key string, keys []string) []string {
	e.t.Helper()
	path := e.fieldPathOf(p, key)
	i := slices.IndexFunc(assumptions.NamedLists, func(l string) bool { return strings.HasPrefix(path, l+"[") || strings.HasPrefix(path, l+".") })
	if i < 0 {
		return nil
	}
	of := assumptions.ItemKeys(assumptions.NamedLists[i])
	found := map[string]bool{key: true}
	for next := []string{key}; len(next) > 0; next = next[1:] {
		at := next[0]
		for _, k := range keys {
			if found[k] || !slices.Contains(of[at].All(), k) && !slices.Contains(of[k].All(), at) {
				continue
			}
			if src, _ := e.srcShown(p.scope + ` [data-row="` + k + `"]`); src != "Base" {
				found[k] = true
				next = append(next, k)
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == key || !found[k] })
}

// restorePage puts back every field that can be (states), as isRestore:
// the fields restored on the page and saved, then each list on its table
// page (its own save). "" when every save was taken, else the page's
// message.
func (e *env) restorePage(p isPage, sens bool, own string, keys []string, states map[string]fieldState) string {
	e.t.Helper()
	e.isOpen(p, sens)
	n := 0
	back := map[string]string{} // fields put back with another, and which
	for _, key := range keys {
		st, sel := states[key], p.scope+` [data-row="`+key+`"]`
		if !st.restore || isList(st) && !(sens && e.hasBase(sel)) {
			continue
		}
		if with := back[key]; with != "" {
			// On Base already, so Base asks nothing.
			if src, text := e.srcShown(sel); src != "Base" {
				e.t.Errorf("%s shows %s %q, want Base: %s put back to Base takes it along", key, src, text, with)
			}
			continue
		}
		var along []string
		if sens && e.hasBase(sel) {
			along = e.backWith(p, key, keys)
		}
		e.isRestore(p, sel, sens, st.src, st.text, st.orig, key)
		for _, k := range along {
			back[k] = key
			if src, text := e.srcShown(p.scope + ` [data-row="` + k + `"]`); src != "Base" {
				e.t.Errorf("%s put back to Base left %s on %s %q", key, k, src, text)
			}
		}
		n++
	}
	if n > 0 {
		if msg := e.saveDocument(own); msg != "" {
			return msg
		}
	}
	for _, key := range keys {
		st := states[key]
		if !st.restore || !isList(st) {
			continue
		}
		e.isOpen(p, sens)
		sel := p.scope + ` [data-row="` + key + `"]`
		if sens && e.hasBase(sel) {
			continue
		}
		e.isRestore(p, sel, sens, st.src, st.text, st.orig, key)
		// A treaty list is saved by its table page. Verify the persisted
		// values before leaving it, without requesting a second save.
		if strings.HasPrefix(p.route, "treaty:") {
			if got := e.origField(p, sens, key); !reflect.DeepEqual(got, st.orig) {
				return fmt.Sprintf("%s on disk: %v, want %v", key, got, st.orig)
			}
			continue
		}
		if msg := e.saveDocument(own); msg != "" {
			return msg
		}
	}
	return ""
}

// pageTrip is fieldTrip on every field of page p at once.
func (e *env) pageTrip(p isPage, sens bool, keys []string, sources []string, obs func(key string) tripObs) {
	t := e.t
	t.Helper()
	own := filepath.Join(e.td, p.file)
	if sens {
		own = filepath.Join(e.td, "sens", "is_"+p.line+".yaml")
	}
	base := filepath.Join(e.td, p.file)
	baseStart, ownStart := readBytes(t, base), readBytes(t, own)
	defer func() {
		os.WriteFile(own, ownStart, 0o644)
		os.WriteFile(base, baseStart, 0o644)
	}()
	states := e.pageFields(p, sens, keys)
	failAll := func(what, why string) {
		for _, k := range keys {
			obs(k).fail(what, why)
		}
	}
	// The file as the app writes it: rules set on every field and put
	// back once.
	e.isOpen(p, sens)
	for _, key := range keys {
		if states[key].restore {
			e.srcSet(p.scope+` [data-row="`+key+`"]`, "rules3", srcKindOf(key))
		}
	}
	if msg := e.saveDocument(own); msg != "" {
		failAll("restore", "not saved: "+msg)
	} else if msg := e.restorePage(p, sens, own, keys, states); msg != "" {
		failAll("restore", "not saved: "+msg)
	}
	start := readBytes(t, own)
	for _, source := range sources {
		e.isOpen(p, sens)
		for _, key := range keys {
			obs(key).ran(source)
			e.srcSet(p.scope+` [data-row="`+key+`"]`, source, srcKindOf(key))
		}
		if msg := e.saveDocument(own); msg != "" {
			failAll(source, "not saved: "+msg)
			continue
		}
		if sens && !bytes.Equal(readBytes(t, base), baseStart) {
			failAll(source, "the save wrote the base file")
		}
		e.isOpen(p, sens)
		for _, key := range keys {
			if why := e.srcWant(p.scope+` [data-row="`+key+`"]`, source, srcKindOf(key)); why != "" {
				obs(key).fail(source, why)
			}
			// The fixed account's pivot seeds every list with the typed
			// rate, even when the box was drawn before it was typed. Where
			// the page offers Base, its rows open in place and each is
			// typed (srcRules): each rule holds its own row's rate.
			if (key == "declared_rate_by_policy_year" || key == "utilization_by_policy_year") && (source == "rules3" || source == "rules5") {
				rules, _ := e.origField(p, sens, key).([]any)
				if len(rules) == 0 {
					obs(key).fail(source, "the schedule rules are missing")
				}
				rows := sens && e.hasBase(p.scope+` [data-row="`+key+`"]`)
				if n := map[string]int{"rules3": 3, "rules5": 5}[source]; rows && len(rules) != n {
					obs(key).fail(source, fmt.Sprintf("%d schedule rules, want %d", len(rules), n))
				}
				for i, rule := range rules {
					want := srcOfList.vals[0]
					if rows {
						want = srcOfList.vals[min(i, len(srcOfList.vals)-1)]
					}
					row, _ := rule.(map[string]any)
					if numText(row["value"]) != want {
						obs(key).fail(source, fmt.Sprintf("declared rate in %v, want %s", rule, want))
					}
				}
			}
		}
	}
	for _, key := range keys {
		if st := states[key]; !st.restore {
			obs(key).notRun("opened on " + st.src + " (" + st.text + "), not a value to type back")
		} else {
			obs(key).restored()
		}
	}
	if msg := e.restorePage(p, sens, own, keys, states); msg != "" {
		failAll("restore", "not saved: "+msg)
	} else if got := readBytes(t, own); !bytes.Equal(got, start) {
		failAll("restore", "the file is not its starting bytes:\n"+strings.Join(lineDiff(start, got), "\n"))
	}
	if sens && !bytes.Equal(readBytes(t, base), baseStart) {
		failAll("restore", "the restore wrote the base file")
	}
}

// overBasePage runs, on every field of the sensitivity's page p at once,
// the cases over a base (overBaseCases: rules by sex with a row typed, one
// left on Base and one typed as the base; rules of five; a table; a
// column) over each of the base's forms (overBaseForms: rules, a table, a
// column): the base written with every field in the form, each case set
// on every field, one save, reopened, each field's reading checked and
// each policy's value from the saved files.
func (e *env) overBasePage(p isPage, keys []string, obs func(key string) tripObs) {
	t := e.t
	t.Helper()
	basePath := filepath.Join(e.td, p.file)
	sensPath := filepath.Join(e.td, "sens", "is_"+p.line+".yaml")
	baseStart, sensStart := readBytes(t, basePath), readBytes(t, sensPath)
	defer func() {
		os.WriteFile(basePath, baseStart, 0o644)
		os.WriteFile(sensPath, sensStart, 0o644)
	}()
	vector := func(key string) bool { return strings.HasSuffix(key, "_by_policy_year") }
	for _, form := range overBaseForms {
		os.WriteFile(basePath, baseStart, 0o644)
		os.WriteFile(sensPath, sensStart, 0o644)
		var held []string
		for _, key := range keys {
			if e.writeBaseField(p, key, baseFormOf(form, srcKindOf(key), vector(key))) {
				held = append(held, key)
			} else {
				obs(key).notRun("over a base on " + form + ": the field's place in the file is not a block")
			}
		}
		baseWritten := readBytes(t, basePath)
		e.isOpen(p, true)
		withBase := map[string]bool{}
		for _, key := range held {
			withBase[key] = e.hasBase(p.scope + ` [data-row="` + key + `"]`)
		}
		baseOf := func(v itemSrcValues, sex string) string {
			switch form {
			case "rules":
				if sex == "female" {
					return "v:" + v.vals[0]
				}
				return "v:" + v.vals[1]
			case "table":
				return "t:" + filepath.Join(e.td, v.table)
			}
			return "c:" + v.column
		}
		for _, c := range overBaseCases {
			what := "over a base on " + form + ": " + c
			var set []string
			for _, key := range held {
				switch {
				case vector(key) && c == "rules3 on base":
				case c == "rules3 on base" && !withBase[key]:
					obs(key).notRun(what + ": the page has no Base for this field")
				default:
					set = append(set, key)
				}
			}
			if len(set) == 0 {
				continue
			}
			os.WriteFile(sensPath, sensStart, 0o644)
			e.isOpen(p, true)
			want := map[string]map[[2]string]string{}
			for _, key := range set {
				sel := p.scope + ` [data-row="` + key + `"]`
				v := srcKindOf(key)
				obs(key).ran(what)
				if src, txt := e.srcShown(sel); withBase[key] && src != "Base" {
					obs(key).fail(what, fmt.Sprintf("opened as %s %q, not on Base", src, txt))
				}
				w := map[[2]string]string{}
				switch c {
				case "rules3 on base":
					e.overBaseRows(sel, form, v)
					for _, pb := range overBasePolicies {
						if pb[0] == "female" {
							w[pb] = "v:" + v.vals[3]
						} else {
							w[pb] = baseOf(v, "male")
						}
					}
				case "rules5":
					e.srcSet(sel, "rules5", v)
					if !vector(key) {
						for i, pb := range overBasePolicies {
							w[pb] = "v:" + v.vals[i]
						}
					}
				case "table":
					e.srcSet(sel, "table", v)
					for _, pb := range overBasePolicies {
						w[pb] = "t:" + filepath.Join(e.td, v.table)
					}
				case "column":
					e.srcSet(sel, "column", v)
					for _, pb := range overBasePolicies {
						w[pb] = "c:" + v.column
					}
				}
				want[key] = w
			}
			if msg := e.saveDocument(sensPath); msg != "" {
				for _, key := range set {
					obs(key).fail(what, "not saved: "+msg)
				}
				continue
			}
			if got := readBytes(t, basePath); !bytes.Equal(got, baseWritten) {
				for _, key := range set {
					obs(key).fail(what, "the save wrote the base file")
				}
			}
			e.isOpen(p, true)
			for _, key := range set {
				sel := p.scope + ` [data-row="` + key + `"]`
				v := srcKindOf(key)
				reopened := c
				if c == "rules3 on base" {
					reopened = "rules3"
				}
				sameAsBase := (c == "table" && form == "table" || c == "column" && form == "column") && e.onBaseShowing(sel, v, c)
				if why := e.srcWant(sel, reopened, v); why != "" && !sameAsBase && !(c == "rules3 on base" && e.overBaseReopened(sel)) {
					obs(key).fail(what, why)
				}
				field, dir := any(nil), filepath.Dir(sensPath)
				if f, ok := e.fileField("sens/is_"+p.line+".yaml", p, key); ok {
					field = f
					if strings.Contains(fmt.Sprint(f), "from_base") { // rows left to the product: as it runs
						field = e.mergedField("sens/is_"+p.line+".yaml", p, key)
					}
				} else {
					field, _ = e.fileField(p.file, p, key)
					dir = filepath.Dir(basePath)
				}
				for pb, wv := range want[key] {
					if got := srcOf(field, dir, pb[0], pb[1]); !sameSrc(got, wv) {
						obs(key).fail(what, fmt.Sprintf("a %s policy of band %s gets %s from the saved file, the page showed %s", pb[0], pb[1], got, wv))
					}
				}
			}
		}
	}
}

// blankRowsPage varies every field of the product's page p by each Varies
// by key the page offers here (sex, band, plan), typing the first row's
// value and leaving the others blank (and any other typed), saves with the
// page's Save, reopens: each field is varied, and the saved file gives each
// row's policies a rule with no value (their blank), the first row's its
// value (such a rule runs as the field left at Default:
// TestItemBlankRuleRunsAsDefault).
func (e *env) blankRowsPage(p isPage, keys []string, obs func(key string) tripObs) {
	t := e.t
	t.Helper()
	path := filepath.Join(e.td, p.file)
	start := readBytes(t, path)
	defer os.WriteFile(path, start, 0o644)
	for _, dim := range []string{"sex", srcBand, "plan"} {
		what := "rows left blank (" + dim + ")"
		os.WriteFile(path, start, 0o644)
		e.isOpen(p, false)
		rows := map[string][]string{}
		for _, key := range keys {
			if strings.HasSuffix(key, "_by_policy_year") {
				continue // a list by year varied by a field is its lists on a table page, no row to leave blank
			}
			sel := p.scope + ` [data-row="` + key + `"]`
			v := srcKindOf(key)
			e.srcValueFirst(sel, v.vals[0])
			e.srcPick(sel, "more:Varies by…")
			dimBtn := `.kmenu button[data-value="dim:` + dim + `"]`
			var has bool
			e.js(`(async () => { for (let i = 0; i < 20; i++) { if (document.querySelector(`+jsString(dimBtn)+`)) return true; await new Promise(r => setTimeout(r, 50)); } return false; })()`, &has)
			if !has {
				e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)
				obs(key).notRun(what + ": not offered here (one value in the file)")
				continue
			}
			obs(key).ran(what)
			e.clickSel(dimBtn)
			e.wait(fieldBox(sel) + `?.dataset.view === "expanded"`)
			var ks []string
			e.js(`[...`+fieldBox(sel)+`.querySelectorAll("[data-branch]")].map(r => r.dataset.branch)`, &ks)
			for i, k := range ks {
				val := ""
				if i == 0 {
					val = v.vals[0]
				}
				e.typeIn(sel+` [data-branch="`+k+`"] input`, val)
			}
			e.typeIn(sel+` [data-branch-rest] input`, v.vals[1])
			rows[key] = ks
		}
		if len(rows) == 0 {
			continue
		}
		if msg := e.saveDocument(path); msg != "" {
			for key := range rows {
				obs(key).fail(what, "not saved: "+msg)
			}
			continue
		}
		e.isOpen(p, false)
		for key, ks := range rows {
			sel := p.scope + ` [data-row="` + key + `"]`
			if src, text := e.srcShown(sel); src != "Varies by" {
				obs(key).fail(what, fmt.Sprintf("reopened as %s %q", src, text))
			}
			field, _ := e.fileField(p.file, p, key)
			v := srcKindOf(key)
			polKey := map[string]string{"sex": "sex", srcBand: srcBand, "plan": "plan"}[dim]
			for i, k := range ks {
				pol := map[string]string{"sex": "female", srcBand: "A", "plan": ""}
				pol[polKey] = k
				want := "blank"
				if i == 0 {
					want = "v:" + v.vals[0]
				}
				if got := srcOfPolicy(field, filepath.Dir(path), pol); !sameSrc(got, want) {
					obs(key).fail(what, fmt.Sprintf("the row %s gives %s in the saved file, want %s", k, got, want))
				}
			}
		}
	}
}
