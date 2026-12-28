//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-190: preneed › Premiums › Mode from a table of modes chosen in the
// table browser: a table of modes is offered for use, saved, reopened and
// run as the same modes typed in the in-force file; one with a word that is
// no mode, or with numbers, is refused there with why.
func TestPremiumModeTable(t *testing.T) {
	// A preneed line of the fixture's multi-pay policies, each on a mode of
	// its own file.
	const line = "  - {name: pay, product: preneed, inforce: pay.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows}\n"
	e := newEnvWith(t, e2eProjection+line+strings.Replace(strings.Replace(line, "name: pay", "name: typed", 1), "pay.csv", "typed.csv", 1))
	modes := map[string]string{"MP3": "monthly", "MP5": "annual", "MP10": "quarterly"}
	raw, err := os.ReadFile(filepath.Join(e.td, "modelpoints.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var pay, typed []string
	for i, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		c := strings.Split(l, ",")
		if i > 0 && modes[c[1]] == "" {
			continue
		}
		pay = append(pay, l)
		if i > 0 {
			c[8] = modes[c[1]] // premium_mode
		} else if c[8] != "premium_mode" {
			t.Fatalf("the fixture's header %v", c)
		}
		typed = append(typed, strings.Join(c, ","))
	}
	if len(pay) < 10 {
		t.Fatalf("%d multi-pay policies", len(pay)-1)
	}
	for name, text := range map[string]string{
		"pay.csv": strings.Join(pay, "\n") + "\n", "typed.csv": strings.Join(typed, "\n") + "\n",
		"mode_by_plan.csv":    "plan_code,value\nMP3,monthly\nMP5,annual\nMP10,quarterly\n",
		"mode_no_mode.csv":    "plan_code,value\nMP3,monthly\nMP5,weekly\nMP10,quarterly\n",
		"mode_as_numbers.csv": "plan_code,value\nMP3,12\nMP5,1\nMP10,4\n",
	} {
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const file, mode = "liability_assumptions.yaml", `[id="field-premium.mode"]`
	first := e.readFile(file)
	assumpts := "assumptions: " + file + ","
	control := act258Numbers(t, e.modeRun("typed", assumpts, file))
	base := act258Numbers(t, e.modeRun("pay", assumpts, file))

	e.open("/product/pay/premiums")
	e.openMenu(mode)
	e.clickSel(".kmenu button[data-value=drawer]")
	pick := func(name string) (why string, usable bool) {
		t.Helper()
		e.wait(`!!document.querySelector(".kbrowser [data-browser-search]") && !!document.querySelector(".kbrowser [data-place]")`)
		e.typeIn(".kbrowser [data-browser-search]", name)
		e.wait(`!!document.querySelector('.kbrowser [data-col=results] button[data-table$="` + name + `"]')`)
		e.clickSel(`.kbrowser [data-col=results] button[data-table$="` + name + `"]`)
		e.wait(`!!document.querySelector(".kbrowser [data-browser-use]") && (document.querySelector(".kbrowser [data-browser-name]") || { textContent: "" }).textContent !== ""`)
		var got struct {
			Why    string
			Usable bool
		}
		e.js(`({ why: document.querySelector("[data-browser-why]").textContent, usable: !document.querySelector(".kbrowser [data-browser-use]").disabled })`, &got)
		return got.Why, got.Usable
	}
	for name, word := range map[string]string{"mode_no_mode.csv": `"weekly"`, "mode_as_numbers.csv": `"12"`} {
		if why, usable := pick(name); usable || !strings.Contains(why, word) || !strings.Contains(why, "must be annual, semiannual, quarterly, monthly or single") || strings.Contains(why, "premium.mode") {
			t.Errorf("%s: usable %v, why %q", name, usable, why)
		}
	}
	if why, usable := pick("mode_by_plan.csv"); !usable || why != "" {
		t.Fatalf("the table of modes is refused: %q", why)
	}
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser") && !!document.querySelector('` + mode + ` [data-source=table]')`)
	var saved bool
	e.js(saveClick, &saved)
	if ans := act258Answer(e); !saved || ans.Error != "" {
		t.Fatalf("Save: saved %v, %+v", saved, ans)
	}
	text := e.readFile(file)
	if !strings.Contains(text, "mode_by_plan.csv") || strings.Contains(text, e.td) {
		t.Errorf("the file:\n%s", text)
	}
	e.noErrors("a payment mode table")

	// Reopened from the disk, on the table; the rest of the file unchanged.
	e.open("/product/pay/premiums")
	e.reload()
	e.wait(`!!document.querySelector('` + mode + ` [data-source=table]')`)
	var shown string
	e.js(`document.querySelector('`+mode+` [data-source=table]').textContent`, &shown)
	if !strings.Contains(shown, "mode_by_plan.csv") {
		t.Errorf("reopened, the mode reads %q", shown)
	}
	was := map[string]bool{}
	for _, l := range strings.Split(first, "\n") {
		was[l] = true
	}
	for _, l := range strings.Split(text, "\n") {
		if !was[l] && !strings.Contains(l, "mode") && strings.TrimSpace(l) != "premium:" {
			t.Errorf("the file also changed: %q", l)
		}
	}

	// Used: the run is the one with the modes typed in the in-force file.
	got := act258Numbers(t, e.modeRun("pay", assumpts, file))
	act258Same(t, "the mode table", got, control)
	if act258Same(nil, "", got, base) {
		t.Error("the mode table did not move the run")
	}
}

// modeRun is moreRun with the line's name out of the results: two lines
// with the same policies give the same files.
func (e *env) modeRun(line, assumpts, file string) map[string]string {
	e.t.Helper()
	out := map[string]string{}
	for name, text := range e.moreRun(line, assumpts, file) {
		if strings.HasSuffix(name, "load_report.csv") {
			continue // the in-force file's name and hash
		}
		out[strings.ReplaceAll(name, line, "LINE")] = strings.ReplaceAll(text, line+",", "LINE,")
	}
	return out
}
