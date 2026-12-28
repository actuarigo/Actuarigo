//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-169 (K37): Shock lapse at an anniversary switched On with nothing
// typed is saved as it means, no share of any year's lapses moved
// (lapse.skew_by_policy_year: [0]), so it reopens On from disk and runs as
// the product did with it off.

const act169Projection = e2eProjection +
	"  - {name: wl, product: whole_life, inforce: modelpoints_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml, reserve_method: pv_cash_flows}\n"

const (
	act169Key    = "  skew_by_policy_year:"
	act169Switch = "#feature-skew .switch input"
)

// act169Cold drops the page's state and opens route from the file on disk.
func (e *env) act169Cold(route string) {
	e.t.Helper()
	e.open("/liabilities/products")
	e.reload()
	e.open(route)
	e.wait(`!!document.querySelector("` + act169Switch + `")`)
}

func (e *env) act169On() bool {
	e.t.Helper()
	var on bool
	e.js(`document.querySelector("`+act169Switch+`").checked`, &on)
	return on
}

// act169Flip turns the switch, answering the question Off may ask.
func (e *env) act169Flip(on bool) {
	e.t.Helper()
	e.clickSel(act169Switch)
	if !on {
		e.wait(`!!document.querySelector("dialog #turn-off")`)
		e.clickSel("dialog .dfoot .primary")
	}
	e.wait(fmt.Sprintf(`!!document.querySelector("%s .num[data-source]") === %v`, skewGrid, on))
}

func (e *env) act169Save(what string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.t.Fatalf("%s: not saved: %s", what, e.banners())
	}
}

// act169Skew is the shares the loaded model reads for a policy of no plan
// named in the file.
func act169Skew(t *testing.T, file string) []float64 {
	t.Helper()
	b, err := loadBasis(file)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	s, err := b.LapseSkew.For(assumptions.Policy{PlanCode: "X"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// act169Without is a file's text without its shock lapse lines: every other
// setting, which a save of the shock alone leaves byte for byte.
func act169Without(raw []byte) string {
	var out []string
	in := false
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(l, act169Key) {
			in = true
			continue
		}
		if in && strings.HasPrefix(l, "    ") {
			continue
		}
		in = false
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func TestACT169ShockOnBlankStaysOn(t *testing.T) {
	for line, name := range map[string]string{"wl": "liability_assumptions_wl.yaml", "term": lines["term"], "endowment": lines["endowment"]} {
		t.Run(line, func(t *testing.T) {
			e := newEnvWith(t, act169Projection)
			file := filepath.Join(e.td, name)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			// The endowment's fixture has a shock of its own: a disposable
			// copy without it.
			before := []byte(act169Without(raw))
			if err := os.WriteFile(file, before, 0o644); err != nil {
				t.Fatal(err)
			}
			proj := filepath.Join(e.td, "e2e_projection.yaml")
			offOut, onOut := filepath.Join(e.td, "out_off"), filepath.Join(e.td, "out_on")
			if err := e.act112Run(proj, line, "", offOut); err != nil {
				t.Fatalf("the original does not run: %v", err)
			}
			route := "/product/" + line + "/lapse"
			e.act169Cold(route)
			if e.act169On() {
				t.Fatal("the shock lapse opens On")
			}

			// On, nothing typed, saved: On when reopened from disk.
			e.act169Flip(true)
			e.act169Save("On with nothing typed")
			e.act169Cold(route)
			after, _ := os.ReadFile(file)
			if !e.act169On() {
				t.Errorf("On with nothing typed reopened Off; the file changed: %v", !bytes.Equal(before, after))
			}
			if got := act169Skew(t, file); len(got) != 1 || got[0] != 0 {
				t.Errorf("the loaded model's shares %v, want [0]", got)
			}
			if act169Without(after) != string(before) {
				t.Errorf("another setting moved:\n%s", after)
			}
			// It runs, to the numbers of the product with the shock off.
			if err := e.act112Run(proj, line, "", onOut); err != nil {
				t.Fatalf("On with nothing typed does not run: %v", err)
			}
			want, got := act112Outputs(t, offOut), act112Outputs(t, onOut)
			if len(want) != len(got) {
				t.Errorf("%d result files, want %d", len(got), len(want))
			}
			for f, b := range want {
				if !bytes.Equal(b, got[f]) {
					t.Errorf("%s differs from the run with the shock off", f)
				}
			}
			if t.Failed() {
				return
			}

			// A share typed is saved as typed.
			e.typeIn(skewGrid+" .num input", "0.4")
			e.act169Save("0.4")
			e.act169Cold(route)
			if got := act169Skew(t, file); !e.act169On() || len(got) != 1 || got[0] != 0.4 {
				t.Errorf("0.4 typed: on %v, the loaded model's shares %v", e.act169On(), got)
			}

			// Off stays off.
			e.act169Flip(false)
			e.act169Save("Off")
			e.act169Cold(route)
			if got := act169Skew(t, file); e.act169On() || len(got) != 0 {
				t.Errorf("Off: on %v, the loaded model's shares %v", e.act169On(), got)
			}
			if now, _ := os.ReadFile(file); act169Without(now) != string(before) {
				t.Errorf("another setting moved:\n%s", now)
			}
			e.noErrors("shock on blank " + line)
		})
	}
}
