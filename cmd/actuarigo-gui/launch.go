package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// The launcher shows the pages in the program's own window (DW1): the same
// server, the same address, in a window (window_desktop.go, -tags desktop)
// in place of a browser tab. Closing the window quits the program, asking
// first when a run is going or the page has changes not saved (closing).
// When the window cannot start, the page opens in the browser as the
// untagged build's does, the idle rules quit the program, and Home says so
// once (browser). The logic is here, untagged, so the tests run it with the
// window faked; the Wails code only opens the window and asks.

// noWindowEnv, set to anything, makes the window fail to start, so the
// browser fallback can be tried on a computer whose window works (-smoke
// under it says "browser").
const noWindowEnv = "ACTUARIGO_NO_WINDOW"

// smokeWait is how long -smoke waits for the page's first ping (P8).
const smokeWait = 30 * time.Second

// stopWait is how long Quit waits for a stopped run to end.
const stopWait = 2 * time.Minute

// The window's size (P7): windowWidth by windowHeight, or the screen's
// size if smaller, never under minWindowWidth by minWindowHeight.
const (
	windowWidth, windowHeight       = 1440, 900
	minWindowWidth, minWindowHeight = 1100, 700
)

// fitWindow is the window's size on a screen whose work area is w by h.
func fitWindow(w, h int) (int, int) {
	return max(min(windowWidth, w), minWindowWidth), max(min(windowHeight, h), minWindowHeight)
}

// zoomLevels are the page's zoom steps in the window, a browser's (Chrome
// and Edge): Cmd or Ctrl with plus and minus move to the next one up or
// down, with zero back to 1 (DW2a item 4; window_desktop.go).
var zoomLevels = []float64{0.25, 0.33, 0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4, 5}

// zoomStep is the zoom after one step from cur: up (in) or down (out), held
// at the ends.
func zoomStep(cur float64, in bool) float64 {
	const eps = 0.005
	if in {
		for _, z := range zoomLevels {
			if z > cur+eps {
				return z
			}
		}
		return zoomLevels[len(zoomLevels)-1]
	}
	for i := len(zoomLevels) - 1; i >= 0; i-- {
		if zoomLevels[i] < cur-eps {
			return zoomLevels[i]
		}
	}
	return zoomLevels[0]
}

// The close question's lines, one per case that applies (D4).
const (
	runGoingLine = "A run is still going."
	unsavedLine  = "Changes on this page are not saved."
)

// server is what the launcher needs of the GUI's server (*gui.Server).
type server interface {
	Listen() (net.Listener, string, error)
	Serve(ln net.Listener) error
	QuitWhenIdle()
	Pending() (running, unsaved bool)
	StopAndWait(limit time.Duration) bool
	OnUnsaved(fn func(unsaved bool))
	OpenedInBrowser()
	FirstPing() <-chan struct{}
	SetPicker(p gui.Picker)
	OnRecent(fn func([]gui.RecentModel))
	ForgetRecent(projection string)
	ClearRecent()
	RefreshRecent()
}

// window is the program's own window (window_desktop.go).
type window interface {
	// run opens the window on url and returns once it has closed and the
	// program is to quit. An error means the window could not start:
	// nothing was shown. While it runs, the window calls l.closing on each
	// close (its close button, Quit; false keeps it open), l.decided when
	// the system asks to quit, and l.fallback where the platform would
	// otherwise exit on failing to start it (fallback does not return).
	run(url string, l *launcher) error
	// ask shows the close question, message its lines; true is Quit.
	ask(message string) bool
	// setTitle sets the window's title.
	setTitle(title string)
	// pick shows the system's Open dialog over the window (gui.Picker's
	// Pick): a file or, mode "dir", a folder, opened at dir; "" on Cancel.
	// It returns when the dialog closes, holding only its caller.
	pick(title, mode, dir string) (string, error)
	// quit closes the window and quits, asking nothing (-smoke).
	quit()
	// setFileMenu draws the Mac's File menu (fileMenu), again on each
	// call; before run, the menu run first draws. Elsewhere it does
	// nothing (no menu bar on Windows, DW P6).
	setFileMenu(items []menuEntry)
	// pageScript runs js in the page (a File menu item's action); one sent
	// before the page has loaded runs once it has.
	pageScript(js string)
}

// launcher shows the pages in the window, or in the browser.
type launcher struct {
	srv         server
	win         window // nil: no window (an untagged build)
	openBrowser func(url string) error
	smoke       bool // -smoke: wait for the page's first ping, say where, quit
	out, errOut io.Writer
	exit        func(code int)
	getenv      func(string) string

	url      string
	asking   sync.Mutex  // held while the close question is up
	quitting atomic.Bool // the close was let through: quit

	titleMu sync.Mutex // guards model and unsaved, the window's title's parts
	model   string     // the open model's name ("" none), from Recent models
	unsaved bool       // the page's unsaved mark
}

// start serves the pages and shows them, returning the exit code: in the
// window, else in the browser (the fallback when the window failed).
func (l *launcher) start() int {
	ln, url, err := l.srv.Listen()
	if err != nil {
		fmt.Fprintln(l.errOut, "actuarigo-gui:", err)
		return 1
	}
	l.url = url
	go func() {
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintln(l.errOut, "actuarigo-gui: internal error in the server:", r)
				l.exit(1)
			}
		}()
		if err := l.srv.Serve(ln); err != nil {
			fmt.Fprintln(l.errOut, "actuarigo-gui:", err)
			l.exit(1)
		}
	}()
	if l.win == nil {
		return l.browser(false)
	}
	if err := l.openWindow(); err != nil {
		fmt.Fprintln(l.out, "The window could not start ("+err.Error()+"); opening the browser instead.")
		return l.browser(true)
	}
	return 0
}

// openWindow runs the window until it closes; an error (a panic in it
// included) when it could not start. Under -smoke, the wait for the page's
// first ping belongs to this attempt: a window that could not start stops
// it before the browser fallback opens, so the browser's ping is never
// said to be the window's.
func (l *launcher) openWindow() (err error) {
	if l.getenv(noWindowEnv) != "" {
		return errors.New(noWindowEnv + " is set")
	}
	failed := make(chan struct{})
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error in the window: %v", r)
		}
		if err != nil {
			close(failed)
		}
	}()
	l.srv.OnUnsaved(func(unsaved bool) { l.retitle(func() { l.unsaved = unsaved }) })
	l.srv.SetPicker(windowPicker{l.win})
	l.srv.OnRecent(func(rows []gui.RecentModel) {
		l.win.setFileMenu(l.fileMenu(rows))
		l.retitle(func() { l.model = openName(rows) })
	})
	if l.smoke {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintln(l.errOut, "-smoke: internal error:", r)
					l.exit(1)
				}
			}()
			code, stopped := l.waitPing("window", failed)
			if stopped {
				return // the window did not start: the fallback waits for its own ping
			}
			if code != 0 {
				l.exit(code)
				return
			}
			l.quitting.Store(true)
			l.win.quit()
		}()
	}
	return l.win.run(l.url, l)
}

// browser opens the page in the default browser and quits by the idle
// rules (ExitWhenIdle), as the untagged build does; fallback: because the
// window could not start, which Home says once.
func (l *launcher) browser(fallback bool) int {
	if fallback {
		l.srv.OpenedInBrowser()
		l.srv.SetPicker(nil) // the browser's page has its own
	}
	fmt.Fprintln(l.out, "Close the browser tab to quit.")
	if err := l.openBrowser(l.url); err != nil {
		fmt.Fprintln(l.out, "could not open a browser:", err)
	}
	if l.smoke {
		code, _ := l.waitPing("browser", nil)
		return code
	}
	l.srv.QuitWhenIdle()
	return 0
}

// fallback is the browser fallback for a window that failed where the
// platform would exit (a Windows computer without Edge's WebView2): it
// opens the browser and never returns.
func (l *launcher) fallback(err error) {
	fmt.Fprintln(l.out, "The window could not start ("+err.Error()+"); opening the browser instead.")
	l.exit(l.browser(true))
	select {} // a test's exit returns
}

// waitPing waits for the page's first ping and says where it ended
// (-smoke). A close of stop (nil: never) ends the wait first, saying
// nothing: stopped is then true.
func (l *launcher) waitPing(where string, stop <-chan struct{}) (code int, stopped bool) {
	select {
	case <-stop:
		return 0, true
	case <-l.srv.FirstPing():
		select {
		case <-stop: // stopped too: the ping is not this wait's
			return 0, true
		default:
		}
		fmt.Fprintln(l.out, where)
		return 0, false
	case <-time.After(smokeWait):
		fmt.Fprintf(l.errOut, "-smoke: the page did not load in the %s within %s\n", where, smokeWait)
		return 1, false
	}
}

// windowPicker is the window's Open dialog as the server asks for it.
type windowPicker struct{ w window }

func (p windowPicker) Pick(title, mode, dir string) (string, error) {
	return p.w.pick(title, mode, dir)
}

// closing is the window's close: true lets it close and the program quit.
// With nothing to lose it is true at once. Else it asks one question (a
// line per case); Keep open is false, Quit stops a run as Stop does, waits
// for it to end, and is true. A close while the question is up is false.
func (l *launcher) closing() bool {
	if l.quitting.Load() {
		return true
	}
	if !l.asking.TryLock() {
		return false
	}
	defer l.asking.Unlock()
	if msg := closeQuestion(l.srv.Pending()); msg != "" && !l.win.ask(msg) {
		return false
	}
	l.quitting.Store(true)
	if !l.srv.StopAndWait(stopWait) {
		fmt.Fprintln(l.errOut, "the run did not stop within", stopWait, "; quitting")
	}
	return true
}

// decided is whether a close has been let through: the system's quit (the
// application menu's Quit) goes ahead only then, else it closes the window
// first, asking.
func (l *launcher) decided() bool { return l.quitting.Load() }

// closeQuestion is the close question's text, a line per case that
// applies; "" when there is nothing to lose.
func closeQuestion(running, unsaved bool) string {
	var lines []string
	if running {
		lines = append(lines, runGoingLine)
	}
	if unsaved {
		lines = append(lines, unsavedLine)
	}
	return strings.Join(lines, "\n")
}

// windowTitle is the window's title (CL3 item 1): "<model> — Actuarigo",
// or "Actuarigo" with no model open (gui.WindowTitle, the page's title
// too), marked while changes are not saved, as the page marks its own
// (shell.js's setDirty).
func windowTitle(model string, unsaved bool) string {
	if unsaved {
		return "• " + gui.WindowTitle(model)
	}
	return gui.WindowTitle(model)
}

// openName is the open model's name in Recent models rows (the one marked
// Current), "" when none is open.
func openName(rows []gui.RecentModel) string {
	for _, r := range rows {
		if r.Current {
			return r.Name
		}
	}
	return ""
}

// retitle changes the title's parts (change, under the lock) and sets the
// window's title from them: when the model or the page's unsaved mark
// changes.
func (l *launcher) retitle(change func()) {
	l.titleMu.Lock()
	change()
	title := windowTitle(l.model, l.unsaved)
	l.titleMu.Unlock()
	l.win.setTitle(title)
}

// activated is the program becoming the active one (the Mac's
// application did-become-active): Recent models are read again, so a
// folder removed on the disk meanwhile is gone from Open Recent (CL3 item
// 6; Wails tells nothing when the File menu itself opens).
func (l *launcher) activated() { l.srv.RefreshRecent() }

// stdLauncher is the launcher on the real server, the system's browser and
// the process's streams.
func stdLauncher(srv server, win window, openBrowser func(string) error, smoke bool) *launcher {
	return &launcher{srv: srv, win: win, openBrowser: openBrowser, smoke: smoke, out: os.Stdout, errOut: os.Stderr, exit: os.Exit, getenv: os.Getenv}
}
