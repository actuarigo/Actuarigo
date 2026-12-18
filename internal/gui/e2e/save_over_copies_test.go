//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

func writeSaveOverFixture(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDuplicateSensitivityKeepsBothOverrides(t *testing.T) {
	e := newEnv(t)
	const portfolio = "format_version: 3\n# the portfolio changes\n"
	const reserved = "# an unrelated file with the candidate name\n"
	writeSaveOverFixture(t, e.td, map[string]string{
		"sens/term.yaml":      "format_version: 2\nbasis_name: term source\n# the product changes\n",
		"sens/portfolio.yaml": portfolio,
		"sens/TERM_COPY.yaml": reserved,
		"sensitivities.yaml": "format_version: 2\nsensitivities:\n  - name: source\n" +
			"    lines: {term: sens/term.yaml}\n    portfolios: {term: sens/portfolio.yaml}\n",
	})
	e.open("/sensitivities/all")
	e.wait(`!!document.querySelector("[data-row-more=source]")`)
	e.clickSel("[data-row-more=source]")
	e.click(".kmenu", "Duplicate…")
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.nameIn("copy")
	e.wait(`/Added copy/.test(document.body.textContent)`)
	list, err := runner.LoadSensitivities(filepath.Join(e.td, "sensitivities.yaml"))
	if err != nil || len(list) != 2 || list[1].Name != "copy" {
		t.Fatalf("saved sensitivities: %+v, %v", list, err)
	}
	productCopy, portfolioCopy := list[1].Lines["term"], list[1].Portfolios["term"]
	for _, p := range []string{productCopy, portfolioCopy} {
		if strings.EqualFold(filepath.Base(p), "TERM_COPY.yaml") {
			t.Errorf("copy uses a name already taken: %s", p)
		}
	}
	if strings.EqualFold(productCopy, portfolioCopy) {
		t.Fatalf("product and portfolio copies still share %s", productCopy)
	}
	for path, want := range map[string]string{
		productCopy: "format_version: 2\nbasis_name: term copy\n# the product changes\n", portfolioCopy: portfolio,
		filepath.Join(e.td, "sens", "TERM_COPY.yaml"): reserved,
	} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", path, got, err, want)
		}
	}
	writeSaveOverFixture(t, e.td, map[string]string{"sens/TERM_MADE.yaml": reserved})
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "made")
	e.pick("#main", "Choose products")
	e.clickSel(`#lineTicks input[aria-label="term"]`)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/made/product/term/")`)
	list, err = runner.LoadSensitivities(filepath.Join(e.td, "sensitivities.yaml"))
	if err != nil || len(list) != 3 || list[2].Name != "made" {
		t.Fatalf("saved sensitivities after Create: %+v, %v", list, err)
	}
	if got := filepath.Base(list[2].Lines["term"]); strings.EqualFold(got, "TERM_MADE.yaml") {
		t.Errorf("Create uses a name already taken: %s", got)
	}
	if got, err := os.ReadFile(filepath.Join(e.td, "sens", "TERM_MADE.yaml")); err != nil || string(got) != reserved {
		t.Errorf("Create changed the existing file: %q, %v", got, err)
	}
	e.noErrors("create and duplicate sensitivities with colliding filenames")
}

func TestDeleteDealNamesInheritingTreaty(t *testing.T) {
	proj := strings.Replace(dealProjection, "assumptions: liability_assumptions_wl.yaml,", "assumptions: liability_assumptions_wl.yaml, reinsurance: "+dealPath+",", 1)
	proj = strings.Replace(proj, "assumptions: liability_assumptions_term.yaml,", "assumptions: liability_assumptions_term.yaml, reinsurance: child_treaty.yaml,", 1)
	e := newEnvWith(t, proj)
	const deal = `deal: Closed block 2026
treaties:
  - name: fw_closed
    form: modco
    quota_share: 0.8
    modco_rate: 0.0425
    allowance_pct_of_premium_by_policy_year: []
`
	const child = "child_treaty.yaml"
	writeSaveOverFixture(t, e.td, map[string]string{dealPath: deal, child: "extends: " + dealPath + "\n"})
	childFile := filepath.Join(e.td, child)
	if _, err := reinsurance.Load(childFile); err != nil {
		t.Fatalf("control: the inheriting treaty does not load before deletion: %v", err)
	}
	e.open("/liabilities/deals")
	e.wait(`!!document.querySelector('[data-delete-deal="Closed block 2026"]')`)
	e.clickSel(`[data-delete-deal="Closed block 2026"]`)
	e.click("dialog", "Delete deal")
	const refusal = `[...document.querySelectorAll(".toast")].some(t => /cannot delete.*child_treaty\.yaml/i.test(t.textContent))`
	e.wait(refusal)

	// Removing the last treaty through its drawer would delete its deal.
	// The same refusal leaves both the drawer and the original links in place.
	e.open("/product/wl/reinsurance")
	e.reinsOn()
	e.openTreaty("fw_closed")
	e.wait(`!(` + refusal + `)`)
	e.pageMenu("Remove treaty from the deal")
	e.wait(`!!document.getElementById("deal-remove-note")`)
	e.click("dialog", "Remove treaty")
	e.wait(refusal)
	var stillOpen bool
	e.js(`!!document.querySelector("#treaty-page[data-treaty='fw_closed']")`, &stillOpen)
	if !stillOpen {
		t.Error("the treaty drawer closed after the removal was refused")
	}
	if got, err := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); err != nil || string(got) != proj {
		t.Errorf("refused delete changed the model: %s, %v", got, err)
	}

	// Leaving the deal is different: its direct link is saved first. The
	// optional deletion of the file still cannot break the inheriting treaty.
	e.wait(`!(` + refusal + `)`)
	e.pageMenu("Take this product out of the deal")
	e.wait(`!!document.getElementById("deal-orphan")`)
	e.click("dialog", "Delete")
	e.wait(refusal)
	e.wait(reinsEmpty)
	if got, err := os.ReadFile(filepath.Join(e.td, dealPath)); err != nil || string(got) != deal {
		t.Errorf("refused delete changed the deal: %s, %v", got, err)
	}
	if _, err := reinsurance.Load(childFile); err != nil {
		t.Errorf("the inheriting treaty no longer loads after the refused deletions: %v", err)
	}
	e.noErrors("delete deal still used by an inheriting treaty")
}

func TestProjectionActionsKeepInheritedSettings(t *testing.T) {
	e := newEnv(t)
	const original = "extends: ../e2e_projection.yaml\nvaluation_date: 2026-06-30\n"
	writeSaveOverFixture(t, e.td, map[string]string{
		"projections/first.yaml":             "projection: first.projection.yaml\nout: ../output/first\n",
		"projections/first.projection.yaml":  original,
		"projections/second.yaml":            "projection: second.projection.yaml\nout: ../output/second\n",
		"projections/second.projection.yaml": "extends: middle.yaml\n",
		"projections/middle.yaml":            "extends: first.projection.yaml\n",
		"projections/TAKEN.projection.yaml":  "# an existing settings file\n",
	})
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='first']") && !!document.querySelector("article[data-projection='second']")`)
	rename := func(to string) {
		e.rowAct("first", "rename")
		e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
		e.typeIn(`dialog input[aria-label='Name']`, to)
		e.click("dialog .dfoot", "Rename")
	}
	rename("taken")
	e.wait(`[...document.querySelectorAll(".toast")].some(t => /already (in use|used)/.test(t.textContent))`)
	if _, err := os.Stat(filepath.Join(e.td, "projections", "taken.yaml")); !os.IsNotExist(err) {
		t.Errorf("refused rename wrote a run file: %v", err)
	}
	rename("renamed")
	e.wait(`!!document.querySelector("article[data-projection='renamed']") && !document.querySelector("article[data-projection='first']")`)
	for _, name := range []string{"first", "renamed"} {
		if got, err := os.ReadFile(filepath.Join(e.td, "projections", name+".projection.yaml")); err != nil || string(got) != original {
			t.Errorf("settings for %s = %q, %v, want %q", name, got, err, original)
		}
	}
	if _, err := projection.LoadSettings(filepath.Join(e.td, "projections", "second.projection.yaml")); err != nil {
		t.Errorf("another projection can no longer read the original settings: %v", err)
	}

	// The same protection applies to a revert (PJ1a: on a scenario set; a
	// projection's dates have none). Reverting renamed's set leaves the own
	// file the second projection extends as it was: renamed moves to a copy,
	// without the set and with its dates.
	const withSet = original + "scenarios:\n  interest: ../interest_scenarios_3.yaml\n"
	writeSaveOverFixture(t, e.td, map[string]string{
		"projections/middle.yaml":             "extends: renamed.projection.yaml\n",
		"projections/renamed.projection.yaml": withSet,
	})
	e.onSettings("renamed")
	e.wait(`!!document.querySelector("[id='field-scenarios.interest'].own")`)
	e.clickSel("[id='field-scenarios.interest'] [data-revert]")
	var saved bool
	e.js(saveClick, &saved)
	e.wait(`!document.querySelector("[id='field-scenarios.interest'].own")`)
	if got, err := os.ReadFile(filepath.Join(e.td, "projections", "renamed.projection.yaml")); err != nil || string(got) != withSet {
		t.Errorf("revert changed the settings the second projection reads: %q, %v", got, err)
	}
	if rf, err := runner.LoadRunFile(filepath.Join(e.td, "projections", "renamed.yaml")); err != nil || rf.Projection != "renamed_2.projection.yaml" {
		t.Errorf("after the revert renamed does not read its copy: %+v, %v", rf, err)
	}
	if got, err := os.ReadFile(filepath.Join(e.td, "projections", "renamed_2.projection.yaml")); err != nil || string(got) != original {
		t.Errorf("renamed's copy after the revert: %q, %v, want %q", got, err, original)
	}

	// Remove also leaves settings that a different run inherits.
	writeSaveOverFixture(t, e.td, map[string]string{
		"third.yaml":                      "projection: projections/third_settings.yaml\nout: output/third\n",
		"projections/third_settings.yaml": "extends: second.projection.yaml\n",
	})
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='second']")`)
	e.rowAct("second", "remove")
	e.wait(`!!document.querySelector("dialog") && /Its output folder is kept/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("article[data-projection='second']")`)
	if _, err := projection.LoadSettings(filepath.Join(e.td, "projections", "third_settings.yaml")); err != nil {
		t.Errorf("remove broke the third projection's settings: %v", err)
	}
	e.noErrors("rename, revert and remove projections whose settings are still used")
}
