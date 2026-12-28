//go:build e2e

package e2e

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// SN2b §2's widgets on a sensitivity's page, each a row of its table: the
// kit's widget drawn, Base first, a change saving its key and nothing
// else, Base putting the base's back; a list item changed, added and
// removed; the life fixture's riders and limited death benefit.

// pickFirstBase picks Value on the first field of sel on Base and types x
// in it; it returns the field's name.
func (e *env) pickFirstBase(sel, x string) string {
	e.t.Helper()
	var name string
	e.js(`(() => { const n = document.querySelector("`+sel+` .num[data-source=base]"); n.dataset.e2ePick = "1"; return n.dataset.field || ""; })()`, &name)
	e.clickSel(`.num[data-e2e-pick] .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector("` + sel + ` .num[data-field='` + name + `'][data-source=value] input")`)
	e.typeIn(sel+" .num[data-field='"+name+"'][data-source=value] input", x)
	return name
}

// frameMenuPick picks an entry of the frame's ⋯ menu by its words.
func (e *env) frameMenuPick(words string) {
	e.t.Helper()
	e.clickSel("[data-page-more]")
	e.wait(`[...document.querySelectorAll(".kmenu button")].some((b) => b.textContent.startsWith("` + words + `"))`)
	e.js(`([...document.querySelectorAll(".kmenu button")].find((b) => b.textContent.startsWith("`+words+`")).click(), true)`, nil)
}

// countItems counts a YAML list's items under key in a file ("  - name:").
func countItems(t *testing.T, path, key string) int {
	t.Helper()
	raw, _ := os.ReadFile(path)
	s := string(raw)
	i := strings.Index(s, "\n"+key+":")
	if i < 0 {
		return 0
	}
	n := 0
	for _, l := range strings.Split(s[i+1:], "\n")[1:] {
		if l != "" && !strings.HasPrefix(l, " ") {
			break
		}
		if strings.HasPrefix(l, "  - ") {
			n++
		}
	}
	return n
}

// A base rider opens its sub-page in sensitivity mode; one of its numbers
// changed saves the riders, the base's untouched; the list says it is the
// sensitivity's own and Base in its ⋯ menu puts the base's back;
// Duplicate adds an item, Remove takes it away.
func TestSN2bRiderItem(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	base := filepath.Join(e.td, "riders_wl.yaml")
	baseBefore, _ := os.ReadFile(base)
	p := filepath.Join(e.td, "sens", "rwl_s.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../riders_wl.yaml\n"), 0o644)
	e.openSens("rwl_s", "rwl", p, "riders")
	e.open(sensRoute("rwl_s", "rwl", "riders/0"))
	e.wait(`!!document.querySelector(".kpage .num[data-source=base]")`)
	var page struct {
		Base, Choices int
		Choose        bool
	}
	e.js(`({ Base: document.querySelectorAll(".kpage .num[data-source=base]").length,
		Choices: document.querySelectorAll(".kpage .seg label[data-seg-base], .kpage select[data-sens-choice]").length,
		Choose: [...document.querySelectorAll(".kpage select option")].some((o) => o.textContent === "Choose…") })`, &page)
	if page.Base == 0 || page.Choices < 2 || page.Choose {
		t.Errorf("a base rider's page: %+v", page)
	}
	e.screenshot("sn2b_rider_item_b")
	e.pickFirstBase(".kpage", "0.9")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	if n := countItems(t, p, "riders"); n != countItems(t, base, "riders") {
		t.Errorf("the sensitivity's riders: %d items", n)
	}
	if after, _ := os.ReadFile(base); string(after) != string(baseBefore) {
		t.Error("the base's file changed")
	}
	// The list: its own, said once; Base in the ⋯ menu puts the base's back.
	e.open(sensRoute("rwl_s", "rwl", "riders"))
	e.wait(`!!document.querySelector("[data-sens-list]") && !!document.querySelector("[data-page-more]")`)
	e.frameMenuPick("Base: the base's riders")
	e.wait(`!document.querySelector("[data-sens-list]")`)
	e.js(saveClick, &saved)
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "riders:") {
		t.Errorf("Base left the riders in the file:\n%s", raw)
	}
	// Duplicate adds an item: the list is the sensitivity's, one longer.
	e.open(sensRoute("rwl_s", "rwl", "riders/0"))
	e.wait(`!!document.querySelector("[data-page-more]")`)
	e.frameMenuPick("Duplicate")
	e.wait(`/\/riders\/1$/.test(location.hash.split("?")[0])`)
	e.js(saveClick, &saved)
	nBase := countItems(t, base, "riders")
	if n := countItems(t, p, "riders"); n != nBase+1 {
		t.Errorf("after Duplicate the sensitivity has %d riders, the base %d", n, nBase)
	}
	// Remove takes it away: the list is the base's again, not written.
	e.frameMenuPick("Remove")
	e.wait(`!!document.querySelector("dialog")`)
	e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => /Remove/.test(b.textContent)).click(), true)`, nil)
	e.wait(`!document.querySelector("dialog")`)
	e.js(saveClick, &saved)
	if n := countItems(t, p, "riders"); n != 0 && n != nBase {
		t.Errorf("after Remove the sensitivity has %d riders", n)
	}
	e.open("/product/rwl/riders/0")
	e.wait(`!!document.querySelector(".kpage")`)
	e.screenshot("sn2b_rider_item_a")
	e.noErrors("SN2b rider item")
}

// The life fixture: when a policy stops paying reads the base's choice;
// the limited death benefit's page has its head row on Base.
func TestSN2bLifeFeatures(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	p := filepath.Join(e.td, "sens", "rwl_f.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../riders_wl.yaml\n"), 0o644)
	e.openSens("rwl_f", "rwl", p, "features")
	var eti string
	e.wait(`!!document.querySelector("[id='field-eti_election'] [data-seg-base]")`)
	e.js(`document.querySelector("[id='field-eti_election'] [data-seg-base]").textContent`, &eti)
	if eti != "Base · Lapses" {
		t.Errorf("when a policy stops paying: %q", eti)
	}
	e.open(sensRoute("rwl_f", "rwl", "features/limited_death_benefit"))
	e.wait(`!!document.querySelector("[data-sens-head=base] .num[data-source=base]")`)
	e.screenshot("sn2b_limited_death_benefit_b")
	e.open("/product/rwl/features/limited_death_benefit")
	e.wait(`!!document.querySelector(".kpage")`)
	e.screenshot("sn2b_limited_death_benefit_a")
	e.noErrors("SN2b life features")
}

// Switches are Base · On · Off on one product, a choice's Base first;
// a switch turned on saves true.
func TestSN2bSwitchesAndChoices(t *testing.T) {
	e, model := sn2aEnv(t)
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	e.open(sensRoute("lapse_fda", "fda", "valuation"))
	const cur = "[id='field-account_value.contract.annuitization_purchase.current_rates_if_better']"
	e.wait(`!!document.querySelector("` + cur + ` [data-sens-switch=base]")`)
	e.clickSel(cur + " label[data-switch=on]")
	e.wait(`document.querySelector("` + cur + ` [data-sens-switch]").dataset.sensSwitch === "on"`)
	var saved bool
	e.js(saveClick, &saved)
	got := sensKeys(t, one)
	// (The emitter writes a yes/no as the text "true", as its reference
	// does, TestEmitterReproducesReference; the loader reads either.)
	if !strings.Contains(got, `current_rates_if_better: true`) && !strings.Contains(got, `current_rates_if_better: "true"`) {
		t.Errorf("the switch saved: %s", got)
	}
	// Modeling's yes/no switch.
	e.open(sensRoute("lapse_fda", "fda", "modeling"))
	e.wait(`!!document.querySelector(".kpage [data-sens-switch]")`)
	// Choices, Base first: the at-issue rate, free on a full surrender,
	// the improvement and how long it runs.
	for _, c := range []struct{ route, sel string }{
		{"crediting", "[data-seg='At-issue rate for new sales'] [data-seg-base]"},
		{"features/surrender", ".kpage [data-seg-base]"},
		{"mortality", "[data-seg='Improvement'] [data-seg-base]"},
	} {
		e.open(sensRoute("lapse_fda", "fda", c.route))
		e.wait(`!!document.querySelector("` + c.sel + `")`)
	}
	e.clickSel("[data-seg='Improvement'] label:nth-of-type(3)")
	e.wait(`!!document.querySelector("[data-seg='Improvement runs'] [data-seg-base]")`)
	e.screenshot("sn2b_improvement")
	e.noErrors("SN2b switches and choices")
}

// Every product's dropdowns read Base and the base's words, never "—"
// or an engine value.
func TestSN2bEveryProductChoices(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "sens", "all_choices.yaml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("format_version: 2\n"), 0o644)
	e.openSens("choices", "", file, "charges")
	var c struct {
		Dash  bool
		Sens  int
		Words []string
	}
	e.js(`({ Dash: [...document.querySelectorAll(".kpage select option")].some((o) => o.textContent === "—"),
		Sens: document.querySelectorAll(".kpage select[data-sens-choice], .kpage [data-seg-base]").length,
		Words: [...document.querySelectorAll(".kpage [data-seg-base]")].map((x) => x.textContent) })`, &c)
	if c.Dash || c.Sens == 0 {
		t.Errorf("every product's choices: %+v", c)
	}
	for _, w := range c.Words {
		if strings.Contains(w, "gpt") || strings.Contains(w, "_") {
			t.Errorf("a Base reads an engine value: %q", w)
		}
	}
	e.screenshot("sn2b_every_charges_b")
	e.open("/product/ul/charges")
	e.wait(`!!document.querySelector(".kpage")`)
	e.screenshot("sn2b_every_charges_a")
	e.noErrors("SN2b every product choices")
}

// Premiums, a by-year list on Table, fees, and the read-back with the
// sensitivity applied, on one product.
func TestSN2bRowsOneProduct(t *testing.T) {
	e, model := sn2aEnv(t)
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	// Premiums: the premium's type Base first. The account value is on
	// Current balances, which a sensitivity does not have (CB1): Crediting
	// rates holds no in-force row.
	e.open(sensRoute("lapse_fda", "fda", "premiums"))
	e.wait(`!!document.querySelector(".kpage [data-seg-base]")`)
	e.open(sensRoute("lapse_fda", "fda", "crediting"))
	e.wait(`!!document.querySelector(".kpage .num[data-source=base]")`)
	var inforce bool
	e.js(`!!document.querySelector(".kpage [data-inforce]")`, &inforce)
	if inforce || slices.Contains(e.railSections(), "Current balances") {
		t.Error("a sensitivity's FDA page shows an in-force balance")
	}
	// A list by year on Table (partial withdrawals): on Base, the
	// standard menu (Base first, then the product page's entries).
	e.open(sensRoute("lapse_fda", "fda", "withdrawals"))
	const wd = "[id='field-account_value.contract.partial_withdrawal_by_policy_year']"
	e.wait(`!!document.querySelector("` + wd + ` .num[data-source=base]")`)
	if got := strings.Join(e.sensMenu(wd), " · "); !strings.HasPrefix(got, "Base✓ · — · Default · Value") || !strings.Contains(got, "Table…") {
		t.Errorf("the list's menu: %s", got)
	}
	var saved bool
	// Fees: a number typed saves its key.
	e.open(sensRoute("lapse_fda", "fda", "charges"))
	e.wait(`!!document.querySelector(".kpage .num[data-source=base]")`)
	e.pickFirstBase(".kpage", "42")
	e.js(saveClick, &saved)
	if got := sensKeys(t, one); !strings.Contains(got, "42") {
		t.Errorf("a fee typed: %s", got)
	}
	// The read-back with the sensitivity applied.
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`!!document.querySelector("[id='field-lapse.scalar'] .num")`)
	e.sensPick("[id='field-lapse.scalar']", "scale")
	e.typeIn("[id='field-lapse.scalar'] input[data-operand]", "1.1")
	e.wait(`[...document.querySelectorAll(".kpage .readback")].some((r) => /multiplied by 1\.1/.test(r.textContent))`)
	e.noErrors("SN2b rows one product")
}

// A product based on another file (not a sensitivity) still edits its
// operators with the Set | × | + control (decided in SN2b: kept outside
// sensitivity mode).
func TestSN2bBasedOnKeepsOperators(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	file := filepath.Join(e.td, "riders_wl.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("discount_rate: {times: 1.2}\n")...), 0o644)
	e.open("/product/rwl/modeling")
	const sc = "[id='field-discount_rate']"
	e.wait(`!!document.querySelector("` + sc + ` .opmode") && !!document.querySelector("` + sc + ` .operand input")`)
	var sens bool
	e.js(`!!document.querySelector(".kpage [data-sens-switch], .kpage .num[data-source=base]")`, &sens)
	if sens {
		t.Error("a product based on another file is drawn in sensitivity mode")
	}
	e.typeIn(sc+" .operand input", "1.3")
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(file); !strings.Contains(string(after), "times: 1.3") {
		t.Errorf("the operator saved:\n%s", after)
	}
	e.noErrors("SN2b based on keeps operators")
}

// endlProjection adds an endowment with policy loans (testdata's
// endowment_loans.yaml) to the browser tests' projection.
const endlProjection = e2eProjection + "  - {name: endl, product: endowment, inforce: modelpoints_endowment.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: endowment_loans.yaml}\n"

// baseSums are the checksums of every file under dir but the
// sensitivities' (sens/) and the run's output.
func baseSums(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if rel == "sens" || rel == "out" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "sensitivities.yaml" {
			return nil
		}
		raw, _ := os.ReadFile(p)
		out[rel] = fmt.Sprintf("%x", sha256.Sum256(raw))
		return nil
	})
	return out
}

// A sensitivity's page never writes a file the base reads (P9): every
// section of a sensitivity on an endowment with loans walked, each pick-one
// control clicked (a Cancel to any question), saved; no base file changed.
// The loans' statements choice is read only, in words.
func TestSN2bNoBaseFileWritten(t *testing.T) {
	e := newEnvWith(t, endlProjection)
	p := filepath.Join(e.td, "sens", "endl_s.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../endowment_loans.yaml\n"), 0o644)
	e.openSens("endl_s", "endl", p, "loans")
	before := baseSums(t, e.td)
	e.wait(`!!document.querySelector("[data-loan-statements-base]")`)
	if !e.act(`document.querySelector("[data-loan-statements-base]").textContent==="Netted from the reserve" && !document.querySelector("[data-loan-statements] input")`) {
		t.Error("sensitivity should show only the base treatment label")
	}
	var also bool
	e.js(`!!document.querySelector(".kpage [data-also]")`, &also)
	if also {
		t.Error("the loans' read-back lists keys set in the file")
	}
	var secs []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.dataset.section)`, &secs)
	for _, sec := range secs {
		e.open(sensRoute("endl_s", "endl", sec))
		e.wait(`!!document.querySelector(".kpage")`)
		e.js(`(async () => {
			const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
			const labels = [...document.querySelectorAll(".kpage .seg label")].filter((l) => !l.dataset.segBase && !l.closest("[data-sens-switch]") && !(l.previousElementSibling || {}).checked);
			for (const l of labels.slice(0, 12)) {
				if (!l.isConnected) continue;
				l.click();
				await sleep(80);
				const d = document.querySelector("dialog");
				if (d) { const c = [...d.querySelectorAll("button")].find((b) => b.textContent === "Cancel"); if (c) c.click(); await sleep(50); }
			}
			return true; })()`, nil)
		var saved bool
		e.js(saveClick, &saved)
	}
	after := baseSums(t, e.td)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("a base file changed: %s", k)
		}
	}
	e.noErrors("SN2b no base file written")
}

// Every product, On with nothing typed writes nothing (P6, P7): the ALM
// starter's partial withdrawals, on in the base.
func TestSN2bEveryOnNothingTyped(t *testing.T) {
	e, model := sn2aEnv(t)
	file := filepath.Join(model, "sens", "all_lapse_all.yaml")
	before, _ := os.ReadFile(file)
	e.open(sensRoute("lapse_all", "", "withdrawals"))
	e.wait(`!!document.querySelector(".kpage [data-sens-switch] label[data-switch=on]")`)
	e.clickSel(".kpage [data-sens-switch] label[data-switch=on]")
	e.wait(`document.querySelector(".kpage [data-sens-switch]").dataset.sensSwitch === "on"`)
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("On with nothing typed wrote:\n%s", after)
	}
	e.noErrors("SN2b every product on")
}

// A base guarantee, the loans, dividends, charges and COI, annuitization
// and valuation settings: each section's page drawn with its rows on
// Base, nothing tinted, no older editor.
func TestSN2bSectionsOnBase(t *testing.T) {
	e := newEnvWith(t, endlProjection)
	ul := filepath.Join(e.td, "sens", "ulsg_s.yaml")
	os.MkdirAll(filepath.Dir(ul), 0o755)
	os.WriteFile(ul, []byte("format_version: 2\n\nextends: ../liability_assumptions_ulsg.yaml\n"), 0o644)
	e.openSens("ulsg_s", "ulsg", ul, "charges")
	en := filepath.Join(e.td, "sens", "endl_b.yaml")
	os.WriteFile(en, []byte("format_version: 2\n\nextends: ../endowment_loans.yaml\n"), 0o644)
	e.addSens("endl_b", "endl", en)
	for _, c := range []struct{ name, line, sec string }{
		{"ulsg_s", "ulsg", "charges"}, {"ulsg_s", "ulsg", "features/secondary_guarantees"}, {"ulsg_s", "ulsg", "valuation"},
		{"endl_b", "endl", "loans"}, {"endl_b", "endl", "dividends"}, {"endl_b", "endl", "features"},
	} {
		e.open(sensRoute(c.name, c.line, c.sec))
		e.wait(`!!document.querySelector(".kpage")`)
		var p struct {
			Tinted []string
			Old    int
		}
		e.js(`({ Tinted: [...document.querySelectorAll(".kpage .num.linked")].filter((n) => !n.closest("[data-sens-head]")).map((n) => n.dataset.field || n.textContent),
			// The rules editor the product page itself draws (a varying
			// choice's, the survival benefits') under its head row.
			Old: document.querySelectorAll(".kpage .opmode, .kpage .unset, .kpage [data-inherited]").length +
				[...document.querySelectorAll(".kpage .vary-by")].filter((v) => !(v.closest(".field") || document).querySelector("[data-sens-head]")).length })`, &p)
		if len(p.Tinted) != 0 || p.Old != 0 {
			t.Errorf("%s %s: tinted %v, old controls %d", c.line, c.sec, p.Tinted, p.Old)
		}
		if shot := map[string]string{"features/secondary_guarantees": "sn2b_guarantees", "loans": "sn2b_loans"}[c.sec]; shot != "" {
			e.screenshot(shot + "_b")
			e.open("/product/" + c.line + "/" + c.sec)
			e.wait(`!!document.querySelector(".kpage")`)
			e.screenshot(shot + "_a")
		}
	}
	e.noErrors("SN2b sections on Base")
}

// Index strategies and lifetime income riders on a sensitivity's page:
// the product page's widgets, nothing tinted while unchanged, an income
// rider design's rows on Base.
func TestSN2bIndexAndIncomeOnBase(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	p := filepath.Join(e.td, "sens", "fiag_s.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../fia_glwb.yaml\n"), 0o644)
	e.openSens("fiag_s", "fiag", p, "strategies")
	var secs []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.dataset.section)`, &secs)
	for _, sec := range secs {
		if sec != "strategies" && sec != "riders" {
			continue
		}
		e.open(sensRoute("fiag_s", "fiag", sec))
		e.wait(`!!document.querySelector(".kpage")`)
		var old int
		e.js(`document.querySelectorAll(".kpage .opmode, .kpage .unset, .kpage [data-inherited]").length`, &old)
		if old != 0 {
			t.Errorf("%s: %d old controls", sec, old)
		}
	}
	e.open(sensRoute("fiag_s", "fiag", "riders/0"))
	e.wait(`!!document.querySelector(".kpage")`)
	var base int
	e.js(`document.querySelectorAll(".kpage .num[data-source=base], .kpage [data-seg-base]").length`, &base)
	if base == 0 {
		t.Error("an income rider design has no row on Base")
	}
	e.screenshot("sn2b_income_rider")
	e.noErrors("SN2b index and income")
}
