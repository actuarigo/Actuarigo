package main

import (
	"bytes"
	"errors"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// fakeServer is the GUI's server as the launcher sees it.
type fakeServer struct {
	mu               sync.Mutex
	running, unsaved bool
	stops, idles     int
	fallback         bool
	onUnsaved        func(bool)
	picker           gui.Picker
	pinged           chan struct{}
	onRecent         func([]gui.RecentModel)
	recent           []gui.RecentModel
	forgot           []string
	cleared          int // ClearRecent calls
	refreshed        int // RefreshRecent calls
}

func newFakeServer() *fakeServer { return &fakeServer{pinged: make(chan struct{})} }

func (f *fakeServer) Listen() (net.Listener, string, error) {
	return nil, "http://127.0.0.1:1/?t=tok", nil
}
func (f *fakeServer) Serve(net.Listener) error { return nil }
func (f *fakeServer) QuitWhenIdle()            { f.mu.Lock(); f.idles++; f.mu.Unlock() }
func (f *fakeServer) Pending() (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.running, f.unsaved
}
func (f *fakeServer) StopAndWait(time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	f.running = false
	return true
}
func (f *fakeServer) OnUnsaved(fn func(bool))    { f.onUnsaved = fn }
func (f *fakeServer) OpenedInBrowser()           { f.fallback = true }
func (f *fakeServer) FirstPing() <-chan struct{} { return f.pinged }
func (f *fakeServer) SetPicker(p gui.Picker)     { f.picker = p }
func (f *fakeServer) OnRecent(fn func([]gui.RecentModel)) {
	f.onRecent = fn
	fn(f.recent)
}
func (f *fakeServer) ForgetRecent(p string) { f.forgot = append(f.forgot, p) }
func (f *fakeServer) ClearRecent()          { f.cleared++ }
func (f *fakeServer) RefreshRecent()        { f.refreshed++ }

// fakeWindow is the window: run does what the test says, ask answers in turn.
type fakeWindow struct {
	run_    func(l *launcher) error
	answers []bool
	asked   []string
	titles  []string
	picks   [][3]string // title, mode, dir
	quits   chan struct{}
	menus   [][]menuEntry // each File menu drawn
	scripts []string      // each script run in the page
}

func (w *fakeWindow) run(url string, l *launcher) error {
	if w.run_ == nil {
		return nil
	}
	return w.run_(l)
}
func (w *fakeWindow) ask(msg string) bool {
	w.asked = append(w.asked, msg)
	a := w.answers[0]
	w.answers = w.answers[1:]
	return a
}
func (w *fakeWindow) setTitle(t string)             { w.titles = append(w.titles, t) }
func (w *fakeWindow) quit()                         { close(w.quits) }
func (w *fakeWindow) setFileMenu(items []menuEntry) { w.menus = append(w.menus, items) }
func (w *fakeWindow) pageScript(js string)          { w.scripts = append(w.scripts, js) }
func (w *fakeWindow) pick(title, mode, dir string) (string, error) {
	w.picks = append(w.picks, [3]string{title, mode, dir})
	return "/picked/" + mode, nil
}

type testLauncher struct {
	*launcher
	srv      *fakeServer
	win      *fakeWindow
	out      *bytes.Buffer
	browsers []string
	env      map[string]string
}

func newTestLauncher(smoke bool) *testLauncher {
	tl := &testLauncher{srv: newFakeServer(), win: &fakeWindow{quits: make(chan struct{})}, out: &bytes.Buffer{}, env: map[string]string{}}
	tl.launcher = &launcher{srv: tl.srv, win: tl.win, smoke: smoke, out: tl.out, errOut: tl.out,
		openBrowser: func(u string) error { tl.browsers = append(tl.browsers, u); return nil },
		exit:        func(int) { panic("exit not expected") },
		getenv:      func(k string) string { return tl.env[k] }}
	return tl
}

// With nothing to lose the window closes at once, asking nothing.
func TestCloseNothingToLose(t *testing.T) {
	tl := newTestLauncher(false)
	if !tl.closing() {
		t.Fatal("the close was refused")
	}
	if len(tl.win.asked) != 0 {
		t.Errorf("asked %q", tl.win.asked)
	}
	if !tl.decided() {
		t.Error("the system's quit is not let through after the close")
	}
}

// A close during a run asks; Keep open keeps the window and the run, Quit
// stops the run and closes.
func TestCloseDuringRun(t *testing.T) {
	tl := newTestLauncher(false)
	tl.srv.running = true
	tl.win.answers = []bool{false, true}
	if tl.closing() {
		t.Fatal("Keep open closed the window")
	}
	if tl.srv.stops != 0 || tl.decided() {
		t.Errorf("Keep open: stops %d, decided %v", tl.srv.stops, tl.decided())
	}
	if !tl.closing() {
		t.Fatal("Quit kept the window open")
	}
	if tl.srv.stops != 1 {
		t.Errorf("Quit stopped the run %d times, want 1", tl.srv.stops)
	}
	if want := []string{runGoingLine, runGoingLine}; strings.Join(tl.win.asked, "|") != strings.Join(want, "|") {
		t.Errorf("asked %q, want %q", tl.win.asked, want)
	}
	if !tl.closing() || len(tl.win.asked) != 2 {
		t.Error("a close after Quit asked again")
	}
}

// Changes not saved ask the same way.
func TestCloseUnsaved(t *testing.T) {
	tl := newTestLauncher(false)
	tl.srv.unsaved = true
	tl.win.answers = []bool{false, true}
	if tl.closing() {
		t.Fatal("Keep open closed the window")
	}
	if !tl.closing() {
		t.Fatal("Quit kept the window open")
	}
	if len(tl.win.asked) != 2 || tl.win.asked[0] != unsavedLine {
		t.Errorf("asked %q, want %q twice", tl.win.asked, unsavedLine)
	}
}

// Both at once: one question, a line for each.
func TestCloseRunAndUnsaved(t *testing.T) {
	tl := newTestLauncher(false)
	tl.srv.running, tl.srv.unsaved = true, true
	tl.win.answers = []bool{true}
	if !tl.closing() {
		t.Fatal("Quit kept the window open")
	}
	if want := runGoingLine + "\n" + unsavedLine; len(tl.win.asked) != 1 || tl.win.asked[0] != want {
		t.Errorf("asked %q, want one question %q", tl.win.asked, want)
	}
}

// A second close while the question is up is refused, asking nothing more.
func TestCloseWhileAsking(t *testing.T) {
	tl := newTestLauncher(false)
	tl.asking.Lock()
	defer tl.asking.Unlock()
	if tl.closing() {
		t.Error("a close while the question is up went through")
	}
}

// In the window the idle rules are off and the browser is not opened; the
// title follows the page's unsaved mark.
func TestWindowNoIdle(t *testing.T) {
	tl := newTestLauncher(false)
	tl.win.run_ = func(l *launcher) error {
		tl.srv.onUnsaved(true)
		tl.srv.onUnsaved(false)
		if !l.closing() {
			t.Error("the close was refused")
		}
		return nil
	}
	if code := tl.start(); code != 0 {
		t.Errorf("exit code %d", code)
	}
	if tl.srv.idles != 0 || len(tl.browsers) != 0 || tl.srv.fallback {
		t.Errorf("in the window: idle rules started %d times, browsers %v, fallback note %v", tl.srv.idles, tl.browsers, tl.srv.fallback)
	}
	if got := strings.Join(tl.win.titles, "|"); got != "Actuarigo|• Actuarigo|Actuarigo" {
		t.Errorf("titles %q", got)
	}
}

// The window's title names the open model (CL3 item 1), "Actuarigo" with
// none, marked while the page has changes not saved, and changes when the
// model does (Recent models' Current row, as the server tells it).
func TestWindowTitleFollowsModel(t *testing.T) {
	tl := newTestLauncher(false)
	tl.srv.recent = []gui.RecentModel{alpha, beta}
	tl.win.run_ = func(l *launcher) error {
		tl.srv.onUnsaved(true)
		tl.srv.onRecent([]gui.RecentModel{{Name: "Beta", Projection: beta.Projection, Current: true}, {Name: "Alpha", Projection: alpha.Projection}})
		tl.srv.onUnsaved(false)
		tl.srv.onRecent([]gui.RecentModel{{Name: "Alpha", Projection: alpha.Projection}})
		return nil
	}
	if code := tl.start(); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	want := "Alpha — Actuarigo|• Alpha — Actuarigo|• Beta — Actuarigo|Beta — Actuarigo|Actuarigo"
	if got := strings.Join(tl.win.titles, "|"); got != want {
		t.Errorf("titles %q, want %q", got, want)
	}
}

// windowTitle: "<model> — Actuarigo", "Actuarigo" with no model, "• "
// before it while unsaved.
func TestWindowTitle(t *testing.T) {
	for _, c := range []struct {
		model   string
		unsaved bool
		want    string
	}{
		{"", false, "Actuarigo"},
		{"", true, "• Actuarigo"},
		{"Pricing 2026", false, "Pricing 2026 — Actuarigo"},
		{"Pricing 2026", true, "• Pricing 2026 — Actuarigo"},
	} {
		if got := windowTitle(c.model, c.unsaved); got != c.want {
			t.Errorf("windowTitle(%q, %v) = %q, want %q", c.model, c.unsaved, got, c.want)
		}
	}
}

// A window that cannot start opens the browser on the same address, starts
// the idle rules and sets Home's note; so does the test switch.
func TestWindowFails(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(tl *testLauncher)
	}{
		{"run fails", func(tl *testLauncher) { tl.win.run_ = func(*launcher) error { return errors.New("no window here") } }},
		{"run panics", func(tl *testLauncher) { tl.win.run_ = func(*launcher) error { panic("boom") } }},
		{noWindowEnv, func(tl *testLauncher) {
			tl.env[noWindowEnv] = "1"
			tl.win.run_ = func(*launcher) error { t.Error("the window was opened with " + noWindowEnv + " set"); return nil }
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tl := newTestLauncher(false)
			c.set(tl)
			if code := tl.start(); code != 0 {
				t.Errorf("exit code %d", code)
			}
			if len(tl.browsers) != 1 || tl.browsers[0] != "http://127.0.0.1:1/?t=tok" {
				t.Errorf("browsers opened %v", tl.browsers)
			}
			if tl.srv.idles != 1 || !tl.srv.fallback {
				t.Errorf("idle rules started %d times, note set %v", tl.srv.idles, tl.srv.fallback)
			}
			if tl.srv.picker != nil {
				t.Error("the browser fallback has the window's Open dialog set")
			}
		})
	}
}

// In the window the server has the window's Open dialog, which asks the
// window; in the browser (no window: the untagged build) it has none.
func TestPickerSet(t *testing.T) {
	tl := newTestLauncher(false)
	tl.win.run_ = func(l *launcher) error {
		if tl.srv.picker == nil {
			t.Fatal("the window's Open dialog is not set")
		}
		path, err := tl.srv.picker.Pick("Folder for the copy", "dir", "/model")
		if err != nil || path != "/picked/dir" {
			t.Errorf("Pick: %q %v", path, err)
		}
		return nil
	}
	if code := tl.start(); code != 0 {
		t.Errorf("exit code %d", code)
	}
	if len(tl.win.picks) != 1 || tl.win.picks[0] != [3]string{"Folder for the copy", "dir", "/model"} {
		t.Errorf("the window was asked %q", tl.win.picks)
	}

	tl = newTestLauncher(false)
	tl.launcher.win = nil
	if code := tl.start(); code != 0 {
		t.Errorf("no window: exit code %d", code)
	}
	if tl.srv.picker != nil || len(tl.browsers) != 1 {
		t.Errorf("no window: picker %v, browsers %v", tl.srv.picker, tl.browsers)
	}
}

// A failure the platform would exit on (no WebView2) falls back too.
func TestWindowFatalFallsBack(t *testing.T) {
	tl := newTestLauncher(false)
	exited := make(chan int, 1)
	tl.exit = func(code int) { exited <- code; runtime.Goexit() }
	tl.win.run_ = func(l *launcher) error { l.fallback(errors.New("unable to initialise WebView2")); return nil }
	go tl.start()
	select {
	case code := <-exited:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the fallback did not end")
	}
	if len(tl.browsers) != 1 || tl.srv.idles != 1 || !tl.srv.fallback || tl.srv.picker != nil {
		t.Errorf("browsers %v, idle rules %d, note %v, picker %v", tl.browsers, tl.srv.idles, tl.srv.fallback, tl.srv.picker)
	}
}

// -smoke waits for the page's first ping and says where it ended.
func TestSmoke(t *testing.T) {
	t.Run("window", func(t *testing.T) {
		tl := newTestLauncher(true)
		tl.win.run_ = func(l *launcher) error {
			close(tl.srv.pinged)
			select {
			case <-tl.win.quits:
			case <-time.After(5 * time.Second):
				t.Error("-smoke did not quit the window")
			}
			if !l.closing() {
				t.Error("-smoke's quit asked")
			}
			return nil
		}
		if code := tl.start(); code != 0 || strings.TrimSpace(tl.out.String()) != "window" {
			t.Errorf("exit code %d, said %q", code, tl.out.String())
		}
	})
	t.Run("browser", func(t *testing.T) {
		tl := newTestLauncher(true)
		tl.env[noWindowEnv] = "1"
		close(tl.srv.pinged)
		if code := tl.start(); code != 0 || !strings.HasSuffix(tl.out.String(), "browser\n") {
			t.Errorf("exit code %d, said %q", code, tl.out.String())
		}
		if tl.srv.idles != 0 || len(tl.browsers) != 1 {
			t.Errorf("idle rules %d, browsers %v", tl.srv.idles, tl.browsers)
		}
	})
}

func TestFitWindow(t *testing.T) {
	for _, c := range [][4]int{
		{2560, 1440, 1440, 900},
		{1280, 800, 1280, 800},
		{1024, 640, 1100, 700},
		{1440, 875, 1440, 875},
	} {
		if w, h := fitWindow(c[0], c[1]); w != c[2] || h != c[3] {
			t.Errorf("on %d by %d: %d by %d, want %d by %d", c[0], c[1], w, h, c[2], c[3])
		}
	}
}

// Zoom moves through a browser's steps, held at the ends; a level between
// two steps moves to the next one each way.
func TestZoomStep(t *testing.T) {
	for _, c := range []struct {
		cur  float64
		in   bool
		want float64
	}{
		{1, true, 1.1}, {1, false, 0.9}, {1.1, false, 1}, {0.9, true, 1},
		{1.05, true, 1.1}, {1.05, false, 1}, {5, true, 5}, {0.25, false, 0.25},
		{0.33, true, 0.5}, {0.67, false, 0.5},
	} {
		if got := zoomStep(c.cur, c.in); got != c.want {
			t.Errorf("zoomStep(%v, %v) = %v, want %v", c.cur, c.in, got, c.want)
		}
	}
}
