//go:build e2e

package e2e

// A save writes what the user set, at its default too: a feature switched
// on at its defaults (its block written, the feature on when reopened),
// and a number typed equal to its default where the file gave none (the
// loader reads blank otherwise). The save's memory of earlier texts
// (savehistory.go) writes an earlier text back only when it is exactly
// the same: neither of these is.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveFeatureOnAtDefaults(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ name, route, feature, file, want string }{
		{"UL dynamic lapse", "/product/ul/lapse/dynamic", "dynamic_lapse", "liability_assumptions_ul.yaml", "\n  dynamic:"},
		{"Preneed face amount over time", "/product/preneed/features", "death_benefit_options", "liability_assumptions.yaml", "\ndeath_benefit:"},
	} {
		before := e.readFile(c.file)
		if strings.Contains(before, c.want) {
			t.Fatalf("%s: the fixture has %s already", c.name, c.want)
		}
		sw := "#feature-" + c.feature + " .switch input"
		e.open(c.route)
		e.reload()
		e.wait(`!!document.querySelector("` + sw + `")`)
		e.clickSel(sw)
		var saved bool
		e.js(saveClick, &saved)
		if after := e.readFile(c.file); !saved || !strings.Contains(after, c.want) {
			t.Errorf("%s switched on and saved (%v): no %s in the file", c.name, saved, c.want)
		}
		e.open(c.route)
		e.reload()
		e.wait(`!!document.querySelector("` + sw + `")`)
		var on bool
		e.js(`document.querySelector("`+sw+`").checked`, &on)
		if !on {
			t.Errorf("%s reopened off", c.name)
		}
		os.WriteFile(filepath.Join(e.td, c.file), []byte(before), 0o644)
	}
}

func TestSaveValueAtDefault(t *testing.T) {
	e := newEnv(t)
	file := "liability_assumptions_ul.yaml"
	raw := e.readFile(file)
	without := strings.Replace(raw, "discount_rate: 0.05\n", "", 1)
	if without == raw {
		t.Fatal("no discount_rate: 0.05 in the fixture")
	}
	os.WriteFile(filepath.Join(e.td, file), []byte(without), 0o644)
	e.open("/product/ul/modeling")
	e.reload()
	e.wait(`!!document.querySelector("#field-discount_rate .num input")`)
	// Blank, then the schema's default typed.
	e.typeIn("#field-discount_rate .num input", "0.05")
	var saved bool
	e.js(saveClick, &saved)
	if after := e.readFile(file); !saved || !strings.Contains(after, "discount_rate: 0.05") {
		t.Errorf("0.05 typed over a blank discount rate and saved (%v): not written:\n%s", saved, after)
	}
}
