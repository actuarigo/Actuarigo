//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A Default a page offers is one its Save takes: picked, saved, reopened
// from disk still on Default, and run as the input left out, against a
// file written by hand. (ACT-188, 189, 191, 205, 206, 210 and 211; a
// source the save refuses is not offered, ACT-213.)

// pickDefault picks Default in row's source menu, saves and reopens route
// from disk; it gives the row's text there. The row must reopen on
// Default.
func (e *env) pickDefault(route, row string) string {
	e.t.Helper()
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	e.sensPick(row, "default")
	e.wait(`document.querySelector("` + row + ` .src").textContent.includes("Default")`)
	e.saveSens(row + " on Default")
	e.coldOpen(route)
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	// What Default means is in the box's placeholder.
	var means string
	e.js(`[...document.querySelectorAll("`+row+` input")].map((i) => i.placeholder).join(" ")`, &means)
	text := e.fieldText(row) + " " + means
	if !strings.Contains(text, "Default") {
		e.t.Fatalf("%s reopened as %q, want Default", row, text)
	}
	return text
}

// lineNumbers are line's results on an assumptions file of the copy, its
// provenance columns left out.
func (e *env) lineNumbers(line, file string) map[string]string {
	e.t.Helper()
	return act258Numbers(e.t, e.moreRun(line, "assumptions: "+e.lineFile(line)+",", file))
}

// over writes a file of the copy that extends base with body, and gives
// its name.
func (e *env) over(name, base, body string) string {
	e.t.Helper()
	writeTo(e.t, filepath.Join(e.td, name), "format_version: 2\n\nextends: "+base+"\n"+body)
	return name
}

// stressNumbers are the coverage model's results under an asset stress
// file (key all_portfolios, or portfolios: {coverage: file}).
func stressNumbers(t *testing.T, model, file string, every bool) map[string]string {
	t.Helper()
	dir := t.TempDir()
	sens := filepath.Join(dir, "sensitivities.yaml")
	key := "portfolios:\n      coverage: " + file
	if every {
		key = "all_portfolios: " + file
	}
	writeTo(t, sens, "format_version: 2\nsensitivities:\n  - name: probe\n    "+key+"\n")
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out, o.Sensitivities = filepath.Join(dir, "out"), sens
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the run on %s: %v", file, err)
	}
	out := map[string]string{}
	root := filepath.Join(o.Out, "sensitivities", "probe")
	filepath.Walk(root, func(p string, i os.FileInfo, err error) error {
		if err != nil || i.IsDir() || !strings.HasSuffix(p, ".csv") || i.Name() == "run_inputs.csv" {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		out[rel] = readText(t, p)
		return nil
	})
	return act258Numbers(t, out)
}

// stressDefault picks Default on a class key of the coverage model's
// stress, whose class file gives it own (put in place of shipped, the
// value the model comes with): the file holds only that key at
// none, it reopens on Default, and the run is the one with own taken out
// of the class's file.
func stressDefault(t *testing.T, every bool, section, key, classFile, shipped, own, want string) {
	req, portfolio := `{name: "k", portfolios: ["coverage"]}`, "coverage"
	file := "coverage_k.yaml"
	if every {
		req, portfolio, file = `{name: "k", all_portfolios: true}`, "", "all_portfolios_k.yaml"
	}
	e, model := sn3aEnv(t, "assets_coverage", req)
	file = filepath.Join(model, "sens", file)
	class := filepath.Join(model, "assets", classFile)
	given := readText(t, class)
	if !strings.Contains(given, shipped) {
		t.Fatalf("%s no longer holds %q", classFile, shipped)
	}
	given = strings.Replace(given, shipped, own, 1)
	writeTo(t, class, given)
	untouched := readText(t, file)
	row := "[id='field-" + key + "']"
	route := stressRoute("k", portfolio, section)
	e.openStress("k", portfolio, section)
	text := e.pickDefault(route, row)
	if !strings.Contains(text, want) {
		t.Errorf("the row reads %q, want its Default %q", text, want)
	}
	block, leaf, _ := strings.Cut(key, ".")
	if got := sensKeys(t, file); !strings.HasSuffix(got, "|"+block+":|"+leaf+": ~") {
		t.Errorf("the file: %s", got)
	}
	if readText(t, class) != given {
		t.Error("the class's own file changed")
	}
	got := stressNumbers(t, model, file, every)

	// The control: the class's file without the block, no stress on it.
	ctl := filepath.Join(model, "sens", "control.yaml")
	writeTo(t, ctl, untouched)
	base := stressNumbers(t, model, ctl, every)
	writeTo(t, class, strings.Replace(given, own, "", 1))
	left := stressNumbers(t, model, ctl, every)
	writeTo(t, class, given)
	if !act258Same(t, "Default against the block left out", left, got) {
		t.Error("Default does not run as the input left out")
	}
	if act258Same(nil, "", base, left) {
		t.Error("the class's own value runs as Default: the comparison proves nothing")
	}

	// Back to Base: the stress holds nothing again.
	e.sensPick(row, "base")
	e.saveSens("Base")
	if got := sensKeys(t, file); strings.Contains(got, block) {
		t.Errorf("Base left %s", got)
	}
	e.noErrors("Default on " + key)
}

// ACT-188 (K22): Prepayment rate on Default, held to maturity.
func TestPrepaymentRateDefault(t *testing.T) {
	for _, every := range []bool{false, true} {
		t.Run(map[bool]string{false: "portfolio", true: "every"}[every], func(t *testing.T) {
			stressDefault(t, every, "class/cml/prepayments", "prepayment.cpr", "mortgage_assumptions.yaml", "prepayment:\n  cpr: [0, 0.02, 0.05]\n", "prepayment:\n  cpr: [0, 0.02, 0.05]\n", "held to maturity")
		})
	}
}

// ACT-189 (K23): Call threshold on Default, 0.01.
func TestCallThresholdDefault(t *testing.T) {
	for _, every := range []bool{false, true} {
		t.Run(map[bool]string{false: "portfolio", true: "every"}[every], func(t *testing.T) {
			stressDefault(t, every, "class/bonds/calls", "calls.threshold", "bonds_assumptions.yaml", "calls:\n  threshold: 0.01\n", "calls:\n  threshold: 0.9\n", "0.01")
		})
	}
}

// improvesBy is the Improves by row of Mortality › Improvement.
const improvesBy = "[data-improvement] [data-part='rate']"

// improvementDefault picks Default on Improves by at route, whose saved
// file is file of line: it runs as a file by hand with no rate, and as no
// improvement, where the 1% it had moves the run.
func (e *env) improvementDefault(route, line, file, plain string) {
	t := e.t
	t.Helper()
	had := e.lineNumbers(line, file)
	e.coldOpen(route)
	if text := e.pickDefault(route, improvesBy); strings.Contains(text, "0.01") {
		t.Errorf("Improves by still reads the rate: %q", text)
	}
	if e.has("[data-improvement-type=none]") {
		t.Error("Improvement reopened as None: Default is a blank rate, the type kept")
	}
	if text := e.readFile(file); strings.Contains(text, "rate: 0.01") || !strings.Contains(text, "generational") {
		t.Errorf("the file:\n%s", text)
	}
	got := e.lineNumbers(line, file)
	absent := e.over("k_absent.yaml", plain, "mortality:\n  improvement:\n    - value: {type: generational, base_year: 2015}\n")
	none := e.over("k_none.yaml", plain, "mortality:\n  improvement: ~\n")
	if !act258Same(t, "Default against the rate left out", e.lineNumbers(line, absent), got) || !act258Same(t, "Default against no improvement", e.lineNumbers(line, none), got) {
		t.Error("Default does not run as the rate left out")
	}
	if act258Same(nil, "", had, got) {
		t.Error("the 1% rate runs as Default: the comparison proves nothing")
	}
	e.noErrors("Improves by on Default")
}

// ACT-191 (K25): Preneed › Mortality › Improves by on Default, on a
// product over a base that improves, and one that gives its own rate.
func TestImprovesByDefaultProduct(t *testing.T) {
	const improving = "mortality:\n  improvement: {rate: 0.01, type: generational, base_year: 2015}\n"
	for name, own := range map[string]string{"base": "", "own": improving} {
		t.Run(name, func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions.yaml", "assumptions: k_preneed.yaml", 1))
			e.over("k_base.yaml", "liability_assumptions.yaml", improving)
			file := e.over("k_preneed.yaml", "k_base.yaml", "basis_name: k_preneed\n"+own)
			base := e.readFile("k_base.yaml")
			e.improvementDefault("/product/preneed/mortality", "preneed", file, "liability_assumptions.yaml")
			if e.readFile("k_base.yaml") != base {
				t.Error("the base changed")
			}
		})
	}
}

// ACT-211 (K54): the same on an endowment sensitivity.
func TestImprovesByDefaultSensitivity(t *testing.T) {
	e := newEnv(t)
	file := e.sensFile("k", "liability_assumptions_endowment.yaml")
	writeTo(t, file, readText(t, file)+"mortality:\n  improvement:\n    rate: 0.014\n")
	e.addSens("k", "endowment", file)
	e.improvementDefault(sensRoute("k", "endowment", "mortality"), "endowment", "sens/k.yaml", "liability_assumptions_endowment.yaml")
	// Back to Base: the base's 1%.
	e.sensPick(improvesBy, "base")
	e.wait(`!!document.querySelector("dialog .dfoot .primary")`) // asked first: its own value goes
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`document.querySelector("` + improvesBy + ` .src").textContent.includes("Base")`)
	e.saveSens("Base")
	if !act258Same(t, "Base", e.lineNumbers("endowment", "liability_assumptions_endowment.yaml"), e.lineNumbers("endowment", "sens/k.yaml")) {
		t.Error("Base does not run as the base")
	}
}

// dynParts are a dynamic lapse whose limits bind and whose sensitivity
// moves the run: each part's Default changes the results.
var dynParts = [][2]string{{"market_rate", "{tenor: 5y}"}, {"sensitivity", "60"}, {"floor", "0.9"}, {"cap", "1.05"}}

// dynBlock is that dynamic lapse less the part without ("" none).
func dynBlock(without string) string {
	var parts []string
	for _, p := range dynParts {
		if p[0] != without {
			parts = append(parts, p[0]+": "+p[1])
		}
	}
	return "lapse:\n  dynamic:\n    - value: {" + strings.Join(parts, ", ") + "}\n"
}

// dynDefaults are the parts' Defaults, as the loader reads them left out.
var dynDefaults = map[string]string{"cap": "no limit", "floor": "0", "sensitivity": "0"}

func dynEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, strings.NewReplacer(
		"assumptions: liability_assumptions_fda.yaml", "assumptions: k_fda.yaml",
		"assumptions: liability_assumptions_fia.yaml", "assumptions: k_fia.yaml",
		"assumptions: liability_assumptions_ul.yaml", "assumptions: k_ul.yaml").Replace(e2eProjection))
	for _, p := range []string{"fda", "fia", "ul"} {
		e.over("k_"+p+".yaml", "liability_assumptions_"+p+".yaml", dynBlock(""))
	}
	// Dynamic lapse reads a fixed strategy: the FIA's records holding none go.
	var held []string
	for _, l := range strings.Split(e.readFile("modelpoints_fia.csv"), "\n") {
		if id, _, _ := strings.Cut(l, ","); !slices.Contains([]string{"ONE_M60", "TWO_YEAR_F62", "MINCV_F72", "MVA_HIGH_M66"}, id) {
			held = append(held, l)
		}
	}
	writeTo(t, filepath.Join(e.td, "modelpoints_fia.csv"), strings.Join(held, "\n"))
	return e
}

// dynDefault picks part's Default at route and checks file: the part left
// out, its row naming what that means, the read-back no invented cap.
func (e *env) dynDefault(route, part, file string) {
	t := e.t
	t.Helper()
	e.coldOpen(route)
	row := "[data-dynamic-lapse] [data-dyn='" + part + "']"
	if text := e.pickDefault(route, row); !strings.Contains(text, dynDefaults[part]) {
		t.Errorf("%s reads %q, want its Default %q", part, text, dynDefaults[part])
	}
	if text := e.readFile(file); strings.Contains(text, part+":") || !strings.Contains(text, "tenor: 5y") {
		t.Errorf("%s on Default, the file:\n%s", part, text)
	}
	if text := e.fieldText("#main"); strings.Contains(text, "Infinity") || strings.Contains(text, "e+308") || strings.Contains(text, "17976931") {
		t.Errorf("%s on Default, the page reads %q", part, text)
	}
}

// ACT-206 (K58): each of dynamic lapse's Defaults, on the MYGA's
// sensitivity, the FIA's sensitivity and page, and the UL's page.
func TestDynamicLapseDefaults(t *testing.T) {
	for _, tc := range []struct{ name, line, file string }{
		{"myga sensitivity", "fda", "sens/k.yaml"}, {"fia sensitivity", "fia", "sens/k.yaml"}, {"fia product", "fia", "k_fia.yaml"}, {"ul product", "ul", "k_ul.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := dynEnv(t)
			route := "/product/" + tc.line + "/lapse/dynamic"
			if strings.HasPrefix(tc.file, "sens/") {
				e.addSens("k", tc.line, e.sensFile("k", "k_"+tc.line+".yaml"))
				route = sensRoute("k", tc.line, "lapse/dynamic")
			}
			start := e.readFile(tc.file)
			given := e.lineNumbers(tc.line, "k_"+tc.line+".yaml")
			moved := 0
			for _, part := range []string{"cap", "floor", "sensitivity"} {
				writeTo(t, filepath.Join(e.td, tc.file), start)
				e.dynDefault(route, part, tc.file)
				got := e.lineNumbers(tc.line, tc.file)
				control := e.over("k_control.yaml", "liability_assumptions_"+tc.line+".yaml", dynBlock(part))
				if !act258Same(t, part+" on Default against left out", e.lineNumbers(tc.line, control), got) {
					t.Errorf("%s on Default does not run as the part left out", part)
				}
				if !act258Same(nil, "", given, got) {
					moved++
				}
			}
			if moved == 0 {
				t.Error("no Default moved the run: the comparison proves nothing")
			}
			e.noErrors("dynamic lapse Defaults")
		})
	}
}

// The same on Every product.
func TestDynamicLapseDefaultsEveryProduct(t *testing.T) {
	e := dynEnv(t)
	file := e.sensFile("k", "")
	e.addSens("k", "", file)
	control := e.sensFile("control", "")
	for _, part := range []string{"cap", "floor", "sensitivity"} {
		writeTo(t, file, "format_version: 2\n"+dynBlock(""))
		e.dynDefault(sensRoute("k", "", "lapse/dynamic"), part, "sens/k.yaml")
		writeTo(t, control, "format_version: 2\n"+dynBlock(part))
		if d := differing(e.mvaResults("fda", control), e.mvaResults("fda", file)); len(d) > 0 {
			t.Errorf("%s on Default differs from left out in %v", part, d)
		}
	}
	e.noErrors("every product's dynamic lapse Defaults")
}

// ACT-210 (K65): the ISWL's fixed market rate on Default: no adjustment.
func TestISWLMarketRateDefault(t *testing.T) {
	e := newEnvWith(t, strings.NewReplacer("modelpoints_iswl.csv", "modelpoints_iswl_mva.csv",
		"assumptions: liability_assumptions_iswl.yaml", "assumptions: k_iswl.yaml").Replace(e2eProjection))
	const mva = "interest_sensitive_whole_life:\n  market_value_adjustment: "
	e.over("k_iswl.yaml", "iswl_mva.yaml", mva+"{market_rate: {rate: 0.05}, floor: -0.1, cap: 0.1}\n")
	file := e.sensFile("k", "k_iswl.yaml")
	e.addSens("k", "iswl", file)
	given := e.lineNumbers("iswl", "k_iswl.yaml")
	route := sensRoute("k", "iswl", "features/surrender")
	e.coldOpen(route)
	row := "[id='field-interest_sensitive_whole_life.market_value_adjustment'] [data-part='rate']"
	if text := e.pickDefault(route, row); !strings.Contains(text, "no adjustment") {
		t.Errorf("the market rate reads %q, want no adjustment", text)
	}
	text := readText(t, file)
	if strings.Contains(text, "market_rate") || !strings.Contains(text, "floor: -0.1") || !strings.Contains(text, "cap: 0.1") {
		t.Errorf("the file:\n%s", text)
	}
	got := e.lineNumbers("iswl", "sens/k.yaml")
	for what, body := range map[string]string{"the rate left out": "\n    - value: {floor: -0.1, cap: 0.1}\n", "no adjustment": "~\n"} {
		if !act258Same(t, "Default against "+what, e.lineNumbers("iswl", e.over("k_control.yaml", "iswl_mva.yaml", mva+body)), got) {
			t.Errorf("Default does not run as %s", what)
		}
	}
	if act258Same(nil, "", given, got) {
		t.Error("the 5% market rate runs as Default: the comparison proves nothing")
	}
	e.noErrors("ISWL market rate on Default")
}

// ACT-205 (K51): Present value test maturity on Default beside a margin:
// the deemed maturity, on the product's page and a sensitivity's.
func TestPresentValueTestMaturityDefault(t *testing.T) {
	const key = "account_value.contract.minimum_cash_value.present_value_test"
	pv := func(years string) string {
		return "account_value:\n  contract:\n    minimum_cash_value:\n      present_value_test: {" + years + "max_rate_over_contract: 0.008}\n"
	}
	for _, sens := range []bool{false, true} {
		t.Run(map[bool]string{false: "product", true: "sensitivity"}[sens], func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_fda.yaml", "assumptions: k_fda.yaml", 1))
			file, route := e.over("k_fda.yaml", "liability_assumptions_fda.yaml", pv("maturity_years: 10, ")), "/product/fda/features/minimum_cash_value"
			if sens {
				e.addSens("k", "fda", e.sensFile("k", "k_fda.yaml"))
				file, route = "sens/k.yaml", sensRoute("k", "fda", "features/minimum_cash_value")
			}
			e.coldOpen(route)
			if text := e.pickDefault(route, "[id='field-"+key+".maturity_years']"); !strings.Contains(text, "the deemed maturity") {
				t.Errorf("the maturity reads %q", text)
			}
			if text := e.readFile(file); strings.Contains(text, "maturity_years: 10") || strings.Contains(text, "maturity_years: 0") {
				t.Errorf("the file:\n%s", text)
			}
			control := e.over("k_control.yaml", "liability_assumptions_fda.yaml", pv(""))
			if !act258Same(t, "Default against left out", e.lineNumbers("fda", control), e.lineNumbers("fda", file)) {
				t.Error("Default does not run as the maturity left out")
			}
			e.noErrors("present value test maturity on Default")
		})
	}
}

// ACT-213 (K68): a YRT treaty needs its rates, so its Rates offer no
// Default: not on a treaty that has them, nor on a new one, whose blank
// row takes a value.
func TestYRTRatesOfferNoDefault(t *testing.T) {
	const row = "#treaty-page [data-row='rates']"
	noDefault := func(e *env, where string) {
		t.Helper()
		menu := strings.Join(e.sensMenu(row), "|")
		if strings.Contains(menu, "Default") || !strings.Contains(menu, "Value") || !strings.Contains(menu, "Table") || !strings.Contains(menu, "Varies by") {
			t.Errorf("%s: the sources are %s", where, menu)
		}
		if text := e.fieldText(row); strings.Contains(text, "Default") {
			t.Errorf("%s: the row reads %q", where, text)
		}
	}
	e := newEnv(t)
	before := e.readFile("reinsurance_preneed.yaml")
	e.open("/product/preneed_re/reinsurance/1")
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	noDefault(e, "a treaty with rates")
	if msg := e.treatySave(); msg != "" || e.readFile("reinsurance_preneed.yaml") != before {
		t.Errorf("an untouched save: %q", msg)
	}
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("other")
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	noDefault(e, "a new treaty")
	e.typeIn("#treaty-page [data-row='excess_of_retention'] input", "250000")
	e.typeIn(row+" input", "1.25")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	if b := treatyBlock(e.readFile("reinsurance_term.yaml"), "yrt_1"); !strings.Contains(b, "rates: 1.25") {
		t.Errorf("the new treaty:\n%s", b)
	}
	e.noErrors("YRT rates")
}
