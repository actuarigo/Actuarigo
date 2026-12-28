//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-196: post-level term turned off, saved, and turned on again with the
// values shown. The ART premium per 1,000 has no age and no rates yet, so its
// key is left out: the file saves, reopens On, and runs as an ART premium of
// 0 at every age. Rates with From age put to Default save with no age, which
// the loader reads as age 0.
func TestPostLevelTermOnAgain(t *testing.T) {
	const (
		route = "/product/term/features/post_level_term"
		on    = `!!document.querySelector("#feature-post_level_term.on")`
	)
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n  - {name: term, product: term, inforce: plt_one.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: liability_assumptions_term.yaml}\n")
	// One policy whose level term ends in the projection, so that it renews.
	block, err := os.ReadFile(filepath.Join(e.td, "modelpoints_term_plt.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.td, "plt_one.csv"), []byte(strings.Join(strings.SplitAfterN(string(block), "\n", 3)[:2], "")), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	base, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	withART := string(base) + "\npost_level_term:\n  art_premium_per_1000: {start_age: 18, rates: [" + strings.TrimSuffix(strings.Repeat("3.05, ", 60), ", ") + "]}\n  art_policy_fee_annual: 65\n  deterioration_effectiveness: 0.75\n"
	if err := os.WriteFile(file, []byte(withART), 0o644); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	e.open(route)
	e.wait(on)
	e.clickSel("#feature-post_level_term .switch")
	e.dialogText()
	e.click("dialog .dfoot", "Turn off")
	e.wait(`!(` + on + `)`)
	e.saveSens("Off")
	off := read()
	if strings.Contains(off, "post_level_term:") {
		t.Fatalf("Off left the block in the file:\n%s", off)
	}

	// On with nothing typed, then again with From age put to Default.
	for _, age := range []string{"as shown", "Default"} {
		if err := os.WriteFile(file, []byte(off), 0o644); err != nil {
			t.Fatal(err)
		}
		e.coldOpen(route)
		if e.featureIsOn("post_level_term") {
			t.Fatal("On before it is switched")
		}
		e.clickSel("#feature-post_level_term .switch")
		e.wait(on)
		if age == "Default" {
			e.clickSel(`[id='field-post_level_term.art_premium_per_1000'] [data-part='start_age'] .src`)
			e.wait(`!!document.querySelector(".kmenu button[data-value='default']")`)
			e.clickSel(".kmenu button[data-value='default']")
		}
		e.saveSens("On, From age " + age)
		saved := read()
		if !strings.Contains(saved, "post_level_term:") || strings.Contains(saved, "art_premium_per_1000") {
			t.Fatalf("On, From age %s, saved:\n%s", age, saved)
		}
		if !strings.HasPrefix(saved, strings.TrimRight(off, "\n")) {
			t.Errorf("On, From age %s, changed the rest of the file", age)
		}
		e.coldOpen(route)
		if !e.featureIsOn("post_level_term") {
			t.Errorf("On, From age %s, reopened Off", age)
		}
	}

	// The run: the same detail as a file written by hand with an ART premium
	// of 0 at every age, and not the detail of the file it started from.
	saved := read()
	run := func(text string) string {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(e.td, "e2e_run.yaml")
		rf, err := runner.LoadRunFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		o := rf.Options(cfg)
		o.Out, o.Lines, o.Sensitivities, o.Detail = filepath.Join(t.TempDir(), "out"), "term", "", "PLT10_M35_A"
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatalf("the run: %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(o.Out, "term", "PLT10_M35_A_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	control := run(off + "\npost_level_term:\n  art_premium_per_1000: {start_age: 0, rates: [" + strings.TrimSuffix(strings.Repeat("0, ", 121), ", ") + "]}\n")
	if got := run(saved); got != control {
		t.Error("the saved file does not run as an ART premium of 0 at every age")
	}
	if run(withART) == control {
		t.Error("the control does not tell the ART premium from none")
	}

	// Rates with From age put to Default.
	if err := os.WriteFile(file, []byte(saved+"  art_premium_per_1000: {start_age: 40, rates: [1.5, 1.6]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.coldOpen(route)
	e.clickSel(`[id='field-post_level_term.art_premium_per_1000'] [data-part='start_age'] .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value='default']")`)
	e.clickSel(".kmenu button[data-value='default']")
	e.saveSens("rates, From age Default")
	if got := read(); !strings.Contains(got, "art_premium_per_1000: {rates: [1.5, 1.6]}") {
		t.Errorf("rates with From age Default saved:\n%s", got[len(off):])
	}
	e.coldOpen(route)
	var age string
	e.js(`document.querySelector("[id='field-post_level_term.art_premium_per_1000'] [data-part='start_age'] input").value`, &age)
	if age != "" {
		t.Errorf("From age reopens as %q, want blank", age)
	}
	e.noErrors("post-level term on again")
}
