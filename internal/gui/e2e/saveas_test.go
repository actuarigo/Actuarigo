//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Save as with an edit that does not load writes no copy: the page shows
// the loader's error, and no "Saved" toast.
func TestSaveAsRefusesBrokenCopy(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	before, _ := os.ReadFile(path)
	e.open("/doc/liability/" + enc(path) + "?product=ul")
	e.js(`document.querySelector('#advSwitch input').click()`, nil)
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Save as…")`)
	var ok bool
	e.js(`(() => { const i = document.querySelector("#field-discount_rate input"); if (!i) return false; i.value = "-2"; i.dispatchEvent(new Event("input")); return true; })()`, &ok)
	if !ok {
		t.Fatal("no discount rate input")
	}
	e.js(`(() => { [...document.querySelectorAll("button")].find((b) => b.textContent === "Save as…").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog .dfoot .primary") && !!document.querySelector("dialog .browser .entry")`)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!!document.querySelector("dialog [data-ask-text]")`)
	e.js(`(async () => {
		window.__toasts = [];
		new MutationObserver(() => document.querySelectorAll(".toast").forEach((x) => window.__toasts.push(x.textContent))).observe(document.body, { childList: true, subtree: true });
		document.querySelector("dialog [data-ask-text]").value = "ul_copy.yaml";
		document.querySelector("dialog .dfoot .primary").click();
		for (let i = 0; i < 50; i++) { await new Promise(r => setTimeout(r, 100)); if (document.querySelector(".banner.bad")) return true; }
		return false; })()`, &ok)
	if !ok {
		t.Fatal("no error banner after Save as")
	}
	var banner string
	var toasts []string
	e.js(`document.querySelector(".banner.bad").textContent`, &banner)
	e.js(`window.__toasts`, &toasts)
	if !strings.Contains(banner, "Not saved as ul_copy.yaml") || !strings.Contains(banner, "Discount rate") || strings.Contains(banner, "discount_rate") {
		t.Errorf("banner %q, want the loader's error on the Discount rate, by its label", banner)
	}
	for _, x := range toasts {
		if strings.Contains(x, "Saved") {
			t.Errorf("toast %q after a refused Save as", x)
		}
	}
	if _, err := os.Stat(filepath.Join(e.td, "ul_copy.yaml")); err == nil {
		t.Error("the copy was written")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("Save as changed the original")
	}
	e.js(`localStorage.setItem("actuarigo.advanced", "0")`, nil)
	e.noErrors("save as")
}
