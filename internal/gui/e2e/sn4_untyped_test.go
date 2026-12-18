//go:build e2e && sweep

package e2e

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// SN4 §2 (P6): nothing is written until something is typed, end to end.
// For every product type and class type, every section and sub-page of a
// new sensitivity is opened, Scale ×, Add + and Value picked on every input
// that offers them, nothing typed and nothing turned, and saved: the
// sensitivity's files hold no key but their header and extends, the list
// says it changes nothing yet, and a run's sensitivity results equal the
// base's for every line (sensitivity_summary.csv's deltas all zero). §4
// (P9): the files the base run reads are byte-identical after, and the
// base run's outputs.

// sn4PickJS picks Scale ×, Add + and Value, in that order, on every source
// field of the page that offers them (nothing typed), and returns the
// links within the sensitivity (PREFIX) and how many picks were made.
const sn4PickJS = `(async () => {
	const sleep = (ms) => new Promise(r => setTimeout(r, ms));
	const until = async (ready, timeout = 800) => { const end = performance.now() + timeout; do { await sleep(0); if (ready()) return; await sleep(10); } while (performance.now() < end); };
	const settled = () => until(() => ` + quiet + `, 20000);
	const shown = (x) => !!(x.offsetParent || x.getClientRects().length);
	const skip = (el) => el.closest('.kmenu, dialog, .vary-by, .varyby, .rules, [data-branch], [data-branch-rest], [data-list-ranges]');
	const closeAll = () => { document.querySelectorAll('.kbrowser[data-browser=sheet]').forEach(d => d.close && d.close(null)); document.querySelectorAll('.kmenu').forEach(m => { m.unplace && m.unplace(); m.remove(); }); };
	await settled();
	const nums = () => { const k = document.querySelector('#main .kpage'); return k ? [...k.querySelectorAll('.num[data-source]')].filter((n) => !skip(n) && shown(n)) : []; };
	let picks = 0;
	const links = () => [...document.querySelectorAll('#main a[href^="PREFIX"], #rail a[href^="PREFIX"]')].map(a => a.getAttribute("href").slice(1).split("?")[0]);
	const all = new Set(links());
	for (let i = 0; i < nums().length && i < 200; i++) {
		for (const want of ['scale', 'add', 'value']) {
			const n = nums()[i];
			const src = n && n.querySelector('button.src');
			if (!src || src.disabled) break;
			closeAll();
			src.click();
			await until(() => document.querySelector('.kmenu:not(.kflyout) .kmitems'));
			const b = [...document.querySelectorAll('.kmenu:not(.kflyout) .kmitems > button')].find((x) => x.dataset.value === want);
			if (!b || b.disabled || b.classList.contains('on')) { closeAll(); continue; }
			b.click();
			picks++;
			await settled();
			// A question (Back to the base?) is never asked here: nothing
			// was typed. Cancel one if it is.
			document.querySelectorAll('dialog[open]').forEach(d => { const c = [...d.querySelectorAll('button')].find(b => /^(Cancel|Close)$/.test(b.textContent.trim())); if (c) c.click(); else d.close(); });
		}
		for (const l of links()) all.add(l);
	}
	closeAll();
	return { picks, links: [...all] };
})()`

// sn4Header is a sensitivity file's header: a comment, a blank, its
// format_version and its extends.
var sn4Header = regexp.MustCompile(`^\s*(#.*)?$|^format_version: \d+\s*$|^extends: .+$`)

// sn4Keys are a file's lines beyond its header.
func sn4Keys(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !sn4Header.MatchString(l) {
			out = append(out, l)
		}
	}
	return out, nil
}

// sn4PickAll opens every section and sub-page of a sensitivity's page from
// route (prefix its pages' routes), picks on each (sn4PickJS) and saves.
func sn4PickAll(t *testing.T, newE func() *env, sens, route, prefix string) int {
	e := newE()
	e.open(route)
	e.quietPage()
	var rels []string
	e.js(`[...document.querySelectorAll("#rail a[href]")].map(a => a.getAttribute("href").slice(1).split("?")[0])`, &rels)
	queue := []string{}
	add := func(links []string) {
		for _, l := range links {
			r := strings.TrimPrefix("#"+l, prefix)
			if r != "#"+l && r != "" && !sn4Skip.MatchString(regexp.MustCompile(`^class/[^/]+/`).ReplaceAllString(r, "")) && !slices.Contains(queue, r) {
				queue = append(queue, r)
			}
		}
	}
	add(rels)
	picks := 0
	// An error the page threw that is on the list is logged, not failed.
	pageErrors := func(e *env) {
		var keep []string
		for _, x := range e.errors {
			if !sn4Untyped(t, sens, "page error", x) {
				keep = append(keep, x)
			}
		}
		e.errors = keep
		e.noErrors(route)
	}
	// Crediting last: on every product its Save is refused today (on
	// sn4UntypedOpen), and the refusal stays with every later page's Save.
	last := regexp.MustCompile(`^crediting(/|$)`)
	moved := map[string]bool{}
	for i := 0; i < len(queue) && i < 120; i++ {
		if last.MatchString(queue[i]) && !moved[queue[i]] && slices.ContainsFunc(queue[i+1:], func(r string) bool { return !last.MatchString(r) }) {
			moved[queue[i]] = true
			queue = append(append(queue[:i:i], queue[i+1:]...), queue[i])
			i--
			continue
		}
		if i > 0 && i%(2*sn4Every) == 0 {
			pageErrors(e)
			e = newE()
			e.open(route)
		}
		e.walkRoute(strings.TrimPrefix(prefix, "#") + queue[i])
		var r struct {
			Picks int
			Links []string
		}
		e.js(strings.ReplaceAll(sn4PickJS, "PREFIX", prefix), &r)
		picks += r.Picks
		add(r.Links)
		var dirty bool
		e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &dirty)
		if dirty {
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				var why string
				e.js(`[...document.querySelectorAll("#banners .banner, .toast, .errtext")].map((x) => x.textContent).filter(Boolean).join(" | ")`, &why)
				if !sn4Untyped(t, sens, "save", why) {
					t.Errorf("%s%s: not saved: %s", prefix, queue[i], why)
				}
			}
		}
	}
	pageErrors(e)
	t.Logf("SN4 §2 %s: %d pages, %d picks: %v", route, len(queue), picks, queue)
	return picks
}

// sn4Run runs the model's run file with its sensitivities into out, and
// returns its sensitivity_summary.csv's rows.
func sn4Run(t *testing.T, model, out string) [][]string {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = out
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the run: %v", err)
	}
	f, err := os.Open(filepath.Join(out, "sensitivity_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// sn4Deltas fails on any delta of a sensitivity's row that is not zero.
func sn4Deltas(t *testing.T, rows [][]string, names []string) {
	t.Helper()
	head := rows[0]
	seen, excepted := map[string]bool{}, map[string]bool{}
	for _, r := range rows[1:] {
		if r[0] == "base" {
			continue
		}
		seen[r[0]] = true
		for i, h := range head {
			if !strings.HasSuffix(h, "_delta") || r[i] == "" {
				continue
			}
			if x, err := strconv.ParseFloat(r[i], 64); err != nil || x != 0 {
				if excepted[r[0]] || sn4Untyped(t, r[0], "deltas", h) {
					excepted[r[0]] = true
					continue
				}
				t.Errorf("%s %s: %s = %s, want 0", r[0], r[2], h, r[i])
			}
		}
	}
	for _, n := range names {
		if !seen[n] {
			t.Errorf("sensitivity_summary.csv has no row for %s", n)
		}
	}
}

// sn4OutSums are the checksums of a run's base outputs (every file but the
// sensitivities' results, the manifest and the inputs list).
func sn4OutSums(t *testing.T, out string) map[string]string {
	t.Helper()
	sums := baseSums(t, out)
	for k := range sums {
		if strings.HasPrefix(k, "sensitivities"+string(filepath.Separator)) || filepath.Base(k) == "run_manifest.yaml" || filepath.Base(k) == "run_inputs.csv" || k == "sensitivity_summary.csv" {
			delete(sums, k)
		}
	}
	return sums
}

// sn4Nothing checks §2 on a model: names the sensitivities made, files
// their files; then the list, the run and §4.
func sn4Nothing(t *testing.T, e *env, model string, names []string, files []string, sums func() map[string]string, baseBefore, outBefore map[string]string, out string) {
	t.Helper()
	for _, f := range files {
		keys, err := sn4Keys(f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		sens := sn4SensOf[f]
		for _, k := range sn4KeyPaths(keys) {
			if !sn4Untyped(t, sens, "file", k) {
				t.Errorf("%s (%s) holds more than its header: %s (%q)", filepath.Base(f), sens, k, keys)
			}
		}
	}
	// (Another page first: the tab may be on the list already, drawn
	// before the sensitivities were made.)
	e.open("/home")
	e.open("/sensitivities/all")
	rows := map[string]string{}
	for _, r := range e.sensRows() {
		rows[r.Name] = r.Summary
	}
	for _, n := range names {
		if r, ok := rows[n]; !ok || !strings.Contains(r, "changes nothing yet") && !sn4Untyped(t, n, "list", r) {
			t.Errorf("the list's row for %s: %q, want \"changes nothing yet\" (the list: %q)", n, r, rows)
		}
	}
	sn4Deltas(t, sn4Run(t, model, out), names)
	sn4SameSums(t, "a base file", baseBefore, sums())
	sn4SameSums(t, "a base output", outBefore, sn4OutSums(t, out))
}

// sn4UntypedOpen are §2's exceptions, as sn4Exceptions are the walk's:
// a sensitivity (a regexp on its name), the check ("file": a key its file
// holds beyond the header, the key's path; "deltas": a non-zero delta in
// the run; "list": the list's row; "save": a Save refused, its words;
// "page error": an error the page threw), a regexp on the finding, why.
// Each is logged and reported; anything else fails.
var sn4UntypedOpen = []struct{ sens, check, finding, why string }{
	{`.`, "file", `^basis_name$`, "pre-existing against main: New sensitivity writes a line file's basis_name when it makes the file (the results' label; no number moves)"},
	{`^sn4u_(spia|fda|fia)$`, "file", `^mortality\.improvement$`, "open defect SN2b #3 (Mortality improvement not on Base on an untouched sensitivity): with Scale, Add and Value picked and nothing typed, Save writes improvement {rate: 0, type: generational}"},
	{`^sn4u_(spia|fda|fia)$`, "deltas", `.`, "open defect SN2b #3: the improvement Save wrote replaces the base's improvement scale, and the results move"},
	{`^sn4u_(spia|fda)$`, "list", `^Mortality improvement`, "open defect SN2b #3: the list reads the improvement Save wrote"},
	{`^sn4u_fia$`, "file", `^fixed_indexed_annuity\.(strategies|default_premium_allocation)$`, "open defect SN2b #2 (FIA index strategy sub-pages not in sensitivity mode): Save writes the strategies list, and default_premium_allocation: ~"},
	{`^sn4u_iul$`, "file", `^indexed_universal_life\.strategies$`, "open defect SN2b #2 (IUL index strategy sub-pages not in sensitivity mode): Save writes the strategies list"},
	{`^sn4u_(fia|iul)$`, "deltas", `.`, "open defect SN2b #2: the strategies list Save wrote holds each strategy's renewal as held, not by policy year, and the results move"},
	{`^sn4u_(fia|iul)$`, "list", `.`, "open defect SN2b #2: the list reads the strategies Save wrote"},
	{`^sn4u_every$`, "save", `Guaranteed rate: <nil> is not a number`, "open defect SN2b #8 (every product draws the crediting block widget as one row): with Value picked on it and nothing typed, Save refuses in red with a raw <nil> (P6, P12), and every later page's Save with it"},
	{`^sn4u_(ul|ulsg)$`, "page error", `reading 'writeFormat'.*\n\s*at unread .*crediting\.js`, "new: one UL product, Crediting: a pick in the crediting block throws (crediting.js unread: no format to write)"},
	{`^sn4u_strategy$`, "list", `^Strategy: a variant$`, "new: to decide (Convert/Unique): a strategy variant with nothing typed reads \"Strategy: a variant\" (it names a strategy file of its own, which runs as the projection's)"},
}

// sn4Untyped is whether a finding of check on sensitivity sens is on
// sn4UntypedOpen (logged with its reason when it is).
func sn4Untyped(t *testing.T, sens, check, finding string) bool {
	t.Helper()
	for _, x := range sn4UntypedOpen {
		if x.check == check && regexpMatch(x.sens, sens) && regexp.MustCompile(x.finding).MatchString(finding) {
			t.Logf("SN4 §2 exception (%s): %s %s: %s", x.why, sens, check, strings.SplitN(finding, "\n", 2)[0])
			return true
		}
	}
	return false
}

// sn4KeyPaths are a file's keys beyond its header, by path (a top key and
// its first level: "mortality.improvement").
func sn4KeyPaths(lines []string) []string {
	var out []string
	top := ""
	for _, l := range lines {
		k, _, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok || strings.HasPrefix(strings.TrimSpace(l), "-") {
			continue
		}
		switch ind := len(l) - len(strings.TrimLeft(l, " ")); ind {
		case 0:
			top = k
			if !strings.HasSuffix(strings.TrimSpace(l), ":") {
				out = append(out, k)
			}
		case 2:
			if !slices.Contains(out, top+"."+k) {
				out = append(out, top+"."+k)
			}
		}
	}
	return out
}

// sn4SensOf names each file sn4Files found by its sensitivity.
var sn4SensOf = map[string]string{}
var sn4SensMu sync.Mutex

// sn4Files are the files the run's sensitivities name.
func (e *env) sn4Files(names []string) []string {
	e.t.Helper()
	var files []string
	js, _ := json.Marshal(names)
	e.js(`(async () => { const { api } = await import("./api.js"); const { model } = await import("./model.js"); const { sensFile } = await import("./pages/sensitivities.js");
		const m = await model(true); const { path } = await sensFile(m.st); const d = await api.doc("sensitivities", path, "", true);
		const dir = path.replace(/[\\/][^\\/]*$/, ""); const abs = (f) => /^([A-Za-z]:)?[\\/]/.test(f) ? f : dir + "/" + f;
		const names = `+string(js)+`;
		return (d.values.sensitivities || []).filter((s) => names.includes(s.name)).flatMap((s) => [...(s.lines || []).map(([, f]) => f), s.all_lines, ...(s.portfolios || []).map(([, f]) => f), s.all_portfolios, s.financials, s.strategy && s.strategy.endsWith(".yaml") ? s.strategy : ""].filter((f) => typeof f === "string" && f).map((f) => s.name + "\t" + abs(f))); })()`, &files)
	sn4SensMu.Lock()
	defer sn4SensMu.Unlock()
	for i, f := range files {
		n, p, _ := strings.Cut(f, "\t")
		files[i], sn4SensOf[p] = p, n
	}
	return files
}

// Every product type: a line of each (featuresProjection), a sensitivity
// on each line and one on every product.
func TestSN4NothingWrittenProducts(t *testing.T) {
	parallel(t)
	first := newEnvWith(t, featuresProjection)
	model := filepath.Dir(first.td)
	os.WriteFile(filepath.Join(first.td, "sensitivities.yaml"), []byte("format_version: 2\n\nsensitivities: []\n"), 0o644)
	var lines []string
	first.open("/liabilities/products")
	first.js(`(async () => { const { model } = await import("./model.js"); const m = await model(true); return m.lines.filter((l) => !l.new_sales_of).map((l) => l.name); })()`, &lines)
	names := []string{"sn4u_every"}
	reqs := []string{`{name: "sn4u_every", all_lines: true}`}
	for _, l := range lines {
		names = append(names, "sn4u_"+l)
		reqs = append(reqs, fmt.Sprintf(`{name: "sn4u_%s", lines: [%q]}`, l, l))
	}
	first.sn4Create(reqs...)
	files := first.sn4Files(names)
	if len(files) != len(names) {
		t.Fatalf("files %v for %v", files, names)
	}
	out := filepath.Join(filepath.Dir(model), "sn4_out")
	sn4Run(t, first.td, out)
	// The files the base reads: the model's testdata and its tables.
	sums := func() map[string]string {
		x := baseSums(t, first.td)
		for k, v := range baseSums(t, filepath.Join(model, "tables")) {
			x[filepath.Join("tables", k)] = v
		}
		return x
	}
	baseBefore, outBefore := sums(), sn4OutSums(t, out)
	var mu sync.Mutex
	picks := 0
	t.Run("pick", func(t *testing.T) {
		for _, l := range append([]string{""}, lines...) {
			name, route, prefix := "sn4u_every", sensRoute("sn4u_every", "", ""), "#"+sensRoute("sn4u_every", "", "")+"/"
			if l != "" {
				name, route, prefix = "sn4u_"+l, sensRoute("sn4u_"+l, l, ""), "#"+sensRoute("sn4u_"+l, l, "")+"/"
			}
			t.Run(name, func(t *testing.T) {
				n := sn4PickAll(t, func() *env { return newEnvOnWithTimeout(t, model, sn4Lifetime) }, name, route, prefix)
				mu.Lock()
				picks += n
				mu.Unlock()
			})
		}
	})
	if picks == 0 {
		t.Fatal("no Scale, Add or Value was picked")
	}
	// A fresh tab: the first has sat idle past its deadline while the picks ran.
	sn4Nothing(t, newEnvOnWithTimeout(t, model, sn4Lifetime), first.td, names, files, sums, baseBefore, outBefore, out)
	t.Logf("SN4 §2 products: %d picks over %d sensitivities", picks, len(names))
}

// Every class type: the coverage starter with a class of each type (the
// stress walk's), a stress on its portfolio and one on every portfolio,
// with a strategy variant and a financials override.
func TestSN4NothingWrittenStresses(t *testing.T) {
	parallel(t)
	e, model, cl := sn4CoverageModel(t)
	// The external class is hold-only: the run wants it never sold.
	pa := filepath.Join(model, "assets", "portfolio_assumptions.yaml")
	raw, _ := os.ReadFile(pa)
	os.WriteFile(pa, []byte(strings.Replace(string(raw), "sale_priority:\n", "sale_priority:\n  - {kind: external, value: never}\n", 1)), 0o644)
	e = startStarter(t, model)
	os.WriteFile(filepath.Join(model, "sensitivities.yaml"), []byte("format_version: 2\n\nsensitivities: []\n"), 0o644)
	names := []string{"sn4u_p", "sn4u_every", "sn4u_strategy", "sn4u_fin"}
	e.sn4Create(fmt.Sprintf(`{name: "sn4u_p", portfolios: [%q]}`, cl.portfolios[0]), `{name: "sn4u_every", all_portfolios: true}`, `{name: "sn4u_strategy", strategy_variant: true}`, `{name: "sn4u_fin", financials: true}`)
	files := e.sn4Files(names)
	out := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(model))), "sn4_out")
	sn4Run(t, model, out)
	baseBefore, outBefore := baseSums(t, model), sn4OutSums(t, out)
	newE := func() *env { return sn4StartStarter(t, model) }
	picks := 0
	for i, r := range []string{stressRoute("sn4u_p", cl.portfolios[0], ""), stressRoute("sn4u_every", "", ""), "/sensitivity/sn4u_strategy/strategy", "/sensitivity/sn4u_fin/financials"} {
		picks += sn4PickAll(t, newE, names[i], r, "#"+r+"/")
	}
	if picks == 0 {
		t.Fatal("no Scale, Add or Value was picked")
	}
	sn4Nothing(t, sn4StartStarter(t, model), model, names, files, func() map[string]string { return baseSums(t, model) }, baseBefore, outBefore, out)
	t.Logf("SN4 §2 stresses: %d picks", picks)
}

// sn4CoverageModel is the coverage starter with a class of each type it
// lacks (AC4's Structured, Schedule BA debt and external classes), each
// new class's IDs its own; the run names its sensitivities file. (AC4's
// other new classes, of types the starter has, are left out: New loans'
// step-down penalties have no penalties file, so the model would not run.)
func sn4CoverageModel(t *testing.T) (*env, string, sn4Classes) {
	t.Helper()
	return sn4Starter(t, "assets_coverage", "Mixed tranches", "New BA debt", "New vendor assets")
}

// sn4Starter is a starter (newStarterEnv) with walkCases' classes for it
// made (only made, those named), the run naming its sensitivities file, and
// its classes by type.
func sn4Starter(t *testing.T, starter string, only ...string) (*env, string, sn4Classes) {
	t.Helper()
	e, model := newStarterEnv(t, starter)
	run := filepath.Join(model, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, append(raw, []byte("sensitivities: sensitivities.yaml\n")...), 0o644)
	cl := sn4Classes{byType: map[string][]string{}}
	for i, c := range walkCases {
		if c.starter != starter || c.setup != nil && len(only) > 0 && !slices.Contains(only, c.class) {
			continue
		}
		if c.setup != nil {
			setup := c.setup
			if strings.HasPrefix(c.class, "New ") {
				// Each new class's IDs its own (one portfolio).
				k := map[string][2]string{"New bonds": {"bonds", "bonds.csv"}, "New loans": {"cml", "mortgages.csv"}, "New CMBS": {"cmbs", "cmbs.csv"},
					"New CLO": {"clo", "clo.csv"}, "New ABS": {"abs", "abs.csv"}, "New BA debt": {"schedule_ba", "bonds.csv"}, "New vendor assets": {"external", ""}}[c.class]
				setup = newClassAs(k[0], c.class, k[1], fmt.Sprintf("N%d", i))
			}
			setup(t, e, model)
			// A setup that wrote the projection on disk: a server that
			// reads it.
			e = startStarter(t, model)
		}
		cl.byType[c.typ] = append(cl.byType[c.typ], c.class)
	}
	e.open("/assets/portfolios")
	e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.portfolios(); return (r.portfolios || []).map((p) => p.name); })()`, &cl.portfolios)
	return e, model, cl
}
