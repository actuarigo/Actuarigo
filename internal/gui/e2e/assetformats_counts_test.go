//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ACT-184: the File formats preview and the Holdings files card count the
// same rows of a file a portfolio holds: a call date with no price is
// rejected in both, and with the price given both accept every row.
func TestFormatPreviewCountsAsHoldingsCard(t *testing.T) {
	e, model := newStarterEnv(t, "assets_coverage")
	file := filepath.Join(model, "assets", "bonds.csv")
	format := filepath.Join(model, "formats", "assets", "coverage_bonds.yaml")
	card := func() string {
		t.Helper()
		e.coldOpen("/assets/holdings")
		const row = `[...document.querySelectorAll(".assetfile[data-file]")].find((f) => f.dataset.file.endsWith("bonds.csv"))`
		e.wait(`!!` + row)
		var text string
		e.js(row+`.children[1].textContent`, &text)
		m := regexp.MustCompile(`4 rows, (\d+) accepted, (\d+) rejected`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("no count on the card:\n%s", text)
		}
		return m[1] + "/" + m[2]
	}
	preview := func() string {
		t.Helper()
		e.coldOpen("/assets/formats/edit?layout=" + enc(format) + "&sample=" + enc(file) + "&step=6")
		e.wait(`!!document.querySelector("[data-accepted]") && !!document.querySelector("[data-rejected]")`)
		var got struct{ A, R string }
		e.js(`({A: document.querySelector("[data-accepted]").textContent, R: document.querySelector("[data-rejected]").textContent})`, &got)
		return got.A + "/" + strings.TrimSuffix(got.R, " rejected")
	}
	if c, p := card(), preview(); c != "4/0" || p != c {
		t.Errorf("the shipped file: card %s, preview %s", c, p)
	}
	raw := readText(t, file)
	writeTo(t, file, strings.Replace(raw, "2030-01-31,1.00", "2030-01-31,", 1))
	if c, p := card(), preview(); c != "3/1" || p != c {
		t.Errorf("a call date with no price: card %s, preview %s", c, p)
	}
	writeTo(t, file, raw)
	if c, p := card(), preview(); c != "4/0" || p != c {
		t.Errorf("the price back: card %s, preview %s", c, p)
	}
	e.noErrors("the preview's counts")
}
