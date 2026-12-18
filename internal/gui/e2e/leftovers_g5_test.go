//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// starterEnv is the starter model's copy, open, with change (when not
// nil) made to its config folder first.
func starterEnv(t *testing.T, change func(config string)) (*env, string) {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	config := filepath.Join(model, "config")
	if change != nil {
		change(config)
	}
	e := startServer(t, needChrome(t), config, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenAtStart("", model, nil)
	})
	return e, config
}

// A holdings row the run refuses (Skip bad records off): the portfolio
// page says so in one quiet note; Holdings files gives the row's reason in
// words (not the reader's zero-coupon warning about it). The New asset
// class dialog lists the portfolios as written; an external class whose
// holdings file picker is canceled shows the File row's empty state only.
func TestLeftoversG5StarterAssets(t *testing.T) {
	e, _ := starterEnv(t, func(config string) {
		p := filepath.Join(config, "assets", "holdings_us_wl.csv")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p, append(raw, []byte("BAD,fixed,100000,100000,100000,abc,2,2040-12-31,,,AAA,,acceptable,,,\n")...), 0o644)
	})
	e.open("/portfolio/p_us_wl")
	e.wait(`!!document.querySelector("[data-rows-note]")`)
	var note struct {
		Text  string
		Quiet bool
		Count int
	}
	e.js(`(() => { const n = document.querySelector("[data-rows-note]"); return { Text: n.textContent, Quiet: n.classList.contains("note") && n.classList.contains("warn"), Count: document.querySelectorAll("[data-rows-note]").length }; })()`, &note)
	if !note.Quiet || note.Count != 1 || !strings.Contains(note.Text, "A run stops at a rejected row: 1 row of holdings_us_wl.csv. Correct it") || strings.Contains(note.Text, "reject_rows") {
		t.Errorf("the portfolio page's note: %+v", note)
	}
	e.ruleCheck("the portfolio page with a rejected row")
	e.open("/assets/holdings?portfolio=p_us_wl")
	e.wait(`!!document.querySelector('.holdingscard[data-portfolio="p_us_wl"] [data-file$="holdings_us_wl.csv"]')`)
	// One quiet note on the page, naming the run's stop and the row's reason.
	var card struct {
		Notes, Boxes, Red   int
		Note, Card, RedHTML string
	}
	e.js(`(() => { const c = document.querySelector('.holdingscard[data-portfolio="p_us_wl"]'); const ns = [...document.querySelectorAll("#main .note")];
		return { Notes: ns.length, Boxes: c.querySelectorAll(".banner.warn").length, Red: document.querySelectorAll("#main .note.err, #main .banner.bad").length, RedHTML: [...document.querySelectorAll("#main .note.err, #main .banner.bad")].map((x) => x.outerHTML.slice(0, 300)).join(" | "),
			Note: ns.map((n) => n.textContent).join(" | "), Card: c.textContent.slice(0, 600) }; })()`, &card)
	if card.Notes != 1 || card.Boxes != 0 || card.Red != 0 || !strings.Contains(card.Note, "A run stops at a rejected row") || !strings.Contains(card.Note, `line 227: asset BAD: coupon rate "abc" is not a number`) ||
		strings.Contains(card.Card, "zero coupon") || strings.Contains(card.Card, "coupon_rate") {
		t.Errorf("Holdings files with a rejected row: %+v", card)
	}

	// New asset class: the portfolios as written.
	e.open("/assets/classes")
	e.wait(`!!document.getElementById("new-asset-class")`)
	e.clickSel("#new-asset-class")
	e.wait(`document.querySelectorAll("dialog #new-class-portfolio option").length > 1`)
	var opts []string
	e.js(`[...document.querySelectorAll("dialog #new-class-portfolio option")].map((o) => o.textContent)`, &opts)
	if !strings.Contains(strings.Join(opts, "|"), "|p_us_wl|") || strings.Contains(strings.Join(opts, "|"), "p us wl") {
		t.Errorf("the Portfolio list: %q", opts)
	}
	// An external class, its holdings file picker canceled.
	e.js(`(() => { const r = document.querySelector('dialog .kind-opt[data-kind="external"] input'); r.click(); r.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.typeIn(`dialog input[aria-label="Name"]`, "Walk external")
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!!document.querySelector("dialog .browser")`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`/\/holdings$/.test(location.hash) && !!document.getElementById("class-file")`)
	e.quietPage()
	var main string
	e.js(`document.getElementById("main").textContent`, &main)
	if !strings.Contains(main, "No holdings file yet") || strings.Contains(main, "is not mapped") || e.has("#class-file-error") {
		t.Errorf("an external class with no holdings file: %.600s", main)
	}
	e.noErrors("starter assets")
}

// A negative book value in Assets › File formats › New file format: one
// quiet note in step 6, in words, and Save stays open.
func TestLeftoversG5AssetFormatNegativeBookValue(t *testing.T) {
	e := newEnv(t)
	src := filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	neg := strings.Replace(string(raw), "FIX,1000000,985000,990000", "FIX,1000000,-985000,990000", 1)
	if neg == string(raw) {
		t.Fatal("bonds_sp.csv: no row to change")
	}
	os.WriteFile(filepath.Join(e.td, "assets", "vendor_like", "bonds_neg.csv"), []byte(neg), 0o644)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.dialogNext("What does the file hold?")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample([]string{"assets", "vendor_like"}, "bonds_neg.csv")
	e.wait(`!!document.getElementById("w-delim")`)
	var got struct {
		Note, Step string
		Notes      int
		Untied     bool
		Yellow     bool
		Save       bool
	}
	e.js(`(async () => { `+wizJS+`
		await click("#w-optional");
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		await choose('[data-scale="spread"]', "0.0001");
		await type("#w-name", "Negative book");
		await settled();
		await until(() => q("#w-rejects-note"), "the note");
		const s6 = q("#step-6");
		return { Note: q("#w-rejects-note").textContent, Step: s6.textContent, Notes: s6.querySelectorAll(".note").length,
			Untied: !!s6.querySelector('[data-rejects=""]'), Yellow: !!s6.querySelector(".banner.warn"), Save: !q("#w-save").disabled }; })()`, &got)
	if !strings.Contains(got.Note, "1 of 10 rows would be rejected") || !strings.Contains(got.Note, "book value") || strings.Contains(got.Step, "book_value") ||
		strings.Contains(got.Step, "not tied to one field") || got.Notes != 1 || got.Untied || got.Yellow || !got.Save {
		t.Errorf("step 6 with a negative book value: %+v", got)
	}
	e.js(`document.getElementById("w-save").click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)
	if _, err := os.Stat(filepath.Join(e.td, "formats", "assets", "negative_book.yaml")); err != nil {
		t.Errorf("the format was not saved: %v", err)
	}
	e.noErrors("negative book value")
}

// bm_fia › Add treaty › Whole policy (coinsurance) › A share with Share
// ceded blank: added, saved as no cession (quota_share 0), and it loads.
func TestLeftoversG5CoinsuranceBlankShare(t *testing.T) {
	e := starterReinsurance(t, "bm_fia")
	e.pickPreset("coins_qs")
	var holder string
	e.js(`document.querySelector("dialog.presets input[aria-label='Share ceded']").placeholder`, &holder)
	if holder != "none" {
		t.Errorf("the blank Share ceded box's placeholder: %q", holder)
	}
	if msg := e.presetAdd(); msg != "" {
		t.Fatalf("Add treaty with Share ceded blank: %q", msg)
	}
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("save: %q", msg)
	}
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "Still to enter") || strings.Contains(text, "does not load") {
		t.Errorf("after the save: %.600s", text)
	}
	var saved string
	filepath.WalkDir(filepath.Dir(e.td), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) == "reinsurance_bm_fia.yaml" {
			raw, _ := os.ReadFile(p)
			saved = string(raw)
		}
		return nil
	})
	if !strings.Contains(saved, "form: coinsurance") || !strings.Contains(saved, "quota_share: 0\n") {
		t.Errorf("the saved treaty file:\n%s", saved)
	}
	e.noErrors("blank coinsurance share")
}

// us_wl › Add treaty › Death claims (YRT) › Something else: the blank
// treaty opens with no required-field message.
func TestLeftoversG5CustomYRTQuiet(t *testing.T) {
	e := starterReinsurance(t, "us_wl")
	e.clickSel("#add-treaty")
	e.takes("yrt")
	e.clickSel("dialog [data-preset=other]")
	e.wait(`!!document.querySelector("#treaty-page")`)
	e.js(`new Promise((resolve) => setTimeout(resolve, 500))`, nil)
	e.quietPage()
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "missing required key") || strings.Contains(text, "quota_share") || e.has("#treaty-check .note") {
		t.Errorf("a blank YRT treaty: %.600s", text)
	}
	// Save and check on the blank treaty: what the loader refuses is said
	// in the page's labels, every line of it.
	e.save()
	e.quietPage()
	var said string
	e.js(`[...document.querySelectorAll("#banners .banner, #main .note, #main .werr")].map((b) => b.textContent).join(" | ")`, &said)
	for _, key := range []string{"missing required key", "rates ({table", "quota_share", "excess_of_retention", "layer_limit"} {
		if strings.Contains(said, key) {
			t.Errorf("Save and check on a blank YRT treaty names %q: %s", key, said)
		}
	}
	if !strings.Contains(said, "treaty yrt_1 has no YRT rates") {
		t.Errorf("Save and check on a blank YRT treaty: %q", said)
	}
	e.noErrors("custom YRT treaty")
}

// Economics › Scenario sets › Describe this file: Not read follows the
// Scenario and Month columns chosen.
func TestLeftoversG5ScenarioNotRead(t *testing.T) {
	e := newEnv(t)
	csv := filepath.Join(e.td, "alt_columns.csv")
	os.WriteFile(csv, []byte("scenario,month,scen_alt,month_alt,3m,1y\n1,0,1,0,0.04,0.041\n1,1,1,1,0.04,0.041\n2,0,2,0,0.05,0.051\n2,1,2,1,0.05,0.051\n"), 0o644)
	e.open("/economics/sets")
	e.clickSel("#add-set-from-file")
	e.wait(`!!document.querySelector('dialog [data-kind-tile="interest"]')`)
	e.clickSel(`dialog [data-kind-tile="interest"]`)
	e.pickPath(csv)
	e.wait(`!!document.getElementById("sheet-summary")`)
	e.wait(`(document.getElementById("sheet-not-read") || {}).textContent === "Not read: columns scen_alt, month_alt"`)
	pick := func(label, col string) {
		e.js(`(() => { const s = document.querySelector('dialog select[aria-label="`+label+`"]'); s.value = "`+col+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	pick("Scenario column", "scen_alt")
	pick("Month column", "month_alt")
	e.wait(`(document.getElementById("sheet-not-read") || {}).textContent === "Not read: columns scenario, month"`)
	e.click("dialog .dfoot", "Cancel")
	e.noErrors("scenario sheet")
}

// Economics › New generator: the AIRG's description starts with a capital;
// its Parameters row offers Browse, the built-in name kept.
func TestLeftoversG5Generators(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	e.open("/economics/generators")
	e.click("#main", "New generator…")
	e.wait(`!!document.querySelector("dialog .help") && document.querySelector("dialog .help").textContent.length > 0`)
	var about string
	e.js(`document.querySelector("dialog .help").textContent`, &about)
	if !strings.HasPrefix(about, "The American Academy") {
		t.Errorf("the AIRG's description: %.80q", about)
	}
	e.click("dialog .dfoot", "Cancel")
	path := filepath.Join(dir, "airg.yaml")
	e.open("/economics/generators/" + url.PathEscape(path))
	e.wait(`!!document.querySelector('[id="field-airg.parameters"] input')`)
	var row struct {
		Value, Holder string
		Browse        bool
	}
	e.js(`(() => { const r = document.querySelector('[id="field-airg.parameters"]'); const i = r.querySelector("input"); return { Value: i.value, Holder: i.placeholder, Browse: [...r.querySelectorAll("button")].some((b) => b.textContent === "Browse") }; })()`, &row)
	if !row.Browse || (row.Value != "default" && row.Value != "") || row.Holder != "the published parameters" {
		t.Errorf("the Parameters row: %+v", row)
	}
	e.noErrors("generators")
}
