//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// DW2a: what a page does differently in a desktop window, tested in the
// browser, which behaves the same way.

// askedText answers the page's own text dialog (ui.js askText): the box
// cleared and typed into key by key, then Enter.
func (e *env) askedText(text string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog [data-ask-text]")`)
	e.js(`(() => { const i = document.querySelector("dialog [data-ask-text]"); i.value = ""; return true; })()`, nil)
	e.keys("dialog [data-ask-text]", text+"\r")
	e.wait(`!document.querySelector("dialog [data-ask-text]")`)
}

// The layout wizard's "other…" separator asks in the page's own dialog,
// not the browser's prompt: Enter takes the character, Escape cancels and
// leaves the separator as it was.
func TestWizardSeparatorAsksInTheDialog(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.dialogNext("What does the file hold?")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample([]string{"assets", "vendor_like"}, "bonds_sp.csv")
	e.wait(`!!document.getElementById("w-delim")`)
	e.js(`window.prompt = () => { window.__prompted = true; return null; }`, nil)
	other := `(() => { const s = document.getElementById("w-delim"); s.value = "other"; s.dispatchEvent(new Event("change")); return true; })()`
	e.js(other, nil)
	var label string
	e.wait(`!!document.querySelector("dialog [data-ask-text]")`)
	e.js(`document.querySelector("dialog").textContent`, &label)
	if !strings.Contains(label, "The character between columns") || !strings.Contains(label, "OK") || !strings.Contains(label, "Cancel") {
		t.Errorf("the dialog says %q", label)
	}
	e.askedText("~")
	e.wait(`document.getElementById("w-delim")?.value === "~"`)
	// Escape: no change.
	e.js(other, nil)
	e.wait(`!!document.querySelector("dialog [data-ask-text]")`)
	e.keys("dialog [data-ask-text]", "\x1b")
	e.wait(`!document.querySelector("dialog") && document.getElementById("w-delim")?.value === "~"`)
	var prompted bool
	e.js(`!!window.__prompted`, &prompted)
	if prompted {
		t.Error("the wizard called the browser's prompt")
	}
	e.noErrors("the separator dialog")
}

// Save as… asks the copy's file name in the page's own dialog, holding the
// suggested name; OK writes the copy under the name typed.
func TestSaveAsAsksTheNameInTheDialog(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/doc/liability/" + enc(path) + "?product=ul")
	e.js(`document.querySelector('#advSwitch input').click()`, nil)
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Save as…")`)
	e.js(`window.prompt = () => { window.__prompted = true; return null; }`, nil)
	e.js(`(() => { [...document.querySelectorAll("button")].find((b) => b.textContent === "Save as…").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog .dfoot .primary") && !!document.querySelector("dialog .browser .entry")`)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`document.querySelector("dialog [data-ask-text]")?.value === "liability_assumptions_ul_copy.yaml"`)
	e.askedText("ul_named_copy.yaml")
	e.wait(`[...document.querySelectorAll(".toast")].some((x) => x.textContent === "Saved as ul_named_copy.yaml")`)
	if _, err := os.Stat(filepath.Join(e.td, "ul_named_copy.yaml")); err != nil {
		t.Errorf("the copy: %v", err)
	}
	var prompted bool
	e.js(`!!window.__prompted`, &prompted)
	if prompted {
		t.Error("Save as called the browser's prompt")
	}
	e.js(`localStorage.setItem("actuarigo.advanced", "0")`, nil)
	e.noErrors("save as in the dialog")
}

// pickFolder chooses a folder in the open folder browser by typing it.
func (e *env) pickFolder(dir string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('dialog input[aria-label="Go to a folder or file"]') && !!document.querySelector("dialog .browser .entry")`)
	var ok bool
	e.js(`(async () => {
		for (let i = 0; i < 20; i++) {
			const box = document.querySelector('dialog input[aria-label="Go to a folder or file"]');
			box.value = `+jsString(dir)+`;
			[...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Go").click();
			await new Promise((r) => setTimeout(r, 300));
			if (document.querySelector("dialog code").textContent === `+jsString(dir)+`) { document.querySelector("dialog .dfoot .primary").click(); return true; }
		}
		return false; })()`, &ok)
	if !ok {
		e.t.Fatalf("could not pick the folder %s", dir)
	}
}

// Structure › Mapping's Export CSV has the server write the file into a
// folder picked in the program's folder browser, byte for byte the CSV the
// export always gave; a second export takes the next free name. The page
// then offers Show in folder. Nothing is downloaded.
func TestMappingExportWritesTheFile(t *testing.T) {
	e := newEnv(t)
	mappingFailureDetails(t, e, e.td)
	e.open("/structure/mapping")
	e.wait(`!!document.querySelector('[data-block-of="term"]')`)
	var want string
	e.js(`(async()=>{const {api}=await import('./api.js');return api.structureMappingCSV()})()`, &want)
	dir := filepath.Join(filepath.Dir(e.td), "exports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e.js(`(() => { window.__downloads = 0; document.addEventListener("click", (ev) => { if (ev.target.closest && ev.target.closest("a[download]")) window.__downloads++; }, true); return true; })()`, nil)
	for _, name := range []string{"structure_mapping.csv", "structure_mapping_2.csv"} {
		e.clickSel("#mapping-export")
		e.pickFolder(dir)
		e.wait(`document.getElementById("mapping-exported")?.textContent === ` + jsString(name+" is saved in "+dir+"."))
		var buttons string
		e.js(`[...document.querySelectorAll("dialog .dfoot button")].map((b) => b.textContent).join("|")`, &buttons)
		if buttons != "Close|Show in folder" {
			t.Errorf("the export's dialog offers %q", buttons)
		}
		e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Close").click()`, nil)
		e.wait(`!document.querySelector("dialog")`)
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, []byte(want)) {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
		}
	}
	var downloads int
	e.js(`window.__downloads`, &downloads)
	if downloads != 0 {
		t.Errorf("%d download links clicked", downloads)
	}
	e.noErrors("mapping export")
}

// A link to an outside address asks the server to open it in the system
// browser, and the page stays where it is; a link of the program's own
// goes where it goes.
func TestOutsideLinkOpensInTheBrowser(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.js(`(() => { document.getElementById("main").append(Object.assign(document.createElement("a"), { id: "dw2a-out", href: "https://example.com/actuarigo?x=1", textContent: "outside" }),
		Object.assign(document.createElement("a"), { id: "dw2a-own", href: "#/structure/mapping", textContent: "own" })); return true; })()`, nil)
	var before string
	e.js(`location.href`, &before)
	if err := chromedp.Run(e.ctx, chromedp.Click("#dw2a-out", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-e.opened:
		if got != "https://example.com/actuarigo?x=1" {
			t.Errorf("opened %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the outside link did not ask the server to open it")
	}
	var after string
	e.js(`location.href`, &after)
	if after != before {
		t.Errorf("the page went from %s to %s", before, after)
	}
	if err := chromedp.Run(e.ctx, chromedp.Click("#dw2a-own", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	e.wait(`location.hash === "#/structure/mapping"`)
	select {
	case got := <-e.opened:
		t.Errorf("the program's own link opened %s", got)
	case <-time.After(500 * time.Millisecond):
	}
	e.noErrors("outside link")
}
