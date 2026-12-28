//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A sensitivity over the term product whose base has the post-level
// multiples [1.3, 1.1] sets one multiple of its own, [1.2]. Its source
// menu's Base names the base's schedule, not the sensitivity's value;
// Base picked and saved takes the key out of the sensitivity's file, the
// page reopened cold shows Base with the base's schedule, and a run of
// the saved sensitivity equals the base's own run.
func TestSensListOneValueBackToBase(t *testing.T) {
	e, file := act166Env(t)
	sens := e.sensFile("fm", filepath.Base(file))
	if err := os.WriteFile(sens, []byte("format_version: 2\n\nextends: ../"+filepath.Base(file)+"\npost_level_term:\n  flat_multiple: [1.2]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	route := sensRoute("fm", "term", "features/post_level_term")
	e.openSens("fm", "term", sens, "features/post_level_term")
	e.wait(`!!document.querySelector("` + act166Field + ` .num[data-source]")`)
	if src, vals := e.act166Source(); src != "value" || vals != "1.2" {
		t.Fatalf("opened, the multiples are %s %q, want the sensitivity's value 1.2", src, vals)
	}
	// The menu's Base says what the base has.
	e.clickSel(act166Field + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='base']")`)
	var base string
	e.js(`document.querySelector(".kmenu button[data-value='base']").textContent`, &base)
	if !strings.Contains(base, "2 years") || strings.Contains(base, "1.2") {
		t.Errorf("the menu's Base reads %q, want the base's schedule (2 years)", base)
	}
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)

	// The save request, as the page sends it.
	e.js(`(() => {
		const send = window.fetch;
		window.saves = [];
		window.fetch = function (...args) {
			if (String(args[0]).startsWith("/api/") && args[1]?.method === "POST" && args[1].body) { try { window.saves.push(JSON.parse(args[1].body)); } catch (_) {} }
			return send.apply(this, args);
		};
		return true; })()`, nil)
	// Base asks first (the sensitivity's own value is dropped): Use the base.
	e.pickBase(act166Field)
	e.quietPage()
	e.saveSens("Base")
	var listed bool
	e.js(`window.saves.some((s) => JSON.stringify(s.overrides || []).includes("post_level_term.flat_multiple"))`, &listed)
	if listed {
		var sent string
		e.js(`JSON.stringify(window.saves)`, &sent)
		t.Errorf("the save still lists the multiples as the sensitivity's: %s", sent)
	}
	if v, ok := ownAt(t, sens, "post_level_term.flat_multiple"); ok {
		t.Fatalf("Base kept the sensitivity's multiples %v:\n%s", v, mustRead(t, sens))
	}
	if err := act166Loads(t, sens); err != nil {
		t.Fatalf("the saved sensitivity does not load: %v", err)
	}

	e.coldOpen(route)
	e.wait(`!!document.querySelector("` + act166Field + ` .num[data-source]")`)
	var shown struct{ Source, Text string }
	e.js(`(() => { const n = document.querySelector("`+act166Field+` .num[data-source]"); return { Source: n.dataset.source, Text: (n.querySelector(".txt") || {}).textContent || "" }; })()`, &shown)
	if shown.Source != "base" || !strings.Contains(shown.Text, "2 years") {
		t.Errorf("reopened, the multiples are %s %q, want Base on the base's schedule", shown.Source, shown.Text)
	}

	// The run: the saved sensitivity is the base's schedule again.
	own := filepath.Join(e.td, "sens", "fm_own.yaml")
	os.WriteFile(own, []byte("format_version: 2\n\nextends: ../"+filepath.Base(file)+"\npost_level_term:\n  flat_multiple: [1.2]\n"), 0o644)
	got, base0, typed := e.act166Run(file, sens), e.act166Run(file, ""), e.act166Run(file, own)
	if d := got.diff(base0, 1, 1<<30); d != "" {
		t.Errorf("the sensitivity back on Base against the base's run: %s", d)
	}
	if d := typed.diff(base0, act166Level+1, 1<<30); d == "" {
		t.Error("the sensitivity's [1.2] runs as the base's [1.3, 1.1]: the control is not sensitive")
	}
	e.noErrors("sens list one value back to base")
}
