//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateDoesNotOverwriteSettingsOrSource(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	const start = "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\n"
	const values = "starting_curve: {values: {1y: 0.04}}\n"
	for _, tc := range []struct {
		name, settings, output, occupied, before, unwritten string
	}{
		{"settings", values, "other.yaml", "other.yaml", start + values + "output: {interest: other_set.yaml}\n", "other.csv"},
		{"source", "starting_curve: {file: rates.csv}\n", "rates.yaml", "rates.csv", "tenor,rate\n1y,0.04\n", "rates.yaml"},
	} {
		path := filepath.Join(dir, tc.occupied)
		if err := os.WriteFile(path, []byte(tc.before), 0o644); err != nil {
			t.Fatal(err)
		}
		config := filepath.Join(dir, tc.name+".yaml")
		if err := os.WriteFile(config, []byte(start+tc.settings+"output: {interest: "+tc.output+"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		e.open("/economics/generators/" + url.PathEscape(config))
		e.wait(`/1 scenarios × 13 months/.test(document.getElementById("generate-plan").textContent)`)
		var text string
		e.js(`document.getElementById("banners").textContent`, &text)
		if strings.Contains(text, "in use") {
			t.Errorf("%s: opening the page showed a refusal before Generate: %s", tc.name, text)
		}
		e.clickSel("#btn-generate")
		e.wait(`/Not generated/.test(document.getElementById("banners").textContent) || /Generated 1 scenarios/.test(document.getElementById("generate-status").textContent)`)
		e.js(`document.getElementById("banners").textContent`, &text)
		if !strings.Contains(text, tc.occupied+" is already in use") {
			t.Errorf("%s: Generate did not name the occupied file in its banner: %q", tc.name, text)
		}
		var quiet bool
		e.js(`!!document.querySelector("#banners .banner.info") && !document.querySelector("#banners .banner.bad")`, &quiet)
		if !quiet {
			t.Errorf("%s: the refusal should be quiet", tc.name)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != tc.before {
			t.Errorf("%s: Generate changed the occupied file: %.150s, %v", tc.name, after, err)
		}
		if _, err := os.Stat(filepath.Join(dir, tc.unwritten)); !os.IsNotExist(err) {
			t.Errorf("%s: refused generation wrote %s: %v", tc.name, tc.unwritten, err)
		}
		e.open("/economics/generators")
		e.open("/economics/generators/" + url.PathEscape(config))
		e.wait(`/1 scenarios × 13 months/.test(document.getElementById("generate-plan").textContent)`)
		e.js(`document.getElementById("banners").textContent`, &text)
		if strings.Contains(text, "in use") {
			t.Errorf("%s: reopening the page carried the refusal: %s", tc.name, text)
		}
	}
	e.noErrors("generator destinations")
}
