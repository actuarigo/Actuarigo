//go:build e2e

package e2e

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func (e *env) switchRun(line, sens string) string {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Lines, o.Out = line, e.t.TempDir()
	if sens == "" {
		o.Sensitivities = ""
	} else {
		o.SensitivitiesRun = []string{sens}
	}
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatal(err)
	}
	return o.Out
}

func TestSwitchMinimum(t *testing.T) {
	const route = "/product/bm_fia/features/minimum_cash_value"
	const key = "fixed_indexed_annuity.contract.minimum_cash_value"
	p := newPreneedDiv(t, nil)
	file := filepath.Join(p.asm, "indexed_annuity.yaml")
	p.open(route)
	p.clickSel("[data-master=minimum_cash_value] .switch")
	p.wait(`!!document.querySelector(".modal button, dialog button")`)
	p.click(".modal, dialog", "Turn off")
	p.switchSave()
	p.coldOpen(route)
	if v, ok := ownAt(t, file, key); ok || p.act(`!!document.querySelector("[data-master=minimum_cash_value].on")`) {
		t.Fatalf("off reopened with %v", v)
	}
	// The starter has in-force minimum balances. Exercise both run
	// states below on a basis whose records permit either choice.
}

func TestSwitchModel805(t *testing.T) {
	e := newEnv(t)
	const file = "liability_assumptions_fia.yaml"
	writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "rate: 0.01, annual_fee", "rate: {model805: {cmt: 0.0375, floor: 0.0015}}, redetermination: {every_years: 2, cmt_series: us_stat/ag41_cmt.csv}, annual_fee", 1))
	e.open("/product/fia/features/minimum_cash_value")
	e.switchSave()
	e.coldOpen("/product/fia/features/minimum_cash_value")
	writeTo(t, filepath.Join(e.td, "replacement.csv"), e.readFile("us_stat/ag41_cmt.csv"))
	const series = "[id='field-fixed_indexed_annuity.contract.minimum_cash_value.redetermination.cmt_series'] input"
	e.typeIn(series, "replacement.csv")
	e.switchSave()
	e.coldOpen("/product/fia/features/minimum_cash_value")
	if !e.act(`document.querySelector("` + series + `").value.endsWith("replacement.csv")`) {
		t.Fatal("lost replacement series")
	}
	if !strings.Contains(e.readFile(file), "model805: {cmt: 0.0375, floor: 0.0015}") {
		t.Fatal("lost Model 805")
	}
	e.switchRun("fia", "")
}

func TestSwitchSplit(t *testing.T) {
	t.Run("local", func(t *testing.T) { switchSplit(t, false) })
	t.Run("inherited", func(t *testing.T) { switchSplit(t, true) })
}

func switchSplit(t *testing.T, inherited bool) {
	e := newEnv(t)
	const file = "liability_assumptions_ul.yaml"
	if inherited {
		writeTo(t, filepath.Join(e.td, "ul_base.yaml"), e.readFile(file))
		writeTo(t, filepath.Join(e.td, file), "format_version: 2\nextends: ul_base.yaml\n")
	}
	const route = "/product/ul/charges"
	e.open(route)
	e.clickSel("#feature-premium_load_at_target .switch")
	for i, v := range []string{"0.046", "0.079"} {
		e.typeIn(pairRow("universal_life", guaranteedPairs[i+1], false)+" .num input", v)
	}
	e.switchSave()
	e.coldOpen(route)
	if v, ok := ownAt(t, filepath.Join(e.td, file), "universal_life.charges.premium_load_by_policy_year"); ok != inherited || v != nil {
		t.Fatalf("single load retained %v", v)
	}
	e.switchRun("ul", "")
	e.clickSel("#feature-premium_load_at_target .switch")
	e.wait(`!!document.querySelector("#turn-off")`)
	e.click(".modal, dialog", "Turn off")
	e.switchSave()
	e.coldOpen(route)
	if e.act(`!!document.querySelector("[data-paired='universal_life.charges.premium_load_excess_by_policy_year']")`) {
		t.Fatal("split reopened on")
	}
	e.switchRun("ul", "")
}

func TestSwitchBonus(t *testing.T) {
	e := newEnvWith(t, strings.NewReplacer("liability_assumptions_wl_par.yaml", "bonus_wl.yaml", "modelpoints_wl_par.csv", "modelpoints_bonus_wl.csv").Replace(parProjection))
	writeTo(t, filepath.Join(e.td, "bonus_wl.yaml"), strings.Replace(e.readFile("bonus_wl.yaml"), "kind: super_compound", "kind: super_compound\n    rate_by_declaration: [{from: 2027-04-01, rate: 0.04, rate_on_bonuses: 0.045}]", 1))
	e.open("/product/wl/dividends")
	e.clickSel("label[data-value=simple]")
	e.switchSave()
	e.coldOpen("/product/wl/dividends")
	if v, _ := ownAt(t, filepath.Join(e.td, "bonus_wl.yaml"), "dividends.bonus.rate_on_bonuses_by_policy_year"); v != nil {
		t.Fatalf("attached rate retained %v", v)
	}
	dated, _ := ownAt(t, filepath.Join(e.td, "bonus_wl.yaml"), "dividends.bonus.rate_by_declaration")
	if rows, ok := dated.([]any); !ok || len(rows) != 1 || rows[0].(map[string]any)["rate"] != 0.04 {
		t.Fatalf("lost dated rate: %v", dated)
	}
	e.switchRun("wl", "")
}

func TestSwitchMethodReset(t *testing.T) {
	e := switchOffEnv(t)
	file := e.sensFile("same", "endowment_par_ia.yaml")
	writeTo(t, file, e.readFile("sens/same.yaml")+`dividends:
  method: scale
  dividend_scale_scalar: 1.2
  interest_adjustment: {scale_rate: 0.031}
`)
	e.openSens("same", "endowment", file, "dividends")
	e.clickSel("[id='field-dividends.method'] [data-seg-base]")
	e.switchSave()
	e.coldOpen(sensRoute("same", "endowment", "dividends"))
	if _, ok := ownAt(t, file, "dividends.method"); ok {
		t.Fatal("method still overridden")
	}
	for key, want := range map[string]float64{"dividend_scale_scalar": 1.2, "interest_adjustment.scale_rate": 0.031} {
		if got, _ := ownAt(t, file, "dividends."+key); got != want {
			t.Errorf("after resetting method, %s = %v, want %v", key, got, want)
		}
	}
	e.switchRun("endowment", "same")
}

func TestSwitchMethod(t *testing.T) {
	for _, m := range []struct{ base, to, old string }{{"endowment_par.yaml", "reversionary_bonus", "scale"}, {"bonus_endowment_uk.yaml", "scale", "bonus"}} {
		t.Run(m.to, func(t *testing.T) {
			e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_endowment.yaml", "assumptions: "+m.base, 1))
			// No policy-specific election or opening balance restricts the method.
			if m.to == "reversionary_bonus" {
				writeTo(t, filepath.Join(e.td, m.base), strings.Replace(e.readFile(m.base), "method: scale", "method: scale\n  option: cash", 1))
			}
			file := e.sensFile("method", m.base)
			if m.to == "reversionary_bonus" {
				writeTo(t, file, e.readFile("sens/method.yaml")+"dividends: {method: scale, dividend_scale_scalar: 1.2}\n")
			}
			e.openSens("method", "endowment", file, "dividends")
			e.clickSel("label[data-value=" + m.to + "]")
			number := func(k, v string) {
				t.Helper()
				sel := "[id='field-dividends." + k + "']"
				e.sensPick(sel, "value")
				e.typeIn(sel+" .num input", v)
			}
			if m.to == "scale" {
				e.chooseTable("[id='field-dividends.scale.table']", filepath.Join(e.td, "par/div_scale_wl.csv"))
				number("dividend_scale_scalar", "1.1")
				number("first_dividend_year", "2")
			} else {
				e.chooseTable("[id='field-dividends.bonus.cash_value_rate.table']", filepath.Join(e.td, "par/bonus_cv_years.csv"))
				number("bonus.rate_by_policy_year", "0.025")
				number("bonus.first_bonus_year", "2")
			}
			e.switchSave()
			e.coldOpen(sensRoute("method", "endowment", "dividends"))
			if v, ok := ownAt(t, file, "dividends."+m.old); !ok || v != nil {
				t.Fatalf("inherited %s not removed: %s", m.old, e.readFile("sens/method.yaml"))
			}
			if m.to == "reversionary_bonus" {
				if v, ok := ownAt(t, file, "dividends.dividend_scale_scalar"); !ok || v != nil {
					t.Fatalf("obsolete scalar still applies: %s", e.readFile("sens/method.yaml"))
				}
			}
			e.switchRun("endowment", "method")
		})
	}
}

func TestSwitchScenario(t *testing.T) {
	e := switchOffEnv(t)
	writeTo(t, filepath.Join(e.td, "endowment_par_ia.yaml"), strings.Replace(endowmentParIA, "0.05", "{rate: 0.041, floor: 0.015}", 1))
	file := e.sensFile("scenario", "endowment_par_ia.yaml")
	e.openSens("scenario", "endowment", file, "dividends/interest_adjustment")
	e.clickSel("label[data-value=tenor]")
	e.typeIn("select[data-key=tenor]", "5y")
	e.typeIn("[data-rate-part=scalar] .num input", "0.96")
	e.typeIn("[data-rate-part=spread] .num input", "-0.0015")
	e.switchSave()
	e.coldOpen(sensRoute("scenario", "endowment", "dividends/interest_adjustment"))
	if !e.act(`document.querySelector("[data-rate-part=floor] input")?.value === "0.015" || document.querySelector("[data-rate-part=floor]").textContent.includes("0.015")`) {
		t.Fatal("lost floor")
	}
	e.checkScenario(file, "dividends.interest_adjustment.dividend_rate", 0.015)
	e.switchRun("endowment", "scenario")
}

func TestSwitchRatedAges(t *testing.T) {
	projection := readText(t, "../../../testdata/projection_structured_settlement.yaml")
	e := newEnvWith(t, projection)
	e.switchRun("structured_settlements", "")
	e.openSens("ages", "", e.sensFile("ages", ""), "mortality")
	for _, k := range []string{"start_age", "end_age"} {
		e.pickSource("[id='field-mortality.rated_age_grade_off."+k+"']", "default")
	}
	e.switchSave()
	e.coldOpen(sensRoute("ages", "", "mortality"))
	if v, ok := ownAt(t, filepath.Join(e.td, "sens/ages.yaml"), "mortality.rated_age_grade_off"); !ok || v != nil {
		t.Fatalf("grade-off still active: %v", v)
	}
	e.switchRun("structured_settlements", "ages")
}

func (e *env) switchSave() {
	e.t.Helper()
	if msg := e.isSave(); msg != "" {
		e.t.Fatal(msg)
	}
}

func TestSwitchScenarioPreneed(t *testing.T) {
	e := newEnv(t)
	writeTo(t, filepath.Join(e.td, "div_scale.csv"), divScaleCSV())
	writeTo(t, filepath.Join(e.td, "base.yaml"), e.readFile("liability_assumptions.yaml")+"\n"+strings.Replace(divScale, "cash", "accumulate", 1)+"  accumulation_rate: {rate: 0.036, floor: 0.014}\n")
	writeTo(t, filepath.Join(e.td, "liability_assumptions.yaml"), "format_version: 2\nextends: base.yaml\n")
	e.open("/product/preneed/dividends/option")
	e.clickSel("label[data-value=tenor]")
	e.typeIn("select[data-key=tenor]", "5y")
	e.typeIn("[data-rate-part=scalar] .num input", "0.96")
	e.typeIn("[data-rate-part=spread] .num input", "-0.0015")
	e.switchSave()
	e.coldOpen("/product/preneed/dividends/option")
	e.checkScenario(filepath.Join(e.td, "liability_assumptions.yaml"), "dividends.accumulation_rate", 0.014)
	e.switchRun("preneed", "")
}

// The base must survive Off. Turning On after a cold reload, with no
// typing, must use the displayed share and rate in the actual projection.
func TestSwitchMinimumInherited(t *testing.T) {
	e := newEnv(t)
	const file = "liability_assumptions_fia.yaml"
	const route = "/product/fia/features/minimum_cash_value"
	const key = "fixed_indexed_annuity.contract.minimum_cash_value"
	base := filepath.Join(e.td, "fia_base.yaml")
	writeTo(t, base, e.readFile(file))
	before := hashOf(t, base)
	child := filepath.Join(e.td, file)
	writeTo(t, child, "format_version: 2\nextends: fia_base.yaml\n")
	want := unsigned(t, filepath.Join(e.switchRun("fia", ""), "fia"))
	e.open(route)
	e.clickSel("[data-master=minimum_cash_value] .switch")
	e.wait(`!!document.querySelector("#turn-off")`)
	e.click(".modal, dialog", "Turn off")
	e.switchSave()
	e.coldOpen(route)
	if v, ok := ownAt(t, child, key); !ok || v != nil || e.act(`!!document.querySelector("[data-master=minimum_cash_value].on")`) {
		t.Fatalf("off reopened with %v", v)
	}
	e.switchRun("fia", "")
	e.clickSel("[data-master=minimum_cash_value] .switch")
	check := func() {
		t.Helper()
		for k, v := range map[string]string{"premium_pct": "0.875", "rate": "0.01"} {
			if !e.act(`document.querySelector("[id='field-` + key + "." + k + `'] .num input")?.value === "` + v + `"`) {
				t.Fatalf("expected %s %s", k, v)
			}
		}
	}
	check()
	e.switchSave()
	e.coldOpen(route)
	check()
	if hashOf(t, base) != before {
		t.Fatal("base changed")
	}
	if _, ok := ownAt(t, child, key); ok {
		t.Fatal("On pinned the inherited minimum")
	}
	// Repeat without leaving the editor between saves. The session's
	// remembered values must not become new overrides.
	e.clickSel("[data-master=minimum_cash_value] .switch")
	e.wait(`!!document.querySelector("#turn-off")`)
	e.click(".modal, dialog", "Turn off")
	e.switchSave()
	e.clickSel("[data-master=minimum_cash_value] .switch")
	check()
	e.switchSave()
	e.coldOpen(route)
	check()
	if v, ok := ownAt(t, child, key); ok {
		t.Fatalf("On pinned the inherited minimum: %v", v)
	}
	got := unsigned(t, filepath.Join(e.switchRun("fia", ""), "fia"))
	if diff := differing(want, got); len(diff) > 0 {
		t.Fatalf("different projection after On: %v", diff)
	}
}

func (e *env) checkScenario(file, key string, floor float64) {
	e.t.Helper()
	for part, want := range map[string]any{"rate": nil, "tenor": "5y", "scalar": 0.96, "spread": -0.0015, "floor": floor} {
		if got, ok := ownAt(e.t, file, key+"."+part); !ok || got != want {
			e.t.Errorf("%s: got %v (present %v), want %v", part, got, ok, want)
		}
	}
}
