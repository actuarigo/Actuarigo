//go:build e2e

package e2e

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ACT-258: the four inputs TestMoreThanOneFieldSweep found, each in
// Chromium on a model of its own. Three rules over sex and issue age with
// 0.0123 and 0.0456, where the field takes a whole number (Paying period's
// stop age) or a table file (Improves by), are refused: every file of the
// model as it was, the line's run the same, the page saying why at the field
// and keeping the rules typed. Corrected, the rules save, reopen varied and
// run as a file written by hand.

type act258Browser struct {
	name, line, sens, route, sel string
	words                        string // the refusal says this
	good                         []string
	control                      func(file string) string // the corrected rules, by hand: the file's text
}

func act258BrowserCases() []act258Browser {
	improves := "[data-part=rate], [data-part=scale]"
	// The improvement corrected: each rule the fallback's table, as the
	// line's own file has it (control: the line's own file).
	return []act258Browser{
		{"IUL sensitivity › Premiums › Paying period (stop age)", "iul", "more_iul", "/sensitivity/more_iul/product/iul/premiums", "#main .num[data-source][data-field='Paying period']",
			"must be a whole number", []string{"85", "90"}, func(file string) string {
				return "format_version: 2\nextends: ../liability_assumptions_iul.yaml\nindexed_universal_life:\n  premium_stop_age: [{sex: female, issue_age: [40, 59], value: 85}, {sex: male, value: 90}, {value: 95}]\n"
			}},
		{"FDA › Mortality › Improves by", "fda", "", "/product/fda/mortality", improves, "give a table file", nil, nil},
		{"FDAG sensitivity › Mortality › Improves by", "fdag", "more_fdag", "/sensitivity/more_fdag/product/fdag/mortality", improves, "give a table file", nil, nil},
		{"FIA sensitivity › Mortality › Improves by", "fia", "more_fia", "/sensitivity/more_fia/product/fia/mortality", improves, "give a table file", nil, nil},
	}
}

func TestTypedValueRefusedInBrowser(t *testing.T) {
	for _, c := range act258BrowserCases() {
		t.Run(c.line, func(t *testing.T) {
			e := newEnvSetUpFor(t, walkProjection, nil, nil, 30*time.Minute)
			own := e.lineFile(c.line)
			file := own
			if c.sens != "" {
				e.sn4Create(`{name: ` + jsString(c.sens) + `, lines: [` + jsString(c.line) + `]}`)
				file = "sens/" + c.line + "_" + c.sens + ".yaml"
			}
			assumpts := "assumptions: " + own + ","
			files := moreFiles(e.td)
			if _, ok := files[file]; !ok {
				t.Fatalf("no file %s", file)
			}
			ran := act258Numbers(t, e.moreRun(c.line, assumpts, file))

			// The invalid rules: refused, every file kept.
			e.moreOpen(c.route, c.sel)
			if o := e.more(c.sel, "more"); o.Err != "" || o.Editors != 1 {
				t.Fatalf("More than one field…: %+v", o)
			}
			conds := []map[string]string{{"sex": "#0", "issue_age": "40-59"}, {"sex": "#1"}}
			if r := e.rules([]string{"sex", "issue_age"}, 2, conds, []string{"0.0123", "0.0456"}); r.Err != "" || r.Rules != 3 {
				t.Fatalf("three rules: %+v", r)
			}
			var saved bool
			e.js(saveClick, &saved)
			ans := act258Answer(e)
			if saved || ans.Saved || !ans.Refused || ans.OK {
				t.Errorf("Save: saved %v, answer %+v (want refused)", saved, ans)
			}
			if d := moreChanged(files, moreFiles(e.td)); d != "" {
				t.Fatalf("the refused save wrote: %s", d)
			}
			// Said at the field, in the page's words, each invalid rule.
			var said string
			e.js(`[...document.querySelectorAll(".banner, .errtext")].map((x) => x.textContent.trim()).filter(Boolean).join("\n")`, &said)
			// (A whole-number field's own note may say it first: "Must be a
			// whole number. 0.0123 is not saved".)
			if !strings.Contains(strings.ToLower(said), c.words) || !strings.Contains(said, "0.0123") || strings.Contains(said, "universal_life") || strings.Contains(said, "mortality.improvement") {
				t.Errorf("the page says %q", said)
			}
			// The rules kept on the page to finish.
			var kept struct {
				Unsaved bool
				First   string
			}
			e.js(`(() => { const ed = document.querySelector("#main [data-more-editor]") || [...document.querySelectorAll("#main .varies")].find((v) => v.querySelector("table.rules"));
				const rows = ed ? [...ed.querySelectorAll("table.rules > tr, table.rules > tbody > tr")].slice(1) : [];
				const vals = rows.map((r) => [...r.querySelectorAll("input")].map((i) => i.value).join("|"));
				return { unsaved: !document.getElementById("unsaved").classList.contains("hidden"), first: vals.join(" / ") }; })()`, &kept)
			if !kept.Unsaved || !strings.Contains(kept.First, "0.0123") || !strings.Contains(kept.First, "0.0456") {
				t.Errorf("the page's edits after the refusal: %+v", kept)
			}
			// The line (and the base under a sensitivity) runs as before.
			if got := act258Numbers(t, e.moreRun(c.line, assumpts, file)); !act258Same(t, "after the refusal", ran, got) {
				t.Error("the run moved after a refused save")
			}

			// Corrected and saved.
			good := c.good
			if good == nil {
				fb := e.act258Fallback()
				if fb == "" || strings.Contains(fb, "0.0") {
					t.Fatalf("the fallback rule's table: %q", fb)
				}
				good = []string{fb, fb}
			}
			if r := e.rules([]string{"sex", "issue_age"}, 0, []map[string]string{}, good); r.Err != "" || r.Rules != 3 {
				t.Fatalf("corrected: %+v", r)
			}
			e.js(saveClick, &saved)
			if ans := act258Answer(e); !saved || ans.Error != "" {
				t.Fatalf("corrected Save: saved %v, %+v", saved, ans)
			}
			text := e.readFile(file)
			if !strings.Contains(text, "issue_age") || !strings.Contains(text, "sex") || strings.Contains(text, "0.0123") {
				t.Errorf("the corrected file:\n%s", text)
			}
			for f := range files {
				if f != file && files[f] != e.readFile(f) {
					t.Errorf("another file changed: %s", f)
				}
			}
			// Reopened cold: varied by both fields.
			e.open(c.route)
			e.reload()
			e.wait(`!!document.querySelector("#main .varies")`)
			var dims []string
			e.js(`[...document.querySelectorAll("#main .varyby .chip[data-dim], #main [data-varied] [data-dim]")].map((c) => c.dataset.dim)`, &dims)
			if d := strings.Join(dims, ","); !strings.Contains(d, "sex") || !strings.Contains(d, "issue_age") {
				t.Errorf("reopened varying by %v", dims)
			}
			// Used: the run of the corrected rules is the run of the same
			// rules written by hand (the improvement: the line's own table on
			// every rule, so the line's own file).
			corrected := act258Numbers(t, e.moreRun(c.line, assumpts, file))
			ctrl := own
			if c.control != nil {
				ctrl = "sens/act258_control_" + c.line + ".yaml"
				if err := os.WriteFile(filepath.Join(e.td, ctrl), []byte(c.control(file)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if !act258Same(t, "corrected against the control", act258Numbers(t, e.moreRun(c.line, assumpts, ctrl)), corrected) {
				t.Error("the corrected rules do not run as the control")
			}
			if c.control != nil && act258Same(nil, "", ran, corrected) {
				t.Error("the corrected stop ages run as the base: the comparison proves nothing")
			}
		})
	}
}

// act258FallbackJS is the rules editor's last rule (everyone else): the
// value its first box shows ("" none).
const act258FallbackJS = `(() => {
	const ed = document.querySelector("#main [data-more-editor]") || [...document.querySelectorAll("#main .varies")].find((v) => v.querySelector("table.rules"));
	if (!ed) return "";
	const rows = [...ed.querySelectorAll("table.rules > tr, table.rules > tbody > tr")].slice(1);
	const head = ed.parentElement && ed.parentElement.querySelector(":scope > .lbl .vary");
	const dims = (head && head.querySelector(".varyby") ? head : ed).querySelectorAll(".varyby .chip[data-dim]").length;
	const cell = rows.length && rows[rows.length - 1].children[dims];
	const box = cell && [...cell.querySelectorAll("input")].find((x) => (x.type === "text" || !x.getAttribute("type")) && !x.disabled);
	return box ? box.value : "";
})()`

func (e *env) act258Fallback() string {
	e.t.Helper()
	var fb string
	e.js(act258FallbackJS, &fb)
	return fb
}

type act258Ans struct {
	OK, Saved, Refused bool
	Error              string
}

// act258Answer is the last document save's answer when it was not a
// success (saveButton's window.__saveError: "<path>: <json>"), else none.
func act258Answer(e *env) act258Ans {
	e.t.Helper()
	var s string
	e.js(`window.__saveError || ""`, &s)
	if s == "" {
		return act258Ans{OK: true, Saved: true}
	}
	var a act258Ans
	a.Error = s
	if i := strings.Index(s, ": {"); i >= 0 {
		json.Unmarshal([]byte(s[i+2:]), &a)
	}
	return a
}

// act258Numbers are a run's CSV files without the columns naming the run's
// source files (names and hashes) and its basis: the numbers.
func act258Numbers(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	if len(files) == 0 {
		t.Fatal("the run wrote no CSV")
	}
	out := map[string]string{}
	for name, text := range files {
		recs, err := csv.NewReader(strings.NewReader(text)).ReadAll()
		if err != nil || len(recs) == 0 {
			out[name] = text
			continue
		}
		var keep []int
		for i, h := range recs[0] {
			// (basis_name: a sensitivity's label, not a number.)
			if !strings.HasSuffix(h, "_sha256") && h != "basis_sources" && h != "basis_name" && !strings.HasSuffix(h, "_file") {
				keep = append(keep, i)
			}
		}
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		for _, r := range recs {
			row := make([]string, 0, len(keep))
			for _, i := range keep {
				if i < len(r) {
					row = append(row, r[i])
				}
			}
			w.Write(row)
		}
		w.Flush()
		out[name] = b.String()
	}
	return out
}

// act258Same reports whether two runs give the same numbers, each file
// that differs said (t nil: quiet).
func act258Same(t *testing.T, what string, a, b map[string]string) bool {
	same := len(a) == len(b)
	for k, v := range a {
		if b[k] != v {
			same = false
			if t != nil {
				al, bl := strings.Split(v, "\n"), strings.Split(b[k], "\n")
				for i := range min(len(al), len(bl)) {
					if al[i] != bl[i] {
						h, x, y := strings.Split(al[0], ","), strings.Split(al[i], ","), strings.Split(bl[i], ",")
						var cols []string
						for j := range min(len(h), len(x), len(y)) {
							if x[j] != y[j] {
								cols = append(cols, h[j]+": "+x[j]+" vs "+y[j])
							}
						}
						t.Errorf("%s: %s differs at line %d: %s", what, k, i+1, strings.Join(cols, "; "))
						break
					}
				}
			}
		}
	}
	return same
}
