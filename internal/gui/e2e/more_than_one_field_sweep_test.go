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
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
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

// name is the input in the sample's report, its own among them all (a page
// can have two fields of one label: the key tells them apart).
func (c moreCandidate) name() string {
	n := c.route + " › " + c.label
	if c.key != "" {
		n += " [" + c.key + "]"
	}
	return n
}

// moreSkip are the pages not walked: the in-force file and new sales
// (each its own page and save), a field's table page (its cells).
var moreSkip = regexp.MustCompile(`^policies/(inforce|new_sales)|(^|/)table:|/table$`)

// What the fixtures give the sweep (the fixture lines without their new
// sales, the inputs that offer More than one field… on them and on a
// sensitivity over each, and the sample's inputs): a sweep that reached
// fewer is incomplete, and fails. More is fine; raise the number then. An
// input taken off the pages on purpose lowers it, said in that change.
const (
	moreLinesWant  = 17
	moreInputsWant = 2037
	moreSampleWant = 29
)

func TestMoreThanOneFieldSweep(t *testing.T) {
	parallel(t)
	probe := newEnvWith(t, walkProjection)
	var lines []string
	probe.open("/liabilities/products")
	probe.js(`(async () => { const { model } = await import("./model.js"); const m = await model(true); return m.lines.filter((l) => !l.new_sales_of).map((l) => l.name); })()`, &lines)
	// MORE_LINES: a few lines only (comma-separated), to look at one.
	only := os.Getenv("MORE_LINES")
	if only != "" {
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
	for _, l := range lines {
		if found[l] == nil {
			short = append(short, l+": its walk did not finish")
		}
	}
	if only == "" && (len(found) < moreLinesWant || offered < moreInputsWant) {
		short = append(short, fmt.Sprintf("the walk is incomplete: %d inputs on %d lines (the fixtures have %d on %d)", offered, len(found), moreInputsWant, moreLinesWant))
	}
	// (Each input short of identical is also named above, by its reason.)
	if offered != opened || offered != identical {
		short = append(short, fmt.Sprintf("of %d inputs, the rules editor opened on %d and Save left every file as it was on %d", offered, opened, identical))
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
		// Each input's outcome: unfinished until its own is known, so one
		// that never answered is counted, named and failed (ACT-257).
		var mu sync.Mutex
		results := map[string]string{}
		for _, p := range append(slices.Clone(picks), moreSampleOn...) {
			results[p.name()] = moreUnfinished
		}
		if n := len(picks) + len(moreSampleOn); len(results) != n {
			t.Errorf("the sample names %d inputs, %d of them different", n, len(results))
		}
		done := func(p moreCandidate, got string) {
			mu.Lock()
			defer mu.Unlock()
			results[p.name()] = got
		}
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
					done(p, moreEnv(t).moreSample(p))
				})
			}
			for _, l := range slices.Sorted(maps.Keys(groups)) {
				t.Run(l, func(t *testing.T) {
					for _, p := range groups[l] {
						// A model of its own for each input: nothing of the
						// last one's saves or page state carried over.
						e := newEnvSetUpFor(t, walkProjection, nil, nil, 30*time.Minute)
						e.sn4Create(fmt.Sprintf(`{name: %q, lines: [%q]}`, "more_"+l, l))
						done(p, e.moreSample(p))
					}
				})
			}
		})
		count := map[string]int{}
		for _, x := range slices.Sorted(maps.Keys(results)) {
			count[results[x]]++
			if results[x] == moreUnfinished {
				t.Errorf("%s: sampled, and no outcome", x)
			}
		}
		msg := fmt.Sprintf("the sample: %d inputs (%d on the walk's lines, %d on lines with dynamic lapse, loans and dividends on); three rules over two fields saved and reopened varied, then put back through the page: every file byte-identical with the page's untouched save on %d, failing %d; a blank rule refused with every file kept and no number to give it on %d; no outcome on %d",
			len(results), len(picks), len(moreSampleOn), count[moreIdentical], count[moreFailed], count[moreRefusedKept], count[moreUnfinished])
		t.Log(msg)
		report += msg + "\n"
		if want := moreSampleWant; only == "" && len(results) < want {
			t.Errorf("a sample of %d (want at least %d)", len(results), want)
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
				answered := e.moreTimed(saveClick, &saved)
				if !answered {
					out.hung = append(out.hung, route+" (Save)")
					e.moreRecover()
				}
				now := moreFiles(e.td)
				if d := moreChanged(files, now); d != "" {
					out.written = append(out.written, route+": "+d)
					files = now
				} else if answered {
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

// moreGo is walkRoute with moreTimed's deadline, and waiting past its two
// seconds while the page has a request in flight (a loaded machine: the page
// not drawn yet has no field to read): false when the page did not answer.
func (e *env) moreGo(route string) bool {
	e.t.Helper()
	return e.moreTimed(`(async () => {
		const target = `+jsString(route)+`;
		location.hash = target;
		let discarded = false;
		const asking = () => Object.values((window.__e2eNet || {}).pending || {}).some((r) => !r.url.includes("/api/ping"));
		for (let waited = 0; waited < 2000 || waited < 30000 && asking();) {
			const pause = discarded ? 100 : 20;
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

// moreTo is moreGo for the sample, whose input ends when the page does not
// answer.
func (e *env) moreTo(route string) {
	e.t.Helper()
	if !e.moreGo(route) {
		e.t.Fatalf("%s: the page did not answer%s", route, e.browser.gone())
	}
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
	// A rule the file needs left with no value, refused before writing
	// (ACT-112), and no number to type in it (a table's rules): every
	// file as it was.
	moreRefusedKept = "refused, files kept"
	// Its test ended (a step that never answered) before an outcome.
	moreUnfinished = "no outcome"
)

// moreBlankRefusal is the words of a save refused for a rule with no value
// (internal/gui/blankrules.go).
const moreBlankRefusal = "has no value; give it one, or remove the rule"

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
	e.moreTo(c.route)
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
	e.moreTo("/home")
	e.moreTo(c.route)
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
	// The rules as entered, read before each Save (a page may draw its
	// editors again after it).
	var entered []string
	save := func() {
		if rows := e.moreRuleRows(); len(rows) == 1 {
			entered = rows[0]
		}
		e.js(saveClick, &saved)
	}
	save()
	if !saved && e.moreSaysBlank() {
		// ACT-112: the rules' fallback (or a rule) left with no value where
		// the file needs one is refused before the file is written. Every
		// file is as it was; the fallback given a value, the save goes
		// through.
		if d := moreChanged(files, moreFiles(e.td)); d != "" {
			e.t.Errorf("%s › %s: a blank rule refused, yet the save wrote: %s", c.route, c.label, d)
			e.moreTo("/home")
			return moreFailed
		}
		// A number only where the rules take one: the first rule shows the
		// 0.0123 typed, in a box that is not a table's (a rider's mortality
		// is a table: no number to give it).
		if e.moreRulesTakeNumbers() {
			vals := make([]string, r.Rules)
			vals[len(vals)-1] = "0.0234"
			if r2 := e.rules(nil, 0, []map[string]string{}, vals); r2.Err != "" || r2.Rules != r.Rules {
				e.t.Errorf("%s › %s: the fallback: %+v", c.route, c.label, r2)
				e.moreTo("/home")
				return moreFailed
			}
			save()
		}
		if !saved && e.moreSaysBlank() {
			if d := moreChanged(files, moreFiles(e.td)); d != "" {
				e.t.Errorf("%s › %s: a blank rule refused, yet the save wrote: %s", c.route, c.label, d)
				e.moreTo("/home")
				return moreFailed
			}
			e.moreTo("/home")
			return moreRefusedKept
		}
	}
	if !saved && act258Answer(e).Refused {
		// ACT-258: a value the field cannot take (0.0123 where a whole
		// number is needed, a number where only a table file is read) is
		// refused, every file kept; each rule given the fallback's value
		// then saves.
		if !e.moreRefusedCorrected(c, files, r.Rules) {
			e.moreTo("/home")
			return moreFailed
		}
		save()
	}
	ruled := moreFiles(e.td)
	d := moreChanged(files, ruled)
	if !saved || d == "" || len(entered) != r.Rules {
		var why []string
		e.js(`[...document.querySelectorAll(".banner, .errtext")].map((x) => x.textContent.trim()).filter(Boolean)`, &why)
		e.t.Errorf("%s › %s: Save after three rules: saved %v, rules %q, wrote %q; the page says %q", c.route, c.label, saved, entered, d, why)
		e.moreTo("/home")
		return moreFailed
	}
	if err := e.moreKept(c, d, entered); err != nil {
		e.t.Errorf("%s › %s: Save after three rules: %v; it wrote %q", c.route, c.label, err, d)
		e.moreTo("/home")
		return moreFailed
	}
	// A crediting rule's rate is typed in its own box (ruleBoxJS): the file
	// holds what was typed.
	if strings.HasSuffix(c.route, "/crediting") && strings.HasPrefix(c.label, "Current credited rate") {
		for _, rate := range []string{"0.0123", "0.0456"} {
			if !strings.Contains(d, "stub: {rate: "+rate+"}") {
				e.t.Errorf("%s › %s: Save after three rules left out the rate typed, %s: %s", c.route, c.label, rate, d)
			}
		}
	}
	e.moreTo("/home")
	e.moreTo(c.route)
	// (Not a count of the fields drawn varied: a sensitivity's list item
	// changed is copied whole, and its other fields leave Base with it.)
	if now := e.moreRuleRows(); !slices.ContainsFunc(now, func(rows []string) bool { return moreSameRules(entered, rows, d) }) {
		e.t.Errorf("%s › %s: reopened with other rules than entered: %q, entered %q", c.route, c.label, now, entered)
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

// moreRefusedCorrected checks a refused save left every file as it was
// (files), then gives each rule but the last the last rule's value (the
// fallback the field holds: a whole number, a table file), unsaved.
func (e *env) moreRefusedCorrected(c moreCandidate, files map[string]string, rules int) bool {
	e.t.Helper()
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		e.t.Errorf("%s › %s: a refused save wrote: %s", c.route, c.label, d)
		return false
	}
	fb := e.act258Fallback()
	if fb == "" || rules < 2 {
		e.t.Errorf("%s › %s: refused (%s), and no fallback value to correct it with", c.route, c.label, act258Answer(e).Error)
		return false
	}
	vals := make([]string, rules-1)
	for i := range vals {
		vals[i] = fb
	}
	if r := e.rules(nil, 0, []map[string]string{}, vals); r.Err != "" || r.Rules != rules {
		e.t.Errorf("%s › %s: corrected: %+v", c.route, c.label, r)
		return false
	}
	return true
}

// moreRulesTakeNumbers reports whether the rules editor's first rule shows
// the 0.0123 typed in it, in a box that is not a table field's.
func (e *env) moreRulesTakeNumbers() bool {
	e.t.Helper()
	var v bool
	e.js(`(() => {
		const ed = document.querySelector("#main [data-more-editor]") || [...document.querySelectorAll("#main .varies")].find((v) => v.querySelector("table.rules"));
		if (!ed) return false;
		const head = ed.parentElement && ed.parentElement.querySelector(":scope > .lbl .vary");
		const dims = (head && head.querySelector(".varyby") ? head : ed).querySelectorAll(".varyby .chip[data-dim]").length;
		const row = [...ed.querySelectorAll("table.rules > tr, table.rules > tbody > tr")][1];
		const cell = row && row.children[dims];
		if (!cell || cell.querySelector("[data-table-std]")) return false;
		const box = `+ruleBoxJS+`(cell);
		return !!box && box.value === "0.0123";
	})()`, &v)
	return v
}

// moreSaysBlank reports whether the page says a save was refused for a
// rule with no value.
func (e *env) moreSaysBlank() bool {
	e.t.Helper()
	var says bool
	e.js(`[...document.querySelectorAll(".banner, .errtext")].some((x) => x.textContent.includes(`+jsString(moreBlankRefusal)+`))`, &says)
	return says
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
		_, value := m["value"]
		if _, link := m[yamlx.FromBaseKey]; !value && !link {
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

// moreRuleRows are the rules each rules editor of the page shows, a line
// each: its conditions and its value, as in their boxes. The editor marked by
// rulesJS alone, where there is one.
func (e *env) moreRuleRows() [][]string {
	e.t.Helper()
	var rows [][]string
	e.js(`(() => {
		const marked = document.querySelector("#main [data-more-editor]");
		const all = [...document.querySelectorAll("#main .varies")].filter((v) => v.querySelector("table.rules"));
		const cell = (c) => {
			const boxes = [...c.querySelectorAll("input:not([type=checkbox]):not([type=hidden]), select")].filter((x) => x.offsetParent).map((x) => x.value);
			return boxes.length ? boxes.join("/") : c.textContent.replace(/\s+/g, " ").replace(/[↑↓✕]/g, "").trim();
		};
		return (marked && marked.querySelector("table.rules") ? [marked] : all).map((v) =>
			[...v.querySelectorAll("table.rules > tr, table.rules > tbody > tr")].slice(1).map((r) => [...r.children].map(cell).join(" | ")));
	})()`, &rows)
	return rows
}

// moreSameRules reports whether an editor reopened shows the rules entered
// (d, the files the save wrote). A value left blank may show as the number
// the field's blank is declared to be, as the page writes it.
func moreSameRules(entered, now []string, d string) bool {
	return slices.EqualFunc(entered, now, func(a, b string) bool {
		if a == b {
			return true
		}
		for _, text := range strings.Split(d, ".yaml:\n") {
			if blank, ok := assumptions.NumericBlank(moreRulesKey(text)); ok {
				if _, number := blank.Number(); number && a == strings.Replace(b, "| "+blank.Value+" |", "|  |", 1) {
					return true
				}
			}
		}
		return false
	})
}

// moreRulesKey is the key path of a file's rule list ("" none).
func moreRulesKey(text string) string {
	for p, v := range moreLeaves(text) {
		if moreIsRules(v) {
			return p
		}
	}
	return ""
}

// moreKept checks a save (d, the files it wrote) lost none of the rules
// entered. Each is written with its value, or, in a sensitivity where it says
// what the product says, as a link to it (from_base, ACT-164): never one that
// says anything else. A file of links alone, and one with each link's value
// typed in its place, run alike.
func (e *env) moreKept(c moreCandidate, d string, entered []string) error {
	e.t.Helper()
	values, links := strings.Count(d, "value:"), strings.Count(d, yamlx.FromBaseKey+": true")
	if values == 0 && links == 0 {
		return fmt.Errorf("no rule written")
	}
	// The value entered is the last cell with anything in it; the last
	// rule's is the one the field had.
	value := func(row string) string {
		cells := strings.Split(strings.TrimRight(row, " |"), " | ")
		return cells[len(cells)-1]
	}
	own := 0
	for _, row := range entered {
		if value(row) != value(entered[len(entered)-1]) {
			own++
		}
	}
	if values < own {
		return fmt.Errorf("%d of the rules entered are not the field's own value, and %d values are written: %q", own, values, entered)
	}
	if links == 0 {
		return nil
	}
	if !strings.HasPrefix(c.route, "/sensitivity/") {
		return fmt.Errorf("a product's file is given a link")
	}
	if values > 0 {
		return nil
	}
	m := regexp.MustCompile(`(?m)^(\S+\.yaml):$`).FindStringSubmatch(d)
	if m == nil {
		return fmt.Errorf("no file named")
	}
	file := filepath.Join(e.td, m[1])
	typed, err := moreLinksTyped(file)
	if err != nil {
		return err
	}
	return e.moreRunsAlike(moreLineOf(c.route), file, typed)
}

// moreLinksTyped writes the sensitivity's file with the product's value in
// place of each link, beside it, and gives its path.
func moreLinksTyped(file string) (string, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	var doc struct {
		Extends string `yaml:"extends"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", err
	}
	key := moreRulesKey(string(raw))
	// The product as merged, read from beside the file: its table files as
	// the file names them.
	out := filepath.Join(filepath.Dir(file), "more_typed.yaml")
	if err := os.WriteFile(out, []byte("format_version: 2\nextends: "+doc.Extends+"\n"), 0o644); err != nil {
		return "", err
	}
	product, _, _, err := yamlx.LoadMergedWith(out, assumptions.Options(nil))
	if err != nil {
		return "", err
	}
	n := product
	for _, k := range strings.Split(key, ".") {
		if n = n.Get(k); n == nil {
			return "", fmt.Errorf("the product gives no %s to link to", key)
		}
	}
	return out, os.WriteFile(out, []byte(strings.ReplaceAll(string(raw), yamlx.FromBaseKey+": true", "value: "+n.Flow())), 0o644)
}

// moreRunsAlike runs line under each of two sensitivity files and reports a
// result that differs. The files it writes go when it is done.
func (e *env) moreRunsAlike(line, saved, typed string) error {
	e.t.Helper()
	defer os.Remove(typed)
	dir := e.t.TempDir()
	list := filepath.Join(dir, "sensitivities.yaml")
	writeTo(e.t, list, fmt.Sprintf("format_version: 2\nsensitivities:\n  - name: saved\n    lines: {%s: %s}\n  - name: typed\n    lines: {%s: %s}\n", line, saved, line, typed))
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		return err
	}
	o := rf.Options(run)
	o.Out, o.Lines, o.Sensitivities = filepath.Join(dir, "out"), line, list
	if err := runner.Run(context.Background(), o); err != nil {
		return fmt.Errorf("the run: %w", err)
	}
	numbers := func(name string) map[string]string {
		files := moreFiles(filepath.Join(o.Out, "sensitivities", name, line))
		maps.DeleteFunc(files, func(f, _ string) bool { return !strings.HasSuffix(f, ".csv") })
		return act258Numbers(e.t, files)
	}
	if !act258Same(e.t, line+": links against the values typed", numbers("saved"), numbers("typed")) {
		return fmt.Errorf("its links run otherwise than the values typed")
	}
	return nil
}
