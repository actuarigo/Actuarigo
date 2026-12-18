//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// Economics › Generators: changing a saved config's Generator (app walk
// finding 18). Choosing a generator saves: the previous one's settings
// leave the file. Each generator starts from its own defaults, shared
// fields (the starting curve) included: nothing typed under another is
// carried into it; back to the generator the file holds, the file's
// values return.

// retypeTypes are the generators the page's Generator offers.
var retypeTypes = []string{"airg", "bma_sba", "deterministic", "forward", "goes_import", "ny7"}

// retypeCurve is a ten-tenor Treasury par curve, as the AIRG takes.
const retypeCurve = "starting_curve:\n  rates: {type: par, compounding: semiannual}\n  values: {3m: 0.043, 6m: 0.0425, 1y: 0.0415, 2y: 0.04, 3y: 0.0395, 5y: 0.039, 7y: 0.0395, 10y: 0.0405, 20y: 0.044, 30y: 0.045}\n"

// retypeSaved is a saved config of each generator, its outputs named
// after stem.
func retypeSaved(gen, stem string) string {
	head := "format_version: 2\ngenerator: " + gen + "\nmonths: 12\nvaluation_date: \"2026-01-31\"\n"
	out := "output:\n  interest: " + stem + "_interest.yaml\n"
	switch gen {
	case "airg":
		return head + "seed: 7\nscenarios: 2\n" + retypeCurve + "airg:\n  parameters: default\n  mean_reversion_point: {value: 0.0375}\n" + out +
			"  index: " + stem + "_index.yaml\n  stats: " + stem + "_stats.csv\n"
	case "bma_sba":
		return head + "starting_curve:\n  rates: {type: spot, compounding: annual}\n  values: {1y: 0.035, 5y: 0.037, 10y: 0.039, 30y: 0.041}\ndeterministic:\n  definition: default\n" + out
	case "deterministic", "ny7":
		return head + retypeCurve + "deterministic:\n  definition: ny7_shape.yaml\n" + out
	case "forward":
		return head + retypeCurve + "forward:\n  shifts: [0, 0.01]\n" + out
	case "goes_import":
		return "format_version: 2\ngenerator: goes_import\nfile: goes_stochastic_20261130.csv\n" + out
	}
	panic(gen)
}

// retypeFill types what the page shows a generator needs to generate
// anything, where its defaults name nothing: a deterministic set's
// definition, a GOES import's file.
func (e *env) retypeFill(gen string) {
	e.t.Helper()
	switch gen {
	case "deterministic", "ny7":
		e.typeIn(`#main [data-key="deterministic.definition"] input`, "ny7_shape.yaml")
	case "goes_import":
		e.typeIn(`#main [data-key="file"] input`, "goes_stochastic_20261130.csv")
	}
}

// retypeEdit edits under the generator shown: the starting curve's first
// rate (a field the generators share) where it shows, and the interest
// rate output's name.
func (e *env) retypeEdit() {
	e.t.Helper()
	var curve bool
	e.js(`!!document.querySelector('#main [data-key="starting_curve.values"] input[aria-label=value]')`, &curve)
	if curve {
		e.typeIn(`#main [data-key="starting_curve.values"] input[aria-label=value]`, "0.0612")
	}
	e.typeIn(`#main [data-key="output.interest"] input`, "typed_elsewhere_interest.yaml")
}

// formShown is what the form shows: each field's inputs, a rate table's
// rows in any order.
const formShownJS = `JSON.stringify([...document.querySelectorAll("#main .form [data-key]")].map((f) => {
  const rows = [...f.querySelectorAll(".rowtable tr")];
  const val = (i) => (i.type === "checkbox" || i.type === "radio" ? String(i.checked) : i.value);
  if (rows.length) return [f.dataset.key, rows.map((r) => [...r.querySelectorAll("input")].map(val).join("=")).sort()];
  return [f.dataset.key, [...f.querySelectorAll("input,select,textarea")].map(val)];
}))`

func (e *env) formShown() string {
	e.t.Helper()
	var s string
	e.js(formShownJS, &s)
	return s
}

func (e *env) chooseType(gen string) {
	e.t.Helper()
	e.chooseGenerator("#main [id=field-generator] select", gen)
	e.wait(`document.querySelector("#main [id=field-generator] select").value === "` + gen + `"`)
}

// saveOK saves and fails the test on a refusal.
func (e *env) saveOK(where string) {
	e.t.Helper()
	e.save()
	var bad string
	e.js(`[...document.querySelectorAll("#banners .banner.bad")].map((b) => b.textContent).join(" | ")`, &bad)
	if bad != "" {
		e.t.Fatalf("%s: not saved: %s", where, bad)
	}
}

// reopen leaves the page and opens it again: it shows the file as saved.
func (e *env) reopen(route string) {
	e.t.Helper()
	e.open("/economics/generators")
	e.open(route)
	e.wait(`!!document.querySelector("#main [id=field-generator] select")`)
}

// generateSaved generates a saved config the way actuarigo generate does
// (ReadSettings, then Run), its first two scenarios.
func generateSaved(t *testing.T, path string) generate.Summary {
	t.Helper()
	c, err := generate.ReadSettings(path)
	if err != nil {
		t.Fatalf("the saved config does not load: %v", err)
	}
	sum, err := generate.Run(context.Background(), c, generate.Options{Scenarios: 2, CreateOnly: true})
	if err != nil {
		t.Fatalf("the saved config does not generate: %v", err)
	}
	return sum
}

func retypeEnv(t *testing.T) (*env, string) {
	e := newEnv(t)
	dir := e.genConfigs()
	raw, err := os.ReadFile(filepath.Join(e.td, "generate", "goes_stochastic_20261130.csv"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "goes_stochastic_20261130.csv"), raw, 0o644)
	return e, dir
}

// Every ordered pair of generators, from a saved config of the first:
//   - changed to the second and back with no edit, Save leaves the file
//     byte for byte as it was;
//   - changed to the second, edited there (the shared starting curve, the
//     output's name), and back: the page shows the saved file again,
//     nothing typed under the second, and Save leaves the file as it was;
//   - changed to the second for good: Save saves it, the file is what the
//     page showed (reopened, the page shows the same), and it loads and
//     generates.
func TestGeneratorRetype(t *testing.T) {
	for _, from := range retypeTypes {
		t.Run(from, func(t *testing.T) {
			e, dir := retypeEnv(t)
			for _, to := range retypeTypes {
				if to == from {
					continue
				}
				where := from + " to " + to
				stem := from + "_to_" + to
				path := filepath.Join(dir, stem+".yaml")
				os.WriteFile(path, []byte(retypeSaved(from, stem)), 0o644)
				if _, err := generate.ReadSettings(path); err != nil {
					t.Fatalf("%s: the starting config does not load: %v", where, err)
				}
				before, _ := os.ReadFile(path)
				route := "/economics/generators/" + url.PathEscape(path)
				e.reopen(route)
				opened := e.formShown()

				// There and back, no edit.
				e.chooseType(to)
				e.chooseType(from)
				if got := e.formShown(); got != opened {
					t.Errorf("%s and back: the page shows\n%s\nnot the saved file's\n%s", where, got, opened)
				}
				e.saveOK(where + " and back")
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Errorf("%s and back, no edit: the file changed:\n%s\nwas:\n%s", where, after, before)
				}

				// There, an edit, and back.
				e.chooseType(to)
				e.retypeEdit()
				e.chooseType(from)
				if got := e.formShown(); got != opened || strings.Contains(got, "0.0612") || strings.Contains(got, "typed_elsewhere") {
					t.Errorf("%s, edited, and back: the page shows\n%s\nnot the saved file's\n%s", where, got, opened)
				}
				e.saveOK(where + ", edited, and back")
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Errorf("%s, edited, and back: the file changed:\n%s\nwas:\n%s", where, after, before)
				}

				// There for good.
				e.chooseType(to)
				e.retypeFill(to)
				want := e.formShown()
				e.saveOK(where)
				saved, _ := os.ReadFile(path)
				if !strings.Contains(string(saved), "generator: "+to+"\n") {
					t.Fatalf("%s: the file still holds another generator:\n%s", where, saved)
				}
				e.reopen(route)
				if got := e.formShown(); got != want {
					t.Errorf("%s: reopened, the page shows\n%s\nnot what was saved\n%s\nthe file:\n%s", where, got, want, saved)
				}
				if sum := generateSaved(t, path); sum.Plan.Scenarios == 0 || sum.Interest == "" {
					t.Errorf("%s: no interest rate scenarios written", where)
				}
			}
			e.noErrors("retype from " + from)
		})
	}
}

// Back to a generator the file does not hold starts it from its defaults
// again: the reviewer's case of the first attempt (Forward curve to BMA
// SBA, a rate edited, back to Forward curve: the BMA SBA's spot rates were
// saved under Forward curve's par, semiannual rate type), and its other
// half, a rate edited under BMA SBA, then AIRG, then BMA SBA again.
func TestGeneratorRetypeStartsFromDefaults(t *testing.T) {
	e, dir := retypeEnv(t)
	path := filepath.Join(dir, "fwd.yaml")
	os.WriteFile(path, []byte(retypeSaved("forward", "fwd")), 0o644)
	before, _ := os.ReadFile(path)
	route := "/economics/generators/" + url.PathEscape(path)
	e.reopen(route)
	opened := e.formShown()

	e.chooseType("bma_sba")
	fresh := e.formShown()
	var spot string
	e.js(`document.querySelector('#main [data-key="starting_curve.rates.type"] select').value`, &spot)
	if spot != "spot" {
		t.Errorf("BMA SBA starts on rate type %q, not its default spot", spot)
	}
	e.typeIn(`#main [data-key="starting_curve.values"] input[aria-label=value]`, "0.0612")
	e.chooseType("forward")
	if got := e.formShown(); got != opened {
		t.Errorf("back to Forward curve, the page shows\n%s\nnot the saved file's\n%s", got, opened)
	}
	e.saveOK("forward, BMA SBA edited, forward")
	after, _ := os.ReadFile(path)
	if string(after) != string(before) || strings.Contains(string(after), "0.0612") || !strings.Contains(string(after), "type: par, compounding: semiannual") {
		t.Errorf("the BMA SBA's edit reached the Forward curve's file:\n%s", after)
	}

	e.chooseType("bma_sba")
	e.typeIn(`#main [data-key="starting_curve.values"] input[aria-label=value]`, "0.0612")
	e.chooseType("airg")
	e.chooseType("bma_sba")
	if got := e.formShown(); got != fresh {
		t.Errorf("BMA SBA again shows\n%s\nnot its defaults\n%s", got, fresh)
	}
	e.saveOK("BMA SBA again")
	e.reopen(route)
	if got := e.formShown(); got != fresh {
		t.Errorf("reopened, the page shows\n%s\nnot what was saved\n%s", got, fresh)
	}
	saved, _ := os.ReadFile(path)
	if strings.Contains(string(saved), "0.0612") || strings.Contains(string(saved), "forward:") || strings.Contains(string(saved), "seed:") {
		t.Errorf("the saved BMA SBA set carries another generator's values:\n%s", saved)
	}
	generateSaved(t, path)
	e.noErrors("retype defaults")
}
