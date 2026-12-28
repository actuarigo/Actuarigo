//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-346 (item 9): on an Every product sensitivity a changed Mortality ›
// Improvement keeps a Base. Changed, saved and reopened from disk it moves
// the run; back on Base, saved and reopened, the file sets what it did
// before and runs as it did.
func TestEveryProductImprovementBase(t *testing.T) {
	const field = "[id='field-mortality.improvement']"
	const lapse = "lapse:\n  scalar: {times: 1.1}\n"
	for _, tc := range []struct{ name, choice, keep string }{
		{"a flat rate", "", ""},
		{"a flat rate beside a lapse scale", "", lapse},
		{"None", "None", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWith(t, linesOnly("fda", "ul", "iswl"))
			file, control := e.sensFile("imp", ""), e.sensFile("control", "")
			start := "format_version: 2\n" + tc.keep
			writeTo(t, file, start)
			writeTo(t, control, start)
			// The FDA's own mortality improves by a scale.
			base, want, err := act171Run(e, "fda", control)
			if err != nil {
				t.Fatal(err)
			}
			if moved := act171Moved(t, base, want); (len(moved) > 0) != (tc.keep != "") {
				t.Fatalf("the control against the base run: %v", moved)
			}
			e.openSens("imp", "", file, "mortality")
			e.wait(`!!document.querySelector("` + field + ` .src")`)
			e.sensPick(field, "value")
			e.wait(`!!document.querySelector("` + field + ` [data-part=rate]")`)
			if tc.choice != "" {
				e.segIn(field, "Improvement", tc.choice)
			} else {
				e.typeIn(field+" [data-part=rate] .num input", "0.03")
			}
			e.saveSens("the improvement")
			if _, ok := ownAt(t, file, "mortality.improvement"); !ok {
				t.Fatalf("saved %s", readText(t, file))
			}
			_, got, err := act171Run(e, "fda", file)
			if err != nil {
				t.Fatal(err)
			}
			if len(act171Moved(t, want, got)) == 0 {
				t.Fatal("the changed improvement moved nothing")
			}

			e.coldOpen(sensRoute("imp", "", "mortality"))
			e.wait(`!!document.querySelector("` + field + ` [data-sens-head=changed] .src")`)
			e.sensPick(field+" [data-sens-head=changed]", "base")
			e.wait(`!!document.querySelector("dialog[open]")`)
			e.js(`[...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base").click()`, nil)
			e.wait(`!!document.querySelector("` + field + ` .num[data-source=base]") && !document.querySelector("` + field + ` [data-improvement]")`)
			e.saveSens("Base")
			if got, want := ownKeys(t, file), ownKeys(t, control); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("after Base the file sets %q, want %q", got, want)
			}
			e.coldOpen(sensRoute("imp", "", "mortality"))
			e.wait(`!!document.querySelector("` + field + ` .num[data-source=base]")`)
			if _, got, err = act171Run(e, "fda", file); err != nil {
				t.Fatal(err)
			}
			if moved := act171Moved(t, want, got); len(moved) > 0 {
				t.Fatalf("back on Base the results differ in %v", moved)
			}
			e.noErrors("improvement Base on every product")
		})
	}
}

// ACT-346 (item 11): an Every product setting no product in the projection's
// run takes is saved, and the page says once, quietly, that the sensitivity
// will not run as it is and why, as the run then does. Back on Base nothing
// is said and it runs.
func TestEveryProductSettingNotTaken(t *testing.T) {
	e := newEnvWith(t, linesOnly("fda", "iswl"))
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	rf.Lines = []string{"fda"}
	text, err := runner.RunFileText(run, rf)
	if err != nil {
		t.Fatal(err)
	}
	writeTo(t, run, string(text))

	file := e.sensFile("cred", "")
	e.openSens("cred", "", file, "crediting")
	e.wait(`!!document.querySelector("` + act171ISWL + ` .src")`)
	e.act171Value(act171ISWL, "0.045", "0.04")
	_, said := e.act171Save()
	var banners, quiet int
	e.js(`document.querySelectorAll("#banners .banner").length`, &banners)
	e.js(`document.querySelectorAll("#banners .banner.warn").length`, &quiet)
	if !strings.Contains(said, "Saved, but this sensitivity will not run as it is:") || !strings.Contains(said, `No product in this projection's run takes the setting "Accumulation rate" on Crediting rates`) || strings.Contains(said, "_") || banners != 1 || quiet != 1 {
		t.Fatalf("said %q (%d quiet of %d)", said, quiet, banners)
	}
	if _, ok := ownAt(t, file, "interest_sensitive_whole_life.accumulation_rate"); !ok {
		t.Fatalf("not saved: %s", readText(t, file))
	}
	if _, _, err := act171Run(e, "fda", file); err == nil || !strings.Contains(err.Error(), "no line in this run takes interest_sensitive_whole_life.accumulation_rate") {
		t.Fatalf("the run the page says stops: %v", err)
	}

	e.coldOpen(sensRoute("cred", "", "crediting"))
	e.wait(`!!document.querySelector("` + act171ISWL + ` [data-sens-head=changed] .src")`)
	e.act171Base(act171ISWL)
	if _, said := e.act171Save(); said != "" {
		t.Fatalf("back on Base: said %q", said)
	}
	if _, _, err := act171Run(e, "fda", file); err != nil {
		t.Fatalf("back on Base: %v", err)
	}
}
