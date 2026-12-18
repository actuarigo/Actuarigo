//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// saveClick keeps the redraw wait for custom pages. On a document page
// the actual response must also say the file was written and loads. Tests
// of intentionally incomplete products use saveWatched and check the error.
const saveClick = saveButton + `()`

// A named item's write must reach its own document, even when the page
// saves several files. Inspect a clone so the application reads its reply.
const saveButton = `(async (path, tablePath) => {
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const clean = () => document.getElementById("unsaved").classList.contains("hidden");
	const button = document.getElementById("btnSave");
	const f = window.fetch;
	let inFlight = 0, quietSince = Date.now();
	const documentSave = !!path || button.textContent === "Save and check";
	const shell = documentSave && (await import("./shell.js")).shell;
	let matched = !documentSave, tableMatched = !tablePath, finished = !documentSave;
	window.__saveError = "";
	window.fetch = function (...args) {
		inFlight++;
		const doc = args[0] === "/api/doc" && args[1]?.method === "POST";
		const table = args[0] === "/api/table/write" && args[1]?.method === "POST";
		return f.apply(this, args).then(async response => {
			if (doc || table) {
				const request = JSON.parse(args[1].body);
				const result = await response.clone().json().catch(() => ({}));
				if (doc && request.path && request.values && (!path || request.path === path)) matched = true;
				if (table && request.path === tablePath && result.path === tablePath) tableMatched = true;
				if (!response.ok || (doc && result.saved !== true) || result.ok !== true)
					window.__saveError = request.path + ": " + JSON.stringify(result);
			}
			return response;
		}).finally(() => { inFlight--; quietSince = Date.now(); });
	};
	try {
		const start = Date.now();
		button.click();
		// An async save hook can be between requests with a dirty form.
		// Wait behind the submitted save before judging refusal or success.
		if (shell) shell.queueSave(() => { finished = true; });
		while (Date.now() - start < 20000) {
			if (finished && inFlight === 0 && clean() && Date.now() - quietSince >= 150) {
				if (!matched && !window.__saveError) window.__saveError = "No document save for " + (path || "the editor");
				if (!tableMatched && !window.__saveError) window.__saveError = "No table write for " + tablePath;
				return !window.__saveError;
			}
			if (finished && inFlight === 0 && !clean() && Date.now() - quietSince >= 300) return false;
			await sleep(50);
		}
		if (!window.__saveError) window.__saveError = "Save timed out for " + (path || "the editor");
		return false;
	} finally {
		window.fetch = f;
	}
})`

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
