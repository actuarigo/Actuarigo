//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// saveClick presses Save and waits for the save to finish: whether the page
// is clean (#unsaved hidden). It waits until the page is clean with no request in flight for 150 ms (true: the redraw a save
// can start has read what it needs), or until no request has been in
// flight for 300 ms with the page still dirty (false: refused, or nothing
// sent), at most 20 s. A loaded machine's slow save is waited for;
// a refusal still answers in under a second. It counts the page's requests
// by wrapping fetch for its own duration (api.js calls the global fetch).
const saveClick = `(async () => {
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const clean = () => document.getElementById("unsaved").classList.contains("hidden");
	const f = window.fetch;
	let inFlight = 0, quietSince = Date.now();
	window.fetch = function (...args) {
		inFlight++;
		return f.apply(this, args).finally(() => { inFlight--; quietSince = Date.now(); });
	};
	try {
		const start = Date.now();
		document.getElementById("btnSave").click();
		while (Date.now() - start < 20000) {
			if (inFlight === 0 && clean() && Date.now() - quietSince >= 150) return true;
			if (inFlight === 0 && !clean() && Date.now() - quietSince >= 300) return false;
			await sleep(50);
		}
		return clean();
	} finally {
		window.fetch = f;
	}
})()`

// The Sensitivities page lists each sensitivity with the lines it changes
// and what each override changes; New writes a sensitivity and its override
// file; Remove takes it out of the file again.
func TestSensitivitiesPage(t *testing.T) {
	e := newEnv(t)
	sens := filepath.Join(e.td, "sensitivities.yaml")
	before, _ := os.ReadFile(sens)
	e.open("/sensitivities/all")
	var text string
	e.js(`new Promise(r => setTimeout(() => r(document.getElementById("main").textContent), 1500))`, &text)
	for _, want := range []string{"mort_up_10", "lapse_down_20", "nier_down_100bp", "preneed"} {
		if !strings.Contains(text, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// Each card is tagged with what it changes (TestSensitivityTagsAndFilter
	// has the rest).
	if c := e.cardText("mort_up_10"); !strings.Contains(c, "Liability") || strings.Contains(c, "Asset") {
		t.Errorf("mort_up_10: %s", c)
	}
	if c := e.cardText("nier_down_100bp"); !strings.Contains(c, "Asset") || strings.Contains(c, "Liability") {
		t.Errorf("nier_down_100bp: %s", c)
	}
	e.screenshot("sensitivities")
	var ok bool
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const r = await api.createSensitivity({ path: `+jsString(sens)+`, name: "e2e_new", lines: ["preneed"], financials: false });
		return r.ok;
	})()`, &ok)
	if !ok {
		t.Fatal("create failed")
	}
	if _, err := os.Stat(filepath.Join(e.td, "sens", "preneed_e2e_new.yaml")); err != nil {
		t.Error("no override file written")
	}
	e.open("/liabilities/products")
	e.open("/sensitivities/all")
	e.wait(`!!document.querySelector("[data-row-more=e2e_new]")`)
	e.js(`(async () => {
		document.querySelector("[data-row-more=e2e_new]").click();
		await new Promise(r => setTimeout(r, 200));
		[...document.querySelectorAll(".kmenu button")].find((b) => b.textContent === "Remove…").click();
		await new Promise(r => setTimeout(r, 200));
		[...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Remove").click();
		await new Promise(r => setTimeout(r, 800));
		return true;
	})()`, &ok)
	after, _ := os.ReadFile(sens)
	// Creating goes through the sensitivities emitter, which writes its own
	// header comment (logged in GUI_REWRITE_NOTES); the rest is as it was.
	if uncommented(before) != uncommented(after) {
		t.Errorf("new then remove changed the sensitivities file:\n%s", after)
	}
	e.noErrors("sensitivities")
}

func uncommented(b []byte) string {
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func jsString(s string) string {
	return "\"" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + "\""
}
