//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/scenarios"
)

// A universal life sensitivity's Testing and charges (ACT-165, K67): the
// deficit interest rate applies only while charges at zero account value
// run a deficit. Switching to Waive charges takes it out of the file (an
// inherited one written as none), switching back brings it back, Reset to
// Base and saves of values equal to the base's leave a file that loads,
// and each saved state runs as an independent direct configuration of
// the same product does.
func TestSensDeficitRateWaive(t *testing.T) {
	e := newEnvSetUpFor(t, e2eProjection, nil, nil, 10*time.Minute)
	read := e.readFile
	write := func(name, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(e.td, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const (
		base      = "liability_assumptions_ulsg.yaml"
		defBase   = "k67_deficit_base.yaml"
		named     = "sens/named_ulsg.yaml"
		inherited = "sens/inherited_ulsg.yaml"
		freq      = `[id="field-universal_life.test_frequency"]`
		zero      = `[id="field-universal_life.zero_av_charges"]`
		rate      = `[id="field-universal_life.deficit_interest_rate"]`
	)
	baseText := read(base)
	if strings.Contains(baseText, "zero_av_charges") || strings.Contains(baseText, "test_frequency") {
		t.Fatal("the ulsg base is expected to test monthly and waive charges by default")
	}
	// A base that runs a deficit at 2%: the inherited rate.
	defText := strings.Replace(baseText, "\nuniversal_life:\n", "\nuniversal_life:\n  zero_av_charges: deficit\n  deficit_interest_rate: 0.02\n", 1)
	write(defBase, defText)
	// Each sensitivity holds an unrelated setting of its own on the same
	// page (the lapse scale while guaranteed) and one on another page (the
	// discount rate): both must survive every switch.
	own := "lapse:\n  scalar_while_guaranteed: 0.7\ndiscount_rate: 0.045\n"
	namedStub := "format_version: 2\nextends: ../" + base + "\n"
	inheritedStub := "format_version: 2\nextends: ../" + defBase + "\n"
	write(named, namedStub+own)
	write(inherited, inheritedStub+own)
	block := "  - name: named\n    lines:\n      ulsg: sens/named_ulsg.yaml\n  - name: inherited\n    lines:\n      ulsg: sens/inherited_ulsg.yaml\n"
	write("sensitivities.yaml", read("sensitivities.yaml")+block)
	write("k67_sensitivities.yaml", "format_version: 2\nsensitivities:\n"+block)

	// The controls: direct product configurations (no extends, no
	// sensitivity), the base's text with the keys written in.
	direct := func(name, keys string) string {
		text := strings.Replace(baseText, "\nuniversal_life:\n", "\nuniversal_life:\n"+keys, 1)
		text = strings.Replace(text, "\ndiscount_rate: 0.05\n", "\ndiscount_rate: 0.045\n", 1)
		text = strings.Replace(text, "  scalar_while_guaranteed: 0.8\n", "  scalar_while_guaranteed: 0.7\n", 1)
		if !strings.Contains(text, "discount_rate: 0.045") || !strings.Contains(text, "scalar_while_guaranteed: 0.7") {
			t.Fatal("control: anchors not found in the ulsg base")
		}
		write(name, text)
		return name
	}
	controls := map[string]string{
		"ctl_waive":      direct("k67_ctl_waive.yaml", ""),
		"ctl_annual_d3":  direct("k67_ctl_annual_d3.yaml", "  test_frequency: annual\n  zero_av_charges: deficit\n  deficit_interest_rate: 0.03\n"),
		"ctl_monthly_d3": direct("k67_ctl_monthly_d3.yaml", "  zero_av_charges: deficit\n  deficit_interest_rate: 0.03\n"),
		"ctl_monthly_d0": direct("k67_ctl_monthly_d0.yaml", "  zero_av_charges: deficit\n"),
	}
	ulsgLine := "  - {name: ulsg, product: ul, inforce: modelpoints_ulsg.csv, inforce_layout: inforce/actuarigo_ulsg.yaml, assumptions: liability_assumptions_ulsg.yaml, reserve_method: pv_cash_flows}\n"
	head := e2eProjection[:strings.Index(e2eProjection, "lines_of_business:")]
	proj := head + "lines_of_business:\n" + ulsgLine
	names := slices.Sorted(func(yield func(string) bool) {
		for k := range controls {
			if !yield(k) {
				return
			}
		}
	})
	for _, n := range names {
		proj += strings.Replace(strings.Replace(ulsgLine, "name: ulsg", "name: "+n, 1), base, controls[n], 1)
	}
	write("k67_projection.yaml", proj)
	write("k67_run.yaml", "projection: k67_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\n")

	// The control run, once: each control line's aggregate cash flows.
	runOnce := func(sens string) string {
		t.Helper()
		run := filepath.Join(e.td, "k67_run.yaml")
		rf, err := runner.LoadRunFile(run)
		if err != nil {
			t.Fatal(err)
		}
		o := rf.Options(run)
		o.Out = t.TempDir()
		if sens != "" {
			o.Lines, o.Sensitivities = "ulsg", filepath.Join(e.td, sens)
		}
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatalf("the projection does not run: %v", err)
		}
		return o.Out
	}
	ctlOut := runOnce("")
	agg := func(dir string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "aggregate_cashflows.csv"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ctl := map[string]string{}
	for _, n := range names {
		ctl[n] = agg(filepath.Join(ctlOut, n))
	}
	baseAgg := agg(filepath.Join(ctlOut, "ulsg"))
	// The controls tell the methods apart on policies at a zero account
	// value: a guarantee holds some, Waive charges repays no deficit, a
	// deficit does, and its interest and the test frequency move it.
	sum := func(text, col string) float64 {
		t.Helper()
		rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.Index(rows[0], col)
		if i < 0 {
			t.Fatalf("no %s in %v", col, rows[0])
		}
		total := 0.0
		for _, r := range rows[1:] {
			x, err := strconv.ParseFloat(r[i], 64)
			if err != nil {
				t.Fatalf("%s %q: %v", col, r[i], err)
			}
			total += x
		}
		return total
	}
	if sum(ctl["ctl_waive"], "guaranteed_zero_av_inforce") <= 0 {
		t.Fatal("no policy reaches a zero account value under a guarantee: the controls cannot tell waive from deficit")
	}
	if got := sum(ctl["ctl_waive"], "av_deficit_repaid"); got != 0 {
		t.Fatalf("waive repays a deficit: %v", got)
	}
	for _, n := range []string{"ctl_annual_d3", "ctl_monthly_d3", "ctl_monthly_d0"} {
		if sum(ctl[n], "av_deficit_repaid") <= 0 {
			t.Fatalf("%s repays no deficit", n)
		}
		if sum(ctl[n], "guarantee_cost") == sum(ctl["ctl_waive"], "guarantee_cost") {
			t.Fatalf("%s has waive's guarantee cost", n)
		}
	}
	d3, d0 := sum(ctl["ctl_monthly_d3"], "av_deficit_repaid"), sum(ctl["ctl_monthly_d0"], "av_deficit_repaid")
	if d3 <= d0 {
		t.Fatalf("the deficit's 3%% interest does not raise what is repaid: %v at 3%%, %v at 0%%", d3, d0)
	}
	if ctl["ctl_annual_d3"] == ctl["ctl_monthly_d3"] || ctl["ctl_monthly_d3"] == ctl["ctl_waive"] {
		t.Fatal("the controls do not differ")
	}
	t.Logf("controls: av_deficit_repaid waive 0, monthly 0%% %.2f, monthly 3%% %.2f, annual 3%% %.2f; guarantee_cost waive %.2f, monthly 3%% %.2f",
		d0, d3, sum(ctl["ctl_annual_d3"], "av_deficit_repaid"), sum(ctl["ctl_waive"], "guarantee_cost"), sum(ctl["ctl_monthly_d3"], "guarantee_cost"))

	// project runs the model with both sensitivities and compares each
	// one's ulsg cash flows with its control.
	project := func(stage string, want map[string]string) {
		t.Helper()
		out := runOnce("k67_sensitivities.yaml")
		if agg(filepath.Join(out, "ulsg")) != baseAgg {
			t.Fatalf("%s: the base line moved", stage)
		}
		for sens, c := range want {
			if agg(filepath.Join(out, "sensitivities", sens, "ulsg")) != ctl[c] {
				t.Fatalf("%s: sensitivity %s does not run as %s", stage, sens, c)
			}
		}
	}
	bases := func() {
		t.Helper()
		if read(base) != baseText || read(defBase) != defText {
			t.Fatal("a sensitivity save changed a base file")
		}
	}
	// loads checks the saved sensitivity file with the loader the run uses.
	loads := func(name string) *assumptions.UniversalLife {
		t.Helper()
		rates, err := scenarios.LoadInterestRates(filepath.Join(e.td, "interest_scenarios_3.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasisWith(filepath.Join(e.td, name), assumptions.LoadOptions{InterestRates: &rates})
		if err != nil {
			t.Fatalf("%s does not load: %v\n%s", name, err, read(name))
		}
		return b.UniversalLife
	}
	save := func(file string) {
		t.Helper()
		if msg := e.saveDocument(filepath.Join(e.td, file)); msg != "" {
			t.Fatalf("save: %s", msg)
		}
		bases()
	}
	page := func(sens string) {
		t.Helper()
		e.open("/sensitivities/all") // leave and come back: a cold reopen
		e.open("/sensitivity/" + sens + "/product/ulsg/features/secondary_guarantees")
		e.wait(`!!document.querySelector(` + jsString(zero) + `)`)
	}
	shown := func() bool { return e.has(rate) }
	// typeRate puts the rate on Value and types v (the sensitivity's
	// Value box, left).
	typeRate := func(v string) {
		t.Helper()
		e.srcPick(rate, "value")
		box := rate + ` .num input[type=text]`
		e.wait(`!!document.querySelector(` + jsString(box) + `)`)
		e.typeIn(box, v)
		e.js(`(document.querySelector(`+jsString(box)+`)?.blur(), true)`, nil)
	}
	choose := func(row, group, label string) {
		t.Helper()
		e.segIn(row, group, label)
		e.wait(`(() => { const g = document.querySelector(` + jsString(row) + `); const r = g && g.querySelector("input:checked"); return !!r && g.querySelector("label[for='" + r.id + "']").textContent === ` + jsString(label) + `; })()`)
	}
	state := func(stage, wantFreq, wantZero string, wantRate bool) {
		t.Helper()
		if got := e.segChosen(freq, "Tested"); got != wantFreq {
			t.Fatalf("%s: Tested shows %q, want %q", stage, got, wantFreq)
		}
		if got := e.segChosen(zero, "While the account value is zero"); got != wantZero {
			t.Fatalf("%s: While the account value is zero shows %q, want %q", stage, got, wantZero)
		}
		if shown() != wantRate {
			t.Fatalf("%s: deficit rate shown %t, want %t", stage, shown(), wantRate)
		}
	}
	keepsOwn := func(stage, name string) {
		t.Helper()
		text := read(name)
		if !strings.Contains(text, "scalar_while_guaranteed: 0.7") || !strings.Contains(text, "discount_rate: 0.045") {
			t.Fatalf("%s: unrelated settings lost:\n%s", stage, text)
		}
	}
	e.open("/sensitivities/all")
	e.reload() // the new sensitivities, read fresh

	// 1. Annually, Run a deficit, 3%: saved, runs as the direct control.
	page("named")
	state("opened", "Monthly", "Waive charges", false)
	choose(freq, "Tested", "Annually")
	choose(zero, "While the account value is zero", "Run a deficit")
	e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
	typeRate("0.03")
	save(named)
	text := read(named)
	for _, want := range []string{"test_frequency: annual", "zero_av_charges: deficit", "deficit_interest_rate: 0.03"} {
		if !strings.Contains(text, want) {
			t.Fatalf("annual deficit: missing %q in\n%s", want, text)
		}
	}
	keepsOwn("annual deficit", named)
	annualDeficit := text
	page("named")
	state("annual deficit reopened", "Annually", "Run a deficit", true)
	if src, v := e.srcShown(rate); !strings.HasPrefix(src, "Value") || !strings.Contains(v, "3") {
		t.Fatalf("annual deficit reopened: rate %s %q", src, v)
	}
	project("annual deficit", map[string]string{"named": "ctl_annual_d3"})

	// 2. Monthly and Waive charges: both equal the base's, the rate is
	// taken out with its choice; the file loads and runs as waive.
	choose(freq, "Tested", "Monthly")
	choose(zero, "While the account value is zero", "Waive charges")
	e.wait(`!document.querySelector(` + jsString(rate) + `)`)
	save(named)
	if got := read(named); got != namedStub+own {
		t.Fatalf("monthly waive wrote\n%s\nwant\n%s", got, namedStub+own)
	}
	if u := loads(named); u.ZeroAVCharges != assumptions.SGWaive || u.SGTestFrequency != assumptions.SGTestMonthly || u.DeficitInterestRate.IsSet() {
		t.Fatalf("monthly waive loads as %v %v rate set %t", u.SGTestFrequency, u.ZeroAVCharges, u.DeficitInterestRate.IsSet())
	}
	page("named")
	state("monthly waive reopened", "Monthly", "Waive charges", false)
	project("monthly waive", map[string]string{"named": "ctl_waive"})

	// 3. Back to Run a deficit, a rate typed, then Waive and Run a deficit
	// again: the rate comes back as typed, and is saved with its choice.
	choose(zero, "While the account value is zero", "Run a deficit")
	e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
	typeRate("0.03")
	choose(zero, "While the account value is zero", "Waive charges")
	e.wait(`!document.querySelector(` + jsString(rate) + `)`)
	choose(zero, "While the account value is zero", "Run a deficit")
	e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
	if src, v := e.srcShown(rate); !strings.HasPrefix(src, "Value") || !strings.Contains(v, "3") {
		t.Fatalf("switched back: rate %s %q, want the 3%% typed", src, v)
	}
	save(named)
	text = read(named)
	if !strings.Contains(text, "zero_av_charges: deficit") || !strings.Contains(text, "deficit_interest_rate: 0.03") || strings.Contains(text, "test_frequency") {
		t.Fatalf("back to deficit wrote\n%s", text)
	}
	keepsOwn("back to deficit", named)
	page("named")
	state("back to deficit reopened", "Monthly", "Run a deficit", true)
	project("back to deficit", map[string]string{"named": "ctl_monthly_d3"})

	// 4. The rate's own Reset to Base, still Run a deficit: the rate leaves
	// the file (the base has none: 0%), the choice stays.
	e.srcPick(rate, "base")
	e.dialogNext("Back to the base?")
	e.wait(`!document.querySelector("dialog[open]")`)
	save(named)
	text = read(named)
	if !strings.Contains(text, "zero_av_charges: deficit") || strings.Contains(text, "deficit_interest_rate") {
		t.Fatalf("rate back to base wrote\n%s", text)
	}
	keepsOwn("rate back to base", named)
	project("rate back to base", map[string]string{"named": "ctl_monthly_d0"})

	// 5. The page's Reset to Base: the section's inputs back to the base's,
	// the other page's discount rate kept.
	page("named")
	e.js(`(()=>{document.querySelectorAll(".toast").forEach(t=>t.remove()); document.querySelector("#reset-base").click(); return true})()`, nil)
	e.wait(`!document.querySelector(` + jsString(rate) + `)`)
	state("section reset", "Monthly", "Waive charges", false)
	save(named)
	if got := read(named); got != namedStub+"discount_rate: 0.045\n" {
		t.Fatalf("section reset wrote\n%s", got)
	}
	loads(named)

	// 6. The historical file (annual deficit), then the reported steps on
	// it: never a saved file that does not load.
	write(named, annualDeficit)
	page("named")
	choose(freq, "Tested", "Monthly")
	choose(zero, "While the account value is zero", "Waive charges")
	save(named)
	if got := read(named); got != namedStub+own {
		t.Fatalf("reported steps wrote\n%s", got)
	}

	// 7. An inherited rate (the base runs a deficit at 2%): Waive writes
	// the rate as none; switching back first shows the inherited rate.
	page("inherited")
	state("inherited opened", "Monthly", "Run a deficit", true)
	if src, v := e.srcShown(rate); !strings.HasPrefix(src, "Base") || !strings.Contains(v, "2") {
		t.Fatalf("inherited opened: rate %s %q", src, v)
	}
	choose(zero, "While the account value is zero", "Waive charges")
	e.wait(`!document.querySelector(` + jsString(rate) + `)`)
	choose(zero, "While the account value is zero", "Run a deficit")
	e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
	if src, v := e.srcShown(rate); !strings.HasPrefix(src, "Base") || !strings.Contains(v, "2") {
		t.Fatalf("inherited switched back: rate %s %q", src, v)
	}
	choose(zero, "While the account value is zero", "Waive charges")
	e.wait(`!document.querySelector(` + jsString(rate) + `)`)
	save(inherited)
	text = read(inherited)
	if !strings.Contains(text, "zero_av_charges: waive") || !strings.Contains(text, "deficit_interest_rate: ~") {
		t.Fatalf("inherited waive wrote\n%s", text)
	}
	keepsOwn("inherited waive", inherited)
	if u := loads(inherited); u.ZeroAVCharges != assumptions.SGWaive || u.DeficitInterestRate.IsSet() {
		t.Fatalf("inherited waive loads as %v rate set %t", u.ZeroAVCharges, u.DeficitInterestRate.IsSet())
	}
	page("inherited")
	state("inherited waive reopened", "Monthly", "Waive charges", false)
	project("inherited waive", map[string]string{"named": "ctl_waive", "inherited": "ctl_waive"})

	// 8. Reset to Base on the inherited one: the base's 2% deficit again.
	e.js(`(()=>{document.querySelectorAll(".toast").forEach(t=>t.remove()); document.querySelector("#reset-base").click(); return true})()`, nil)
	e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
	state("inherited reset", "Monthly", "Run a deficit", true)
	save(inherited)
	if got := read(inherited); got != inheritedStub+"discount_rate: 0.045\n" {
		t.Fatalf("inherited reset wrote\n%s", got)
	}
	if u := loads(inherited); u.ZeroAVCharges != assumptions.SGDeficit {
		t.Fatalf("inherited reset loads as %v", u.ZeroAVCharges)
	}
	bases()
}

// A save the page cannot make loadable is refused (ACT-165): the deficit
// rate sent beside Waive charges, the way the page sent it before. The
// runnable file stays byte for byte, the page names the field and keeps
// its edits, and the retry saves. (The server's reply itself:
// TestSensDeficitRateSaves.)
func TestSensDeficitRateRefused(t *testing.T) {
	e := newEnvSetUpFor(t, e2eProjection, nil, nil, 4*time.Minute)
	named := filepath.Join(e.td, "sens", "named_ulsg.yaml")
	if err := os.MkdirAll(filepath.Dir(named), 0o755); err != nil {
		t.Fatal(err)
	}
	runnable := "format_version: 2\nextends: ../liability_assumptions_ulsg.yaml\nuniversal_life:\n  test_frequency: annual\n  zero_av_charges: deficit\n  deficit_interest_rate: 0.03\n"
	if err := os.WriteFile(named, []byte(runnable), 0o644); err != nil {
		t.Fatal(err)
	}
	block := "  - name: named\n    lines:\n      ulsg: sens/named_ulsg.yaml\n"
	if err := os.WriteFile(filepath.Join(e.td, "sensitivities.yaml"), []byte(e.readFile("sensitivities.yaml")+block), 0o644); err != nil {
		t.Fatal(err)
	}
	baseText := e.readFile("liability_assumptions_ulsg.yaml")
	e.open("/sensitivities/all")
	e.reload()
	e.open("/sensitivity/named/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector('[id="field-universal_life.zero_av_charges"]')`)
	// The page no longer sends that save: a request still carrying the
	// stale rate is sent in its place, to the real server. The refusal
	// leaves the page unsaved, the draft as chosen and the field named at
	// the top; the next Save and check, as the page sends it, succeeds.
	const zero = `[id="field-universal_life.zero_av_charges"]`
	e.segIn(`[id="field-universal_life.test_frequency"]`, "Tested", "Monthly")
	e.segIn(zero, "While the account value is zero", "Waive charges")
	e.wait(`!document.querySelector('[id="field-universal_life.deficit_interest_rate"]')`)
	e.js(`(async () => {
		const f = window.fetch, k = "universal_life.deficit_interest_rate";
		window.fetch = (u, o) => {
			if (u === "/api/doc" && o?.method === "POST") {
				const b = JSON.parse(o.body);
				b.values[k] = [{ when: {}, value: 0.03 }];
				if (!b.overrides.includes(k)) b.overrides.push(k);
				o = { ...o, body: JSON.stringify(b) };
			}
			return f(u, o);
		};
		document.getElementById("btnSave").click();
		await new Promise((r) => setTimeout(r, 2000));
		window.fetch = f;
		return true;
	})()`, nil)
	if got := e.readFile("sens/named_ulsg.yaml"); got != runnable {
		t.Fatalf("a refused save changed the file:\n%s", got)
	}
	var unsaved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if !unsaved {
		t.Fatal("a refused save left the page marked saved")
	}
	if got := e.segChosen(`[id="field-universal_life.test_frequency"]`, "Tested"); got != "Monthly" {
		t.Fatalf("a refused save lost the draft: Tested shows %q", got)
	}
	if got := e.segChosen(zero, "While the account value is zero"); got != "Waive charges" {
		t.Fatalf("a refused save lost the draft: zero shows %q", got)
	}
	var banner string
	e.js(`[...document.querySelectorAll(".banner")].map((x) => x.textContent).join(" | ")`, &banner)
	if !strings.Contains(banner, "Not saved") || !strings.Contains(banner, "Deficit interest rate") {
		t.Fatalf("a refused save does not say which field: %q", banner)
	}
	// Retry: the page's own request.
	if msg := e.saveDocument(named); msg != "" {
		t.Fatalf("retry: %s", msg)
	}
	if got := e.readFile("sens/named_ulsg.yaml"); got != "format_version: 2\nextends: ../liability_assumptions_ulsg.yaml\n" {
		t.Fatalf("retry wrote\n%s", got)
	}
	if e.readFile("liability_assumptions_ulsg.yaml") != baseText {
		t.Fatal("a save changed the base")
	}
}
