//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// Home's Valuations section and New valuation (VP2a) on the preneed
// starter as it ships: no section and the bar; New valuation with every
// box as it opens creates one and lands on its Covered business; Home then
// shows its row (name, basis, first close, Not run) and the bases' note
// once, the count line counting it, the whole row opening its page. With
// two legal entities declared and the first valuation on one, a second on
// the same basis offers the other (the first's entity says where it is
// valued); Rename through the row's ⋯ moves its row and its route; Remove
// takes it off, and removing the last takes the section away. The UI02
// rule holds on Home and in the dialog.
func TestHomeValuations(t *testing.T) {
	e, model := newStarterEnv(t, "preneed")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation") && !!document.getElementById("home-new-projection")`)
	var has bool
	e.js(`!!document.getElementById("home-valuations")`, &has)
	if has {
		t.Fatal("a model with no valuation shows the Valuations section")
	}
	var summary string
	e.js(`document.getElementById("home-summary").textContent`, &summary)
	if strings.Contains(summary, "valuation") {
		t.Fatalf("the count line counts valuations the model has none of: %q", summary)
	}
	e.ruleCheck("Home with no valuation")

	// New valuation, as it opens: the name blank (its placeholder the
	// basis's label), EBS first, the one implied entity ticked, the model's
	// date.
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	var dlg struct {
		Placeholder, Date string
		Bases             []string
		Entities          []string
		Ticked            int
	}
	e.js(`(() => { const d = document.querySelector('dialog[aria-label="New valuation"]');
		return {Placeholder: d.querySelector("#new-valuation-name").placeholder, Date: d.querySelector("#new-valuation-date").value,
			Bases: [...d.querySelectorAll(".seg label")].map((l) => l.textContent),
			Entities: [...d.querySelectorAll(".ventity span")].map((s) => s.textContent),
			Ticked: d.querySelectorAll("input[data-entity]:checked").length}; })()`, &dlg)
	if dlg.Placeholder != "Bermuda EBS" || dlg.Date != "" /* PJ1a: no date offered */ || len(dlg.Bases) == 0 || dlg.Bases[0] != "Bermuda EBS" || len(dlg.Entities) != 1 || dlg.Ticked != 1 {
		t.Fatalf("the dialog as it opens: %+v", dlg)
	}
	e.ruleCheck("New valuation")
	e.vpShot("val_new_valuation")
	// A name it refuses is said in the dialog, which stays open; no red.
	e.typeIn("#new-valuation-name", "two words")
	e.click("dialog", "Create")
	e.wait(`document.getElementById("new-valuation-why").textContent === "Letters, digits, _ and - only" && !!document.querySelector('dialog[open][aria-label="New valuation"]')`)
	var red bool
	e.js(`!!document.querySelector(".toast.bad")`, &red)
	if red {
		t.Fatal("a refusal in New valuation is a red toast")
	}
	e.ruleCheck("New valuation refusing a name")
	e.typeIn("#new-valuation-name", "")
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash === "#/valuation/Bermuda_EBS/covered" && !!document.querySelector("#valuation-page")`)
	e.noErrors("New valuation")
	if _, err := os.Stat(filepath.Join(model, "valuations/Bermuda_EBS/closes/2026-01-31.tmp")); err != nil {
		t.Fatalf("the first close: %v", err)
	}

	// Home: the row.
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 1`)
	var row struct{ Text, Note, Summary string }
	e.js(`(() => ({Text: document.querySelector('[data-valuation="Bermuda_EBS"]').textContent,
		Note: (document.getElementById("home-valuation-note") || {}).textContent || "",
		Summary: document.getElementById("home-summary").textContent}))()`, &row)
	for _, want := range []string{"Bermuda EBS", "2026-01-31", "first close", "Not run", "—", "Run"} {
		if !strings.Contains(row.Text, want) {
			t.Errorf("the row has no %q: %q", want, row.Text)
		}
	}
	if !strings.HasPrefix(row.Note, "Bermuda EBS: "+yamlx.UnvettedNote) {
		t.Errorf("the note's line: %q", row.Note)
	}
	if !strings.HasPrefix(row.Summary, "1 valuation · ") || !strings.HasSuffix(row.Summary, "1 valuation not run") {
		t.Errorf("the count line: %q", row.Summary)
	}
	e.ruleCheck("Home with a valuation")
	// The whole row opens the valuation's page.
	e.act(`(() => { document.querySelector('[data-valuation="Bermuda_EBS"] [data-valuation-sub]').click(); return true; })()`)
	e.wait(`location.hash.startsWith("#/valuation/Bermuda_EBS")`)

	// Two legal entities, the first valuation on company_e: a second on EBS
	// offers reinsurer_w, ticked, and says where company_e is valued.
	os.WriteFile(filepath.Join(model, "entities.yaml"), []byte("format_version: 1\nentities:\n  - {name: company_e, label: Company E}\n  - {name: reinsurer_w, label: Reinsurer W}\n"), 0o644)
	os.WriteFile(filepath.Join(model, "blocks.yaml"), []byte("format_version: 1\nblocks:\n  - {name: funeral, entity: company_e, fungibility: pooled, lines: [preneed]}\n"), 0o644)
	proj := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	next := strings.Replace(string(raw), "\ntime_step: monthly\n", "\ntime_step: monthly\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\n", 1)
	if next == string(raw) {
		t.Fatal("the starter's time_step line moved")
	}
	os.WriteFile(proj, []byte(next), 0o644)
	os.WriteFile(filepath.Join(model, "valuations/Bermuda_EBS.yaml"), []byte("format_version: 1\nbasis: ebs\nentities: [company_e]\n"), 0o644)
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 1`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] input[data-entity="reinsurer_w"]')`)
	var ents struct {
		East, West bool
		Held       string
	}
	e.js(`(() => { const d = document.querySelector('dialog[aria-label="New valuation"]');
		return {East: !!d.querySelector('input[data-entity="company_e"]'), West: d.querySelector('input[data-entity="reinsurer_w"]').checked,
			Held: (d.querySelector('[data-held="company_e"]') || {}).textContent || ""}; })()`, &ents)
	if ents.East || !ents.West || ents.Held != "In Bermuda EBS" {
		t.Fatalf("the entities on EBS: %+v", ents)
	}
	e.typeIn("#new-valuation-name", "reinsurer_w_first")
	e.typeIn("#new-valuation-date", "2026-03-31")
	e.click("dialog", "Create")
	e.wait(`location.hash === "#/valuation/reinsurer_w_first/covered"`)
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 2`)
	var two struct {
		Names []string
		West  string
		Note  string
	}
	e.js(`(() => ({Names: [...document.querySelectorAll("#home-valuations [data-valuation]")].map((r) => r.dataset.valuation),
		West: document.querySelector('[data-valuation="reinsurer_w_first"]').textContent,
		Note: document.getElementById("home-valuation-note").textContent}))()`, &two)
	if strings.Join(two.Names, ",") != "Bermuda_EBS,reinsurer_w_first" || !strings.Contains(two.West, "Reinsurer W") || !strings.Contains(two.West, "2026-03-31") || strings.Count(two.Note, "Bermuda EBS:") != 1 {
		t.Fatalf("two valuations: %+v", two)
	}
	e.ruleCheck("Home with two valuations")
	e.vpShot("val_home")

	// Rename through the row's ⋯.
	e.rowMenu("reinsurer_w_first")
	e.clickSel(`[data-valuation="reinsurer_w_first"] [data-act="rename"]`)
	e.wait(`!!document.querySelector("dialog #valuation-rename")`)
	e.typeIn("dialog #valuation-rename", "reinsurer_w_ebs")
	e.click("dialog", "Rename")
	e.wait(`!!document.querySelector('[data-valuation="reinsurer_w_ebs"] a.hname[href="#/valuation/reinsurer_w_ebs"]') && !document.querySelector('[data-valuation="reinsurer_w_first"]')`)
	if _, err := os.Stat(filepath.Join(model, "valuations/reinsurer_w_ebs.yaml")); err != nil {
		t.Fatalf("the renamed file: %v", err)
	}
	e.open("/valuation/reinsurer_w_ebs/covered")
	e.wait(`!!document.querySelector("#valuation-page")`)

	// Remove: one question; off the list, its files stay.
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="reinsurer_w_ebs"]')`)
	e.rowMenu("reinsurer_w_ebs")
	e.clickSel(`[data-valuation="reinsurer_w_ebs"] [data-act="remove"]`)
	e.wait(`!!document.querySelector('dialog[aria-label="Remove reinsurer_w_ebs?"]')`)
	e.click("dialog", "Remove")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 1`)
	if _, err := os.Stat(filepath.Join(model, "valuations/reinsurer_w_ebs.yaml")); err != nil {
		t.Fatalf("Remove took the file: %v", err)
	}
	e.rowMenu("Bermuda_EBS")
	e.clickSel(`[data-valuation="Bermuda_EBS"] [data-act="remove"]`)
	e.wait(`!!document.querySelector('dialog[aria-label="Remove Bermuda EBS?"]')`)
	e.click("dialog", "Remove")
	e.wait(`!document.getElementById("home-valuations") && !!document.getElementById("home-new-valuation")`)
	e.noErrors("Home's valuations")
}

// The EBS fixture's valuation with its first close run (made and run
// through the engine, as VP3a's Run will): its row says up to date with
// the time it ran, the basis's headline result and Open results.
func TestHomeValuationRunRow(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting/ebs")
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-headline]')`)
	var row struct{ Status, Headline, Results string }
	e.js(`(() => { const r = document.querySelector('[data-valuation="ebs"]'); return {Status: r.querySelector(".hfresh").textContent,
		Headline: r.querySelector("[data-headline]").textContent, Results: r.querySelector("[data-results]").getAttribute("href")}; })()`, &row)
	if !strings.HasPrefix(row.Status, "Up to date · ran 20") || !strings.HasPrefix(row.Headline, "Technical provisions ") || row.Results != "#/valuation/ebs/results" {
		t.Fatalf("the run row: %+v", row)
	}
	e.ruleCheck("Home with a run valuation")
	e.vpShot("val_home_run")
	// New valuation here: the one entity is in the EBS valuation, so none
	// is ticked, and the dialog says what Create would then cover.
	e.clickSel("#home-new-valuation")
	e.wait(`document.getElementById("new-valuation-none-ticked")?.textContent === "None ticked: every legal entity not in another valuation on Bermuda EBS, which here is none"`)
	e.ruleCheck("New valuation, the entity held")
	e.vpShot("val_new_valuation_held")
	e.noErrors("a run valuation's row")
}

// A valuation whose current close is signed off and needs to run again
// (its earlier close re-opened): Home's row says Results' state and offers
// no Run but the way on, matching what Results offers: "Run the
// 2026-01-31 close again." lands on Results with the re-opened close
// chosen and Run in its foot; Run there runs that close, and Home then
// says to sign it off again. The current close's Results keeps Re-open…
// and its sentence.
func TestHomeValuationSignedNeedsRerun(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	f, dir := signOffFolder(t, e)
	model := filepath.Join(dir, "projection.yaml")
	market := map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("A"); err != nil {
		t.Fatal(err)
	}
	if p, err = f.New(period.Model{Projection: model, Files: market}, "2026-04-30", "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("B"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Reopen("2026-01-31", "a later in-force file"); err != nil {
		t.Fatal(err)
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-reopen-close]')`)
	var row struct {
		Status, Link, Href string
		Run, NewClose      bool
	}
	e.js(`(() => { const r = document.querySelector('[data-valuation="ebs"]'); const a = r.querySelector("[data-reopen-close]");
		return {Status: r.querySelector(".hfresh").textContent, Link: a.textContent, Href: a.getAttribute("href"),
			Run: !!r.querySelector("[data-run-valuation]"), NewClose: !!r.querySelector("[data-new-close]")}; })()`, &row)
	if row.Status != "Needs to run again · the 2026-01-31 close was re-opened after this one ran" || row.Link != "Run the 2026-01-31 close again." ||
		row.Href != "#/valuation/ebs/results?close=2026-01-31" || row.Run || row.NewClose {
		t.Fatalf("the row: %+v", row)
	}
	e.ruleCheck("Home with a signed close that needs to run again")
	e.vpShot("home_signed_needs_rerun")
	e.clickSel(`[data-valuation="ebs"] [data-reopen-close]`)
	e.wait(`location.hash === "#/valuation/ebs/results?close=2026-01-31" && document.querySelector(".kr-period.on strong")?.textContent === "2026-01-31"`)
	e.wait(`!!document.getElementById("valuation-run") && !!document.getElementById("results-sign") && !document.getElementById("results-reopen")`)
	e.ruleCheck("Results on a re-opened earlier close")
	// Run runs the re-opened close (its requirements rewritten), not the
	// current one (still signed off).
	reqs := filepath.Join(dir, "reporting/periods/2026-01-31.tmp", period.RequirementsFile)
	was, err := os.Stat(reqs)
	if err != nil {
		t.Fatal(err)
	}
	e.clickSel("#valuation-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	now, err := os.Stat(reqs)
	if err != nil || !now.ModTime().After(was.ModTime()) {
		t.Fatalf("the re-opened close did not run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reporting/periods/2026-04-30", period.SignedFile)); err != nil {
		t.Fatalf("the current close's sign-off: %v", err)
	}
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="ebs"] [data-reopen-close]')?.textContent === "Sign off the 2026-01-31 close again."`)
	// The current close's Results: Re-open… and its sentence, no Run.
	e.open("/valuation/ebs/results?close=2026-04-30")
	e.wait(`document.getElementById("results-foot-sentence")?.textContent === "Re-open this close to run it again." && !!document.getElementById("results-reopen") && !document.getElementById("valuation-run")`)
	e.noErrors("a signed close that needs to run again")
}
