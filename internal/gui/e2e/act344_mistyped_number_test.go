//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// ACT-344: text that is not a number, typed in a field that can vary by
// policy, stays in the box with its error when the box is left, and Save is
// refused with the file as it was: never the number the text began with.
// Typed with real keys, one at a time: each prefix that is a number is a
// value until the next key.

// The first five begin with a number, the last two do not.
var act344Texts = []string{"12x", "5%", "1,000", "1e3x", "0.05.1", "abc", "-"}

const act344GradeOff = "[data-varied='mortality.rated_age_grade_off.start_age']"

// act344Type clears the box at sel, types text key by key and leaves the
// box as a click on the page's title does.
func (e *env) act344Type(sel, text string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`); i.scrollIntoView({ block: "center" }); i.focus(); i.select(); })()`, nil)
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\b"), chromedp.KeyEvent(text)); err != nil {
		e.t.Fatal(err)
	}
	e.act344Leave()
}

func (e *env) act344Leave() {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.Click("#page-title", chromedp.ByQuery)); err != nil {
		e.t.Fatal(err)
	}
	// The redraw a box asks for as it is left comes after the click.
	e.js(`new Promise((r) => setTimeout(r, 60))`, nil)
}

// act344Refused checks the box still holds text with its error, and that
// Save is refused with every file as it was.
func (e *env) act344Refused(sel, text string, files map[string]string) {
	e.t.Helper()
	at := func(when string) {
		e.t.Helper()
		var got struct{ Value, Said string }
		e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`); const r = i && i.closest(".row"); return { value: i ? i.value : "(no box)", said: r ? [...r.querySelectorAll(".errtext")].map((x) => x.textContent).join("|") : "" }; })()`, &got)
		if want := "Must be a number — you typed " + text; got.Value != text || got.Said != want {
			e.t.Errorf("%q, %s: the box holds %q, its error %q (want the text, and %q)", text, when, got.Value, got.Said, want)
		}
	}
	at("box left")
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		e.t.Errorf("%q: Save was taken", text)
	}
	at("after Save")
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		e.t.Fatalf("%q: the refused Save wrote: %s", text, d)
	}
}

// act344Cold opens route again from the file on disk.
func (e *env) act344Cold(route, sel, want string) {
	e.t.Helper()
	e.open("/liabilities/products")
	e.reload()
	e.open(route)
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	if got := e.appFixValue(sel); got != want {
		e.t.Errorf("reopened from disk the box holds %q, want %q", got, want)
	}
}

func TestMistypedNumberOnDefault(t *testing.T) {
	for _, c := range []struct {
		name, line, route, field string
		texts                    []string
		good, want               string // a number that saves, and its line in the file
		with                     string // a field the number needs beside it
	}{
		{"age", "spia", "/product/spia/mortality", act344GradeOff, act344Texts, "85", "start_age: 85", "[data-varied='mortality.rated_age_grade_off.end_age']"},
		{"rate", "fda", "/product/fda/lapse", "[data-varied='lapse.additive']", act344Texts, "0.05", "additive: 0.05", ""},
		{"schedule", "ul", "/product/ul/charges", "[data-varied='universal_life.charges.guaranteed.premium_load_by_policy_year']", []string{"0.1x", "5%"}, "0.25", "premium_load_by_policy_year: [0.25]", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			box := c.field + " .num input"
			file := e.lineFile(c.line)
			before, files := e.readFile(file), moreFiles(e.td)
			e.open(c.route)
			e.wait(`document.querySelector(` + jsString(c.field) + `)?.dataset.view === "default"`)
			for _, text := range c.texts {
				e.act344Type(box, text)
				e.act344Refused(box, text, files)
			}
			// The section left with the text in the box: a save from elsewhere
			// on the page is refused, and goes back to it.
			e.act344Type(box, c.texts[0])
			e.toSection("modeling")
			e.act350Back(c.route, box, c.texts[0], files)
			// Cleared, the field is blank again: it saves, the key left out.
			e.act344Type(box, "")
			e.appFixSave()
			if got := e.readFile(file); got != before {
				t.Errorf("cleared and saved, the file changed:\n%s", got)
			}
			e.act344Cold(c.route, box, "")
			// Mistyped, then corrected (with the age it goes with).
			if c.with != "" {
				e.act344Type(c.with+" .num input", "100")
			}
			e.act344Type(box, c.texts[0])
			e.act344Type(box, c.good)
			e.appFixSave()
			if got := e.readFile(file); !strings.Contains(got, c.want) {
				t.Errorf("the saved file has no %q:\n%s", c.want, got)
			}
			e.act344Cold(c.route, box, c.good)
		})
	}
}

// act344GradeOffIs writes the SPIA's Grade off from true age (YAML) to its
// file, with the age it ends at.
func (e *env) act344GradeOffIs(value string) {
	e.t.Helper()
	const file = "liability_assumptions_spia.yaml"
	text := strings.Replace(e.readFile(file), "\nmortality:\n", "\nmortality:\n  rated_age_grade_off: {start_age: "+value+", end_age: 100}\n", 1)
	if err := os.WriteFile(filepath.Join(e.td, file), []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// A row of a field that varies by policy: a click outside folds the rows,
// but not over text that is not a number.
func TestMistypedNumberInVariedRow(t *testing.T) {
	e := newEnv(t)
	const file, field = "liability_assumptions_spia.yaml", act344GradeOff
	e.act344GradeOffIs("[{sex: male, value: 80}, {value: 85}]")
	files := moreFiles(e.td)
	e.open("/product/spia/mortality")
	e.clickSel(field + " [data-varied-toggle]")
	const box = field + " [data-branch=male] .num input"
	e.act344Type(box, "12x")
	e.act344Refused(box, "12x", files)
	e.act344Type(box, "82")
	e.wait(`document.querySelector(` + jsString(field) + `)?.dataset.view === "collapsed"`)
	e.appFixSave()
	if got := e.readFile(file); !strings.Contains(got, "value: 82") || strings.Contains(got, "value: 12") {
		t.Errorf("the saved file:\n%s", got)
	}
}

// A sensitivity's own Value, waiting for its first key.
func TestMistypedNumberOnSensitivity(t *testing.T) {
	e := newEnv(t)
	e.act344GradeOffIs("80")
	e.sn4Create(`{name: "act344", lines: ["spia"]}`)
	const file, route = "sens/spia_act344.yaml", "/sensitivity/act344/product/spia/mortality"
	const box = act344GradeOff + " .num input"
	files := moreFiles(e.td)
	e.open(route)
	e.sensPick(act344GradeOff, "value")
	e.act344Type(box, "12x")
	e.act344Refused(box, "12x", files)
	// Left for another section, the field is on Base again.
	e.open("/sensitivity/act344/product/spia/modeling")
	e.js(saveClick, nil)
	if got := e.readFile(file); strings.Contains(got, "start_age") {
		t.Errorf("saved from another section: the sensitivity holds the field:\n%s", got)
	}
	e.open(route)
	if got := e.appFixValue(box); got == "12" {
		t.Error("back on the section, the field holds 12")
	}
	e.sensPick(act344GradeOff, "value")
	e.act344Type(box, "85")
	e.appFixSave()
	if got := e.readFile(file); !strings.Contains(got, "start_age: 85") {
		t.Errorf("the saved sensitivity:\n%s", got)
	}
	e.act344Cold(route, box, "85")
}
