//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// coverageCopy copies the coverage example into root/<folder>/examples
// (a folder name with a space; its tables two folders up, as its paths
// expect) with its run file e2e_run.yaml writing to out; edit changes
// projection.yaml's text first. It returns the model folder.
func coverageCopy(t *testing.T, root, folder, out string, edit func(string) string) string {
	t.Helper()
	model := filepath.Join(root, folder, "examples", "assets_coverage")
	copyExcept(t, filepath.Join("../../..", "testdata", "examples_legacy", "assets_coverage"), model, "")
	if _, err := os.Stat(filepath.Join(root, "tables")); err != nil {
		copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(root, "tables"), "")
	}
	p := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(edit(string(raw))), 0o644)
	run, _ := os.ReadFile(filepath.Join(model, "run.yaml"))
	run = []byte(strings.Replace(string(run), "out: ../../../output/starter_assets_coverage", "out: "+out, 1))
	os.WriteFile(filepath.Join(model, "e2e_run.yaml"), run, 0o644)
	return model
}

// projectionDoc is a projection.yaml as data.
func projectionDoc(t *testing.T, path string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc
}

// The 0.3.0 known issue K04: Assets › Holdings › Add › Bond principal
// schedules offers the bond principal schedule format, and adds the file
// through it. On the coverage example without its schedule (in a folder
// whose name has a space; the schedule saved with Windows line ends): a
// format whose record no portfolio file holds is refused and writes
// nothing; the schedule is added through the format offered, the model
// then lists it as the example does (no other file changed); it reads back on a reload and on a server opened again,
// on Holdings and on Bonds › Holdings; and the run's asset cash flows are
// the example's.
func TestHoldingsAddPrincipalSchedule(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	companion := "        companions:\n          - {file: assets/principal_schedule.csv, layout: formats/assets/coverage_principal_schedule.yaml}\n"
	model := coverageCopy(t, dir, "my models", out, func(s string) string {
		if !strings.Contains(s, "assets/bonds_assumptions.yaml\n"+companion) {
			t.Fatalf("the example's principal schedule moved:\n%s", s)
		}
		return strings.Replace(s, companion, "", 1)
	})
	// The control: the example as shipped, run by the runner.
	controlOut := filepath.Join(dir, "control_out")
	control := coverageCopy(t, dir, "control", controlOut, func(s string) string { return s })
	proj := filepath.Join(model, "projection.yaml")
	sched := filepath.Join(model, "assets", "principal_schedule.csv")
	lf, _ := os.ReadFile(sched)
	os.WriteFile(sched, []byte(strings.ReplaceAll(string(lf), "\n", "\r\n")), 0o644)
	format := filepath.Join(model, "formats", "assets", "coverage_principal_schedule.yaml")
	universe := filepath.Join(model, "formats", "assets", "universe.yaml")
	os.WriteFile(universe, []byte("name: Universe\nrecord: purchase_universe\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  name: {column: name}\n  term_years: {column: term_years}\n  frequency: {column: frequency}\n  rating: {column: rating}\n"), 0o644)
	files := func() map[string]string {
		m := map[string]string{}
		filepath.Walk(model, func(p string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() && !strings.Contains(p, string(filepath.Separator)+"store"+string(filepath.Separator)) {
				b, _ := os.ReadFile(p)
				m[p] = string(b)
			}
			return nil
		})
		return m
	}
	before := files()

	runFile := filepath.Join(model, "e2e_run.yaml")
	dirs := userDirs{config: filepath.Join(dir, "config"), home: dir}
	e := startServer(t, bin, model, dirs, nil, func(s *gui.Server) { s.OpenRunFile(runFile) })
	e.open("/assets/holdings?portfolio=coverage")
	e.wait(`!!document.querySelector('#holdings-coverage [data-record="bond_holdings"]')`)
	if has := e.has(`#holdings-coverage [data-record="bond_principal_schedule"]`); has {
		t.Fatal("the model lists a principal schedule before the test adds one")
	}

	// A format whose record no portfolio file holds (as the wizard's way
	// back hands it over): refused, nothing written.
	e.open("/assets/holdings?add=coverage&file=" + enc(sched) + "&layout=" + enc(universe))
	e.wait(`document.body.textContent.includes("principal_schedule.csv was not added")`)
	var refusal string
	e.js(`document.querySelector(".banner").textContent`, &refusal)
	if !strings.Contains(refusal, "universe.yaml reads purchase_universe files, not holdings or cash flows") {
		t.Errorf("the refusal %q", refusal)
	}
	e.screenshot("k04_refused_universe")
	if now := files(); !reflect.DeepEqual(now, before) {
		t.Fatal("a refused add changed the model's files")
	}

	// Holdings › Add › Bond principal schedules…, the format offered.
	e.open("/assets/holdings?portfolio=coverage")
	e.clickSel(`[data-add="coverage"][data-add-record="bond_principal_schedule"]`)
	e.pickPath(sched)
	e.wait(`!!document.getElementById("add-format")`)
	var offered string
	e.js(`document.getElementById("add-format").value`, &offered)
	if offered != format {
		t.Errorf("the format offered first is %q, want %q", offered, format)
	}
	e.screenshot("k04_format_offered")
	e.dialogNext("Its format")
	// This add's outcome: the file on the card, or a refusal naming its
	// format (the refusal above may still be on the page).
	e.wait(`!!document.querySelector('#holdings-coverage [data-record="bond_principal_schedule"]') || [...document.querySelectorAll(".banner")].some((b) => b.textContent.includes("coverage_principal_schedule.yaml"))`)
	e.screenshot("k04_added")
	if !e.has(`#holdings-coverage [data-record="bond_principal_schedule"]`) {
		var banners string
		e.js(`[...document.querySelectorAll(".banner")].map((b) => b.textContent).join(" | ")`, &banners)
		t.Fatalf("the schedule was not added: %s", banners)
	}

	// Saved: the model lists the schedule as the example does; no other
	// file changed.
	if got, want := projectionDoc(t, proj), projectionDoc(t, filepath.Join(control, "projection.yaml")); !reflect.DeepEqual(got, want) {
		t.Errorf("projection.yaml as data:\n got %v\nwant %v", got, want)
	}
	now := files()
	delete(now, proj)
	delete(before, proj)
	if !reflect.DeepEqual(now, before) {
		for p := range now {
			if now[p] != before[p] {
				t.Errorf("changed or written: %s", p)
			}
		}
	}

	// Read back: the page reloaded, then a server opened again on the folder.
	check := func(e *env, when string) {
		t.Helper()
		e.open("/assets/holdings?portfolio=coverage")
		e.wait(`!!document.querySelector('#holdings-coverage [data-record="bond_principal_schedule"]')`)
		var card string
		e.js(`document.getElementById("holdings-coverage").textContent`, &card)
		if !strings.Contains(card, "principal_schedule.csv") || !strings.Contains(card, "3 rows, 3 accepted, 0 rejected") {
			t.Errorf("%s: the card %q", when, card)
		}
		e.open("/asset/Bonds/holdings")
		e.wait(`!!document.querySelector('[data-companion="bond_principal_schedule"]')`)
		var comp string
		e.js(`document.querySelector('[data-companion="bond_principal_schedule"]').textContent`, &comp)
		if !strings.Contains(comp, "principal_schedule.csv") || !strings.Contains(comp, "3 records") {
			t.Errorf("%s: Bonds › Holdings' principal schedule %q", when, comp)
		}
		e.noErrors(when)
	}
	check(e, "reloaded")
	e2 := startServer(t, bin, model, dirs, nil, func(s *gui.Server) { s.OpenRunFile(runFile) })
	check(e2, "reopened")
	e2.screenshot("k04_reopened_bonds_holdings")

	// The run from the page, against the example run by the runner.
	e2.runFromPage(out)
	if err := runner.Run(context.Background(), runner.Options{RunFile: filepath.Join(control, "e2e_run.yaml"), Projection: filepath.Join(control, "projection.yaml"),
		Nonforfeiture: "none", Financials: filepath.Join(control, "financials.yaml"), Strategy: "coverage_fixed", Out: controlOut}); err != nil {
		t.Fatalf("the control run: %v", err)
	}
	for _, f := range []string{"asset_cashflows.csv", "asset_trades.csv", "asset_holdings_eoy.csv"} {
		got, err1 := os.ReadFile(filepath.Join(out, f))
		want, err2 := os.ReadFile(filepath.Join(controlOut, f))
		if err1 != nil || err2 != nil || string(got) != string(want) {
			t.Errorf("%s differs from the example's run (%v, %v)", f, err1, err2)
		}
	}
}
