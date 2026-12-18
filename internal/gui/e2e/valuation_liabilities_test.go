//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// up2bSensitivities is the model's sensitivities file (the run's default,
// beside the run file): the fixture's prudent estimate and the term line's
// margins alone.
const up2bSensitivities = `format_version: 2
sensitivities:
  - name: prudent_estimate
    lines:
      a_term: reporting/vm20/pe_term.yaml
      a_wl: sens/whole_life_lapse_down_20.yaml
  - name: term_margins
    lines:
      a_term: reporting/vm20/pe_term.yaml
`

// up2bEnv is the two-entity fixture with the model's sensitivities, entity
// a's valuation at a 3-year horizon (a close runs in seconds).
func up2bEnv(t *testing.T) (*env, string) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		if err := os.WriteFile(filepath.Join(td, "sensitivities.yaml"), []byte(up2bSensitivities), 0o644); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(td, "reporting", "us_stat_two_entities", "a", "valuation.yaml")
		raw, _ := os.ReadFile(file)
		if !strings.Contains(string(raw), "horizon_years: 60\n") {
			t.Fatal("the fixture's valuation no longer has horizon_years: 60")
		}
		os.WriteFile(file, []byte(strings.Replace(string(raw), "horizon_years: 60\n", "horizon_years: 3\n", 1)), 0o644)
	})
	return e, filepath.Join(e.td, "reporting", "us_stat_two_entities")
}

// liabilitiesRead is what Liabilities shows.
const liabilitiesRead = `(() => {
	const page = document.getElementById("valuation-page");
	const row = (input) => page.querySelector('[data-row="' + input + '"]');
	const series = row("block:us_stat.vm20.npr_rates.series");
	const seed = row("block:us_stat.vm20.npr_rates.seed");
	const pe = row("block:us_stat.vm20.prudent_estimate");
	const sub = (id) => page.querySelector('a[data-sub="' + id + '"]');
	return {
		Groups: [...page.querySelectorAll(".kgroup > .gh")].map((x) => x.textContent),
		Series: series ? [...series.querySelectorAll("input")].map((x) => x.value).join(" ") + " " + series.textContent : "",
		Heads: seed ? [...seed.querySelectorAll("thead th")].map((x) => x.textContent).filter(Boolean) : [],
		Cells: seed ? [...seed.querySelectorAll("tbody input")].map((x) => x.value) : [],
		PE: pe ? pe.querySelector("select").value : "",
		Open: pe && pe.querySelector("[data-sensitivity-open]") ? pe.querySelector("[data-sensitivity-open]").getAttribute("href") : "",
		Basis: sub("legacy_products") ? sub("legacy_products").querySelector("[data-state]").textContent : "",
		Groups3: ["exclusion_groups", "aggregation", "amounts"].map((x) => sub(x) ? sub(x).querySelector("[data-state]").textContent : ""),
		Red: page.querySelectorAll(".errtext:not(:empty), [data-file-error]").length,
	};
})()`

type liabilitiesShown struct {
	Groups, Heads, Cells, Groups3 []string
	Series, PE, Open, Basis       string
	Red                           int
}

func (e *env) liabilities() liabilitiesShown {
	e.t.Helper()
	e.open("/valuation/a_stat/liabilities")
	e.wait(`!!document.querySelector('[data-row="block:us_stat.vm20.prudent_estimate"] select')`)
	var out liabilitiesShown
	e.js(liabilitiesRead, &out)
	return out
}

// UP2b §4.1 to §4.4, on the two-entity fixture: Liabilities shows the
// fixture's Moody's series with the last year it holds, its starting rates
// and its prudent estimate; the starting year changed and saved reads back
// after a reload. Another sensitivity picked and saved, the valuation runs
// and its close takes that sensitivity (the close's information names it;
// the reserves equal a close given the same sensitivity the old way:
// reporting/period TestUSStatPrudentEstimateByName). The series cleared,
// the run finishes and the close says the net premium reserve is not
// calculated; nothing on Liabilities is red. The picked sensitivity removed
// from the model: None, with one line beneath, and a run finishes.
func TestUSStatLiabilities(t *testing.T) {
	e, dir := up2bEnv(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	read := func() string { raw, _ := os.ReadFile(file); return string(raw) }
	got := e.liabilities()
	if strings.Join(got.Groups, "|") != "Legacy formula reserves|VM-20 net premium reserve|VM-20 prudent estimate|VM-20 groups" {
		t.Errorf("Liabilities' groups: %q", got.Groups)
	}
	if !strings.Contains(got.Series, "moodys_june30") || !strings.Contains(got.Series, "through 2025") {
		t.Errorf("the Moody's series shows %q", got.Series)
	}
	if strings.Join(got.Heads, "|") != "Starting year|10 years or less|Over 10, up to 20 years|Over 20 years" || strings.Join(got.Cells, "|") != "2020|0.035|0.035|0.0325" {
		t.Errorf("the starting rates: %q %q", got.Heads, got.Cells)
	}
	wantLink := "#/sensitivity/prudent_estimate?" + url.Values{"in": {filepath.Join(dir, "a", "pe.yaml")}}.Encode()
	if got.PE != "prudent_estimate@pe.yaml" || got.Open != wantLink {
		t.Errorf("the prudent estimate: %q, open %q", got.PE, got.Open)
	}
	if got.Basis != "3 products" || strings.Join(got.Groups3, "|") != "Each reserving category in each block|a_ulsg with a_wl|None" {
		t.Errorf("the subpages' rows: %q %q", got.Basis, got.Groups3)
	}
	valuationRuleCheck(e, "Liabilities")
	e.upShot("us_liabilities")
	e.noErrors("Liabilities")

	// The products' subpage: each with its reserve basis, to its Valuation
	// settings.
	e.clickSel(`a[data-sub="legacy_products"]`)
	e.wait(`document.querySelectorAll("#valuation-page [data-product]").length === 3`)
	var products []string
	e.js(`[...document.querySelectorAll("#valuation-page [data-product]")].map((x) => x.dataset.product + " " + x.getAttribute("href"))`, &products)
	if strings.Join(products, "|") != "a_term #/product/a_term/valuation|a_ulsg #/product/a_ulsg/valuation|a_wl #/product/a_wl/valuation" {
		t.Errorf("the products: %q", products)
	}
	e.upShot("us_reserve_basis")
	valuationRuleCheck(e, "Reserve basis")

	// §4.1: the starting year changed, saved, reloaded.
	e.liabilities()
	const startingYear = `[data-row="block:us_stat.vm20.npr_rates.seed"] input[data-cell="year"]`
	e.typeIn(startingYear, "2021")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(read(), "year: 2021") {
		t.Fatalf("the starting year after the save:\n%s", read())
	}
	if got = e.liabilities(); strings.Join(got.Cells, "|") != "2021|0.035|0.035|0.0325" {
		t.Errorf("after the reload: %q", got.Cells)
	}

	// §4.3: restore the starting rates for the 2020 issues before testing
	// the other sensitivity, so the run includes both unaffected lines.
	e.typeIn(startingYear, "2020")
	e.js(`(() => { const s = document.querySelector('[data-row="block:us_stat.vm20.prudent_estimate"] select'); s.value = "term_margins"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector('[data-sensitivity-open="term_margins"]')`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(read(), "year: 2020") {
		t.Fatalf("the starting year after restoring 2020:\n%s", read())
	}
	if !strings.Contains(read(), "sensitivity: term_margins") {
		t.Fatalf("the prudent estimate after the save:\n%s", read())
	}
	info := e.up2bRun(dir)
	if !strings.Contains(info, "term_margins (sensitivities.yaml) gives nothing for a_ulsg, a_wl") {
		t.Errorf("the close's information does not take term_margins:\n%s", info)
	}

	// §4.2: the series cleared, saved, run: the close says why.
	e.liabilities()
	e.openMenu(`[data-row="block:us_stat.vm20.npr_rates.series"]`)
	e.clickSel(`.kmenu button[data-value="default"]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if strings.Contains(read(), "moodys_june30") {
		t.Fatalf("the series not cleared:\n%s", read())
	}
	if got = e.liabilities(); got.Red != 0 {
		t.Errorf("Liabilities is red with the series blank")
	}
	// §1.3: the row's small print is the blank's meaning.
	const blankSaid = "Blank: the net premium reserve is not calculated"
	small := func(input string) string {
		var out string
		e.js(`document.querySelector('[data-row="`+input+`"] .lbl small').textContent`, &out)
		return out
	}
	if got := small("block:us_stat.vm20.npr_rates.series"); got != blankSaid {
		t.Errorf("the blank series' small print: %q", got)
	}
	if got := small("block:us_stat.vm20.npr_rates.seed"); got != "The rates in force in the starting year, by length of the guarantee" {
		t.Errorf("the starting rates' small print with a year: %q", got)
	}
	e.upShot("us_liabilities_series_blank")
	info = e.up2bRun(dir)
	if !strings.Contains(info, "VM-20's net premium reserve sets its valuation interest rate from the Moody's averages (VM-20 3.C.2)") {
		t.Errorf("the close's information does not say the net premium reserve is not calculated:\n%s", info)
	}
	// §1.3: the starting year blank, saved: its row says so too.
	e.liabilities()
	e.typeIn(startingYear, "")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if strings.Contains(read(), "year: 2020") {
		t.Fatalf("the starting year not cleared:\n%s", read())
	}
	if got = e.liabilities(); got.Red != 0 || small("block:us_stat.vm20.npr_rates.seed") != blankSaid {
		t.Errorf("the blank year: red %d, small print %q", got.Red, small("block:us_stat.vm20.npr_rates.seed"))
	}

	// §4.4: the picked sensitivity removed from the model.
	sens := filepath.Join(e.td, "sensitivities.yaml")
	if err := os.WriteFile(sens, []byte(strings.Replace(up2bSensitivities, "term_margins", "term_only", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	// (Changed outside the program: the page read afresh.)
	e.open("/valuation/a_stat/liabilities")
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.readyState === "complete" && !!document.querySelector('[data-row="block:us_stat.vm20.prudent_estimate"] select') && !document.querySelector('[data-sensitivity-open="term_margins"]')`)
	var line string
	e.js(`document.querySelector('[data-row="block:us_stat.vm20.prudent_estimate"]').parentElement.innerText`, &line)
	if got = e.liabilities(); got.PE != "" || !strings.Contains(line, `The sensitivity "term_margins" is no longer in the model.`) {
		t.Errorf("a removed sensitivity: %q, %q", got.PE, line)
	}
	var blank string
	e.js(`document.querySelector('[data-row="block:us_stat.vm20.prudent_estimate"] select').selectedOptions[0].textContent`, &blank)
	if blank != "No margins: each product's own assumptions" {
		t.Errorf("the selected blank prudent estimate is %q", blank)
	}
	e.upShot("us_liabilities_removed")
	if info := e.up2bRun(dir); !strings.Contains(info, `The sensitivity "term_margins" is no longer in the model.`) {
		t.Errorf("the close does not name the removed sensitivity:\n%s", info)
	}
	e.noErrors("Liabilities, removed")

	// §2.4: the Sensitivities page says which valuation uses a sensitivity.
	os.WriteFile(sens, []byte(up2bSensitivities), 0o644)
	e.open("/sensitivity/term_margins")
	e.wait(`!!document.querySelector("[data-used-by]")`)
	var used string
	e.js(`document.querySelector("[data-used-by]").textContent`, &used)
	if !strings.Contains(used, "Used by the valuation a_stat as its prudent estimate") {
		t.Errorf("the sensitivity's page says %q", used)
	}
	e.upShot("sensitivity_used_by")
}

// up2bRun runs a_stat from Results (making its first close the first time)
// and waits for it to end, its close's requirements written anew: the
// close's information.
func (e *env) up2bRun(dir string) string {
	e.t.Helper()
	req := func() (string, time.Time) {
		for _, d := range []string{"2026-01-31.tmp", "2026-01-31"} {
			p := filepath.Join(dir, "a", "closes", d, "requirements.yaml")
			if st, err := os.Stat(p); err == nil {
				raw, _ := os.ReadFile(p)
				return string(raw), st.ModTime()
			}
		}
		return "", time.Time{}
	}
	_, before := req()
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if text, at := req(); text != "" && at.After(before) {
			e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]') && !document.getElementById("valuation-run").disabled`)
			text, _ = req()
			return text
		}
	}
	e.t.Fatal("the run wrote no close's requirements")
	return ""
}
