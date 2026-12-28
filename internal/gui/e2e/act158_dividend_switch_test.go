//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// ACT-158 (known issue K55): an endowment sensitivity's Dividends switch
// over a base on a dividend scale. On writes only what the page shows as
// the sensitivity's own (never a blank or the other method's key as ~),
// Off writes the block off (dividends: ~) and is refused where the line's
// participating records need dividends, On again comes back with the
// base's scale and year, and a method switch leaves no key of the old
// method in force. Each accepted save is reopened cold and run against a
// configuration written by hand; a refused one leaves the file byte for
// byte and the page's draft as it was.

// act158NonPar is e2eProjection with its endowment line on the
// participating basis endowment_par_ia.yaml (switchOffEnv writes it) over
// the non-participating records: dividends can be switched off there.
var act158NonPar = strings.Replace(e2eProjection, "assumptions: liability_assumptions_endowment.yaml", "assumptions: endowment_par_ia.yaml", 1)

func act158NonParEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, act158NonPar)
	writeTo(t, filepath.Join(e.td, "endowment_par_ia.yaml"), endowmentParIA)
	return e
}

const (
	act158Year   = "[id='field-dividends.first_dividend_year']"
	act158Method = "[id='field-dividends.method']"
	act158Scale  = "[id='field-dividends.scale.table']"
)

// act158Run runs the endowment line under one sensitivity file and gives
// the sensitivity's output folder.
func (e *env) act158Run(file string) string {
	e.t.Helper()
	dir := e.t.TempDir()
	sens := filepath.Join(dir, "sensitivities.yaml")
	writeTo(e.t, sens, "format_version: 2\n\nsensitivities:\n  - name: act158\n    lines:\n      endowment: "+file+"\n")
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Lines, o.Sensitivities = filepath.Join(dir, "out"), "endowment", sens
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("run under %s: %v\n%s", filepath.Base(file), err, readText(e.t, file))
	}
	return filepath.Join(o.Out, "sensitivities", "act158", "endowment")
}

// act158Control writes a sensitivity file by hand (body after its
// header) and runs it.
func (e *env) act158Control(name, body string) string {
	e.t.Helper()
	p := filepath.Join(e.td, "sens", name+".yaml")
	writeTo(e.t, p, body)
	return e.act158Run(p)
}

// act158Diff lists the CSV files of two runs that differ, their
// provenance columns (the basis' name, its files and their digest) left
// out: a control written by hand names other files for the same basis.
func act158Diff(t *testing.T, a, b string) []string {
	t.Helper()
	read := func(dir string) map[string]string {
		out := map[string]string{}
		filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(p, ".csv") {
				return nil
			}
			rel, _ := filepath.Rel(dir, p)
			rows := act158CSV(t, p)
			var drop []int
			if len(rows) > 0 {
				for i, h := range rows[0] {
					if h == "basis_sources" || h == "basis_sha256" || h == "basis_name" {
						drop = append(drop, i)
					}
				}
			}
			var sb strings.Builder
			for _, r := range rows {
				for i, c := range r {
					if !slices.Contains(drop, i) {
						sb.WriteString(c + ",")
					}
				}
				sb.WriteString("\n")
			}
			out[rel] = sb.String()
			return nil
		})
		return out
	}
	x, y := read(a), read(b)
	if len(x) == 0 || len(y) == 0 {
		t.Fatalf("no outputs: %s %d, %s %d", a, len(x), b, len(y))
	}
	var diff []string
	for k, v := range x {
		if y[k] != v {
			diff = append(diff, k)
		}
	}
	for k := range y {
		if _, ok := x[k]; !ok {
			diff = append(diff, k)
		}
	}
	slices.Sort(diff)
	return diff
}

func act158CSV(t *testing.T, p string) [][]string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return rows
}

// act158Sum is the total of one column of a run's aggregate cash flows.
func act158Sum(t *testing.T, dir, col string) float64 {
	t.Helper()
	rows := act158CSV(t, filepath.Join(dir, "aggregate_cashflows.csv"))
	i := slices.Index(rows[0], col)
	if i < 0 {
		t.Fatalf("no column %s", col)
	}
	var s float64
	for _, r := range rows[1:] {
		v, _ := strconv.ParseFloat(r[i], 64)
		s += v
	}
	return s
}

// same fails unless two runs agree in every CSV.
func (e *env) act158Same(what, a, b string) {
	e.t.Helper()
	if d := act158Diff(e.t, a, b); len(d) > 0 {
		e.t.Errorf("%s: the runs differ in %v", what, d)
		if keep := os.Getenv("ACT158_KEEP"); keep != "" {
			os.CopyFS(filepath.Join(keep, strings.ReplaceAll(what, " ", "_"), "a"), os.DirFS(a))
			os.CopyFS(filepath.Join(keep, strings.ReplaceAll(what, " ", "_"), "b"), os.DirFS(b))
		}
	}
}

// act158Dividends is the file's own dividends block: (nil, false) when the
// file has none, (nil, true) when it is ~.
func act158Dividends(t *testing.T, path string) (map[string]any, bool) {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(readText(t, path)), &doc); err != nil {
		t.Fatal(err)
	}
	v, ok := doc["dividends"]
	m, _ := v.(map[string]any)
	return m, ok
}

// act158Own fails unless a sensitivity file's own keys (its format and
// base aside), as YAML, are want.
func act158Own(t *testing.T, path, want, what string) {
	t.Helper()
	var got, exp map[string]any
	text := readText(t, path)
	if err := yaml.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(want), &exp); err != nil {
		t.Fatal(err)
	}
	if got["extends"] != "../endowment_par_ia.yaml" {
		t.Fatalf("%s: the base is %v", what, got["extends"])
	}
	delete(got, "format_version")
	delete(got, "extends")
	if exp == nil {
		exp = map[string]any{}
	}
	g, _ := yaml.Marshal(got)
	w, _ := yaml.Marshal(exp)
	if string(g) != string(w) {
		t.Fatalf("%s wrote:\n%s\nwant own keys:\n%s", what, text, w)
	}
}

// act158Nulls counts the ~ a file writes, its comments left out.
func act158Nulls(text string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "#") {
			n += strings.Count(l, "~")
		}
	}
	return n
}

// act158Input is the value in a field's own box ("" when it shows none).
func (e *env) act158Input(sel string) string {
	e.t.Helper()
	var s string
	e.js(`(document.querySelector(`+jsString(sel+" input:not([type=radio])")+`) || {}).value || ""`, &s)
	return s
}

// act158Checked is the method's choice drawn checked.
func (e *env) act158Checked() string {
	e.t.Helper()
	var s string
	e.js(`(document.querySelector(`+jsString(act158Method+" input[type=radio]:checked")+`) || {}).value || ""`, &s)
	return strings.TrimPrefix(s, "\x00") // Base's value is the page's sentinel (dom.js SEG_BASE)
}

func (e *env) act158Text(sel string) string {
	e.t.Helper()
	var s string
	e.js(`(document.querySelector(`+jsString(sel)+`) || {}).textContent || ""`, &s)
	return s
}

// act158SetYear gives First dividend year its own value.
func (e *env) act158SetYear(v string) {
	e.t.Helper()
	e.sensPick(act158Year, "value")
	e.wait(`!!document.querySelector(` + jsString(act158Year+" input:not([type=radio])") + `)`)
	e.typeIn(act158Year+" input:not([type=radio])", v)
}

// act158Refused saves expecting a refusal and gives its words.
func (e *env) act158Refused() string {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		e.t.Fatal("saved: want refused")
	}
	var msg string
	e.js(`[...document.querySelectorAll("#banners .banner")].map((b) => b.textContent).join(" | ")`, &msg)
	return msg
}

// act158Discard leaves the page's draft unsaved, so a cold reopen reads
// the file.
func (e *env) act158Discard() {
	e.t.Helper()
	e.js(`import("./shell.js").then(({ shell }) => { shell.setDirty(false); return true; })`, nil)
}

const act158Head = "format_version: 2\n\nextends: ../endowment_par_ia.yaml\n"

// On over the base's dividend scale on a participating line, First
// dividend year changed: the file gives the year alone, reopens On with
// the scale inherited and runs as the same change written by hand. Off on
// that line is refused before the file changes, naming the records' terms;
// Base then removes the sensitivity's dividends.
func TestACT158ParOnInherited(t *testing.T) {
	e := switchOffEnv(t)
	base0, par0 := readText(t, filepath.Join(e.td, "endowment_par_ia.yaml")), readText(t, filepath.Join(e.td, "endowment_par.yaml"))
	file := e.sensFile("k55", "endowment_par_ia.yaml")
	route := sensRoute("k55", "endowment", "dividends")
	baseRun := e.act158Run(file)
	e.openSens("k55", "endowment", file, "dividends")
	if st, b := e.switchState("dividends"); st != "base" || !strings.Contains(b, "on") {
		t.Fatalf("opened %s (%s), want Base · on", st, b)
	}
	e.pickSwitch("dividends", "on")
	if m, y, s := e.act158Checked(), e.act158Input(act158Year), e.act158Input(act158Scale); m != "scale" || y != "2" || !strings.Contains(s, "div_scale_wl") {
		t.Fatalf("On shows method %q, year %q, scale %q; want the base's scale, 2, #div_scale_wl", m, y, s)
	}
	e.act158SetYear("10")
	e.switchSave()
	act158Own(t, file, "dividends: {first_dividend_year: 10}", "On with year 10")
	e.coldOpen(route)
	if st, _ := e.switchState("dividends"); st != "on" {
		t.Fatalf("reopened %s, want on", st)
	}
	if m, y, s := e.act158Checked(), e.act158Input(act158Year), e.act158Text(act158Scale); m != "base" || y != "10" || !strings.Contains(s, "div_scale_wl") {
		t.Fatalf("reopened with method %q, year %q, scale %q", m, y, s)
	}
	on := e.act158Run(file)
	e.act158Same("year 10 against its control", on, e.act158Control("k55ctl", act158Head+"dividends:\n  first_dividend_year: 10\n"))
	if len(act158Diff(t, on, baseRun)) == 0 {
		t.Error("year 10 runs as the base's year 2")
	}
	if a, b := act158Sum(t, on, "dividends"), act158Sum(t, baseRun, "dividends"); a >= b || a == 0 {
		t.Errorf("dividends: year 10 %v, base (year 2) %v: want fewer, not none", a, b)
	}

	// Off: the records hold dividend options, paid-up additions and
	// accumulations, which need a dividends block. Refused, the file as it
	// was, the page still Off with its draft.
	before := readText(t, file)
	e.pickSwitch("dividends", "off")
	msg := e.act158Refused()
	if !strings.Contains(msg, "Not saved") || !strings.Contains(msg, "dividend option") || !strings.Contains(msg, "dividends block") {
		t.Errorf("Off refused with %q", msg)
	}
	if got := readText(t, file); got != before {
		t.Fatalf("a refused Off changed the file:\n%s", got)
	}
	if st, _ := e.switchState("dividends"); st != "off" {
		t.Errorf("the draft did not stay Off: %s", st)
	}
	e.act158Run(file) // still runnable

	// Base: no dividends of the sensitivity's own; the run is the base's.
	e.pickSwitch("dividends", "base")
	e.switchSave()
	if _, ok := act158Dividends(t, file); ok {
		t.Fatalf("Base left dividends:\n%s", readText(t, file))
	}
	e.act158Same("Base against the base", e.act158Run(file), baseRun)
	e.coldOpen(route)
	if st, _ := e.switchState("dividends"); st != "base" {
		t.Errorf("Base reopened %s", st)
	}
	if readText(t, filepath.Join(e.td, "endowment_par_ia.yaml")) != base0 || readText(t, filepath.Join(e.td, "endowment_par.yaml")) != par0 {
		t.Error("a base file changed")
	}
}

// Reversionary bonus on a line whose records hold dividend options is
// refused before the file changes; the page keeps the method chosen.
func TestACT158ParBonusRefused(t *testing.T) {
	e := switchOffEnv(t)
	file := e.sensFile("bonus", "endowment_par_ia.yaml")
	writeTo(t, file, act158Head+"dividends:\n  first_dividend_year: 3\n")
	e.openSens("bonus", "endowment", file, "dividends")
	before := readText(t, file)
	e.clickSel("label[data-value=reversionary_bonus]")
	sel := "[id='field-dividends.bonus.rate_by_policy_year']"
	e.sensPick(sel, "value")
	e.typeIn(sel+" .num input", "0.025")
	msg := e.act158Refused()
	if !strings.Contains(msg, "Not saved") || !strings.Contains(msg, "PAR_") {
		t.Errorf("bonus refused with %q", msg)
	}
	if got := readText(t, file); got != before {
		t.Fatalf("a refused method changed the file:\n%s", got)
	}
	if m := e.act158Checked(); m != "reversionary_bonus" {
		t.Errorf("the draft's method is %q", m)
	}
	e.act158Run(file)
}

// On, Off, On again and Base over and over, on records that do not need
// dividends: each save reopens as saved and runs as written by hand; On
// after Off comes back with the base's scale and year (the walk's second
// On), and Off then On before leaving keeps the sensitivity's own year.
func TestACT158Cycles(t *testing.T) {
	e := act158NonParEnv(t)
	file := e.sensFile("cycle", "endowment_par_ia.yaml")
	route := sensRoute("cycle", "endowment", "dividends")
	baseRun := e.act158Run(file)
	e.openSens("cycle", "endowment", file, "dividends")
	for round := 1; round <= 2; round++ {
		// On, year 3.
		e.pickSwitch("dividends", "on")
		e.act158SetYear("3")
		e.switchSave()
		act158Own(t, file, "dividends: {first_dividend_year: 3}", "On")
		e.act158Same("On year 3", e.act158Run(file), e.act158Control("ctl3", act158Head+"dividends:\n  first_dividend_year: 3\n"))

		// Off: the block off, written once; reopens Off; no dividends.
		e.coldOpen(route)
		e.pickSwitch("dividends", "off")
		e.switchSave()
		act158Own(t, file, "dividends: ~", "Off")
		if n := act158Nulls(readText(t, file)); n != 1 {
			t.Fatalf("round %d Off writes %d ~", round, n)
		}
		off := e.act158Run(file)
		e.act158Same("Off", off, e.act158Control("ctloff", act158Head+"dividends: ~\n"))
		if d := act158Sum(t, off, "dividends"); d != 0 {
			t.Errorf("Off pays dividends %v", d)
		}
		e.coldOpen(route)
		if st, _ := e.switchState("dividends"); st != "off" {
			t.Fatalf("round %d Off reopened %s", round, st)
		}

		// On again: the base's method, scale and year are back.
		e.pickSwitch("dividends", "on")
		if m, y, s := e.act158Checked(), e.act158Input(act158Year), e.act158Input(act158Scale); m != "scale" || y != "2" || !strings.Contains(s, "div_scale_wl") {
			t.Fatalf("round %d On after Off shows method %q, year %q, scale %q", round, m, y, s)
		}
		e.act158SetYear("4")
		e.switchSave()
		act158Own(t, file, "dividends: {first_dividend_year: 4}", "On after Off")
		e.coldOpen(route)
		if st, _ := e.switchState("dividends"); st != "on" || e.act158Input(act158Year) != "4" || !strings.Contains(e.act158Text(act158Scale), "div_scale_wl") {
			t.Fatalf("round %d reopened %s, year %q, scale %q", round, st, e.act158Input(act158Year), e.act158Text(act158Scale))
		}
		four := e.act158Run(file)
		e.act158Same("On year 4", four, e.act158Control("ctl4", act158Head+"dividends:\n  first_dividend_year: 4\n"))
		if act158Sum(t, four, "dividends") == 0 {
			t.Error("year 4 pays no dividends")
		}

		// Off, then On before leaving: the sensitivity's own year 4 is
		// kept, as the question turning it off says.
		e.pickSwitch("dividends", "off")
		e.pickSwitch("dividends", "on")
		if y := e.act158Input(act158Year); y != "4" {
			t.Fatalf("round %d Off then On shows year %q, want 4", round, y)
		}
		e.switchSave()
		act158Own(t, file, "dividends: {first_dividend_year: 4}", "Off then On")

		// Base: the base's again.
		e.pickSwitch("dividends", "base")
		e.switchSave()
		act158Own(t, file, "", "Base")
		e.act158Same("Base", e.act158Run(file), baseRun)
		e.coldOpen(route)
		if st, _ := e.switchState("dividends"); st != "base" {
			t.Fatalf("round %d Base reopened %s", round, st)
		}
	}
}

// A method switch over the base's scale: the scale's keys the base sets
// are removed (~), keys the base does not set are not written, the bonus
// terms typed are the file's, and an unrelated override stays. It runs as
// the same bonus written by hand over the non-participating basis (no
// scale to remove). Back to the base's method, the bonus keys go and the
// unrelated override stays.
func TestACT158Methods(t *testing.T) {
	e := act158NonParEnv(t)
	file := e.sensFile("method", "endowment_par_ia.yaml")
	writeTo(t, file, act158Head+"discount_rate: 0.045\ndividends:\n  dividend_scale_scalar: 1.2\n")
	route := sensRoute("method", "endowment", "dividends")
	scaleRun := e.act158Run(file)
	e.openSens("method", "endowment", file, "dividends")
	if st, _ := e.switchState("dividends"); st != "on" {
		t.Fatalf("opened %s", st)
	}
	e.clickSel("label[data-value=reversionary_bonus]")
	e.chooseTable("[id='field-dividends.bonus.cash_value_rate.table']", filepath.Join(e.td, "par/bonus_cv_years.csv"))
	for k, v := range map[string]string{"bonus.rate_by_policy_year": "0.025", "bonus.first_bonus_year": "2"} {
		sel := "[id='field-dividends." + k + "']"
		e.sensPick(sel, "value")
		e.typeIn(sel+" .num input", v)
	}
	e.switchSave()
	d, _ := act158Dividends(t, file)
	if d["method"] != "reversionary_bonus" {
		t.Fatalf("method not saved:\n%s", readText(t, file))
	}
	for _, k := range []string{"scale", "pua_scale", "dividend_scale_scalar", "first_dividend_year", "interest_adjustment", "terminal_dividend_per_1000_by_policy_year"} {
		if v, ok := d[k]; !ok || v != nil {
			t.Errorf("the base's %s still applies:\n%s", k, readText(t, file))
		}
	}
	for _, k := range []string{"scale_scalar_by_calendar_year", "terminal_dividend_scalar", "option", "terminal_bonus", "cash_bonus"} {
		if _, ok := d[k]; ok {
			t.Errorf("%s written though the base does not set it:\n%s", k, readText(t, file))
		}
	}
	if !strings.Contains(readText(t, file), "discount_rate: 0.045") {
		t.Errorf("lost the unrelated override:\n%s", readText(t, file))
	}
	bonus, _ := yaml.Marshal(map[string]any{"format_version": 2, "extends": "../liability_assumptions_endowment.yaml", "discount_rate": 0.045,
		"dividends": map[string]any{"method": "reversionary_bonus", "bonus": d["bonus"]}})
	bonusRun := e.act158Run(file)
	e.act158Same("bonus against its control", bonusRun, e.act158Control("bonusctl", string(bonus)))
	if act158Sum(t, bonusRun, "bonus_declared") == 0 || act158Sum(t, scaleRun, "dividends") == 0 {
		t.Error("the bonus run declares no bonus, or the scale run pays no dividends")
	}
	e.coldOpen(route)
	if m := e.act158Checked(); m != "reversionary_bonus" {
		t.Fatalf("reopened with method %q", m)
	}
	if v, _ := strconv.ParseFloat(e.act158Input("[id='field-dividends.bonus.rate_by_policy_year']"), 64); math.Abs(v-0.025) > 1e-12 {
		t.Errorf("reopened with bonus rate %v", v)
	}

	// Back to the base's method: the bonus terms and the masks go; the
	// unrelated override stays and the run is the base's scale with it.
	e.clickSel(act158Method + " [data-seg-base]")
	e.switchSave()
	if d, ok := act158Dividends(t, file); ok && len(d) > 0 {
		if _, bad := d["bonus"]; bad || d["method"] != nil && d["method"] != "scale" {
			t.Fatalf("Base method left the bonus:\n%s", readText(t, file))
		}
	}
	e.act158Same("back to the scale", e.act158Run(file), e.act158Control("scalectl", act158Head+"discount_rate: 0.045\n"))
	e.coldOpen(route)
	if m := e.act158Checked(); m != "base" {
		t.Errorf("reopened with method %q, want Base", m)
	}
}

// act158BonusProjection is e2eProjection with its endowment line on
// reversionary bonuses (bonus_endowment_uk.yaml) over its with-profits
// records, which take a bonus line (no dividend option).
var act158BonusProjection = strings.Replace(e2eProjection,
	"inforce: modelpoints_endowment.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_endowment.yaml",
	"inforce: modelpoints_bonus_endowment.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: act158_bonus.yaml", 1)

// On over a base already on reversionary bonuses, of each bonus kind:
// the method stays the base's (no scale key written), First bonus year
// changed is the file's one key, it reopens On on the base's method, and
// it runs as the same change written by hand, declaring bonuses.
func TestACT158OnOverBonus(t *testing.T) {
	for _, kind := range []string{"simple", "compound", "super_compound"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnvWith(t, act158BonusProjection)
			base := "format_version: 2\n\nextends: bonus_endowment_uk.yaml\ndividends:\n  bonus:\n    kind: " + kind + "\n"
			if kind == "super_compound" {
				base += "    rate_on_bonuses_by_policy_year: [0.03]\n"
			}
			writeTo(t, filepath.Join(e.td, "act158_bonus.yaml"), base)
			const head = "format_version: 2\n\nextends: ../act158_bonus.yaml\n"
			file := e.sensFile("bonus", "act158_bonus.yaml")
			route := sensRoute("bonus", "endowment", "dividends")
			baseRun := e.act158Run(file)
			e.openSens("bonus", "endowment", file, "dividends")
			if st, b := e.switchState("dividends"); st != "base" || !strings.Contains(b, "on") {
				t.Fatalf("opened %s (%s)", st, b)
			}
			e.pickSwitch("dividends", "on")
			if m := e.act158Checked(); m != "reversionary_bonus" {
				t.Fatalf("On shows method %q, want the base's reversionary bonus", m)
			}
			sel := "[id='field-dividends.bonus.first_bonus_year']"
			e.sensPick(sel, "value")
			e.typeIn(sel+" .num input", "3")
			e.switchSave()
			d, _ := act158Dividends(t, file)
			b, _ := d["bonus"].(map[string]any)
			if len(d) != 1 || len(b) != 1 || fmt.Sprint(b["first_bonus_year"]) != "3" {
				t.Fatalf("On with first bonus year 3 wrote:\n%s", readText(t, file))
			}
			e.coldOpen(route)
			if st, _ := e.switchState("dividends"); st != "on" {
				t.Fatalf("reopened %s", st)
			}
			if m := e.act158Checked(); m != "base" || !strings.Contains(e.act158Text(act158Method), "Reversionary bonus") {
				t.Fatalf("reopened with method %q: %s", m, e.act158Text(act158Method))
			}
			run := e.act158Run(file)
			e.act158Same("first bonus year 3 against its control", run, e.act158Control("bonusctl", head+"dividends:\n  bonus: {first_bonus_year: 3}\n"))
			if act158Sum(t, run, "bonus_declared") == 0 {
				t.Error("the run declares no bonus")
			}
			if len(act158Diff(t, run, baseRun)) == 0 {
				t.Error("first bonus year 3 runs as the base's year 1")
			}
		})
	}
}
