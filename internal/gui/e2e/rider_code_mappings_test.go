//go:build e2e

package e2e

// ACT-159 (K30): a preneed accidental death rider's table rate (Rate per
// 1,000, Claim rate) mapped by in-force code through the In-force column
// and its "Tables by …" dialog. The loader takes codes only for a value
// that is one number or text, so the page writes the mapping as the rule
// list the loader reads for a table block: a rule per code on the column's
// attribute, then any other code's. Each case saves through the page (the
// product's and a named sensitivity's), checks the disk, reopens, runs the
// saved file and compares every policy with a run on a flat control for
// its code; a save sending the codes form is refused with the files left
// byte for byte and the draft kept.

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// k30Projection is one preneed line whose every record holds ADB (the
// frozen fixture's 29 records: rop N or Y).
const k30Projection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: adb, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/k30_adb.yaml, assumptions: k30_adb.yaml, reserve_method: pv_cash_flows}
`

// k30Rider is the seeded rider (the report's precondition, with a
// commission override mapped by code: a scalar mapping the loader takes,
// which every save must keep as it is).
const k30Rider = `riders:
  - name: ADB
    kind: accidental_death
    claim_rate: {table: riders/adb_q.csv}
    premium_per_1000: {table: riders/adb_prem_per_1000.csv}
    premium_mode: annual
    to_age: 70
    commission_pct_of_premium: {from_inforce: rop_flag, codes: {"N": 0.05, "Y": 0.08}, default: 0.06}
`

const (
	k30PremRow  = ".krider [data-row='premium_per_1000']"
	k30ClaimRow = ".krider [data-row='claim_rate']"
)

// k30Env is the model: the standard layout with every record holding ADB
// for its face, the base with the rider, and a second premium table (the
// fixture's at twice its rates) for a code mapped to a file.
func k30Env(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, k30Projection)
	lay := readText(t, filepath.Join(e.td, "inforce", "actuarigo_standard.yaml"))
	writeTo(t, filepath.Join(e.td, "inforce", "k30_adb.yaml"), lay+"  riders: {value: [ADB]}\n  rider_amounts: {column: face}\n")
	writeTo(t, filepath.Join(e.td, "k30_adb.yaml"), "format_version: 2\n\nextends: liability_assumptions.yaml\n"+k30Rider)
	// The run file's sensitivities: only the tests' own (addSens), none
	// over the fixture's other lines.
	writeTo(t, filepath.Join(e.td, "sensitivities.yaml"), "format_version: 2\n\nsensitivities:\n")
	var out []string
	for _, l := range strings.Split(readText(t, filepath.Join(e.td, "riders", "adb_prem_per_1000.csv")), "\n") {
		if a, v, ok := strings.Cut(l, ","); ok && !strings.HasPrefix(l, "#") && a != "attained_age" {
			out = append(out, a+","+doubled(t, v))
			continue
		}
		out = append(out, l)
	}
	writeTo(t, filepath.Join(e.td, "riders", "k30_prem_y.csv"), strings.Join(out, "\n"))
	return e
}

// doubled is a CSV cell's rate times two.
func doubled(t *testing.T, v string) string {
	t.Helper()
	x, err := yamlx.ParseFinite(strings.TrimSpace(v))
	if err != nil {
		t.Fatalf("the premium table's rate %q: %v", v, err)
	}
	return strconv.FormatFloat(2*x, 'f', -1, 64)
}

// k30Codes fills the open "Tables by …" dialog: each code's table or rate
// (a code the dialog does not list is added), any other code's (blank:
// none), then Use these.
func (e *env) k30Codes(codes [][2]string, other string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog [data-code-row]")`)
	var title string
	e.js(`document.querySelector("dialog h2, dialog .dhead, dialog header")?.textContent || ""`, &title)
	if !strings.Contains(title, "Tables by rop") {
		e.t.Errorf("the codes dialog: %q", title)
	}
	for _, c := range codes {
		if !e.act(`(() => {
			const code = ` + jsString(c[0]) + `, val = ` + jsString(c[1]) + `;
			let row = [...document.querySelectorAll("dialog [data-code-row]")].find((r) => r.querySelector("[data-code]").value === code);
			if (!row) {
				const rows = document.querySelectorAll("dialog [data-code-row]").length;
				document.querySelector("dialog [data-code-add]").click();
				row = document.querySelectorAll("dialog [data-code-row]")[rows];
				if (!row) return false;
				row.querySelector("[data-code]").value = code;
			}
			row.querySelector("[data-code-table]").value = val;
			return true;
		})()`) {
			e.t.Fatalf("no row for code %s", c[0])
		}
	}
	// Codes the case does not map are cleared (a row with no table is left out).
	e.js(`(() => { const want = new Set([`+jsStrings(codeNames(codes))+`]); for (const r of document.querySelectorAll("dialog [data-code-row]")) if (!want.has(r.querySelector("[data-code]").value)) r.querySelector("[data-code-table]").value = ""; document.querySelector("dialog [data-code-default]").value = `+jsString(other)+`; return true; })()`, nil)
	e.js(`(() => { [...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Use these").click(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog [data-code-row]")`)
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
}

func codeNames(codes [][2]string) []string {
	var out []string
	for _, c := range codes {
		out = append(out, c[0])
	}
	return out
}

// k30Case is one mapping: the row, the codes and any other code's value,
// the rule list the file must hold, and each code's flat control (the
// rider's key and value written for every policy).
type k30Case struct {
	name, row, key string
	codes          [][2]string
	other          string
	want           []string          // the rules, in order, under the key
	control        map[string]string // rop code ("" any other) -> the key's value
}

var k30Cases = []k30Case{
	{"premium values", k30PremRow, "premium_per_1000", [][2]string{{"N", "1.5"}, {"Y", "2.0"}}, "1.0",
		[]string{`{rop_flag: "N", value: {table: 1.5}}`, `{rop_flag: "Y", value: {table: 2}}`, `{value: {table: 1}}`},
		map[string]string{"N": "{table: 1.5}", "Y": "{table: 2}", "": "{table: 1}"}},
	{"premium tables", k30PremRow, "premium_per_1000", [][2]string{{"N", "riders/adb_prem_per_1000.csv"}, {"Y", "riders/k30_prem_y.csv"}}, "riders/adb_prem_per_1000.csv",
		[]string{`{rop_flag: "N", value: {table: riders/adb_prem_per_1000.csv}}`, `{rop_flag: "Y", value: {table: riders/k30_prem_y.csv}}`, `{value: {table: riders/adb_prem_per_1000.csv}}`},
		map[string]string{"N": "{table: riders/adb_prem_per_1000.csv}", "Y": "{table: riders/k30_prem_y.csv}", "": "{table: riders/adb_prem_per_1000.csv}"}},
	{"claim values", k30ClaimRow, "claim_rate", [][2]string{{"N", "0.0004"}, {"Y", "0.0006"}}, "0.0005",
		[]string{`{rop_flag: "N", value: {table: 0.0004}}`, `{rop_flag: "Y", value: {table: 0.0006}}`, `{value: {table: 0.0005}}`},
		map[string]string{"N": "{table: 0.0004}", "Y": "{table: 0.0006}", "": "{table: 0.0005}"}},
	// Y falls back to any other code's rate.
	{"premium fallback", k30PremRow, "premium_per_1000", [][2]string{{"N", "1.5"}}, "1.0",
		[]string{`{rop_flag: "N", value: {table: 1.5}}`, `{value: {table: 1}}`},
		map[string]string{"N": "{table: 1.5}", "Y": "{table: 1}", "": "{table: 1}"}},
}

// k30Original is the base rider's line for key, as seeded.
func k30Original(key string) string {
	for _, l := range strings.Split(k30Rider, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), key+":") {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// k30Unrelated are the rider's lines a case's save must keep as they are.
func k30Unrelated(key string) []string {
	var out []string
	for _, l := range strings.Split(k30Rider, "\n") {
		if l = strings.TrimSpace(l); l != "" && l != "riders:" && !strings.HasPrefix(l, key+":") {
			out = append(out, l)
		}
	}
	return out
}

// k30Run runs the line on file (its own projection naming file as the
// line's assumptions; no sensitivities; seriatim, the policies'
// summaries) and gives each policy's summary row.
func (e *env) k30Run(file string) map[string]map[string]string {
	e.t.Helper()
	dir := e.t.TempDir()
	rel, err := filepath.Rel(e.td, file)
	if err != nil {
		e.t.Fatal(err)
	}
	proj := filepath.Join(e.td, "k30_run_"+filepath.Base(dir)+".yaml")
	writeTo(e.t, proj, strings.Replace(k30Projection, "assumptions: k30_adb.yaml", "assumptions: "+rel, 1))
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Projection, o.Out, o.Lines, o.Sensitivities, o.Seriatim, o.PolicySummary = proj, filepath.Join(dir, "out"), "adb", "", true, true
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("run on %s: %v", filepath.Base(file), err)
	}
	return policyRows(e.t, filepath.Join(o.Out, "adb", "policy_summary.csv"))
}

// policyRows are a policy summary's rows by id, every column but those
// naming a file (their paths differ between the runs' files).
func policyRows(t *testing.T, path string) map[string]map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("%s: %v", path, err)
	}
	out := map[string]map[string]string{}
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			if !strings.Contains(h, "table") {
				m[h] = r[i]
			}
		}
		out[m["id"]] = m
	}
	return out
}

// k30Codes are the fixture's records' rop codes by id.
func k30RopCodes(t *testing.T, td string) map[string]string {
	t.Helper()
	f, err := os.Open(filepath.Join(td, "modelpoints.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, _ := csv.NewReader(f).ReadAll()
	out := map[string]string{}
	for _, r := range rows[1:] {
		out[r[0]] = r[11]
	}
	return out
}

// k30Compare runs the saved file and a flat control per code, and checks
// each policy's summary equals its code's control's, every column.
func (e *env) k30Compare(c k30Case, saved string) {
	e.t.Helper()
	got := e.k30Run(saved)
	codes := k30RopCodes(e.t, e.td)
	controls := map[string]map[string]map[string]string{}
	for code, v := range c.control {
		p := filepath.Join(e.td, "k30_control_"+strings.ReplaceAll(c.name, " ", "_")+"_"+code+".yaml")
		body := "format_version: 2\n\nextends: liability_assumptions.yaml\n" + strings.Replace(k30Rider, k30Original(c.key), c.key+": "+v, 1)
		writeTo(e.t, p, body)
		controls[code] = e.k30Run(p)
	}
	same, per := 0, map[string]int{}
	for id, row := range got {
		code := codes[id]
		ctl, ok := controls[code]
		if !ok {
			ctl = controls[""]
		}
		per[code]++
		want := ctl[id]
		var diff []string
		for k, v := range want {
			if row[k] != v {
				diff = append(diff, k+": "+row[k]+" want "+v)
			}
		}
		if len(diff) > 0 {
			e.t.Errorf("%s: policy %s (rop %s) differs from its control: %v", c.name, id, code, diff[:min(4, len(diff))])
			continue
		}
		same++
	}
	if len(got) != len(codes) || same != len(got) {
		e.t.Errorf("%s: %d of %d policies match their code's control (%d records)", c.name, same, len(got), len(codes))
	}
	// The controls differ where the codes do, so the comparison can fail.
	differ := 0
	for id, row := range controls["N"] {
		if other, ok := controls["Y"][id]; ok && other["pv_premiums"]+other["pv_death_benefits"] != row["pv_premiums"]+row["pv_death_benefits"] {
			differ++
		}
	}
	if c.control["N"] != c.control["Y"] && differ == 0 {
		e.t.Errorf("%s: the N and Y controls give the same results: the comparison cannot tell them apart", c.name)
	}
	e.t.Logf("%s: %d/%d policies equal their code's flat control %v; controls N and Y differ on %d policies", c.name, same, len(got), per, differ)
}

// k30Check is a saved file's checks: the rule list, every other line of
// the rider as it was, and the file loading.
func (e *env) k30Check(c k30Case, file string) string {
	e.t.Helper()
	saved := readText(e.t, file)
	// A sensitivity's file (sens/) holds its tables' paths from its own
	// folder.
	rebase := func(l string) string { return l }
	if filepath.Base(filepath.Dir(file)) == "sens" {
		rebase = func(l string) string { return strings.ReplaceAll(l, "riders/", "../riders/") }
	}
	at := strings.Index(saved, c.key+":")
	for _, r := range c.want {
		r = rebase(r)
		i := -1
		if at >= 0 {
			i = strings.Index(saved[at:], r)
		}
		if i < 0 {
			e.t.Errorf("%s: the file does not hold the rule %s under %s:\n%s", c.name, r, c.key, saved)
			break
		}
		at += i + len(r)
	}
	if n := strings.Count(saved, "rop_flag: \""); n != len(c.codes) {
		e.t.Errorf("%s: %d rules on rop_flag, want %d:\n%s", c.name, n, len(c.codes), saved)
	}
	if strings.Contains(saved, "codes: {\"N\": {table") || strings.Contains(saved, c.key+": {codes:") || strings.Contains(saved, c.key+": {from_inforce:") {
		e.t.Errorf("%s: the file holds the codes form:\n%s", c.name, saved)
	}
	for _, l := range k30Unrelated(c.key) {
		// (A sensitivity's file holds the change alone: the rest is the
		// product's, which the save leaves as it is. A claim rate's kind is
		// held with it.)
		if strings.Contains(saved, "change_by_name") && (strings.Contains(l, "name:") || strings.HasPrefix(l, "kind:")) {
			continue
		}
		if l = rebase(l); strings.Contains(saved, l) == strings.Contains(saved, "change_by_name") {
			e.t.Errorf("%s: the save lost, or copied, %q:\n%s", c.name, l, saved)
		}
	}
	if _, err := assumptions.LoadBasis(file); err != nil {
		e.t.Errorf("%s: the saved file does not load: %v", c.name, err)
	}
	return saved
}

// k30Reopened checks the field reopened from disk: varied by rop, each
// code's value shown.
func (e *env) k30Reopened(c k30Case) {
	e.t.Helper()
	var text string
	e.wait(`!!document.querySelector(` + jsString(c.row) + `)`)
	e.js(`(async () => { await new Promise((r) => setTimeout(r, 300)); const r = document.querySelector(`+jsString(c.row)+`); return r ? r.innerText + " " + [...r.querySelectorAll("input")].map((i) => i.value).join(" ") + " SEL " + [...r.querySelectorAll("select")].map((x) => x.value + "/" + x.getAttribute("aria-label")).join(" ") : ""; })()`, &text)
	for _, w := range append(codeVals(c), "rop") {
		if !strings.Contains(text, w) {
			e.t.Errorf("%s: reopened, the field does not show %q: %q", c.name, w, text)
		}
	}
	// A rule per code, in order, each on the column's field.
	var sel []string
	for _, x := range c.codes {
		sel = append(sel, x[0]+"/rop flag")
	}
	if want := "SEL " + strings.Join(sel, " "); !strings.HasSuffix(text, want) {
		e.t.Errorf("%s: reopened, the rules' codes are not %q: %q", c.name, want, text)
	}
	// The rider reads back (the loader reads the rule list), no error.
	e.wait(`(() => { const r = document.querySelector("[data-readback='rider']"); return !!r && !r.classList.contains("pending") && r.textContent.includes("ADB pays"); })()`)
	var rb struct {
		Text string
		Errs []string
	}
	e.js(`(() => { const r = document.querySelector("[data-readback='rider']"); return { Text: r.textContent, Errs: [...r.querySelectorAll(".errtext")].map((x) => x.textContent) }; })()`, &rb)
	if len(rb.Errs) > 0 {
		e.t.Errorf("%s: reopened, the rider's read-back has errors: %v", c.name, rb.Errs)
	}
	e.t.Logf("%s: reopened field %q; read-back %q", c.name, strings.Join(strings.Fields(text), " "), rb.Text)
}

func codeVals(c k30Case) []string {
	var out []string
	for _, x := range c.codes {
		v := strings.TrimSuffix(strings.TrimSuffix(x[1], ".0"), ".csv")
		out = append(out, filepath.Base(v))
	}
	return out
}

// TestK30RiderCodeMappingsProduct: each case on the product's page.
func TestK30RiderCodeMappingsProduct(t *testing.T) {
	for _, c := range k30Cases {
		t.Run(c.name, func(t *testing.T) {
			e := k30Env(t)
			file := filepath.Join(e.td, "k30_adb.yaml")
			route := "/product/adb/riders/0"
			e.open(route)
			e.srcPick(c.row, "inforce:rop")
			e.k30Codes(c.codes, c.other)
			e.saveSens("product " + c.name)
			e.k30Check(c, file)
			e.coldOpen(route)
			e.k30Reopened(c)
			// Save with no edit keeps the file byte for byte.
			before := readText(t, file)
			e.save()
			if after := readText(t, file); after != before {
				t.Errorf("%s: Save with no edit changed the file:\n%s", c.name, after)
			}
			e.k30Compare(c, file)
			e.noErrors(c.name)
		})
	}
}

// TestK30RiderCodeMappingsSensitivity: the report's sensitivity path, on a
// named sensitivity over the product: the mapping saved in the
// sensitivity's file, the base byte for byte, and the whole run (the base
// and the sensitivity) completing.
func TestK30RiderCodeMappingsSensitivity(t *testing.T) {
	for _, c := range []k30Case{k30Cases[0], k30Cases[2]} {
		t.Run(c.name, func(t *testing.T) {
			e := k30Env(t)
			base := filepath.Join(e.td, "k30_adb.yaml")
			was := readText(t, base)
			file := e.sensFile("k30_sens", "k30_adb.yaml")
			e.openSens("k30_sens", "adb", file, "riders/0")
			e.srcPick(c.row, "inforce:rop")
			e.k30Codes(c.codes, c.other)
			e.saveSens("sensitivity " + c.name)
			e.k30Check(c, file)
			if now := readText(t, base); now != was {
				t.Errorf("%s: the sensitivity's save changed the base:\n%s", c.name, now)
			}
			e.coldOpen(sensRoute("k30_sens", "adb", "riders/0"))
			e.k30Reopened(c)
			// The run file names the sensitivity: the whole run completes,
			// the base's results and the sensitivity's.
			run := filepath.Join(e.td, "e2e_run.yaml")
			rf, err := runner.LoadRunFile(run)
			if err != nil {
				t.Fatal(err)
			}
			o := rf.Options(run)
			o.Out, o.Lines = filepath.Join(t.TempDir(), "out"), "adb"
			if err := runner.Run(context.Background(), o); err != nil {
				t.Fatalf("%s: the run with the sensitivity stops: %v", c.name, err)
			}
			for _, p := range []string{filepath.Join(o.Out, "adb", "aggregate_summary.csv"), filepath.Join(o.Out, "sensitivities", "k30_sens", "adb", "aggregate_summary.csv")} {
				if _, err := os.Stat(p); err != nil {
					t.Errorf("%s: no %s: %v", c.name, p, err)
				}
			}
			e.k30Compare(c, file)
			e.noErrors(c.name)
		})
	}
}

// TestK30RiderCodesFormRefused: a save sending the codes form (the page
// before ACT-159, or a direct submission) on a product's and a
// sensitivity's rider rate is refused: Not saved, the field named, every
// file byte for byte, the draft still unsaved for a retry; the retry
// through the page's own dialog saves.
func TestK30RiderCodesFormRefused(t *testing.T) {
	for _, sens := range []bool{false, true} {
		name := map[bool]string{false: "product", true: "sensitivity"}[sens]
		t.Run(name, func(t *testing.T) {
			e := k30Env(t)
			base := filepath.Join(e.td, "k30_adb.yaml")
			file, route := base, "/product/adb/riders/0"
			if sens {
				file = e.sensFile("k30_sens", "k30_adb.yaml")
				e.openSens("k30_sens", "adb", file, "riders/0")
				route = sensRoute("k30_sens", "adb", "riders/0")
			} else {
				e.open(route)
			}
			snap := map[string]string{}
			for _, p := range []string{base, file, filepath.Join(e.td, "sensitivities.yaml"), filepath.Join(e.td, "e2e_projection.yaml")} {
				if b, err := os.ReadFile(p); err == nil {
					snap[p] = string(b)
				}
			}
			c := k30Cases[0]
			e.srcPick(c.row, "inforce:rop")
			e.k30Codes(c.codes, c.other)
			// The request rewritten to the codes form the loader refuses.
			e.js(`(() => {
				const f = window.fetch;
				window.__k30Once = true;
				window.fetch = function (url, init) {
					if (window.__k30Once && url === "/api/doc" && init && init.method === "POST") {
						window.__k30Once = false;
						const req = JSON.parse(init.body);
						for (const it of (req.values && req.values.riders) || []) {
							if (Array.isArray(it.premium_per_1000) && it.premium_per_1000.length > 1)
								it.premium_per_1000 = [{ when: {}, raw: { from_inforce: "rop_flag", codes: { N: { table: 1.5 }, Y: { table: 2 } }, default: { table: 1 } } }];
						}
						init = { ...init, body: JSON.stringify(req) };
					}
					return f.call(this, url, init);
				};
				return true;
			})()`, nil)
			var saved bool
			e.js(saveClick, &saved)
			if saved {
				t.Fatalf("%s: the codes form was saved", name)
			}
			var said string
			e.js(`[...document.querySelectorAll("#banners .banner, .errtext")].map((b) => b.textContent).join(" | ")`, &said)
			if !strings.Contains(said, "Not saved") || !strings.Contains(said, "Rate per 1,000") || strings.Contains(said, "premium_per_1000") {
				t.Errorf("%s: the refusal does not say Not saved at Rate per 1,000, in labels: %q", name, said)
			}
			t.Logf("%s: refused: %q", name, strings.Trim(said, " |"))
			for p, was := range snap {
				if now, _ := os.ReadFile(p); string(now) != was {
					t.Errorf("%s: %s changed:\n%s", name, filepath.Base(p), now)
				}
			}
			if e.has("#unsaved.hidden") {
				t.Errorf("%s: the draft is not kept unsaved after the refusal", name)
			}
			// The retry, the page's own form.
			e.saveSens(name + " retry")
			e.k30Check(c, file)
			e.coldOpen(route)
			e.k30Reopened(c)
		})
	}
}

// TestK30RepairsCodesFile: a file a 0.3.0 page wrote (the codes form on
// Rate per 1,000) shows its codes on the page; Edit codes, Use these and
// Save write the rule list, and the file loads and runs.
func TestK30RepairsCodesFile(t *testing.T) {
	e := k30Env(t)
	file := filepath.Join(e.td, "k30_adb.yaml")
	broken := strings.Replace(readText(t, file), k30Original("premium_per_1000"),
		`premium_per_1000: {from_inforce: rop_flag, codes: {"N": {table: 1.5}, "Y": {table: 2}}, default: {table: 1}}`, 1)
	writeTo(t, file, broken)
	if _, err := assumptions.LoadBasis(file); err == nil {
		t.Fatal("the 0.3.0 file loads: the fixture no longer shows the defect")
	}
	e.open("/product/adb/riders/0")
	e.wait(`!!document.querySelector(` + jsString(k30PremRow+" .src") + `)`)
	var shown string
	e.js(`(() => { const r = document.querySelector(`+jsString(k30PremRow)+`); return r.querySelector(".src").textContent + " " + [...r.querySelectorAll("input")].map((i) => i.value).join(" ") + " " + r.innerText; })()`, &shown)
	if !strings.Contains(shown, "In-force") || !strings.Contains(shown, "rop") {
		t.Errorf("the file's codes: the field shows %q, not In-force on the rop column", shown)
	}
	// In-force › rop again opens the file's codes in the dialog.
	e.srcPick(k30PremRow, "inforce:rop")
	e.wait(`!!document.querySelector("dialog [data-code-row]")`)
	var got struct {
		Codes map[string]string
		Other string
	}
	e.js(`(() => ({ Codes: Object.fromEntries([...document.querySelectorAll("dialog [data-code-row]")].map((r) => [r.querySelector("[data-code]").value, r.querySelector("[data-code-table]").value])),
		Other: document.querySelector("dialog [data-code-default]").value }))()`, &got)
	if got.Codes["N"] != "1.5" || got.Codes["Y"] != "2" || got.Other != "1" {
		t.Errorf("the file's codes in the dialog: %+v", got)
	}
	e.k30Codes([][2]string{{"N", "1.5"}, {"Y", "2"}}, "1")
	e.saveSens("repair")
	e.k30Check(k30Cases[0], file)
	e.k30Compare(k30Cases[0], file)
}
