//go:build e2e && sweep

package e2e

// The sweep of Varies by… › More than one field… (app walk findings 147
// and 30): every input of every fixture line (walkProjection: every product
// type and list item kind) and of a sensitivity over each, on every page
// either has, that offers More than one field…: chosen, the rules editor
// opens and nothing is pending; Save then leaves every file of the model
// as it was. On a sample of them (each kind of input the fix reaches), three
// rules over two fields are entered, saved, reopened and put back through
// the page (moreRestore). MORE_REPORT names a file for the counts,
// MORE_LINES a few lines only.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/goccy/go-yaml"
)

// moreSweepJS probes each field of the page not in SEEN (keys: the field's
// name and its count among fields of that name): Varies by…, then More
// than one field…, the editor left open. Each probe says whether the
// field offers it, whether a rules editor opened and whether the page had
// changes to save after it.
const moreSweepJS = `(async () => {
	const seen = new Set(SEEN);
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const until = async (f, ms = 1500) => { const end = Date.now() + ms; for (;;) { const x = f(); if (x || Date.now() > end) return x; await sleep(20); } };
	const closeAll = () => document.querySelectorAll(".kmenu").forEach((m) => { m.unplace && m.unplace(); m.remove(); });
	const skip = (el) => el.closest(".kmenu, dialog, .vary-by, .varyby, .rules, .varies, [data-branch], [data-branch-rest], [data-list-ranges]");
	const label = (el) => { const r = el.closest(".row, .field, .krow"); const l = r && r.querySelector(".lbl > span, .lbl, .label .fname, .label"); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 60); };
	const fields = [...document.querySelectorAll("#main .num[data-source]")].filter((n) => !skip(n));
	const count = {};
	const keyed = fields.map((n) => { const k = (n.dataset.field || label(n)) + ""; count[k] = (count[k] || 0) + 1; return { n, key: k + "#" + count[k], label: label(n) }; });
	const out = [];
	for (const { n, key, label: lb } of keyed) {
		if (seen.has(key)) continue;
		if (!n.isConnected) continue; // drawn over by an editor opened above: the next pass
		const src = n.querySelector(".src");
		if (!src || src.tagName !== "BUTTON" || src.disabled) { out.push({ key, label: lb, offers: false }); continue; }
		closeAll();
		src.click();
		const vb = await until(() => [...document.querySelectorAll(".kmenu:not(.kflyout) button")].find((b) => b.dataset.value === "more:Varies by…"), 600);
		if (!vb || vb.disabled || vb.classList.contains("on")) { closeAll(); out.push({ key, label: lb, offers: false, why: vb ? (vb.disabled ? "disabled" : "varied") : "no Varies by" }); continue; }
		const before = new Set(document.querySelectorAll("#main .varies"));
		const dirty0 = !document.getElementById("unsaved").classList.contains("hidden");
		vb.click();
		const more = await until(() => document.querySelector(".kmenu[data-menu=varies-by] button[data-value=more]"));
		if (!more || more.disabled) { closeAll(); out.push({ key, label: lb, offers: false, why: "no More than one field" }); continue; }
		const h0 = location.hash;
		more.click();
		await until(() => [...document.querySelectorAll("#main .varies")].some((v) => !before.has(v)), 1500);
		await sleep(60);
		const fresh = [...document.querySelectorAll("#main .varies")].filter((v) => !before.has(v)).length;
		out.push({ key, label: lb, offers: true, editors: fresh, unsaved: !dirty0 && !document.getElementById("unsaved").classList.contains("hidden"), moved: location.hash !== h0 });
		closeAll();
		if (location.hash !== h0) break;
	}
	return out;
})()`

type moreProbe struct {
	Key, Label, Why string
	Offers          bool
	Editors         int
	Unsaved, Moved  bool
}

// moreSweepRulesJS finds the field KEY on the page and chooses More than
// one field… on it (moreJS's FIELD).
const moreFieldByKey = `(() => {
	const skip = (el) => el.closest(".kmenu, dialog, .vary-by, .varyby, .rules, .varies, [data-branch], [data-branch-rest], [data-list-ranges]");
	const label = (el) => { const r = el.closest(".row, .field, .krow"); const l = r && r.querySelector(".lbl > span, .lbl, .label .fname, .label"); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 60); };
	const count = {};
	for (const n of [...document.querySelectorAll("#main .num[data-source]")].filter((n) => !skip(n))) {
		const k = (n.dataset.field || label(n)) + "";
		count[k] = (count[k] || 0) + 1;
		if (k + "#" + count[k] === KEY) return n;
	}
	return null;
})()`

// moreSweepLine is what one line's walk found.
type moreSweepLine struct {
	offered, opened, identical, notOpened, pending, written []string
	hung                                                    []string // a step that did not answer in time
	candidates                                              []moreCandidate
}

type moreCandidate struct{ route, key, label, kind, sel string }

// moreSkip are the pages not walked: the in-force file and new sales
// (each its own page and save), a field's table page (its cells).
var moreSkip = regexp.MustCompile(`^policies/(inforce|new_sales)|(^|/)table:|/table$`)

func TestMoreThanOneFieldSweep(t *testing.T) {
	parallel(t)
	probe := newEnvWith(t, walkProjection)
	var lines []string
	probe.open("/liabilities/products")
	probe.js(`(async () => { const { model } = await import("./model.js"); const m = await model(true); return m.lines.filter((l) => !l.new_sales_of).map((l) => l.name); })()`, &lines)
	// MORE_LINES: a few lines only (comma-separated), to look at one.
	if only := os.Getenv("MORE_LINES"); only != "" {
		lines = slices.DeleteFunc(lines, func(l string) bool { return !slices.Contains(strings.Split(only, ","), l) })
	}
	var mu sync.Mutex
	found := map[string]*moreSweepLine{}
	t.Run("walk", func(t *testing.T) {
		for _, line := range lines {
			t.Run(line, func(t *testing.T) {
				// A model of its own: its saves and checks are this line's only.
				e := newEnvSetUpFor(t, walkProjection, nil, nil, 40*time.Minute)
				sens := "more_" + line
				e.sn4Create(fmt.Sprintf(`{name: %q, lines: [%q]}`, sens, line))
				r := e.moreSweepLine(line, sens)
				mu.Lock()
				found[line] = r
				mu.Unlock()
			})
		}
	})
	// The counts, and each input that falls short.
	var offered, opened, identical int
	var short []string
	for _, l := range slices.Sorted(maps.Keys(found)) {
		r := found[l]
		offered += len(r.offered)
		opened += len(r.opened)
		identical += len(r.identical)
		for _, x := range r.notOpened {
			short = append(short, l+": no rules editor: "+x)
		}
		for _, x := range r.pending {
			short = append(short, l+": changes to save after More than one field…: "+x)
		}
		for _, x := range r.written {
			short = append(short, l+": Save wrote: "+x)
		}
		for _, x := range r.hung {
			short = append(short, l+": the page did not answer (its other fields not probed): "+x)
		}
	}
	report := fmt.Sprintf("More than one field…: %d inputs offer it (%d lines, products and a sensitivity over each); the rules editor opened on %d; Save left every file as it was on %d\n", offered, len(found), opened, identical)
	t.Log(report)
	for _, s := range short {
		t.Error(s)
	}
	// The sample: three rules over two fields, saved, reopened, put back
	// through the page. Each kind of input the fix reaches, on products and
	// on sensitivities, then the premiums and features pages.
	t.Run("sample", func(t *testing.T) {
		var all []moreCandidate
		for _, l := range slices.Sorted(maps.Keys(found)) {
			all = append(all, found[l].candidates...)
		}
		picks := moreSamplePicks(all)
		for _, p := range picks {
			t.Logf("sampled (%s): %s › %s", p.kind, p.route, p.label)
		}
		var mu sync.Mutex
		results := map[string][]string{}
		groups := map[string][]moreCandidate{}
		for _, p := range picks {
			l := moreLineOf(p.route)
			groups[l] = append(groups[l], p)
		}
		for _, p := range moreSampleOn {
			t.Logf("sampled (%s): %s › %s", p.kind, p.route, p.label)
		}
		// (The lines in a group of their own: the count below waits for
		// every line, each run in parallel.)
		t.Run("lines", func(t *testing.T) {
			// Dynamic lapse, loan rates and a dividend accumulation rate,
			// which no line of the walk has on: the focused tests' model
			// (moreEnv), a model of its own for each input.
			for i, p := range moreSampleOn {
				t.Run(fmt.Sprintf("switched_on_%d", i), func(t *testing.T) {
					got := moreEnv(t).moreSample(p)
					mu.Lock()
					results[got] = append(results[got], p.route+" › "+p.label)
					mu.Unlock()
				})
			}
			for _, l := range slices.Sorted(maps.Keys(groups)) {
				t.Run(l, func(t *testing.T) {
					for _, p := range groups[l] {
						// A model of its own for each input: nothing of the
						// last one's saves or page state carried over.
						e := newEnvSetUpFor(t, walkProjection, nil, nil, 30*time.Minute)
						e.sn4Create(fmt.Sprintf(`{name: %q, lines: [%q]}`, "more_"+l, l))
						got := e.moreSample(p)
						mu.Lock()
						results[got] = append(results[got], p.route+" › "+p.label)
						mu.Unlock()
					}
				})
			}
		})
		msg := fmt.Sprintf("the sample: %d inputs (%d on the walk's lines, %d on lines with dynamic lapse, loans and dividends on); three rules over two fields saved and reopened varied, then put back through the page: every file byte-identical with the page's untouched save on %d, failing %d",
			len(picks)+len(moreSampleOn), len(picks), len(moreSampleOn), len(results[moreIdentical]), len(results[moreFailed]))
		t.Log(msg)
		report += msg + "\n"
		if n := len(picks) + len(moreSampleOn); n < 20 {
			t.Errorf("a sample of %d (want at least 20)", n)
		}
	})
	if f := os.Getenv("MORE_REPORT"); f != "" {
		os.WriteFile(f, []byte(report+strings.Join(short, "\n")+"\n"), 0o644)
	}
}

// moreSampleOn are the sample's inputs on moreEnv's lines, by name: each
// kind the walk's lines do not switch on, on a product and a sensitivity.
var moreSampleOn = []moreCandidate{
	{route: "/product/ul/lapse/dynamic", label: "Sensitivity", sel: `[data-dynamic-lapse] [data-dyn='sensitivity']`, kind: "dynamic lapse"},
	{route: "/sensitivity/ul_part/product/ul/lapse/dynamic", label: "Maximum multiple", sel: `[data-dynamic-lapse] [data-dyn='cap']`, kind: "dynamic lapse"},
	{route: "/product/preneed/loans", label: "Loan rate charged", sel: "[data-loan-rate]", kind: "loan rate"},
	{route: "/sensitivity/endow_named/product/endowment/loans", label: "Loan rate charged", sel: "[data-loan-rate]", kind: "loan rate"},
	{route: "/sensitivity/endow_named/product/endowment/dividends/option", label: "Accumulation rate", sel: `[data-rate="dividends.accumulation_rate"] [data-rate-part=rate]`, kind: "accumulation or dividend rate"},
}

// moreSampleKinds are the kinds of input the sample takes, by the page
// (after the product) and the field's name: each input the fix rewired
// (varies.js varyWhole, openRules), then the premiums and features pages.
var moreSampleKinds = []struct{ kind, page, label string }{
	{"dynamic lapse", `^lapse/dynamic$`, `.`},
	{"loan rate", `^loans$`, `^(Loan rate charged|Where a policy has none)`},
	{"accumulation or dividend rate", `^dividends`, `[Rr]ate`},
	{"scheduled premium", `^premiums$`, `^Scheduled premium`},
	{"income rider steps", `^riders/\d+$`, `.`},
	{"YRT rates", `^reinsurance`, `^(YRT rates|Rates)`},
	{"crediting", `^crediting`, `.`},
	{"mortality improvement", `^mortality`, `^Improves by`},
	{"premiums or features", `^(premiums|features)$`, `.`},
}

// moreSamplePicks are up to four inputs of each kind (two on products, two
// on sensitivities, each on another line where it can), then more of the
// premiums and features pages up to 24 in all.
func moreSamplePicks(all []moreCandidate) []moreCandidate {
	rel := func(route string) (string, bool) {
		m := regexp.MustCompile(`^/(product|sensitivity/[^/]+/product)/[^/]+/(.*)$`).FindStringSubmatch(route)
		if m == nil {
			return "", false
		}
		return m[2], m[1] != "product"
	}
	var picks []moreCandidate
	taken := func(c moreCandidate) bool {
		return slices.ContainsFunc(picks, func(p moreCandidate) bool { return p.route == c.route && p.key == c.key })
	}
	for i, k := range moreSampleKinds {
		want := 4
		if i == len(moreSampleKinds)-1 {
			want = max(4, 24-len(picks))
		}
		lines := map[string]bool{}
		got := map[bool]int{}
		for pass := 0; pass < 2 && got[false]+got[true] < want; pass++ {
			for _, c := range all {
				r, sens := rel(c.route)
				if !regexp.MustCompile(k.page).MatchString(r) || !regexp.MustCompile(k.label).MatchString(c.label) || taken(c) || moreSampleHeld(c) != "" {
					continue
				}
				if got[sens] >= (want+1)/2 && pass == 0 || pass == 0 && lines[moreLineOf(c.route)] {
					continue
				}
				if got[false]+got[true] >= want {
					break
				}
				c.kind = k.kind
				picks = append(picks, c)
				lines[moreLineOf(c.route)] = true
				got[sens]++
			}
		}
	}
	return picks
}

// moreSampleHeld says why an input is left out of the sample: a fault the
// rules editor shows that is not More than one field…'s (on main too).
func moreSampleHeld(c moreCandidate) string {
	if regexp.MustCompile(`/premiums$`).MatchString(c.route) && strings.HasPrefix(c.label, "Mode") {
		return "a premium mode varied by policy is refused on Save (\"rule 1: choose a table file\"), whichever way the rules are entered, on main too"
	}
	return ""
}

// moreLineOf is a route's line.
func moreLineOf(route string) string {
	m := regexp.MustCompile(`/product/([^/]+)/`).FindStringSubmatch(route)
	if m == nil {
		return ""
	}
	l, _ := url.PathUnescape(m[1])
	return l
}

// moreSweepLine walks line's pages and the sensitivity sens's.
func (e *env) moreSweepLine(line, sens string) *moreSweepLine {
	e.t.Helper()
	out := &moreSweepLine{}
	prefixes := []string{"/product/" + line + "/", "/sensitivity/" + url.PathEscape(sens) + "/product/" + url.PathEscape(line) + "/"}
	e.open("/product/" + line + "/policies")
	var rels []string
	queue := []string{}
	add := func(links []string) {
		for _, l := range links {
			for _, p := range prefixes {
				if r, ok := strings.CutPrefix(l, "#"+p); ok && r != "" && !moreSkip.MatchString(r) && !slices.Contains(queue, r) {
					queue = append(queue, r)
				}
			}
		}
	}
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.getAttribute("href").split("?")[0])`, &rels)
	add(rels)
	files := moreFiles(e.td)
	for i := 0; i < len(queue) && i < 150; i++ {
		for _, p := range prefixes {
			route := p + queue[i]
			if os.Getenv("MORE_VERBOSE") != "" {
				e.t.Logf("%s: %s", time.Now().Format("15:04:05"), route)
			}
			seen := []string{}
			for pass := 0; pass < 12; pass++ {
				var hash string
				if !e.moreGo(route) || !e.moreTimed(`location.hash.split("?")[0]`, &hash) {
					out.hung = append(out.hung, route)
					e.moreRecover()
					break
				}
				if hash != "#"+route {
					break
				}
				if pass == 0 {
					var links []string
					e.moreTimed(`[...document.querySelectorAll('#main a[href^="#/"]')].map(a => a.getAttribute("href").split("?")[0])`, &links)
					add(links)
				}
				var got []moreProbe
				b, _ := json.Marshal(seen)
				if !e.moreTimed(strings.Replace(moreSweepJS, "SEEN", string(b), 1), &got) {
					out.hung = append(out.hung, route)
					e.moreRecover()
					break
				}
				if len(got) == 0 {
					break
				}
				tried := false
				for _, x := range got {
					seen = append(seen, x.Key)
					if !x.Offers {
						continue
					}
					tried = true
					where := route + " › " + x.Label
					out.offered = append(out.offered, where)
					switch {
					case x.Editors < 1:
						out.notOpened = append(out.notOpened, where)
					case x.Unsaved:
						out.pending = append(out.pending, where)
					default:
						out.opened = append(out.opened, where)
						out.candidates = append(out.candidates, moreCandidate{route: route, key: x.Key, label: x.Label})
					}
				}
				if !tried {
					continue
				}
				var saved bool
				if !e.moreTimed(saveClick, &saved) {
					out.hung = append(out.hung, route+" (Save)")
					e.moreRecover()
				}
				now := moreFiles(e.td)
				if d := moreChanged(files, now); d != "" {
					out.written = append(out.written, route+": "+d)
					files = now
				} else {
					for _, x := range got {
						if x.Offers && x.Editors > 0 && !x.Unsaved {
							out.identical = append(out.identical, route+" › "+x.Label)
						}
					}
				}
			}
		}
	}
	e.t.Logf("%s: %d pages, %d inputs offer More than one field…", line, len(queue), len(out.offered))
	return out
}

// moreTimed is e.js with a deadline: false when the page did not answer
// in a minute (a walk under load once waited on one for good).
func (e *env) moreTimed(expr string, out any) bool {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	defer cancel()
	err := chromedp.Run(ctx, chromedp.Evaluate(expr, out, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	if err != nil {
		e.t.Logf("no answer from the page: %v", err)
	}
	return err == nil
}

// moreGo is walkRoute with moreTimed's deadline: false when the page did
// not answer.
func (e *env) moreGo(route string) bool {
	e.t.Helper()
	return e.moreTimed(`(async () => {
		const target = `+jsString(route)+`;
		location.hash = target;
		let discarded = false;
		for (let waited = 0; waited < 2000;) {
			const pause = Math.min(discarded ? 100 : 20, 2000 - waited);
			await new Promise((r) => setTimeout(r, pause));
			waited += pause;
			const d = [...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Discard");
			if (d) { discarded = true; d.click(); await new Promise((r) => setTimeout(r, 300)); location.hash = target; }
			const main = document.getElementById("main");
			if (!discarded && waited >= 100 && location.hash === "#" + target && main && main.children.length > 0 &&
				!/^Opening/.test(main.textContent) && `+quiet+`) return true;
		}
		return true;
	})()`, nil)
}

// moreRecover loads the page again after a step that did not answer.
func (e *env) moreRecover() {
	ctx, cancel := context.WithTimeout(e.ctx, time.Minute)
	defer cancel()
	chromedp.Run(ctx, chromedp.Reload())
}

// The sample's outcomes.
const (
	moreIdentical = "byte-identical"
	moreFailed    = "failing"
)

// moreSample enters three rules over two fields on the field c through
// More than one field…, saves (the rules written), reopens (the page shows
// the field varied), then puts it back through the page (moreRestore) and
// compares every file of the model, byte for byte, with the original: the
// file as the page writes it opened and saved untouched (the every-field
// replay's canonical, here through the page itself), taken before the
// rules are entered. A field given by its row (c.sel, c.key "") is the
// field in that row.
func (e *env) moreSample(c moreCandidate) string {
	e.t.Helper()
	e.open(c.route)
	e.walkRoute(c.route)
	if c.key == "" {
		e.js(`(() => {
			const skip = (el) => el.closest(".kmenu, dialog, .vary-by, .varyby, .rules, .varies, [data-branch], [data-branch-rest], [data-list-ranges]");
			const label = (el) => { const r = el.closest(".row, .field, .krow"); const l = r && r.querySelector(".lbl > span, .lbl, .label .fname, .label"); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 60); };
			const count = {};
			const want = `+jsString(c.sel)+` ? document.querySelector(`+jsString(c.sel)+`) : null;
			for (const n of [...document.querySelectorAll("#main .num[data-source]")].filter((n) => !skip(n))) {
				const k = (n.dataset.field || label(n)) + "";
				count[k] = (count[k] || 0) + 1;
				if (want ? want.contains(n) : k.startsWith(`+jsString(c.label)+`)) return k + "#" + count[k];
			}
			return "";
		})()`, &c.key)
		if c.key == "" {
			e.t.Errorf("%s: no field %s", c.route, c.label)
			return moreFailed
		}
	}
	var saved bool
	e.js(saveClick, &saved)
	files := moreFiles(e.td)
	e.walkRoute("/home")
	e.walkRoute(c.route)
	varied := e.moreVaried()
	field := strings.Replace(moreFieldByKey, "KEY", jsString(c.key), 1)
	src, text, _ := e.moreFieldState(field)
	var o moreOut
	e.js(strings.ReplaceAll(strings.ReplaceAll(moreJS, "FIELD", field), "PICK", jsString("more")), &o)
	if o.Err != "" || o.Editors < 1 {
		e.t.Errorf("%s › %s: More than one field…: %+v", c.route, c.label, o)
		return moreFailed
	}
	r := e.rules(nil, 2, nil, []string{"0.0123", "0.0456"})
	if r.Err != "" || r.Rules < 3 || len(r.Shown) < 2 {
		e.t.Errorf("%s › %s: three rules over two fields: %+v", c.route, c.label, r)
		return moreFailed
	}
	e.js(saveClick, &saved)
	ruled := moreFiles(e.td)
	d := moreChanged(files, ruled)
	if !saved || d == "" || !strings.Contains(d, "value") {
		var why []string
		e.js(`[...document.querySelectorAll(".banner, .errtext")].map((x) => x.textContent.trim()).filter(Boolean)`, &why)
		e.t.Errorf("%s › %s: Save after three rules: saved %v, wrote %q; the page says %q", c.route, c.label, saved, d, why)
		e.walkRoute("/home")
		return moreFailed
	}
	e.walkRoute("/home")
	e.walkRoute(c.route)
	if v := e.moreVaried(); v <= varied {
		e.t.Errorf("%s › %s: reopened, no field varied (%d, was %d)", c.route, c.label, v, varied)
	}
	did := e.moreRestore(c.route, field, r.Shown, src, text, func() bool { return moreChanged(files, moreFiles(e.td)) == "" })
	after := moreFiles(e.td)
	if d := moreChanged(files, after); d != "" {
		why := moreKeysBack(files, ruled, after)
		e.t.Errorf("%s › %s: put back through the page (%s, from %s %q), not byte-identical: %s\n%s", c.route, c.label, did, src, text, why, d)
		return moreFailed
	}
	return moreIdentical
}

// moreKeysBack names, for a put back that is not byte-identical, the key
// paths that differ from the original (orig), saying which the rules'
// save (ruled) wrote at the field and which it wrote elsewhere.
func moreKeysBack(orig, ruled, after map[string]string) string {
	var out []string
	for f, a := range after {
		if a == orig[f] {
			continue
		}
		o, r, got := moreLeaves(orig[f]), moreLeaves(ruled[f]), moreLeaves(a)
		keys := map[string]bool{}
		for p := range o {
			keys[p] = true
		}
		for p := range got {
			keys[p] = true
		}
		n := 0
		for p := range keys {
			if moreEq(got[p], o[p]) {
				continue
			}
			n++
			where := "elsewhere"
			if moreHasRules(r[p]) {
				where = "at the rules"
			}
			out = append(out, fmt.Sprintf("%s: %s is %s, was %s (%s)", f, p, moreShow(got[p]), moreShow(o[p]), where))
		}
		if n == 0 {
			out = append(out, f+": the same values, other text")
		}
	}
	slices.Sort(out)
	return strings.Join(out, "; ")
}

// moreLeaves are a YAML file's values by key path: maps opened, anything
// else (a list, a number) a leaf.
func moreLeaves(text string) map[string]any {
	out := map[string]any{}
	var v any
	if yaml.Unmarshal([]byte(text), &v) != nil {
		return out
	}
	var walk func(p string, v any)
	walk = func(p string, v any) {
		m, ok := moreJSON(v).(map[string]any)
		if !ok || len(m) == 0 {
			out[p] = moreJSON(v)
			return
		}
		for k, x := range m {
			q := k
			if p != "" {
				q = p + "." + k
			}
			walk(q, x)
		}
	}
	walk("", v)
	return out
}

// moreHasRules reports whether v is or holds (a list item's key) a list
// of varies-by rules.
func moreHasRules(v any) bool {
	if moreIsRules(v) {
		return true
	}
	switch x := v.(type) {
	case []any:
		return slices.ContainsFunc(x, moreHasRules)
	case map[string]any:
		for _, e := range x {
			if moreHasRules(e) {
				return true
			}
		}
	}
	return false
}

// moreIsRules reports whether v is a list of varies-by rules.
func moreIsRules(v any) bool {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		return false
	}
	for _, x := range l {
		m, ok := x.(map[string]any)
		if !ok {
			return false
		}
		if _, ok := m["value"]; !ok {
			return false
		}
	}
	return true
}

func moreEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func moreShow(v any) string {
	if v == nil {
		return "absent"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// moreJSON is a parsed YAML value with string keys and float numbers.
func moreJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, e := range x {
			m[k] = moreJSON(e)
		}
		return m
	case map[any]any:
		m := map[string]any{}
		for k, e := range x {
			m[fmt.Sprint(k)] = moreJSON(e)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = moreJSON(e)
		}
		return out
	case uint64:
		return float64(x)
	case int64:
		return float64(x)
	case int:
		return float64(x)
	}
	return v
}

// moreVaried counts the page's fields drawn varied.
func (e *env) moreVaried() int {
	var n int
	e.js(`document.querySelectorAll("#main .varies, #main [data-varied]:not([data-view=one]):not([data-view=list])").length`, &n)
	return n
}
