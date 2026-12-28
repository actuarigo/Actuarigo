//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func TestHoldingsSaveReceipt(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	e := startServer(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) { s.OpenModel(filepath.Join(model, "config", "projection.yaml")) })
	format := filepath.Join(model, "config", "formats", "assets", "bond_holdings.yaml")
	readFormat := func() []byte {
		t.Helper()
		b, err := os.ReadFile(format)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := bytes.ReplaceAll(bytes.ReplaceAll(readFormat(), []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	if err := os.WriteFile(format, before, 0o644); err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(model, "config", "assets", "holdings_us_preneed.csv")
	e.open("/assets/formats/edit?layout=" + enc(format) + "&sample=" + enc(sample))
	e.wait(`!!document.querySelector("#w-name")`)
	e.typeIn("#w-name", "Renamed bonds")
	e.wait(`!!document.querySelector("#w-save:not(:disabled)")`)
	e.clickSel("#w-save")
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)
	before = bytes.Replace(before, []byte("name: Bond holdings"), []byte(`name: "Renamed bonds"`), 1)
	if !bytes.Equal(before, readFormat()) {
		t.Fatal("rename changed more than the name")
	}

	e.reload() // Clear the earlier rename toast before checking for false success.
	e.hmSection("us_preneed bonds", "credit")
	e.openMenu("#inforce-default_rate")
	e.clickSel(`.kmenu button[data-value="value"]`)
	const input = "#inforce-default_rate input"
	e.wait(`!!document.querySelector("#inforce-default_rate input")`)
	e.js(`(() => {
        const send = window.fetch;
        window.attempts = 0;
        window.fetch = async (...args) => {
            if (args[0] === "/api/layouts/save") {
                if (++attempts === 1) return new Response("");
                if (attempts === 2) return new Response(JSON.stringify({error: "Write rejected"}), {status: 403});
            }
            return send(...args);
        };
    })()`, nil)
	e.typeIn(input, "0.004")
	for _, msg := range []string{"Not saved", "Write rejected"} {
		e.wait(`document.querySelector("#banners").textContent.includes("` + msg + `")`)
		var intact bool
		e.js(`document.querySelector("#inforce-default_rate input")?.value === "0.004" &&
            ![...document.querySelectorAll(".toast")].some(t => t.textContent.includes("Saved"))`, &intact)
		if !intact || !bytes.Equal(before, readFormat()) {
			t.Fatal("failed save lost the draft, reported success or wrote the file")
		}
		e.clickSel("#btnSave")
	}
	e.wait(`attempts===3 && [...document.querySelectorAll(".toast")].some(t => t.textContent.includes("Saved bond_holdings.yaml"))`)
	e.reload()
	e.wait(`document.querySelector("#inforce-default_rate input")?.value==="0.004"`)
	openRules := func() {
		e.openMenu("#inforce-default_rate")
		e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
		e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="rating"]')`)
		e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="rating"]`)
		e.wait(`!!document.querySelector('dialog [data-vary-by="rating"]')`)
	}
	openRules()
	values := map[string]string{"AAA": "0.001", "AA": "0.002", "A": "0.003", "BBB": "0.004", "": "0.005"}
	for k, v := range values {
		e.typeIn(`dialog [data-vary-value="`+k+`"]`, v)
	}
	checkRules := func() {
		t.Helper()
		openRules()
		for k, v := range values {
			var got string
			e.js(`document.querySelector('dialog [data-vary-value="`+k+`"]').value`, &got)
			if got != v {
				t.Errorf("rule %q reopened as %q, want %q", k, got, v)
			}
		}
	}
	// Refuse the first rule save. Reopening the editor must recover all five entries.
	scalar := readFormat()
	e.js(`(() => {
        const send = window.fetch;
        window.fetch = async (...args) => {
            if (args[0] !== "/api/layouts/save") return send(...args);
            window.fetch = send;
            return new Response("");
        };
    })()`, nil)
	e.click("dialog[open]", "Save")
	e.wait(`document.querySelector("#banners").textContent.includes("Not saved")`)
	if !bytes.Equal(scalar, readFormat()) {
		t.Fatal("unconfirmed rules changed the format")
	}
	checkRules()
	e.click("dialog[open]", "Save")
	e.hmWaitSource("default_rate", "varies")
	e.reload()
	e.hmWaitSource("default_rate", "varies")
	checkRules()
	got := readFormat()
	if !bytes.Contains(got, []byte("  # before: default_rate: {column: default_rate}\r\n")) || bytes.Contains(bytes.ReplaceAll(got, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatal("lost original mapping or CRLF")
	}
}
