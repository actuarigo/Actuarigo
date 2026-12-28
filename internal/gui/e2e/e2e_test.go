//go:build e2e

// Package e2e drives the GUI in a headless Chrome (chromedp): it starts the
// server on a temporary copy of testdata/, opens each page and checks what
// a person would do with it. Run with
//
//	go test -tags e2e ./internal/gui/e2e/
//
// The tests skip when no Chrome or Chromium is found (set CHROME_PATH),
// unless E2E_REQUIRED=1 (tools/pre_merge.sh), which makes that a failure:
// the merge gate cannot pass by not finding a browser.
package e2e

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo"
	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/chromedp/cdproto/inspector"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// chrome finds a Chrome or Chromium to drive.
func chrome() string {
	if p := os.Getenv("CHROME_PATH"); p != "" {
		return p
	}
	for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	if m, _ := filepath.Glob("/opt/pw-browsers/chromium-*/chrome-linux/chrome"); len(m) > 0 {
		return m[0]
	}
	return ""
}

// needChrome is the browser to drive; the test skips without one, unless
// E2E_REQUIRED=1.
func needChrome(t *testing.T) string {
	t.Helper()
	bin := chrome()
	if bin == "" {
		if os.Getenv("E2E_REQUIRED") == "1" {
			t.Fatal("no Chrome or Chromium found (set CHROME_PATH); E2E_REQUIRED=1 does not let the browser tests skip")
		}
		t.Skip("no Chrome or Chromium found (set CHROME_PATH)")
	}
	return bin
}

// modes are the tests marked parallel (true) or serial (false), so that a
// test making a second env (or a serial one) calls t.Parallel at most once.
var modes = struct {
	sync.Mutex
	of map[*testing.T]bool
}{of: map[*testing.T]bool{}}

// parallel runs t in parallel with the other tests (go test -parallel),
// from the shared setup, before anything is copied or started: each env
// has its own folder, server, port, preferences, home folder and browser.
// A test stays serial when it changed what every server in the process
// draws before making its env: it called serial, or set the build's
// scope (gui.Scope). Go runs every serial top-level test before it
// releases the parallel ones, so a serial test never overlaps them.
func parallel(t *testing.T) {
	modes.Lock()
	_, marked := modes.of[t]
	if !marked {
		modes.of[t] = gui.Scope == ""
		t.Cleanup(func() { forget(t) })
	}
	on := modes.of[t]
	modes.Unlock()
	if !marked && on {
		t.Parallel()
	}
}

func forget(t *testing.T) { modes.Lock(); delete(modes.of, t); modes.Unlock() }

// serial keeps t out of the parallel tests: call it first, before any
// change to package-level state that every server reads (a registered
// list group, say), and before the env.
func serial(t *testing.T) {
	modes.Lock()
	defer modes.Unlock()
	on, marked := modes.of[t]
	if marked && on {
		t.Fatal("serial called after the test went parallel")
	}
	if !marked {
		modes.of[t] = false
		t.Cleanup(func() { forget(t) })
	}
}

// env is a server on a copy of testdata/ and a browser on it.
type env struct {
	t      *testing.T
	td     string // the copy's testdata folder
	url    string // the page's address, with its token
	ctx    context.Context
	errors []string // uncaught page errors and console errors
	// opened are the files the server was asked to open with the default
	// application: the tests' stub opener records them and opens nothing.
	opened  chan string
	loaded  bool     // open has loaded a page
	browser *chrome1 // the shared Chrome its tab is on
	// What a failed test's report says of the page (whatPageSays).
	tab     context.Context        // the tab's own context, without the lifetime
	asked   time.Time              // when the last script call (js) began
	crashed atomic.Pointer[string] // when the page's process crashed
	dialog  atomic.Pointer[string] // the browser dialog open now, nil or "" for none
}

// e2eProjection is the projection the tests open: a line of each product,
// each on present value reserves.
const e2eProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml, reserve_method: pv_cash_flows}
  - {name: spia, product: spia, inforce: modelpoints_spia.csv, inforce_layout: inforce/actuarigo_spia.yaml, assumptions: liability_assumptions_spia.yaml, reserve_method: pv_cash_flows}
  - {name: fda, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml, reserve_method: pv_cash_flows}
  - {name: ulsg, product: ul, inforce: modelpoints_ulsg.csv, inforce_layout: inforce/actuarigo_ulsg.yaml, assumptions: liability_assumptions_ulsg.yaml, reserve_method: pv_cash_flows}
  - {name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml, reserve_method: pv_cash_flows}
  - {name: iul, product: iul, inforce: modelpoints_iul.csv, inforce_layout: inforce/actuarigo_iul.yaml, assumptions: liability_assumptions_iul.yaml, reserve_method: pv_cash_flows}
  - {name: iswl, product: iswl, inforce: modelpoints_iswl.csv, inforce_layout: inforce/actuarigo_iswl.yaml, assumptions: liability_assumptions_iswl.yaml, reserve_method: pv_cash_flows}
  - {name: endowment, product: endowment, inforce: modelpoints_endowment.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_endowment.yaml, reserve_method: pv_cash_flows}
  - {name: preneed_re, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reinsurance: reinsurance_preneed.yaml, reserve_method: pv_cash_flows}
`

// e2eProjectionNoScenarios is e2eProjection with no scenarios block, for
// a test that names its own or runs only lines that read none.
var e2eProjectionNoScenarios = strings.Replace(e2eProjection, "scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\n", "", 1)

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, e2eProjection)
}

// newEnvWith is newEnv on another projection (one with no lines, say).
func newEnvWith(t *testing.T, projection string) *env {
	t.Helper()
	return newEnvFiles(t, projection, nil)
}

// newEnvFiles is newEnvWith with the server on files (nil: the disk), a
// fake that fails on purpose.
func newEnvFiles(t *testing.T, projection string, files gui.Files) *env {
	t.Helper()
	return newEnvSetUp(t, projection, files, nil)
}

// newEnvSetUp is newEnvFiles with setUp (when not nil) called on the
// server before the browser opens it.
func newEnvSetUp(t *testing.T, projection string, files gui.Files, setUp func(*gui.Server)) *env {
	t.Helper()
	return newEnvSetUpFor(t, projection, files, setUp, defaultBrowserLifetime)
}

// newEnvSetUpFor is newEnvSetUp with the browser's lifetime given (a test
// whose steps take longer than the default's).
func newEnvSetUpFor(t *testing.T, projection string, files gui.Files, setUp func(*gui.Server), lifetime time.Duration) *env {
	t.Helper()
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	td := filepath.Join(dir, "testdata")
	copyInputs(t, td, filepath.Join(dir, "tables"))
	completeFDAFixtures(t, td)
	completePreneedFixtures(t, td)
	completeFIAFixture(t, td)
	completeULFixtures(t, td)
	os.WriteFile(filepath.Join(td, "e2e_projection.yaml"), []byte(projection), 0o644)
	run := filepath.Join(td, "e2e_run.yaml")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+filepath.Join(dir, "out")+"\nsensitivities: sensitivities.yaml\n"), 0o644)
	return startEnvSetUp(t, bin, dir, files, lifetime, setUp)
}

// notCopied is the testdata folder no browser test reads: the golden
// tests' expected outputs (25 MB of its 29).
var notCopied = filepath.Join("golden", "expected")

// copyInputs copies the repository's testdata (but notCopied) to td and
// its tables to tables, with cp: a real copy, never links (the fixture
// patches and the GUI's saves write the copies in place).
func copyInputs(t *testing.T, td, tables string) {
	t.Helper()
	copyExcept(t, filepath.Join("../../..", "testdata"), td, notCopied)
	copyExcept(t, filepath.Join("../../..", "tables"), tables, "")
}

// copyExcept copies the folder src to dst but its path skip (relative to
// src; "" skips nothing): the entries beside skip's are copied whole, the
// one holding it entry by entry, a level down.
func copyExcept(t *testing.T, src, dst, skip string) {
	t.Helper()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	first, rest, _ := strings.Cut(skip, string(filepath.Separator))
	des, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	var whole []string
	for _, de := range des {
		switch {
		case de.Name() != first:
			whole = append(whole, filepath.Join(src, de.Name()))
		case rest != "" && de.IsDir():
			copyExcept(t, filepath.Join(src, first), filepath.Join(dst, first), rest)
		}
	}
	cp(t, dst, whole...)
}

// cp copies each of srcs (files or folders) into the folder dst.
func cp(t *testing.T, dst string, srcs ...string) {
	t.Helper()
	if len(srcs) == 0 {
		return
	}
	if out, err := exec.Command("cp", append(append([]string{"-R"}, srcs...), dst)...).CombinedOutput(); err != nil {
		t.Fatalf("copying to %s: %v: %s", dst, err, out)
	}
}

// completeULFixtures gives the copy's UL files the maturity age the UL
// page requires (SPEC_38f) that the frozen fixtures leave to the loader's
// default, at that default (0: one year past the last age of the COI table), as
// completeFDAFixtures does for the FDA's.
func completeULFixtures(t *testing.T, td string) {
	t.Helper()
	for _, name := range []string{"liability_assumptions_ul.yaml", "liability_assumptions_ulsg.yaml"} {
		p := filepath.Join(td, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		const block = "\nuniversal_life:\n"
		if !strings.Contains(s, block) || strings.Contains(s, "maturity_age") {
			t.Fatalf("%s: not the fixture completeULFixtures knows", name)
		}
		s = strings.Replace(s, block, block+"  maturity_age: 0\n", 1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// completeFDAFixtures gives the copy's FDA files the inputs the FDA page
// requires that the frozen fixtures leave to the loader's defaults
// (whether the free withdrawal applies on full surrender, the maturity
// age; the free withdrawal itself is written in them), at those defaults: the same numbers, and lines the page counts as
// complete, so the runs include them.
func completeFDAFixtures(t *testing.T, td string) {
	t.Helper()
	for _, name := range []string{"liability_assumptions_fda.yaml", "liability_assumptions_fda_flex.yaml", "fda_three_scenarios.yaml"} {
		p := filepath.Join(td, name)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		const free = "\n    free_withdrawal: 0.10\n" // the loader's old blank, written in the fixture
		if !strings.Contains(s, free) || strings.Contains(s, "free_withdrawal_on_full_surrender") || strings.Contains(s, "maturity_age") {
			t.Fatalf("%s: not the fixture completeFDAFixtures knows", name)
		}
		s = strings.Replace(s, free, free+"    free_withdrawal_on_full_surrender: true\n", 1) + "\nmaturity_age: 0\n"
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// completePreneedFixtures gives the copy's preneed basis the inputs the
// preneed page requires (SPEC_38d) that the frozen fixture leaves to the
// loader (no maturity age) or gives as none ([] lapse rates): the maturity
// age 0 and lapse rates [0], the same numbers, so its lines run.
func completePreneedFixtures(t *testing.T, td string) {
	t.Helper()
	p := filepath.Join(td, "liability_assumptions.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	const lapse = "lapse:\n  rates_by_policy_year: []"
	if !strings.Contains(s, lapse) || strings.Contains(s, "maturity_age") {
		t.Fatalf("%s: not the fixture completePreneedFixtures knows", p)
	}
	s = strings.Replace(s, lapse, "lapse:\n  rates_by_policy_year: [0]", 1) + "\nmaturity_age: 0\n"
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// completeFIAFixture is completeFDAFixtures for the FIA's file (its free
// withdrawal is given): whether the free withdrawal applies on full
// surrender and the maturity age, at the loader's defaults.
func completeFIAFixture(t *testing.T, td string) {
	t.Helper()
	p := filepath.Join(td, "liability_assumptions_fia.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	const free = "\n    free_withdrawal: 0.10\n"
	if !strings.Contains(s, free) || strings.Contains(s, "free_withdrawal_on_full_surrender") || strings.Contains(s, "maturity_age") {
		t.Fatal("liability_assumptions_fia.yaml: not the fixture completeFIAFixture knows")
	}
	s = strings.Replace(s, free, free+"    free_withdrawal_on_full_surrender: true\n", 1) + "\nmaturity_age: 0\n"
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newEnvOn starts a second server and browser on the folder an earlier
// env left (its dir: the parent of its td), as they are: a person opening
// the app again on the files the first session saved.
func newEnvOn(t *testing.T, dir string) *env {
	t.Helper()
	return newEnvOnWithTimeout(t, dir, defaultBrowserLifetime)
}

func newEnvOnWithTimeout(t *testing.T, dir string, lifetime time.Duration) *env {
	t.Helper()
	bin := chrome()
	if bin == "" {
		t.Fatal("no Chrome or Chromium found (set CHROME_PATH)")
	}
	return startEnvWithTimeout(t, bin, dir, nil, lifetime)
}

const defaultBrowserLifetime = 4 * time.Minute

// startEnv starts the server on dir/testdata/e2e_run.yaml and a browser on it.
func startEnv(t *testing.T, bin, dir string, files gui.Files) *env {
	t.Helper()
	return startEnvWithTimeout(t, bin, dir, files, defaultBrowserLifetime)
}

func startEnvWithTimeout(t *testing.T, bin, dir string, files gui.Files, lifetime time.Duration) *env {
	t.Helper()
	return startEnvSetUp(t, bin, dir, files, lifetime, nil)
}

// startEnvSetUp is startEnvWithTimeout with setUp (when not nil) called on
// the server after its run file is opened.
func startEnvSetUp(t *testing.T, bin, dir string, files gui.Files, lifetime time.Duration, setUp func(*gui.Server)) *env {
	t.Helper()
	td := filepath.Join(dir, "testdata")
	run := filepath.Join(td, "e2e_run.yaml")
	return startServerWithTimeout(t, bin, td, userDirs{config: filepath.Join(dir, "config"), home: dir}, files, func(s *gui.Server) {
		s.OpenRunFile(run)
		if setUp != nil {
			setUp(s)
		}
	}, lifetime)
}

// userDirs are the server's own config folder (its preferences) and home
// folder (the picker's), in the env's temporary folder: never the
// process's environment, so that tests run in parallel.
type userDirs struct{ config, home string }

// startServer starts the server, open choosing its run file, and a browser
// on it; td is the env's testdata folder.
func startServer(t *testing.T, bin, td string, dirs userDirs, files gui.Files, open func(*gui.Server)) *env {
	t.Helper()
	return startServerWithTimeout(t, bin, td, dirs, files, open, defaultBrowserLifetime)
}

// endRuns stops a run a finished test left going and waits for it: it writes
// its output into the test's folder, which is removed next ("TempDir RemoveAll
// cleanup: directory not empty"). The server takes no more requests by now.
func endRuns(t *testing.T, s http.Handler, token string) {
	t.Helper()
	ask := func(method, path string) string {
		r := httptest.NewRequest(method, path, strings.NewReader("{}"))
		r.Header.Set("X-Token", token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Body.String()
	}
	const status = "/api/run/status?since=1000000000"
	if !strings.Contains(ask("GET", status), `"running":true`) {
		return
	}
	ask("POST", "/api/run/stop")
	for end := time.Now().Add(time.Minute); strings.Contains(ask("GET", status), `"running":true`); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Error("the run this test started did not stop")
			return
		}
	}
}

func startServerWithTimeout(t *testing.T, bin, td string, dirs userDirs, files gui.Files, open func(*gui.Server), lifetime time.Duration) *env {
	t.Helper()
	docs, _ := fs.Sub(actuarigo.Docs, actuarigo.DocsRoot)
	opened := make(chan string, 16)
	s, err := gui.New(filepath.Join(td, "e2e_run.yaml"), gui.Options{Docs: docs, Version: "e2e", Files: files, Opener: func(p string) error { opened <- p; return nil },
		ConfigDir: dirs.config, HomeDir: dirs.home})
	if err != nil {
		t.Fatal(err)
	}
	open(s)
	srv, token := httptest.NewServer(s), s.Token()
	// The testing package keeps a finished parallel test, and the cleanups
	// it ran, until every test has finished: with the server closed, its
	// Handler is dropped, so the gui.Server (and its parse cache) can go.
	// So the cleanup reaches the server through srv, never by naming s.
	t.Cleanup(func() { srv.Close(); endRuns(t, srv.Config.Handler, token); srv.Config.Handler = nil })
	// A tab of its own in a browser context of its own (cookies, storage,
	// cache), on the package's one Chrome; canceling closes the tab and
	// disposes of the context.
	b := sharedBrowser(t, bin)
	tab, closeTab := chromedp.NewContext(b.ctx, chromedp.WithNewBrowserContext())
	t.Cleanup(closeTab)
	openTab(t, b, tab, closeTab, lifetime)
	// The steps have the lifetime; the open tab does not (openTab).
	ctx, cancelT := context.WithTimeout(tab, lifetime)
	t.Cleanup(cancelT)
	e := &env{t: t, td: td, url: srv.URL + "/?t=" + token, ctx: ctx, opened: opened, browser: b, tab: tab}
	chromedp.ListenTarget(ctx, func(ev any) {
		switch x := ev.(type) {
		case *inspector.EventTargetCrashed:
			at := time.Now().UTC().Format("15:04:05.000 UTC")
			e.crashed.CompareAndSwap(nil, &at)
		case *page.EventJavascriptDialogOpening:
			text := fmt.Sprintf("%s %q", x.Type, x.Message)
			e.dialog.Store(&text)
		case *page.EventJavascriptDialogClosed:
			e.dialog.Store(nil)
		case *runtime.EventExceptionThrown:
			e.errors = append(e.errors, x.ExceptionDetails.Error())
		case *runtime.EventConsoleAPICalled:
			if x.Type == runtime.APITypeError {
				var parts []string
				for _, a := range x.Args {
					parts = append(parts, strings.Trim(string(a.Value), `"`))
				}
				e.errors = append(e.errors, "console: "+strings.Join(parts, " "))
			}
		}
	})
	// The last cleanup registered runs first: the tab is still open. A tab
	// no step has used has nothing to say.
	t.Cleanup(func() {
		if t.Failed() && (e.loaded || !e.asked.IsZero()) {
			t.Log("the page at the failure: " + e.whatPageSays())
		}
	})
	return e
}

// whatPageSays is a failed test's report on its page: whether the page's
// process crashed, whether the page still answers, and either what it shows
// (its hash, the requests in flight, those that failed, its messages) or
// what else answers on the same Chrome. It asks past the lifetime, on the
// tab's own context, a few seconds at most, and only once the test has
// failed: it changes no step, wait or check.
func (e *env) whatPageSays() string {
	var say []string
	if at := e.crashed.Load(); at != nil {
		say = append(say, "its process crashed at "+*at)
	}
	if d := e.dialog.Load(); d != nil {
		say = append(say, "a browser dialog is open: "+*d)
	}
	if !e.asked.IsZero() {
		say = append(say, fmt.Sprintf("the last script call began %v ago", time.Since(e.asked).Round(100*time.Millisecond)))
	}
	ask := func(parent context.Context, a ...chromedp.Action) error {
		ctx, cancel := context.WithTimeout(parent, 3*time.Second)
		defer cancel()
		return chromedp.Run(ctx, a...)
	}
	const shows = `JSON.stringify({
	hash: location.hash,
	inFlight: Object.values(window.__e2eNet?.pending || {}).map((r) => r.method + " " + r.url + " for " + (Date.now() - r.started) + " ms"),
	failed: (window.__e2eNet?.failures || []).slice(-5).map((r) => r.method + " " + r.url + " " + (r.status || r.error)),
	messages: [...document.querySelectorAll(".banner, .toast, dialog")].map((x) => x.textContent.slice(0, 300)),
})`
	var page string
	err := ask(e.tab, chromedp.Evaluate(shows, &page))
	if err == nil {
		return strings.Join(append(say, "it answers: "+page), "; ")
	}
	say = append(say, fmt.Sprintf("it does not answer (%v)", err))
	// A script running without end is stopped by this; a page whose
	// process is gone, or whose answers are lost, stays silent.
	stop := ask(e.tab, runtime.TerminateExecution())
	if err := ask(e.tab, chromedp.Evaluate(shows, &page)); err == nil {
		say = append(say, "it answers once its running script is stopped, so a script was running without end: "+page)
	} else {
		say = append(say, fmt.Sprintf("nor after its running script was told to stop (%v; %v)", stop, err))
	}
	if gone := e.browser.gone(); gone != "" {
		return strings.Join(append(say, strings.TrimSpace(gone)), "; ")
	}
	// Bounded by closing the tab, never by a deadline (openTab).
	other, closeOther := chromedp.NewContext(e.browser.ctx, chromedp.WithNewBrowserContext())
	defer closeOther()
	late := time.AfterFunc(3*time.Second, closeOther)
	defer late.Stop()
	if err := chromedp.Run(other, chromedp.Evaluate("1", nil)); err != nil {
		say = append(say, fmt.Sprintf("a new tab on the same Chrome does not answer either (%v)", err))
	} else {
		say = append(say, "a new tab on the same Chrome answers")
	}
	return strings.Join(say, "; ")
}

// openTab opens tab on the shared Chrome b, within limit, counting its
// requests (netCounter) and recording its landings (landings). Its
// viewport is what a Chrome of its own gave (1280×757); its window has
// focus (document.hasFocus(), false on a Chrome's first tab; keys are sent
// by the protocol either way).
//
// chromedp reads a tab's messages until the context of the tab's first Run
// is done, and Chrome sends them until the tab closes. So that context is
// tab, which only closeTab ends, never one with a deadline: a tab past its
// deadline but not yet closed (a test's first env, held to the test's end)
// is then sent messages nobody reads (every other tab's address changes
// among them), and at 1,024 chromedp stops reading for the whole Chrome.
// Every tab on it hangs, and every new one (ACT-257;
// TestExpiredTabLeavesItsChromeAnswering).
func openTab(t *testing.T, b *chrome1, tab context.Context, closeTab func(), limit time.Duration) {
	t.Helper()
	late := time.AfterFunc(limit, closeTab)
	err := chromedp.Run(tab, chromedp.ActionFunc(func(ctx context.Context) error {
		if _, err := page.AddScriptToEvaluateOnNewDocument(netCounter).Do(ctx); err != nil {
			return err
		}
		_, err := page.AddScriptToEvaluateOnNewDocument(landings).Do(ctx)
		return err
	}))
	if !late.Stop() {
		t.Fatalf("a tab on the shared browser: not open after %v%s", limit, b.gone())
	}
	if err != nil {
		t.Fatalf("a tab on the shared browser: %v%s", err, b.gone())
	}
}

// browsers are the Chromes the package's tests share, started as the
// tests first need them (sharedBrowser) and stopped by TestMain. Each env
// opens its own tab in its own browser context on one of them, in turn, so
// tests keep separate cookies, storage and cache without a Chrome each to
// start. There are as many as tests run at once (-parallel; E2E_BROWSERS
// overrides): one Chrome for all made its browser process the bottleneck
// (measured at -parallel 4: 779 s, against 680 s with a Chrome per test).
var browsers struct {
	once sync.Once
	pool []*chrome1
	next atomic.Int64
}

// chrome1 is one shared Chrome.
type chrome1 struct {
	once   sync.Once
	ctx    context.Context // the browser's own context: done once it has stopped
	cancel func()
	err    error
}

// sharedBrowser is the next shared Chrome in turn, started on bin the
// first time; a test fails at once if it could not start or has stopped
// (crashed).
func sharedBrowser(t *testing.T, bin string) *chrome1 {
	t.Helper()
	browsers.once.Do(func() {
		n := 1
		if f := flag.Lookup("test.parallel"); f != nil {
			n, _ = strconv.Atoi(f.Value.String())
		}
		if v, err := strconv.Atoi(os.Getenv("E2E_BROWSERS")); err == nil {
			n = v
		}
		browsers.pool = make([]*chrome1, max(n, 1))
		for i := range browsers.pool {
			browsers.pool[i] = &chrome1{}
		}
	})
	c := browsers.pool[int(browsers.next.Add(1)-1)%len(browsers.pool)]
	c.once.Do(func() {
		opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(bin), chromedp.NoSandbox, chromedp.WindowSize(1280, 900))
		actx, cancelA := chromedp.NewExecAllocator(context.Background(), opts...)
		bctx, cancelB := chromedp.NewContext(actx, chromedp.WithErrorf(func(string, ...any) {}))
		c.ctx, c.cancel = bctx, func() { cancelB(); cancelA() }
		c.err = chromedp.Run(bctx)
	})
	if c.err != nil {
		t.Fatalf("starting a shared browser: %v", c.err)
	}
	if c.ctx.Err() != nil {
		t.Fatal("a shared browser has stopped (it crashed or was closed): the tests on it cannot run")
	}
	return c
}

// gone says, for a failure's message, that the shared browser has
// stopped, when it has: every later test on it then fails the same way.
func (c *chrome1) gone() string {
	if c != nil && c.ctx != nil && c.ctx.Err() != nil {
		return " (the shared browser has stopped: it crashed or was closed)"
	}
	return ""
}

// TestMain runs the tests with the garbage collector at 400% (unless GOGC
// is set): the servers parse YAML on every request, and at Go's default
// the collector took about a third of their CPU (measured at -parallel 4:
// the test process 1192 CPU-s at 100%, 846 at 400%; 3.7 GB in use at the
// peak). It stops the shared browsers once every test has run.
func TestMain(m *testing.M) {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(400)
	}
	code := m.Run()
	for _, c := range browsers.pool {
		if c.cancel != nil {
			c.cancel()
		}
	}
	os.Exit(code)
}

// netCounter counts the page's requests in flight (window.__e2eNet), in
// every document the browser opens: api.js calls the global fetch, so a
// helper can tell a page still reading (or redrawing after a save) from a
// quiet one.
const netCounter = `(() => {
	const f = window.fetch, net = window.__e2eNet = { n: 0, quietSince: Date.now(), pending: {}, failures: [] };
	let next = 0;
	window.fetch = function (...args) {
		const id = ++next, request = { url: String(args[0]), method: args[1]?.method || 'GET', started: Date.now() };
		net.n++; net.pending[id] = request;
		return f.apply(this, args).then(response => {
			if (!response.ok) {
				const failure = { ...request, status: response.status, finished: Date.now() };
				net.failures.push(failure);
				// Observe the clone without delaying or consuming the real response.
				response.clone().text().then(body => { failure.body = body.slice(0, 2000); }, error => { failure.readError = String(error); });
			}
			return response;
		}, error => { net.failures.push({ ...request, error: String(error), finished: Date.now() }); throw error; })
		.finally(() => { delete net.pending[id]; net.n--; net.quietSince = Date.now(); });
	};
})();`

// landings records the elements the shell's land() has marked since the
// last route change (window.__e2eLanded), in every document the browser
// opens. The mark, the class "landed", is taken off after 2.4 s, so a poll
// held up on a loaded machine can miss it; the record stays. A route change
// starts a new one: this listener is added before the page's own, so it
// clears the record before the new route lands.
const landings = `(() => {
	const landed = window.__e2eLanded = new Set();
	window.addEventListener("hashchange", () => landed.clear());
	new MutationObserver((changes) => {
		for (const { target } of changes) if (target.classList.contains("landed")) landed.add(target.id);
	}).observe(document, { subtree: true, attributes: true, attributeFilter: ["class"] });
})();`

// landedOn is a JavaScript condition: the route open now has landed on the
// element with this id (landings), and the page still draws it. Waits use
// it, never the short-lived class itself.
func landedOn(id string) string {
	return `(window.__e2eLanded.has(` + jsString(id) + `) && !!document.getElementById(` + jsString(id) + `))`
}

// quiet is a JavaScript condition: no request in flight for 100 ms.
const quiet = `(!window.__e2eNet || (window.__e2eNet.n === 0 && Date.now() - window.__e2eNet.quietSince >= 100))`

// open loads a route and waits for the page to settle (drawn, and its
// requests answered).
func (e *env) open(route string) {
	e.t.Helper()
	// The page open now may still be drawing (a route the last step went
	// to): leaving it mid-draw can find it dirty, or have it draw last.
	// Wait for it to be quiet first. (Before the first open there is no
	// page: the browser's blank one has no frame to poll.)
	if e.loaded {
		e.quietPage()
	}
	e.loaded = true
	if err := chromedp.Run(e.ctx, chromedp.Navigate(e.url+"#"+route), chromedp.WaitReady("#main"), e.settle()); err != nil {
		var snapshot string
		diagnosticCtx, cancel := context.WithTimeout(e.ctx, 2*time.Second)
		defer cancel()
		diagnosticErr := chromedp.Run(diagnosticCtx, chromedp.Evaluate(`JSON.stringify({hash: location.hash, main: document.getElementById('main')?.outerHTML, banners: [...document.querySelectorAll('#banners .banner, .toast')].map(x => x.textContent), network: window.__e2eNet})`, &snapshot))
		e.t.Fatalf("open %s: %v%s; page snapshot: %s; snapshot error: %v; page errors: %v", route, err, e.browser.gone(), snapshot, diagnosticErr, e.errors)
	}
}

// quietPage waits, for at most 20 s, until the page has had no request in
// flight for 100 ms; past that it goes on (what the test checks next says
// what is wrong).
func (e *env) quietPage() {
	qctx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	defer cancel()
	chromedp.Run(qctx, chromedp.Poll(quiet, nil, chromedp.WithPollingTimeout(20*time.Second)))
}

// settle waits until the main area has drawn something other than the
// opening note, then until the page's requests have answered (the rail, a
// card read after the first draw, a field it focuses), for at most 20 s
// more: the next step acts on the page as drawn. Past those 20 s it goes
// on (what the test checks next says what is wrong).
func (e *env) settle() chromedp.Action {
	return chromedp.Tasks{
		chromedp.Poll(mainDrawn, nil, chromedp.WithPollingTimeout(30*time.Second)),
		chromedp.ActionFunc(func(ctx context.Context) error {
			qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			chromedp.Poll(quiet, nil, chromedp.WithPollingTimeout(20*time.Second)).Do(qctx)
			return nil
		}),
	}
}

// mainDrawn is true once the main area has drawn something other than the
// opening note.
const mainDrawn = `(() => { const m = document.getElementById("main"); return m && m.children.length > 0 && !/^Opening/.test(m.textContent); })()`

// openAnswered is open for a page whose own request is slow for a reason
// (a valuation's page read after its run: see waitAnswered): it waits for
// the main area to draw as long as the page has a request in flight, then
// for the page to be quiet.
func (e *env) openAnswered(route string) {
	e.t.Helper()
	if e.loaded {
		e.quietPage()
	}
	e.loaded = true
	if err := chromedp.Run(e.ctx, chromedp.Navigate(e.url+"#"+route), chromedp.WaitReady("#main")); err != nil {
		e.t.Fatalf("open %s: %v%s", route, err, e.browser.gone())
	}
	e.waitAnswered(mainDrawn)
	e.quietPage()
}

// waitAnswered polls an expression in the page until it is true, as wait
// does, but waits on the page's requests rather than for a fixed time:
// while a request is in flight (other than the page's keep-alive ping, sent
// every 20 s) the wait goes on, and it fails only once the page has had
// none in flight for 20 s with the expression still false (or at the
// test's own deadline, for a request that never answers). It is for a step
// whose answer is slow for a reason: a valuation's page read after its run
// reads the close's results, about 10 s on four cores alone and over 30 s
// under the browser suite's load on two.
func (e *env) waitAnswered(expr string) {
	e.t.Helper()
	check := `(async () => {
	let done = false;
	try { done = !!(await (
` + expr + `
	)); } catch (err) {}
	return {done, busy: Object.values(window.__e2eNet?.pending || {}).some((r) => !r.url.includes("/api/ping"))};
})()`
	idle := time.Now()
	for {
		var state struct{ Done, Busy bool }
		e.js(check, &state)
		switch {
		case state.Done:
			return
		case state.Busy:
			idle = time.Now()
		case time.Since(idle) > 20*time.Second:
			var at string
			chromedp.Run(e.ctx, chromedp.Evaluate(`location.hash + " | " + [...document.querySelectorAll(".banner.bad, .toast.bad")].map((b) => b.textContent).join(" / ")`, &at))
			e.t.Fatalf("waiting for %s: no request in flight for 20 s and it is still false (at %s)%s", expr, at, e.browser.gone())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waits numbers the waits, so a timeout reports its own wait's last error.
var waits atomic.Int64

// wait polls an expression in the page until it is true, for at most 20 s.
// An exception the expression throws (an element not drawn yet, the page
// redrawing) counts as not yet, not as the end of the wait: the poll goes
// on, and a timeout reports the last exception with the page's state. The
// exception is caught in the page, so it is not one of e.errors.
func (e *env) wait(expr string) {
	e.t.Helper()
	id := waits.Add(1)
	guarded := fmt.Sprintf(`(async () => {
	try {
		return !!(await (
%s
		));
	} catch (err) {
		window.__e2eWait = {id: %d, err: String(err)};
		return false;
	}
})()`, expr, id)
	if err := chromedp.Run(e.ctx, chromedp.Poll(guarded, nil, chromedp.WithPollingTimeout(20*time.Second))); err != nil {
		var at, last string
		chromedp.Run(e.ctx, chromedp.Evaluate(`location.hash + " | " + [...document.querySelectorAll(".banner.bad, .toast.bad")].map((b) => b.textContent).join(" / ") + " | dialog: " + (document.querySelector("dialog") ? document.querySelector("dialog").textContent.slice(0, 400) : "none")`, &at))
		chromedp.Run(e.ctx, chromedp.Evaluate(fmt.Sprintf(`(window.__e2eWait && window.__e2eWait.id === %d) ? window.__e2eWait.err : ""`, id), &last))
		if last != "" {
			last = "; last exception: " + last
		}
		e.t.Fatalf("waiting for %s: %v%s (at %s)%s", expr, err, last, at, e.browser.gone())
	}
}

// act evaluates expr, an action that answers true once it has acted (false:
// its element is not drawn yet), once the page is quiet (no request in
// flight for 100 ms) and the element there, for at most 20 s; whether it
// acted. The click, pick and type helpers go through it, so that an action
// right after a save or a navigation does not land on a page still
// drawing (an element about to be replaced), as e.wait does not fail on
// one. Past 20 s it acts on the page as it is.
func (e *env) act(expr string) bool {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		last := time.Now().After(deadline)
		guarded := "(" + quiet + " && (\n" + expr + "\n))"
		if last {
			guarded = expr
		}
		var ok bool
		e.js(guarded, &ok)
		if ok || last {
			return ok
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// js evaluates an expression in the page.
func (e *env) js(expr string, out any) {
	e.t.Helper()
	e.asked = time.Now()
	if err := chromedp.Run(e.ctx, chromedp.Evaluate(expr, out, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) })); err != nil {
		e.t.Fatalf("%s: %v%s", expr, err, e.browser.gone())
	}
}

// noErrors fails on any uncaught page error so far.
func (e *env) noErrors(where string) {
	e.t.Helper()
	if len(e.errors) > 0 {
		e.t.Errorf("%s: page errors:\n%s", where, strings.Join(e.errors, "\n"))
		e.errors = nil
	}
}

// advanced turns the strip's Advanced switch on or off (kept per viewer, so
// a test that turns it on turns it off again).
func (e *env) advanced(on bool) {
	e.t.Helper()
	e.js(`(() => { const i = document.querySelector("#advSwitch input"); if (i.checked !== `+fmt.Sprint(on)+`) i.click(); return true; })()`, nil)
}

// screenshot writes the page to dir/name.png when E2E_SHOTS names a folder.
func (e *env) screenshot(name string) {
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.CaptureScreenshot(&buf)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

func enc(p string) string { return strings.ReplaceAll(strings.ReplaceAll(p, "%", "%25"), "/", "%2F") }

var _ = fmt.Sprint
