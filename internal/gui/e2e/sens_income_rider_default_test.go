//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// K64 (ACT-162): Default on a named sensitivity's second lifetime income
// rider's share taking income by policy year. Through the pages: an
// explicit schedule, Default (written as left out, never as an empty
// schedule), a cold reopen, Reset to Base, and a base change after it.
// (The refusal of a schedule Default cannot stand for is checked on the
// save itself: sens_income_rider_default_test.go in internal/gui.) Each accepted state's projection (every policy,
// and each rider's policies alone) equals a direct product file's.
func TestSensIncomeRiderDefault(t *testing.T) {
	e := newEnvSetUpFor(t, walkProjection, nil, nil, 5*time.Minute)
	read := e.readFile
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const base = "fia_glwb.yaml"
	const child = "sens/named_fiag.yaml"
	const control = "control_fiag.yaml"
	prefix, _, ok := strings.Cut(read(base), "    glwb:\n")
	if !ok {
		t.Fatal("missing income rider")
	}
	const riders = `    glwb:
      - name: Income A
        withdrawal_pct_by_age: [{age: 55, value: 0.045}, {age: 65, value: 0.055}]
        utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}]
        fee_pct: 0.0095
      - name: Income B
        withdrawal_pct_by_age: [{age: 55, value: 0.040}, {age: 65, value: 0.050}]
        utilization_by_policy_year: [0.10, 0.35, 0.65]
        fee_pct: 0.0100
`
	original := prefix + riders
	write(base, original)
	const points = "modelpoints_fia_glwb.csv"
	rows := strings.Split(strings.TrimSpace(read(points)), "\n")
	head := rows[0] + ",glwb_rider"
	all, a, b := []string{head}, []string{head}, []string{head}
	for i, r := range rows[1:] {
		if i%2 == 0 {
			all, a = append(all, r+",Income A"), append(a, r+",Income A")
		} else {
			all, b = append(all, r+",Income B"), append(b, r+",Income B")
		}
	}
	write(points, strings.Join(all, "\n")+"\n")
	write("k64_a.csv", strings.Join(a, "\n")+"\n")
	write("k64_b.csv", strings.Join(b, "\n")+"\n")
	const layout = "inforce/actuarigo_fia_glwb.yaml"
	write(layout, read(layout)+"  glwb_rider: {column: glwb_rider}\n")
	write(child, "format_version: 2\nextends: ../fia_glwb.yaml\n")
	write(control, original)
	const named = "  - name: named\n    lines:\n      fiag: sens/named_fiag.yaml\n"
	write("sensitivities.yaml", read("sensitivities.yaml")+named)
	// The projection's own run of fiag and of each rider's policies, under
	// the named sensitivity and the direct control.
	lineOf := func(name, inforce string) string {
		return "  - {name: " + name + ", product: fia, inforce: " + inforce + ", inforce_layout: " + layout + ", assumptions: " + base + ", reserve_method: pv_cash_flows}\n"
	}
	proj, _, _ := strings.Cut(read("e2e_projection.yaml"), "lines_of_business:\n")
	write("k64_projection.yaml", proj+"lines_of_business:\n"+lineOf("fiag", points)+lineOf("fiag_a", "k64_a.csv")+lineOf("fiag_b", "k64_b.csv"))
	sensLines := func(f string) string {
		return "    lines:\n      fiag: " + f + "\n      fiag_a: " + f + "\n      fiag_b: " + f + "\n"
	}
	write("k64_sensitivities.yaml", "format_version: 2\nsensitivities:\n  - name: named\n"+sensLines(child)+"  - name: control\n"+sensLines(control))

	lines := []string{"fiag", "fiag_a", "fiag_b"}
	project := func(stage string) map[string]map[string][]string {
		t.Helper()
		run := filepath.Join(e.td, "e2e_run.yaml")
		rf, err := runner.LoadRunFile(run)
		if err != nil {
			t.Fatal(err)
		}
		o := rf.Options(run)
		o.Projection, o.Lines, o.Out, o.Sensitivities = filepath.Join(e.td, "k64_projection.yaml"), "", t.TempDir(), filepath.Join(e.td, "k64_sensitivities.yaml")
		if err := runner.Run(context.Background(), o); err != nil {
			t.Fatalf("%s: the projection did not run: %v", stage, err)
		}
		f, err := os.Open(filepath.Join(o.Out, "sensitivity_summary.csv"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		records, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		var cols []int
		for i, h := range records[0] {
			if strings.HasPrefix(h, "pv_") && !strings.Contains(h, "_delta") {
				cols = append(cols, i)
			}
		}
		out := map[string]map[string][]string{}
		for _, r := range records[1:] {
			if out[r[0]] == nil {
				out[r[0]] = map[string][]string{}
			}
			var pv []string
			for _, i := range cols {
				pv = append(pv, records[0][i]+"="+r[i])
			}
			out[r[0]][r[2]] = pv
		}
		for _, s := range []string{"base", "named", "control"} {
			for _, l := range lines {
				if out[s][l] == nil {
					t.Fatalf("%s: no %s row for %s", stage, s, l)
				}
			}
		}
		t.Logf("%s: fiag base %s, named %s, control %s", stage, out["base"]["fiag"][1], out["named"]["fiag"][1], out["control"]["fiag"][1])
		return out
	}
	// equalControl: named equals the direct control on every line, and
	// Income A's policies equal the base's (the rider not edited).
	equalControl := func(stage, riders string) map[string]map[string][]string {
		t.Helper()
		write(control, prefix+riders)
		got := project(stage)
		for _, l := range lines {
			if !reflect.DeepEqual(got["named"][l], got["control"][l]) {
				t.Errorf("%s: %s named %v\ncontrol %v", stage, l, got["named"][l], got["control"][l])
			}
		}
		if !reflect.DeepEqual(got["named"]["fiag_a"], got["base"]["fiag_a"]) {
			t.Errorf("%s: Income A's policies moved", stage)
		}
		return got
	}
	save := func(stage string) {
		t.Helper()
		if msg := e.saveDocument(filepath.Join(e.td, child)); msg != "" {
			t.Fatalf("%s: %s", stage, msg)
		}
		if read(base) != original {
			t.Fatalf("%s: saving the sensitivity changed the base", stage)
		}
	}
	const contract = "fixed_indexed_annuity.contract."
	const yearKey = contract + "glwb[1].utilization_by_policy_year"
	openTable := func(want string) {
		t.Helper()
		e.open("/sensitivities/all")
		e.open("/sensitivity/named/product/fiag/riders/table:" + yearKey)
		e.wait(`!!document.querySelector(` + jsString(gridCell(yearKey, 0)) + `)`)
		if cells := e.gridCells(); len(cells) == 0 || cells[0] != want {
			t.Fatalf("Income B's table: want first %s in %v", want, cells)
		}
	}
	const page = "/sensitivity/named/product/fiag/riders/1"
	const yearSrc = `#main .num[data-field="By policy year"] .src`
	openRider := func() {
		t.Helper()
		e.open("/sensitivities/all")
		e.open(page)
		e.wait(`!!document.querySelector('#main [data-design="Income B"]')`)
	}
	inherited := project("clean")
	for _, l := range lines {
		if !reflect.DeepEqual(inherited["named"][l], inherited["base"][l]) || !reflect.DeepEqual(inherited["control"][l], inherited["base"][l]) {
			t.Fatalf("clean: %s differs from the base", l)
		}
	}

	// 1. An explicit schedule over the inherited one.
	openTable("0.1")
	e.retype(gridCell(yearKey, 0), "0.14")
	save("explicit")
	explicit := read(child)
	if !strings.Contains(explicit, "utilization_by_policy_year: [0.14, 0.35, 0.65]") || strings.Contains(explicit, "Income A") {
		t.Fatalf("explicit: %s", explicit)
	}
	equalControl("explicit", strings.Replace(riders, "[0.10, 0.35, 0.65]", "[0.14, 0.35, 0.65]", 1))

	// 2. Default on Income B's schedule: the key on its blank, Income A the
	// product's.
	openRider()
	var src string
	e.js(`document.querySelector(`+jsString(yearSrc)+`)?.closest(".num")?.dataset.source || ""`, &src)
	if src == "" {
		t.Fatal("no By policy year field on Income B")
	}
	var picked bool
	e.js(`(async () => {
		const sleep = (ms) => new Promise(r => setTimeout(r, ms));
		document.querySelector(`+jsString(yearSrc)+`).click();
		for (let i = 0; i < 50; i++) { const b = document.querySelector(".kmenu button[data-value='default']"); if (b) { b.click(); await sleep(400); return true; } await sleep(100); }
		return false; })()`, &picked)
	if !picked {
		t.Fatal("Default is not offered on By policy year")
	}
	save("Default")
	got := read(child)
	if !strings.Contains(got, "utilization_by_policy_year: ~") || strings.Contains(got, "[]") || strings.Contains(got, "Income A") || !strings.Contains(got, "name: Income B") {
		t.Fatalf("Default wrote: %s", got)
	}
	// A cold reopen: no banner, Income B on Default (0, as left out), the
	// file unchanged by a second save.
	openRider()
	var reopened struct {
		Banner string
		Bad    bool
		Source string
	}
	e.js(`({Banner: [...document.querySelectorAll("#banners .banner")].map(b => b.innerText).join(" | "), Bad: !!document.querySelector(".banner.bad"),
		Source: document.querySelector('#main [data-design="Income B"] .num[data-field="By attained age"]')?.dataset.source || ""})`, &reopened)
	if reopened.Bad || strings.Contains(reopened.Banner, "does not load") || reopened.Source != "default" {
		t.Fatalf("reopened Default: %+v", reopened)
	}
	defaultRiders := strings.Replace(riders, "        utilization_by_policy_year: [0.10, 0.35, 0.65]\n", "", 1)
	afterDefault := equalControl("Default", defaultRiders)
	if reflect.DeepEqual(afterDefault["named"]["fiag_b"], inherited["base"]["fiag_b"]) {
		t.Error("Default did not move Income B's policies")
	}

	// 3. Reset to Base on the rider: the riders' override gone.
	openRider()
	var toast string
	e.js(`(()=>{document.querySelectorAll(".toast").forEach(t=>t.remove()); document.querySelector("#reset-base").click(); return document.querySelector(".toast")?.textContent||""})()`, &toast)
	if !strings.Contains(toast, "Reset to Base") {
		t.Fatalf("reset: %q", toast)
	}
	save("reset")
	if strings.Contains(read(child), "glwb:") {
		t.Fatalf("reset kept the riders: %s", read(child))
	}
	equalControl("reset", riders)

	// 4. The base's schedule changed after: the sensitivity follows it.
	changed := strings.Replace(original, "[0.10, 0.35, 0.65]", "[0.18, 0.40, 0.70]", 1)
	write(base, changed)
	original = changed
	openTable("0.18")
	moved := equalControl("base changed", strings.Replace(riders, "[0.10, 0.35, 0.65]", "[0.18, 0.40, 0.70]", 1))
	if !reflect.DeepEqual(moved["named"]["fiag"], moved["base"]["fiag"]) || reflect.DeepEqual(moved["named"]["fiag_b"], inherited["base"]["fiag_b"]) {
		t.Error("the sensitivity did not follow the base")
	}
	e.noErrors("K64")
}
