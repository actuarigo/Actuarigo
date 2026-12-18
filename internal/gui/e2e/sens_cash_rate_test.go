//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A strategy variant's cash and borrowing rates (walk finding 121): each
// part offers only the sources the rate takes (Base or a Value; a part
// of the way the base does not have no Base, a scale or spread its own
// Default; never an in-force column, a table or Varies by…), each saves,
// reopens and runs with the value chosen; a fixed rate picked over the
// base's tenor sets nothing until a number is typed; Base after a change
// leaves the variant without its own rate, and a save that does not touch
// the rate writes none.

// cashSensEnv is the ALM starter with a strategy variant v, its base
// strategy's lines replaced (each pair the line as shipped, then its
// replacement).
func cashSensEnv(t *testing.T, lines ...string) (*env, string, string) {
	t.Helper()
	e, model := sn3aEnv(t, "alm", `{name: "v", strategy_variant: true}`)
	sf := filepath.Join(model, "strategies", "starter_fixed.yaml")
	raw, _ := os.ReadFile(sf)
	text := string(raw)
	for i := 0; i+1 < len(lines); i += 2 {
		if !strings.Contains(text, lines[i]) {
			t.Fatalf("fixture's %q moved:\n%s", lines[i], text)
		}
		text = strings.Replace(text, lines[i], lines[i+1], 1)
	}
	os.WriteFile(sf, []byte(text), 0o644)
	return e, model, filepath.Join(model, "sens", "strategy_v.yaml")
}

// cashPart is a part's row of a rate on a strategy variant's page.
func cashPart(key, part string) string {
	return "[id='field-" + key + "'] [data-rate-part='" + part + "']"
}

// openCash opens a variant's page and waits for the part sel drawn.
func (e *env) openCash(page, sel string) {
	e.t.Helper()
	e.open("/sensitivity/v/strategy/" + page)
	e.wait(`!!document.querySelector(` + jsString(sel+" .num[data-source]") + `)`)
}

// coldCash opens a variant's page afresh: the browser's page reloaded,
// every file read again.
func (e *env) coldCash(page, sel string) {
	e.t.Helper()
	e.open("/sensitivity/v/strategy/" + page)
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(sel+" .num[data-source]") + `)`)
}

// toBase picks Base in the source menu of the field at sel and confirms
// the question it asks.
func (e *env) toBase(sel string) {
	e.t.Helper()
	e.pickSource(sel, "base")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Use the base")
	e.wait(`!document.querySelector("dialog")`)
}

// saveCash saves the page, failing the test on a refusal.
func (e *env) saveCash(where string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var bad string
		e.js(`[...document.querySelectorAll("#banners .banner, .errtext")].map((b) => b.textContent).filter(Boolean).join(" | ")`, &bad)
		e.t.Fatalf("%s: not saved: %s", where, bad)
	}
}

// partShows is the part's source (its data-source) and the number shown
// (on Base, the base's).
func (e *env) partShows(sel string) (string, string) {
	e.t.Helper()
	var p struct{ Source, Value string }
	e.js(`(() => { const n = document.querySelector(`+jsString(sel+" .num[data-source]")+`); const i = n.querySelector("input");
		const b = n.querySelector(".sbase");
		return { Source: n.dataset.source, Value: i ? i.value : b ? b.textContent : "" }; })()`, &p)
	return p.Source, p.Value
}

// cashLines are the variant's cash block's lines (sensKeys's, from cash: on).
func cashLines(t *testing.T, variant string) string {
	t.Helper()
	got := sensKeys(t, variant)
	if i := strings.Index(got, "cash:"); i >= 0 {
		return got[i:]
	}
	return ""
}

// runVariant runs the projection (the base and sensitivity v) from the
// page, failing the test if it does not finish, and returns the run's
// total of column col of asset_cashflows.csv for the base and for v.
func (e *env) runVariant(model, col string) (base, sens float64) {
	e.t.Helper()
	out := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(model))), "out")
	e.runFromPage(out)
	return assetTotal(e.t, filepath.Join(out, "asset_cashflows.csv"), col), assetTotal(e.t, filepath.Join(out, "sensitivities", "v", "asset_cashflows.csv"), col)
}

// assetTotal is the sum of column col of an asset cash flow file.
func assetTotal(t *testing.T, path, col string) float64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := yamlx.NewCSVReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("%s: %v", path, err)
	}
	at := slices.Index(rows[0], col)
	if at < 0 {
		t.Fatalf("%s has no %s", path, col)
	}
	var sum float64
	for _, r := range rows[1:] {
		x, err := yamlx.ParseFinite(r[at])
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		sum += x
	}
	return sum
}

func TestSensStrategyCashRateFixed(t *testing.T) {
	// A fixed cash rate of 2% and a borrowing rate of 4.5%, the shortfall
	// borrowed (so the borrowing rate is used).
	const cash = "cash: {rate: 0.02, borrowing_rate: 0.045, minimum_pct: 0.01}"
	e, model, variant := cashSensEnv(t, "cash: {rate: {tenor: 3m, scalar: 1.0, spread: -0.0025}, minimum_pct: 0.01}", cash,
		"shortfall: sell_shortest", "shortfall: borrow")
	rate, borrow := cashPart("cash.rate", "rate"), cashPart("cash.borrowing_rate", "rate")
	e.openCash("cash", rate)
	if got := e.sourcesAt(rate); !slices.Equal(got, []string{"Value"}) {
		t.Errorf("the cash rate offers %v, want Value (and Base)", got)
	}
	if got := e.menuText(rate); got != "Base|Value" {
		t.Errorf("the cash rate's menu: %s", got)
	}
	if src, v := e.partShows(rate); src != "base" {
		t.Errorf("untouched cash rate: %s %q", src, v)
	}

	// A save that does not touch the rate writes none.
	e.pickSource("[id='field-cash.minimum_pct']", "value")
	e.typeIn("[id='field-cash.minimum_pct'] .num input", "0.02")
	e.saveCash("minimum share")
	if got := cashLines(t, variant); !strings.Contains(got, "minimum_pct: 0.02") || strings.Contains(got, "rate") {
		t.Errorf("an untouched rate was written: %s", got)
	}

	// Value 0.026: saved, reopened, run.
	e.openCash("cash", rate)
	e.pickSource(rate, "value")
	e.typeIn(rate+" .num input", "0.026")
	e.saveCash("cash rate 0.026")
	if got := cashLines(t, variant); !strings.Contains(got, "0.026") {
		t.Errorf("the cash rate not saved: %s", got)
	}
	e.coldCash("cash", rate)
	if src, v := e.partShows(rate); src == "base" || v != "0.026" {
		t.Errorf("reopened cash rate: %s %q", src, v)
	}
	// Cash earns 2.6% in the variant, 2% in the base.
	if b, v := e.runVariant(model, "cash_interest"); !(b > 0 && v > b) {
		t.Errorf("cash interest: base %v, variant at 0.026 %v", b, v)
	} else {
		t.Logf("cash interest: base (0.02) %.2f, variant (0.026, minimum 2%%) %.2f", b, v)
	}

	// Base: the variant's own rate leaves the file; the page shows the
	// base's 0.02 as Base.
	e.openCash("cash", rate)
	e.toBase(rate)
	e.saveCash("cash rate Base")
	if got := cashLines(t, variant); strings.Contains(got, "rate") || !strings.Contains(got, "minimum_pct: 0.02") {
		t.Errorf("Base left the rate in the variant: %s", got)
	}
	if raw, _ := os.ReadFile(filepath.Join(model, "strategies", "starter_fixed.yaml")); !strings.Contains(string(raw), cash) {
		t.Errorf("the base strategy was written:\n%s", raw)
	}
	e.coldCash("cash", rate)
	if src, v := e.partShows(rate); src != "base" || v != "0.02" {
		t.Errorf("cash rate after Base: %s %q", src, v)
	}

	// The minimum share back on Base: the variant changes nothing.
	e.toBase("[id='field-cash.minimum_pct']")
	e.saveCash("minimum share Base")
	if got := cashLines(t, variant); got != "" {
		t.Errorf("the variant still changes the cash: %s", got)
	}

	// The borrowing rate: the same sources; Value 0.05 saved, reopened,
	// run (the only change, so the variant borrows at more); Base takes
	// it out again.
	e.openCash("short", borrow)
	if got := e.sourcesAt(borrow); !slices.Equal(got, []string{"Value"}) {
		t.Errorf("the borrowing rate offers %v, want Value (and Base)", got)
	}
	e.pickSource(borrow, "value")
	e.typeIn(borrow+" .num input", "0.05")
	e.saveCash("borrowing rate 0.05")
	if got := cashLines(t, variant); !strings.Contains(got, "borrowing_rate") || !strings.Contains(got, "0.05") {
		t.Errorf("the borrowing rate not saved: %s", got)
	}
	e.coldCash("short", borrow)
	if src, v := e.partShows(borrow); src == "base" || v != "0.05" {
		t.Errorf("reopened borrowing rate: %s %q", src, v)
	}
	if b, v := e.runVariant(model, "borrowing_cost"); !(b > 0 && v > b) {
		t.Errorf("borrowing cost: base %v, variant at 0.05 %v", b, v)
	} else {
		t.Logf("borrowing cost: base (0.045) %.2f, variant (0.05) %.2f", b, v)
	}
	e.openCash("short", borrow)
	e.toBase(borrow)
	e.saveCash("borrowing rate Base")
	if got := cashLines(t, variant); strings.Contains(got, "rate") {
		t.Errorf("Base left the borrowing rate in the variant: %s", got)
	}

	// The scenarios in place of the base's fixed rate: the tenor is the
	// one shown, its scale and spread have no Base (the base has none)
	// but their own blank (Default: 1 and 0); saved, reopened, run; the
	// source's Base puts the base's fixed rate back.
	const source = "[id='field-cash.rate'] [data-rate-part='source']"
	tenor := "[id='field-cash.rate'] [data-rate-part='tenor'] select"
	e.coldCash("cash", rate)
	e.pick(source, "From the scenarios")
	e.wait(`!!document.querySelector(` + jsString(tenor) + `)`)
	for _, p := range []string{"scalar", "spread"} {
		if got := e.sourcesAt(cashPart("cash.rate", p)); !slices.Equal(got, []string{"Default", "Value"}) {
			t.Errorf("%s over a fixed base offers %v, want Default and Value", p, got)
		}
	}
	var shown string
	e.js(`document.querySelector(`+jsString(tenor)+`).value`, &shown)
	e.saveCash("tenor over a fixed rate")
	if got := cashLines(t, variant); !strings.Contains(got, "tenor: "+shown) || strings.Contains(got, "scalar") || strings.Contains(got, "spread") {
		t.Errorf("tenor over a fixed rate (shown %s): %s", shown, got)
	}
	t.Logf("tenor over a fixed rate saved: %s", cashLines(t, variant))
	e.coldCash("cash", cashPart("cash.rate", "scalar"))
	var back struct{ Tenor, Scalar, Spread string }
	e.js(`({ Tenor: document.querySelector(`+jsString(tenor)+`).value, Scalar: document.querySelector(`+jsString(cashPart("cash.rate", "scalar")+" .num")+`).dataset.source,
		Spread: document.querySelector(`+jsString(cashPart("cash.rate", "spread")+" .num")+`).dataset.source })`, &back)
	if back.Tenor != shown || back.Scalar != "default" || back.Spread != "default" {
		t.Errorf("reopened tenor over a fixed rate: %+v (want %s, default, default)", back, shown)
	}
	if b, v := e.runVariant(model, "cash_interest"); b == v || v <= 0 {
		t.Errorf("cash interest: base %v, variant on the %s tenor %v", b, shown, v)
	} else {
		t.Logf("cash interest: base (0.02) %.2f, variant (%s × 1 + 0) %.2f", b, shown, v)
	}
	e.coldCash("cash", cashPart("cash.rate", "scalar"))
	e.pick(source, "Base · A fixed rate")
	e.wait(`!!document.querySelector(` + jsString(rate+" .num[data-source=base]") + `)`)
	e.saveCash("source Base")
	if got := cashLines(t, variant); strings.Contains(got, "rate") {
		t.Errorf("the source's Base left the rate in the variant: %s", got)
	}
	e.noErrors("strategy variant cash rate")
}

// The base's cash rate a scenario tenor (the ALM starter's): its scale and
// spread offer Value (and Base), each saved, reopened and run; Base on
// both leaves the variant without a rate; a fixed rate in place of the
// tenor saves and runs.
func TestSensStrategyCashRateTenor(t *testing.T) {
	e, model, variant := cashSensEnv(t)
	scalar, spread := cashPart("cash.rate", "scalar"), cashPart("cash.rate", "spread")
	e.openCash("cash", spread)
	for _, p := range []string{scalar, spread} {
		if got := e.sourcesAt(p); !slices.Equal(got, []string{"Value"}) {
			t.Errorf("%s offers %v, want Value (and Base)", p, got)
		}
	}
	e.pickSource(spread, "value")
	e.typeIn(spread+" .num input", "-0.001")
	e.pickSource(scalar, "value")
	e.typeIn(scalar+" .num input", "1.1")
	e.saveCash("spread and scale")
	if got := cashLines(t, variant); !strings.Contains(got, "spread: -0.001") || !strings.Contains(got, "scalar: 1.1") || strings.Contains(got, "tenor") {
		t.Errorf("spread and scale: %s", got)
	}
	e.coldCash("cash", spread)
	if src, v := e.partShows(spread); src == "base" || v != "-0.001" {
		t.Errorf("reopened spread: %s %q", src, v)
	}
	if src, v := e.partShows(scalar); src == "base" || v != "1.1" {
		t.Errorf("reopened scale: %s %q", src, v)
	}
	// The 3-month rate × 1.1 − 0.1% earns more than × 1 − 0.25%.
	if b, v := e.runVariant(model, "cash_interest"); !(b > 0 && v > b) {
		t.Errorf("cash interest: base %v, variant %v", b, v)
	} else {
		t.Logf("cash interest: base (3m × 1 − 0.0025) %.2f, variant (3m × 1.1 − 0.001) %.2f", b, v)
	}

	// Base on one part keeps the other's; on both, the variant has no rate.
	e.openCash("cash", spread)
	e.toBase(spread)
	e.saveCash("spread Base")
	if got := cashLines(t, variant); strings.Contains(got, "spread") || !strings.Contains(got, "scalar: 1.1") {
		t.Errorf("spread's Base: %s", got)
	}
	e.coldCash("cash", scalar)
	e.toBase(scalar)
	e.saveCash("scale Base")
	if got := cashLines(t, variant); strings.Contains(got, "rate") {
		t.Errorf("Base left the rate in the variant: %s", got)
	}
	e.coldCash("cash", scalar)
	for _, p := range []string{scalar, spread} {
		if src, v := e.partShows(p); src != "base" {
			t.Errorf("%s after Base: %s %q", p, src, v)
		}
	}

	// A fixed rate in place of the base's tenor: no Base (the base has
	// no fixed rate), and nothing set until a number is typed: a save
	// then writes nothing, the field reopens as the base's tenor and the
	// variant runs as the base.
	rate := cashPart("cash.rate", "rate")
	const source = "[id='field-cash.rate'] [data-rate-part='source']"
	e.pick(source, "A fixed rate")
	e.wait(`!!document.querySelector(` + jsString(rate+" .num[data-source]") + `)`)
	if got := e.sourcesAt(rate); !slices.Equal(got, []string{"Value"}) {
		t.Errorf("the fixed rate offers %v, want Value alone", got)
	}
	if got := e.menuText(rate); got != "Value" {
		t.Errorf("the fixed rate's menu: %s", got)
	}
	if src, v := e.partShows(rate); src != "value" || v != "" {
		t.Errorf("the fixed rate before a number: %s %q", src, v)
	}
	e.saveCash("fixed rate, nothing typed")
	if got := cashLines(t, variant); strings.Contains(got, "rate") {
		t.Errorf("a fixed rate with nothing typed wrote: %s", got)
	}
	e.coldCash("cash", scalar)
	for _, p := range []string{scalar, spread} {
		if src, _ := e.partShows(p); src != "base" {
			t.Errorf("%s reopened after nothing typed: %s", p, src)
		}
	}
	if b, v := e.runVariant(model, "cash_interest"); b != v {
		t.Errorf("cash interest with nothing typed: base %v, variant %v", b, v)
	} else {
		t.Logf("cash interest with a fixed rate and nothing typed: base %.2f, variant %.2f", b, v)
	}

	e.coldCash("cash", scalar)
	e.pick(source, "A fixed rate")
	e.wait(`!!document.querySelector(` + jsString(rate+" .num input") + `)`)
	e.typeIn(rate+" .num input", "0.03")
	e.saveCash("fixed rate")
	if got := cashLines(t, variant); !strings.Contains(got, "rate: 0.03") {
		t.Errorf("fixed rate: %s", got)
	}
	e.coldCash("cash", rate)
	if src, v := e.partShows(rate); src == "base" || v != "0.03" {
		t.Errorf("reopened fixed rate: %s %q", src, v)
	}
	if b, v := e.runVariant(model, "cash_interest"); b == v || v <= 0 {
		t.Errorf("cash interest: base %v, variant at 0.03 %v", b, v)
	} else {
		t.Logf("cash interest: base (3m × 1 − 0.0025) %.2f, variant (0.03) %.2f", b, v)
	}

	// The number cleared: the sensitivity sets nothing again.
	e.coldCash("cash", rate)
	e.typeIn(rate+" .num input", "")
	e.saveCash("fixed rate cleared")
	if got := cashLines(t, variant); strings.Contains(got, "rate") {
		t.Errorf("a cleared fixed rate wrote: %s", got)
	}
	e.coldCash("cash", scalar)
	if src, _ := e.partShows(scalar); src != "base" {
		t.Errorf("reopened after the fixed rate cleared: %s", src)
	}

	// The source's Base after a fixed rate: the base's tenor, nothing set.
	e.pick(source, "A fixed rate")
	e.wait(`!!document.querySelector(` + jsString(rate+" .num input") + `)`)
	e.typeIn(rate+" .num input", "0.04")
	e.pick(source, "Base · From the scenarios")
	e.wait(`!!document.querySelector(` + jsString(scalar+" .num[data-source=base]") + `)`)
	e.saveCash("source Base")
	if got := cashLines(t, variant); strings.Contains(got, "rate") {
		t.Errorf("the source's Base left the rate in the variant: %s", got)
	}
	e.noErrors("strategy variant cash tenor")
}
