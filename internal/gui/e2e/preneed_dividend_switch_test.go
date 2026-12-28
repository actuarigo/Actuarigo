//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// Walk finding 38: Preneed (funeral) whole life › Dividends › Interest
// adjustment on the starter model, whose preneed.yaml extends
// preneed_base.yaml. As designed: turning a feature
// off removes its settings from the product's file; where the feature is
// inherited from a base file the product's own file states that it is off
// (the base never changes); off reopens off and the run does not apply it;
// on again with nothing typed gives what the page then shows, and the run
// uses exactly that.

const (
	iaFeature = "dividend_interest_adjustment"
	iaRoute   = "/product/us_preneed/dividends/interest_adjustment"
	iaScale   = "[id='field-dividends.interest_adjustment.scale_rate']"
	// divScale is the dividend scale every test's preneed declares.
	divScale = "dividends:\n  method: scale\n  option: cash\n  scale:\n    table: div_scale.csv\n"
	// iaOn is an interest adjustment that moves the dividends: the scale
	// built on 3%, dividends credited at 5%.
	iaOn = "  interest_adjustment:\n    dividend_rate: 0.05\n    scale_rate: 0.03\n"
)

// preneedDiv is the starter model with the dividend scale on preneed,
// its server opened on the all-blocks run.
type preneedDiv struct {
	*env
	model, asm, run string
}

// newPreneedDiv copies the starter model, gives it the dividend scale
// (divScaleCSV) and calls setUp (when not nil) to write
// the assumption files before the server opens the run.
func newPreneedDiv(t *testing.T, setUp func(asm string)) *preneedDiv {
	t.Helper()
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, "../../../examples/starter/model", model, "")
	copyExcept(t, "../../../tables", filepath.Join(dir, "tables"), "")
	asm := filepath.Join(model, "config", "assumptions")
	writeTo(t, filepath.Join(asm, "div_scale.csv"), divScaleCSV())
	if setUp != nil {
		setUp(asm)
	}
	run := filepath.Join(model, "config", "projections", "all_blocks.yaml")
	e := startServer(t, bin, model, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenRunFile(run)
	})
	return &preneedDiv{env: e, model: model, asm: asm, run: run}
}

// divScaleCSV is a dividend scale for every issue age of the starter's
// preneed: 2 per 1,000 of face from the second policy year.
func divScaleCSV() string {
	var b strings.Builder
	b.WriteString("issue_age,policy_year,rate\n")
	for age := 0; age <= 120; age++ {
		for year := 1; year <= 121; year++ {
			rate := "2.00"
			if year == 1 {
				rate = "0.00"
			}
			fmt.Fprintf(&b, "%d,%d,%s\n", age, year, rate)
		}
	}
	return b.String()
}

func writeTo(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hashOf(t *testing.T, path string) string {
	t.Helper()
	return fmt.Sprintf("%x", sha256.Sum256([]byte(readText(t, path))))
}

// starterPreneed is the starter's own preneed.yaml.
func starterPreneed(t *testing.T) string {
	t.Helper()
	return readText(t, "../../../examples/starter/model/config/assumptions/preneed.yaml")
}

// iaShown is the interest adjustment page as drawn: whether its switch is
// on and each field's boxes (the choices' selected values included).
type iaShown struct {
	On     bool
	Fields map[string]string
}

func (p *preneedDiv) shown() iaShown {
	p.t.Helper()
	var s iaShown
	p.js(`(() => {
		const sw = document.querySelector("#feature-`+iaFeature+` [data-sens-switch]");
		const on = sw ? sw.dataset.sensSwitch !== "off" && !!document.querySelector("[id='field-dividends.interest_adjustment.scale_rate']")
			: !!document.querySelector("[data-master=`+iaFeature+`].on");
		const fields = {};
		for (const f of document.querySelectorAll("#main [id^='field-dividends.interest_adjustment.']")) {
			const vals = [...f.querySelectorAll("input:not([type=radio]):not([type=checkbox]), select")].map((i) => i.value).filter((v) => v !== "");
			const picked = [...f.querySelectorAll("label.on[data-value], label[aria-checked=true][data-value], input[type=radio]:checked")].map((l) => l.dataset.value || l.value);
			fields[f.id.slice("field-dividends.interest_adjustment.".length)] = [...picked, ...vals].join(" ");
		}
		return { On: on, Fields: fields };
	})()`, &s)
	return s
}

// coldShown is the page opened afresh.
func (p *preneedDiv) coldShown(route string) iaShown {
	p.t.Helper()
	p.coldOpen(route)
	p.wait(`!!document.querySelector("[data-master=` + iaFeature + `], #feature-` + iaFeature + ` [data-sens-switch]")`)
	return p.shown()
}

// flipMaster flips the product page's interest adjustment switch, saying
// Turn off to the question it asks.
func (p *preneedDiv) flipMaster(on bool) {
	p.t.Helper()
	p.clickSel("[data-master=" + iaFeature + "] .switch")
	p.js(`new Promise((r) => setTimeout(() => { const b = [...document.querySelectorAll(".modal button, dialog button")].find((x) => /^Turn off$/.test(x.textContent)); if (b) b.click(); r(true); }, 150))`, nil)
	if on {
		p.wait(`!!document.querySelector("[data-master=` + iaFeature + `].on") && !!document.querySelector("` + iaScale + `")`)
	} else {
		p.wait(`!document.querySelector("[data-master=` + iaFeature + `].on") && !document.querySelector("` + iaScale + `")`)
	}
}

// runPreneed runs the preneed line (and sens, when not "", a sensitivities
// file) and returns the run's output folder.
func (p *preneedDiv) runPreneed(sens string, only ...string) string {
	p.t.Helper()
	rf, err := runner.LoadRunFile(p.run)
	if err != nil {
		p.t.Fatal(err)
	}
	o := rf.Options(p.run)
	o.Out, o.Lines, o.Sensitivities, o.Detail = filepath.Join(p.t.TempDir(), "out"), "us_preneed", sens, ""
	o.SensitivitiesRun = only
	if err := runner.Run(context.Background(), o); err != nil {
		p.t.Fatalf("the run: %v", err)
	}
	return o.Out
}

// lineOutputs are the CSV files under dir (a line's results), by path
// within it, as written.
func lineOutputs(t *testing.T, dir string) map[string][]byte {
	return outputsOf(t, dir, false)
}

// unsigned are lineOutputs with the columns that name or fingerprint the
// input files (aggregate_summary.csv's *_sha256 and basis_sources)
// blanked: two runs on files written differently that state the same
// assumptions compare equal.
func unsigned(t *testing.T, dir string) map[string][]byte {
	return outputsOf(t, dir, true)
}

func outputsOf(t *testing.T, dir string, blankSHA bool) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".csv") {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if blankSHA {
			raw = blankSHAColumns(t, raw)
		}
		out[rel] = raw
		return nil
	})
	if err != nil {
		t.Fatalf("reading the results under %s: %v", dir, err)
	}
	if len(out) == 0 {
		t.Fatalf("no results under %s", dir)
	}
	return out
}

// blankSHAColumns is a CSV with its *_sha256 and basis_sources columns
// blanked.
func blankSHAColumns(t *testing.T, raw []byte) []byte {
	t.Helper()
	head, _, _ := bytes.Cut(raw, []byte("\n"))
	if !bytes.Contains(head, []byte("_sha256")) && !bytes.Contains(head, []byte("basis_sources")) {
		return raw
	}
	rows := csvRows(t, raw)
	var cols []int
	for i, h := range rows[0] {
		if strings.HasSuffix(h, "_sha256") || h == "basis_sources" {
			cols = append(cols, i)
		}
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	for i, r := range rows {
		if i > 0 {
			for _, c := range cols {
				r[c] = ""
			}
		}
		w.Write(r)
	}
	w.Flush()
	return b.Bytes()
}

// differing are the files of a and b that differ, or that only one has.
func differing(a, b map[string][]byte) []string {
	var out []string
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			out = append(out, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// sameRun fails unless the two line results are byte-identical.
func samePreneedRun(t *testing.T, what string, a, b map[string][]byte) {
	t.Helper()
	if d := differing(a, b); len(d) > 0 {
		t.Errorf("%s: the results differ in %v", what, d)
		for _, f := range d {
			la, lb := strings.Split(string(a[f]), "\n"), strings.Split(string(b[f]), "\n")
			for i := 0; i < len(la) && i < len(lb); i++ {
				if la[i] != lb[i] {
					t.Logf("%s line %d:\n%.2000s\n%.2000s\nheader %.2000s", f, i+1, la[i], lb[i], la[0])
					break
				}
			}
		}
	}
}

// dividendsMoved fails unless the line's dividends differ between a and b,
// and logs the figure that moves: the first month's dividends where they
// do, in the line's cash flows.
func dividendsMoved(t *testing.T, what string, a, b map[string][]byte) {
	t.Helper()
	const file = "aggregate_cashflows.csv"
	ra, rb := csvRows(t, a[file]), csvRows(t, b[file])
	col := slices.Index(ra[0], "dividends")
	month, group := slices.Index(ra[0], "month"), slices.Index(ra[0], "group")
	if col < 0 || month < 0 || len(ra) != len(rb) {
		t.Fatalf("%s: %s has no dividends column (%v)", what, file, ra[0])
	}
	for i := 1; i < len(ra); i++ {
		if ra[i][col] != rb[i][col] {
			t.Logf("%s: %s, group %s, month %s, dividends: %s against %s", what, file, ra[i][group], ra[i][month], ra[i][col], rb[i][col])
			return
		}
	}
	t.Errorf("%s: the dividends in %s do not move", what, file)
}

func csvRows(t *testing.T, raw []byte) [][]string {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("cash flows: %v (%d rows)", err, len(rows))
	}
	return rows
}

// explicitIA is the interest adjustment block stating the values a page
// shows (each field's boxes: dividend_rate's "rate <value> [<floor>]",
// the base's kind and, for a reserve table, its tables), under dividends:.
func explicitIA(t *testing.T, s iaShown) string {
	t.Helper()
	nums := func(k string) []string {
		var out []string
		for _, f := range strings.Fields(s.Fields[k]) {
			if _, err := strconv.ParseFloat(f, 64); err == nil {
				out = append(out, f)
			}
		}
		if len(out) == 0 {
			t.Fatalf("%s shows no number: %q", k, s.Fields[k])
		}
		return out
	}
	first := func(k string) string {
		f := strings.Fields(s.Fields[k])
		if len(f) == 0 {
			t.Fatalf("%s shows nothing", k)
		}
		return f[0]
	}
	rate := nums("dividend_rate")
	dr := rate[0]
	if len(rate) > 1 {
		dr = "{rate: " + rate[0] + ", floor: " + rate[1] + "}"
	}
	base := "\n    base:\n      kind: " + first("base.kind")
	if first("base.kind") == "reserve_table" {
		base += "\n      table: " + first("base.table") + "\n      net_premium: {table: " + first("base.net_premium.table") + "}"
	}
	return "  interest_adjustment:\n    dividend_rate: " + dr + "\n    scale_rate: " + nums("scale_rate")[len(nums("scale_rate"))-1] +
		base + "\n    pua_base: " + first("pua_base") + "\n"
}

// The finding's own steps, with the adjustment the product's own (its base
// has none): on, a rate typed, saved, reopens on and moves the run; off
// removes the settings from the file (no ~: nothing is inherited to switch
// off), reopens off, and the run is the one never turned on; on again with
// nothing typed saves what the page shows, and the run is that of a file
// stating those values.
func TestPreneedInterestAdjustmentOwn(t *testing.T) {
	var own string
	p := newPreneedDiv(t, func(asm string) {
		own = starterPreneed(t) + divScale
		writeTo(t, filepath.Join(asm, "preneed.yaml"), own)
	})
	file := filepath.Join(p.asm, "preneed.yaml")
	baseHash := hashOf(t, filepath.Join(p.asm, "preneed_base.yaml"))
	never := lineOutputs(t, filepath.Join(p.runPreneed(""), "us_preneed"))

	// On, the scale's rate typed.
	if s := p.coldShown(iaRoute); s.On {
		t.Fatalf("the adjustment opens on: %+v", s)
	}
	p.flipMaster(true)
	p.typeIn(iaScale+" .num input", "0.03")
	p.saveSens("On")
	if v, ok := ownAt(t, file, "dividends.interest_adjustment.scale_rate"); !ok || v != 0.03 {
		t.Fatalf("On: scale_rate %v (set %v):\n%s", v, ok, readText(t, file))
	}
	if s := p.coldShown(iaRoute); !s.On || !strings.Contains(s.Fields["scale_rate"], "0.03") {
		t.Fatalf("On saved, reopened %+v", s)
	}
	on := lineOutputs(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	dividendsMoved(t, "on against never on", never, on)

	// Off: the settings leave the file; nothing is written in their place.
	p.flipMaster(false)
	p.saveSens("Off")
	t.Logf("off, the file:\n%s", readText(t, file))
	if v, ok := ownAt(t, file, "dividends.interest_adjustment"); ok {
		t.Errorf("Off: the file still sets the interest adjustment (%v), want it removed:\n%s", v, readText(t, file))
	}
	if got := readText(t, file); got != own {
		t.Errorf("Off: the file is not the one before the adjustment was turned on:\n%s", got)
	}
	if s := p.coldShown(iaRoute); s.On {
		t.Errorf("Off saved, reopened on: %+v", s)
	}
	off := lineOutputs(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	samePreneedRun(t, "off against never on", never, off)
	dividendsMoved(t, "on against off", off, on)

	// On again, nothing typed: what the page shows is saved and run.
	p.flipMaster(true)
	shown := p.shown()
	t.Logf("on again, the page shows %v", shown.Fields)
	p.saveSens("On again")
	if s := p.coldShown(iaRoute); !s.On || !maps.Equal(s.Fields, shown.Fields) {
		t.Errorf("On again: shown %+v, reopened %+v", shown, s)
	}
	t.Logf("on again, preneed.yaml:\n%s", readText(t, file))
	again := unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	saved := readText(t, file)
	writeTo(t, file, own+explicitIA(t, shown))
	stated := unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	writeTo(t, file, saved)
	samePreneedRun(t, "on again against a file stating what the page showed", stated, again)

	if h := hashOf(t, filepath.Join(p.asm, "preneed_base.yaml")); h != baseHash {
		t.Errorf("preneed_base.yaml was written")
	}
	p.noErrors("preneed interest adjustment, own")
}

// The adjustment inherited from a base file (preneed.yaml extends
// preneed_ia_base.yaml, which holds the scale and the adjustment): off
// states it off in preneed.yaml and the run is the base's without it; on
// again with nothing typed runs exactly what the page shows. The base file
// never changes.
func TestPreneedInterestAdjustmentInherited(t *testing.T) {
	stub := "format_version: 2\n\nextends: preneed_ia_base.yaml\n"
	p := newPreneedDiv(t, func(asm string) {
		writeTo(t, filepath.Join(asm, "preneed_ia_base.yaml"), starterPreneed(t)+divScale+iaOn)
		writeTo(t, filepath.Join(asm, "preneed_no_ia.yaml"), starterPreneed(t)+divScale)
		writeTo(t, filepath.Join(asm, "preneed.yaml"), stub)
	})
	file := filepath.Join(p.asm, "preneed.yaml")
	basePath := filepath.Join(p.asm, "preneed_ia_base.yaml")
	baseHash := hashOf(t, basePath)
	t.Logf("preneed_ia_base.yaml sha256 %s", baseHash)
	baseSame := func(where string) {
		t.Helper()
		if h := hashOf(t, basePath); h != baseHash {
			t.Errorf("%s: the base file changed (sha256 %s):\n%s", where, h, readText(t, basePath))
		}
	}
	runWith := func(text string) map[string][]byte {
		t.Helper()
		saved := readText(t, file)
		writeTo(t, file, text)
		defer writeTo(t, file, saved)
		return unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	}
	never := runWith("format_version: 2\n\nextends: preneed_no_ia.yaml\n")

	// On, as inherited.
	if s := p.coldShown(iaRoute); !s.On || !strings.Contains(s.Fields["scale_rate"], "0.03") {
		t.Fatalf("the inherited adjustment opens %+v", s)
	}
	on := unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	dividendsMoved(t, "inherited on against never on", never, on)

	// Off: preneed.yaml states it off; the base is untouched.
	p.flipMaster(false)
	p.saveSens("Off")
	t.Logf("off, the file:\n%s", readText(t, file))
	if got, want := readText(t, file), stub+"dividends:\n  interest_adjustment: ~\n"; got != want {
		t.Errorf("Off wrote:\n%s\nwant:\n%s", got, want)
	}
	baseSame("off")
	if s := p.coldShown(iaRoute); s.On {
		t.Errorf("Off saved, reopened on: %+v", s)
	}
	off := unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	samePreneedRun(t, "inherited, off against never on", never, off)

	// On again, nothing typed.
	p.flipMaster(true)
	shown := p.shown()
	t.Logf("on again, the page shows %v", shown.Fields)
	p.saveSens("On again")
	baseSame("on again")
	if s := p.coldShown(iaRoute); !s.On || !maps.Equal(s.Fields, shown.Fields) {
		t.Errorf("On again: shown %+v, reopened %+v", shown, s)
	}
	t.Logf("on again, preneed.yaml:\n%s", readText(t, file))
	again := unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	stated := runWith(stub + "dividends:\n" + explicitIA(t, shown))
	samePreneedRun(t, "inherited, on again against a file stating what the page showed", stated, again)
	baseSame("end")
	p.noErrors("preneed interest adjustment, inherited")
}

// The same three states in a preneed sensitivity over a base with the
// adjustment on: off states it off in the sensitivity's file and its run
// is the one with no adjustment; on again with nothing typed inherits
// what the page shows (the base's), and its run is that of a sensitivity
// stating those values.
func TestPreneedInterestAdjustmentSensitivity(t *testing.T) {
	var sens string
	p := newPreneedDiv(t, func(asm string) {
		writeTo(t, filepath.Join(asm, "preneed.yaml"), starterPreneed(t)+divScale+iaOn)
		writeTo(t, filepath.Join(asm, "preneed_no_ia.yaml"), starterPreneed(t)+divScale)
		dir := filepath.Join(filepath.Dir(asm), "projections")
		writeTo(t, filepath.Join(dir, "sens", "ia.yaml"), "format_version: 2\n\nextends: ../../assumptions/preneed.yaml\n")
		writeTo(t, filepath.Join(dir, "sens", "never.yaml"), "format_version: 2\n\nextends: ../../assumptions/preneed_no_ia.yaml\n")
		sens = filepath.Join(dir, "sensitivities.yaml")
		writeTo(t, sens, "format_version: 2\n\nsensitivities:\n"+
			"  - name: ia\n    lines:\n      us_preneed: sens/ia.yaml\n"+
			"  - name: never\n    lines:\n      us_preneed: sens/never.yaml\n")
		run := filepath.Join(dir, "all_blocks.yaml")
		writeTo(t, run, readText(t, run)+"sensitivities: sensitivities.yaml\n")
	})
	file := filepath.Join(filepath.Dir(p.run), "sens", "ia.yaml")
	basePath := filepath.Join(p.asm, "preneed.yaml")
	baseHash := hashOf(t, basePath)
	route := sensRoute("ia", "us_preneed", "dividends/interest_adjustment")
	results := func(name string) map[string][]byte {
		t.Helper()
		return unsigned(t, filepath.Join(p.runPreneed(sens, name), "sensitivities", name, "us_preneed"))
	}
	initial := readText(t, file)

	if st, base := p.coldSwitch(route); st != "base" || base != "Base · on" {
		t.Fatalf("the sensitivity opens %s (%s), want base (Base · on)", st, base)
	}

	// Off.
	p.pickSwitch(iaFeature, "off")
	p.saveSens("Off")
	t.Logf("off, the file:\n%s", readText(t, file))
	if v, ok := ownAt(t, file, "dividends.interest_adjustment"); !ok || v != nil {
		t.Errorf("Off saved as %v (set %v):\n%s", v, ok, readText(t, file))
	}
	if st, _ := p.coldSwitch(route); st != "off" {
		t.Errorf("Off saved, reopened %s", st)
	}
	off := readText(t, file)

	// On again, nothing typed: the base's values, as the page shows them.
	p.pickSwitch(iaFeature, "on")
	shown := p.shown()
	t.Logf("on again, the page shows %v", shown.Fields)
	p.saveSens("On again")
	if st, _ := p.coldSwitch(route); st == "off" {
		t.Errorf("On again saved, reopened off")
	}
	for k, v := range shown.Fields {
		// The value itself (dividend_rate's after its "rate" choice).
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		if got := p.fieldText("[id='field-dividends.interest_adjustment." + k + "']"); !strings.Contains(got, f[len(f)-1]) {
			t.Errorf("On again: %s showed %q, reopened %q", k, v, got)
		}
	}
	t.Logf("on again, the sensitivity's file:\n%s", readText(t, file))
	p.noErrors("preneed interest adjustment, sensitivity")

	// Project the exact sensitivity files from each reopen after finishing
	// the browser work. Include the original and explicit controls.
	saved := readText(t, file)
	defer writeTo(t, file, saved)
	never := results("never")
	writeTo(t, file, initial)
	on := results("ia")
	dividendsMoved(t, "sensitivity on against never on", never, on)
	writeTo(t, file, off)
	samePreneedRun(t, "sensitivity off against never on", never, results("ia"))
	writeTo(t, file, saved)
	again := results("ia")
	writeTo(t, file, "format_version: 2\n\nextends: ../../assumptions/preneed.yaml\ndividends:\n"+explicitIA(t, shown))
	stated := results("ia")
	samePreneedRun(t, "sensitivity on again against one stating what the page showed", stated, again)
	if h := hashOf(t, basePath); h != baseHash {
		t.Errorf("the sensitivity's base changed")
	}
}

// coldSwitch opens route afresh and gives the interest adjustment's
// sensitivity switch.
func (p *preneedDiv) coldSwitch(route string) (state, base string) {
	p.t.Helper()
	p.coldOpen(route)
	return p.switchState(iaFeature)
}

// reserveTables are a reserve table (per 1,000, issue age by policy
// year) and a net premium table (per 1,000 by issue age) for every issue
// age of the starter's preneed.
func reserveTables(asm string, t *testing.T) {
	t.Helper()
	var r, np strings.Builder
	r.WriteString("issue_age,policy_year,rate\n")
	np.WriteString("issue_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&np, "%d,10.00\n", age)
		for year := 1; year <= 121; year++ {
			fmt.Fprintf(&r, "%d,%d,%d.00\n", age, year, 20+year)
		}
	}
	writeTo(t, filepath.Join(asm, "div_res.csv"), r.String())
	writeTo(t, filepath.Join(asm, "div_np.csv"), np.String())
}

// The adjustment inherited from a base that sets every key the page can
// hide (a dividend rate with a floor, a reserve table base with its
// tables, PUA dividends adjusted): on as inherited, off, on again with
// nothing typed, off, on again, each saved and reopened afresh. Off runs
// as never on; each on again runs exactly what the page shows (a file
// stating those values over a base with no adjustment): nothing hidden
// comes in from the base. The base never changes.
func TestPreneedInterestAdjustmentInheritedHidden(t *testing.T) {
	stub := "format_version: 2\n\nextends: preneed_ia_base.yaml\n"
	const hidden = "  interest_adjustment:\n    dividend_rate: {rate: 0.055, floor: 0.02}\n    scale_rate: 0.035\n" +
		"    base: {kind: reserve_table, table: div_res.csv, net_premium: {table: div_np.csv}}\n    pua_base: pua_cash_value\n"
	p := newPreneedDiv(t, func(asm string) {
		reserveTables(asm, t)
		writeTo(t, filepath.Join(asm, "preneed_ia_base.yaml"), starterPreneed(t)+divScale+hidden)
		writeTo(t, filepath.Join(asm, "preneed_no_ia.yaml"), starterPreneed(t)+divScale)
		writeTo(t, filepath.Join(asm, "preneed.yaml"), stub)
	})
	file := filepath.Join(p.asm, "preneed.yaml")
	basePath := filepath.Join(p.asm, "preneed_ia_base.yaml")
	baseHash := hashOf(t, basePath)
	t.Logf("preneed_ia_base.yaml sha256 %s", baseHash)
	runWith := func(text string) map[string][]byte {
		t.Helper()
		saved := readText(t, file)
		writeTo(t, file, text)
		defer writeTo(t, file, saved)
		return unsigned(t, filepath.Join(p.runPreneed(""), "us_preneed"))
	}
	// Capture the actual saved files and independent controls while the
	// browser is live. Run the full projections after the last reopen so
	// engine time does not consume the browser's interaction deadline.
	type comparison struct{ where, saved, control string }
	var checks []comparison
	const never = "format_version: 2\n\nextends: preneed_no_ia.yaml\n"
	if s := p.coldShown(iaRoute); !s.On || !strings.Contains(s.Fields["base.kind"], "reserve_table") {
		t.Fatalf("the inherited adjustment opens %+v", s)
	}
	on := readText(t, file)

	for cycle := 1; cycle <= 2; cycle++ {
		where := fmt.Sprintf("cycle %d", cycle)
		p.coldShown(iaRoute)
		p.flipMaster(false)
		p.saveSens(where + ": Off")
		if got, want := readText(t, file), stub+"dividends:\n  interest_adjustment: ~\n"; got != want {
			t.Errorf("%s: Off wrote:\n%s\nwant:\n%s", where, got, want)
		}
		if s := p.coldShown(iaRoute); s.On {
			t.Errorf("%s: Off saved, reopened on: %+v", where, s)
		}
		checks = append(checks, comparison{where + ": off against never on", readText(t, file), never})

		p.flipMaster(true)
		shown := p.shown()
		t.Logf("%s: on again, the page shows %v", where, shown.Fields)
		p.saveSens(where + ": On again")
		t.Logf("%s: on again, preneed.yaml:\n%s", where, readText(t, file))
		if s := p.coldShown(iaRoute); !s.On || !maps.Equal(s.Fields, shown.Fields) {
			t.Errorf("%s: on again: shown %+v, reopened %+v", where, shown, s)
		}
		checks = append(checks, comparison{where + ": on again against a file stating what the page showed", readText(t, file), never + "dividends:\n" + explicitIA(t, shown)})
		if h := hashOf(t, basePath); h != baseHash {
			t.Errorf("%s: the base file changed:\n%s", where, readText(t, basePath))
		}
	}

	// The base's reserve table chosen away on the page (its tables hidden,
	// still held), then off and on again without leaving the page: the
	// page shows the choice it had, and the hidden tables are not saved.
	writeTo(t, file, stub)
	p.coldShown(iaRoute)
	p.clickSel("[id='field-dividends.interest_adjustment.base.kind'] label[data-value=cash_value]")
	p.wait(`!document.querySelector("[id='field-dividends.interest_adjustment.base.table']")`)
	p.flipMaster(false)
	p.flipMaster(true)
	shown := p.shown()
	t.Logf("same page: on again, the page shows %v", shown.Fields)
	p.saveSens("same page: On again")
	t.Logf("same page: on again, preneed.yaml:\n%s", readText(t, file))
	if s := p.coldShown(iaRoute); !s.On || !maps.Equal(s.Fields, shown.Fields) {
		t.Errorf("same page: on again: shown %+v, reopened %+v", shown, s)
	}
	checks = append(checks, comparison{"same page: on again against a file stating what the page showed", readText(t, file), never + "dividends:\n" + explicitIA(t, shown)})
	if h := hashOf(t, basePath); h != baseHash {
		t.Errorf("same page: the base file changed")
	}
	p.noErrors("preneed interest adjustment, inherited, hidden keys")

	// Reuse only byte-identical control inputs. Exercise every saved file,
	// including both Off/On cycles, and compare every output as before.
	controls := map[string]map[string][]byte{never: runWith(never)}
	dividendsMoved(t, "inherited on against never on", controls[never], runWith(on))
	for _, check := range checks {
		if controls[check.control] == nil {
			controls[check.control] = runWith(check.control)
		}
		samePreneedRun(t, check.where, controls[check.control], runWith(check.saved))
		if hashOf(t, basePath) != baseHash {
			t.Fatalf("%s: base changed during projection", check.where)
		}
	}
}
