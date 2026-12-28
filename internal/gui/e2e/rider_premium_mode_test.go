//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// K29 (ACT-157): a preneed accidental death rider's Rate per 1,000 put
// back to Default while a premium mode is set. Default is no rider premium
// (the loader's blank), and a premium mode goes only with a rate per
// 1,000, so the mode leaves with the rate: the page stops drawing it, the
// file saved loads and runs, and its results are those of the same rider
// written directly with neither key. A mode beside a rate is kept, and a
// save that would still leave a mode with no rate is refused with the
// file left byte for byte and the page's draft kept.

// riderModeProjection is a preneed line whose policies hold the ADB and
// WP riders (testdata/riders_preneed.yaml over modelpoints_riders_preneed.csv).
const riderModeProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: rpre, product: preneed, inforce: modelpoints_riders_preneed.csv, inforce_layout: inforce/actuarigo_riders.yaml, assumptions: rider_mode.yaml, reserve_method: pv_cash_flows}
`

const (
	riderModeRoute = "/product/rpre/riders/0"
	adbRate        = "    premium_per_1000: {table: riders/adb_prem_per_1000.csv}\n"
)

// riderModeEnv writes rider_mode.yaml, the fixture's riders with ADB's
// premium mode set to mode, and returns the env and the file.
func riderModeEnv(t *testing.T, mode string) (*env, string) {
	t.Helper()
	e := newEnvWith(t, riderModeProjection)
	file := filepath.Join(e.td, "rider_mode.yaml")
	writeTo(t, file, riderModeText(t, e, func(s string) string { return strings.Replace(s, adbRate, adbRate+"    premium_mode: "+mode+"\n", 1) }))
	if _, err := assumptions.LoadBasisWith(file, assumptions.LoadOptions{}); err != nil {
		t.Fatalf("the seeded rider does not load: %v", err)
	}
	return e, file
}

// riderModeText is riders_preneed.yaml (the riders fixture) changed by
// edit, which must change it.
func riderModeText(t *testing.T, e *env, edit func(string) string) string {
	t.Helper()
	base := readText(t, filepath.Join(e.td, "riders_preneed.yaml"))
	out := edit(base)
	if out == base || !strings.Contains(base, adbRate) {
		t.Fatal("the riders fixture changed")
	}
	return out
}

// riderControl writes a control beside the line's file: the fixture's
// riders as a user would type them, edited by edit.
func riderControl(t *testing.T, e *env, name string, edit func(string) string) string {
	t.Helper()
	p := filepath.Join(e.td, name)
	writeTo(t, p, riderModeText(t, e, edit))
	if _, err := assumptions.LoadBasisWith(p, assumptions.LoadOptions{}); err != nil {
		t.Fatalf("control %s does not load: %v", name, err)
	}
	return p
}

// wpRider is the WP rider as the file gives it, decoded: an unrelated
// rider the edits must leave as it was (a save writes the list again, so
// 0.10 may come back as 0.1, the same number).
func wpRider(t *testing.T, text string) map[string]any {
	t.Helper()
	var doc struct {
		Riders []map[string]any `yaml:"riders"`
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		t.Fatal(err)
	}
	for _, r := range doc.Riders {
		if r["name"] == "WP" {
			return r
		}
	}
	t.Fatalf("no WP rider:\n%s", text)
	return nil
}

// adbRider is the ADB rider's lines in a file.
func adbRider(t *testing.T, text string) string {
	t.Helper()
	_, adb, ok := strings.Cut(text, "  - name: ADB\n")
	if !ok {
		t.Fatalf("no ADB rider:\n%s", text)
	}
	adb, _, _ = strings.Cut(adb, "  - name: WP\n")
	return adb
}

// riderPage is what the ADB rider's page shows of its premium.
type riderPage struct {
	Rate     string
	ModeRow  bool
	Mode     string
	Readback string
	Errors   []string
	Unsaved  bool
}

func (e *env) riderPage() riderPage {
	e.t.Helper()
	e.wait(`!!document.querySelector("[data-rider='ADB']") && !document.querySelector("[data-readback='rider']")?.textContent.startsWith("…")`)
	e.js(`new Promise((r) => setTimeout(() => r(true), 400))`, nil)
	var p riderPage
	e.js(`(() => ({
		Rate: document.querySelector("[data-row='premium_per_1000'] input")?.value ?? "",
		ModeRow: !!document.querySelector("[data-row='premium_mode']"),
		Mode: document.querySelector("[data-row='premium_mode'] select")?.value ?? "",
		Readback: document.querySelector("[data-readback='rider']")?.textContent ?? "",
		Errors: [...document.querySelectorAll("[data-readback='rider'] .errtext")].map((x) => x.textContent),
		Unsaved: !document.getElementById("unsaved").classList.contains("hidden"),
	}))()`, &p)
	return p
}

// riderRun runs the rpre line as actuarigo -run does on the env's run
// file, with file as the line's assumptions (the line's own file: the run
// file's projection as it stands; another, a control: the same projection
// naming it), and gives the line's results. The run must finish.
func (e *env) riderRun(file string) map[string][]byte {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	if file != filepath.Join(e.td, "rider_mode.yaml") {
		rel, err := filepath.Rel(e.td, file)
		if err != nil {
			e.t.Fatal(err)
		}
		o.Projection = filepath.Join(e.td, "run_"+strings.ReplaceAll(rel, string(filepath.Separator), "_"))
		writeTo(e.t, o.Projection, strings.Replace(riderModeProjection, "assumptions: rider_mode.yaml", "assumptions: "+filepath.ToSlash(rel), 1))
	}
	o.Out, o.Lines, o.Sensitivities = filepath.Join(e.t.TempDir(), "out"), "rpre", ""
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run of %s stops: %v", filepath.Base(file), err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "RUN_INCOMPLETE.txt")); err == nil {
		e.t.Fatalf("the run of %s left RUN_INCOMPLETE.txt", filepath.Base(file))
	}
	return unsigned(e.t, filepath.Join(o.Out, "rpre"))
}

func sameRiderResults(a, b map[string][]byte) bool {
	return maps.EqualFunc(a, b, bytes.Equal)
}

// differingFiles names the results that differ (or one side lacks).
func differingFiles(a, b map[string][]byte) []string {
	var out []string
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			out = append(out, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// Default on Rate per 1,000, with each premium mode set: the mode leaves
// with the rate, the save is reported and used, the reopened page agrees
// with the file, and the run equals the rider written directly with no
// premium (and differs from the run before, so the comparison is not
// vacuous: the fixture's policies hold the rider).
func TestRiderRateDefaultDropsMode(t *testing.T) {
	for _, mode := range []string{"annual", "semiannual", "quarterly", "monthly"} {
		t.Run(mode, func(t *testing.T) {
			e, file := riderModeEnv(t, mode)
			seeded := readText(t, file)
			control := riderControl(t, e, "rider_mode_control.yaml", func(s string) string { return strings.Replace(s, adbRate, "", 1) })
			before := e.riderRun(file)
			want := e.riderRun(control)
			if sameRiderResults(before, want) {
				t.Fatal("the rider's premium moves no result: the control would prove nothing")
			}

			e.open(riderModeRoute)
			p := e.riderPage()
			if !p.ModeRow || p.Mode != mode || !strings.HasSuffix(p.Rate, "adb_prem_per_1000.csv") {
				t.Fatalf("the seeded page: %+v", p)
			}
			e.pickSource("[data-row='premium_per_1000']", "default")
			e.wait(`!document.querySelector("[data-row='premium_mode']")`)
			p = e.riderPage()
			if p.Rate != "" || p.ModeRow || len(p.Errors) > 0 || !strings.Contains(p.Readback, "It has no premium of its own.") {
				t.Fatalf("after Default: %+v", p)
			}
			e.screenshot("k29-" + mode + "-default")
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				var why string
				e.js(`window.__saveError`, &why)
				t.Fatalf("Save refused: %s", why)
			}
			after := readText(t, file)
			adb := adbRider(t, after)
			if strings.Contains(adb, "premium_per_1000") || strings.Contains(adb, "premium_mode") {
				t.Errorf("the rate or mode is still written:\n%s", adb)
			}
			for _, kept := range []string{"kind: accidental_death", "claim_rate: {table: riders/adb_q.csv}", "to_age: 70"} {
				if !strings.Contains(adb, kept) {
					t.Errorf("%q lost:\n%s", kept, adb)
				}
			}
			if !reflect.DeepEqual(wpRider(t, after), wpRider(t, seeded)) {
				t.Errorf("the WP rider changed:\n%s", wpRider(t, after))
			}
			if _, err := assumptions.LoadBasisWith(file, assumptions.LoadOptions{}); err != nil {
				t.Fatalf("the saved file does not load: %v", err)
			}

			e.coldOpen(riderModeRoute)
			p = e.riderPage()
			if p.Rate != "" || p.ModeRow || len(p.Errors) > 0 || p.Unsaved || !strings.Contains(p.Readback, "It has no premium of its own.") {
				t.Errorf("reopened: %+v", p)
			}
			e.noErrors("rider rate default " + mode)

			if got := e.riderRun(file); !sameRiderResults(got, want) {
				t.Errorf("the saved rider's results differ from the direct control's: %v", differingFiles(got, want))
			}
			e.riderRun(file)
		})
	}
}

// A mode beside a rate is kept and can change; switching Charged as to a
// share and back leaves no mode until a rate is given again, then the
// mode chosen is saved with it. Each save runs as its direct control.
func TestRiderPremiumMethodsKeepModeWithRate(t *testing.T) {
	e, file := riderModeEnv(t, "annual")
	seeded := readText(t, file)
	monthly := riderControl(t, e, "rider_monthly.yaml", func(s string) string {
		return strings.Replace(s, adbRate, adbRate+"    premium_mode: monthly\n", 1)
	})
	quarterly := riderControl(t, e, "rider_quarterly.yaml", func(s string) string {
		return strings.Replace(s, adbRate, adbRate+"    premium_mode: quarterly\n", 1)
	})

	// The mode changed beside the rate.
	e.open(riderModeRoute)
	e.riderPage()
	if !e.act(`(() => { const s = document.querySelector("[data-row='premium_mode'] select"); if (!s) return false; s.value = "monthly"; s.dispatchEvent(new Event("change")); return true; })()`) {
		t.Fatal("no Premium mode")
	}
	e.wait(`document.querySelector("[data-row='premium_mode'] select")?.value === "monthly"`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("monthly not saved")
	}
	adb := adbRider(t, readText(t, file))
	if !strings.Contains(adb, adbRate) || !strings.Contains(adb, "premium_mode: monthly") {
		t.Errorf("monthly:\n%s", adb)
	}
	if got, want := e.riderRun(file), e.riderRun(monthly); !sameRiderResults(got, want) {
		t.Errorf("monthly: results differ from the direct control's: %v", differingFiles(got, want))
	}
	e.riderRun(file)

	// A share of the base premium, then back to a rate: no rate, no mode.
	e.coldOpen(riderModeRoute)
	e.riderPage()
	e.clickSel(`[data-row='charged_as'] label[data-value='share']`)
	e.wait(`!document.querySelector("[data-row='premium_mode']") && !!document.querySelector("[data-row='premium_pct_of_base_premium']")`)
	e.clickSel(`[data-row='charged_as'] label[data-value='rate']`)
	e.wait(`!!document.querySelector("[data-row='premium_per_1000']")`)
	if p := e.riderPage(); p.ModeRow || p.Rate != "" {
		t.Fatalf("back to a rate, before one is given: %+v", p)
	}
	// The rate given again: its mode row returns, blank (the base's mode),
	// and the mode chosen is saved with it.
	e.srcTable(`[data-row='premium_per_1000']`, filepath.Join(e.td, "riders", "adb_prem_per_1000.csv"))
	e.wait(`!!document.querySelector("[data-row='premium_mode'] select")`)
	if p := e.riderPage(); p.Mode != "" {
		t.Errorf("the mode returned with a value: %+v", p)
	}
	e.act(`(() => { const s = document.querySelector("[data-row='premium_mode'] select"); s.value = "quarterly"; s.dispatchEvent(new Event("change")); return true; })()`)
	e.wait(`document.querySelector("[data-row='premium_mode'] select")?.value === "quarterly"`)
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("quarterly not saved")
	}
	after := readText(t, file)
	adb = adbRider(t, after)
	if !strings.Contains(adb, "adb_prem_per_1000.csv") || !strings.Contains(adb, "premium_mode: quarterly") || strings.Contains(adb, "premium_pct_of_base_premium") {
		t.Errorf("quarterly:\n%s", adb)
	}
	if !reflect.DeepEqual(wpRider(t, after), wpRider(t, seeded)) {
		t.Errorf("the WP rider changed:\n%s", wpRider(t, after))
	}
	e.coldOpen(riderModeRoute)
	if p := e.riderPage(); !p.ModeRow || p.Mode != "quarterly" || len(p.Errors) > 0 {
		t.Errorf("reopened: %+v", p)
	}
	if got, want := e.riderRun(file), e.riderRun(quarterly); !sameRiderResults(got, want) {
		t.Errorf("quarterly: results differ from the direct control's: %v", differingFiles(got, want))
	}
	e.riderRun(file)
	e.noErrors("rider premium methods")
}

// A save that would still leave a mode with no rate (here the save's
// request is given the mode back on its way, as an older page or another
// path might send it) is refused: no success, the file byte for byte as it
// was and still running, the page keeping its draft (still unsaved, still
// on Default) and saying which input; saving the draft again then works.
func TestRiderModeWithoutRateRefusedKeepsDraft(t *testing.T) {
	e, file := riderModeEnv(t, "annual")
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	control := riderControl(t, e, "rider_mode_control.yaml", func(s string) string { return strings.Replace(s, adbRate, "", 1) })

	e.open(riderModeRoute)
	e.riderPage()
	e.pickSource("[data-row='premium_per_1000']", "default")
	e.wait(`!document.querySelector("[data-row='premium_mode']")`)
	e.js(`(() => {
		const send = window.fetch;
		window.__k29 = { injected: 0, answer: null };
		window.fetch = function (url, init) {
			if (url === "/api/doc" && init?.method === "POST" && !window.__k29.injected) {
				const req = JSON.parse(init.body);
				const adb = (req.values?.riders || []).find((r) => r.name === "ADB");
				if (adb) {
					adb.premium_mode = "annual";
					window.__k29.injected++;
					init = { ...init, body: JSON.stringify(req) };
					return send.call(this, url, init).then(async (r) => { window.__k29.answer = await r.clone().json(); return r; });
				}
			}
			return send.call(this, url, init);
		};
		return true;
	})()`, nil)
	var saved bool
	e.js(saveClick, &saved)
	var answer map[string]any
	e.js(`window.__k29.answer`, &answer)
	if saved || answer == nil || answer["saved"] != false || answer["refused"] != true {
		t.Fatalf("the refused save: saved %v, answer %v", saved, answer)
	}
	if now, _ := os.ReadFile(file); !bytes.Equal(now, original) {
		t.Fatalf("the file changed:\n%s", now)
	}
	var shown string
	e.js(`(() => document.getElementById("main").textContent + " " + [...document.querySelectorAll("#banners .banner")].map((b) => b.textContent).join(" "))()`, &shown)
	if !strings.Contains(shown, "Premium mode of rider ADB is set with no rate per 1,000") {
		t.Errorf("the page does not say which input: %q", shown)
	}
	var toast string
	e.js(`document.querySelector(".toast")?.textContent ?? ""`, &toast)
	if strings.HasPrefix(toast, "Saved") {
		t.Errorf("a refused save reported %q", toast)
	}
	e.screenshot("k29-refused")
	if p := e.riderPage(); !p.Unsaved || p.Rate != "" || p.ModeRow {
		t.Errorf("the draft after the refusal: %+v", p)
	}
	if _, err := assumptions.LoadBasisWith(file, assumptions.LoadOptions{}); err != nil {
		t.Fatalf("the file left does not load: %v", err)
	}
	e.riderRun(file)

	// The draft saved again, as the page has it: saved and used.
	e.js(saveClick, &saved)
	if !saved {
		var why string
		e.js(`window.__saveError`, &why)
		t.Fatalf("the retry: %s", why)
	}
	adb := adbRider(t, readText(t, file))
	if strings.Contains(adb, "premium_per_1000") || strings.Contains(adb, "premium_mode") {
		t.Errorf("the retry wrote:\n%s", adb)
	}
	if got, want := e.riderRun(file), e.riderRun(control); !sameRiderResults(got, want) {
		t.Errorf("results differ from the direct control's: %v", differingFiles(got, want))
	}
	e.riderRun(file)
}

// The same Default on a sensitivity's page over the line: the sensitivity
// file saved loads and runs as the rider with no premium, and the line's
// own file is not touched.
func TestRiderRateDefaultInSensitivity(t *testing.T) {
	e, file := riderModeEnv(t, "annual")
	seeded := readText(t, file)
	control := riderControl(t, e, "rider_mode_control.yaml", func(s string) string { return strings.Replace(s, adbRate, "", 1) })
	sens := e.sensFile("k29s", "rider_mode.yaml")
	e.openSens("k29s", "rpre", sens, "riders/0")
	route := sensRoute("k29s", "rpre", "riders/0")
	// On Base: the base's rate and mode (Base · Annual).
	var modeBase string
	e.js(`document.querySelector("[data-row='premium_mode'] select option[data-seg-base]")?.textContent ?? ""`, &modeBase)
	if p := e.riderPage(); !p.ModeRow || modeBase != "Base · Annual" {
		t.Fatalf("the sensitivity's rider page: %+v, mode %q", p, modeBase)
	}
	e.pickSource("[data-row='premium_per_1000']", "default")
	e.wait(`!document.querySelector("[data-row='premium_mode']")`)
	e.saveSens("rider rate default")
	if _, err := assumptions.LoadBasisWith(sens, assumptions.LoadOptions{}); err != nil {
		t.Fatalf("the sensitivity file does not load: %v\n%s", err, readText(t, sens))
	}
	if readText(t, file) != seeded {
		t.Error("the line's own file changed")
	}
	e.coldOpen(route)
	if p := e.riderPage(); p.ModeRow || p.Rate != "" || len(p.Errors) > 0 || !strings.Contains(p.Readback, "It has no premium of its own.") {
		t.Errorf("reopened: %+v", p)
	}
	if got, want := e.riderRun(sens), e.riderRun(control); !sameRiderResults(got, want) {
		t.Errorf("the sensitivity's results differ from the direct control's: %v", differingFiles(got, want))
	}
	e.noErrors("rider rate default in a sensitivity")
}
