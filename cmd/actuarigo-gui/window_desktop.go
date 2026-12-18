//go:build desktop

package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The program's own window (DW1), with Wails: one window on the local
// server's address (P1), 1440 by 900 or the screen if smaller, never under
// 1100 by 700 (P7), the application, Edit and Window menus on the Mac and
// no menu bar on Windows (P6). Closing it asks the launcher (closing); the
// system's quit (the menu's Quit) closes the window first, so it asks too.

// newWindow is the window, for a build with it.
func newWindow(version string) window { return &desktop{version: version} }

// desktop is the Wails window.
type desktop struct {
	version string
	app     *application.App
	win     *application.WebviewWindow

	menuMu sync.Mutex
	file   []menuEntry // the File menu (setFileMenu)
	live   bool        // the application is running: a new File menu is drawn at once
}

func (d *desktop) run(url string, l *launcher) error {
	d.app = application.New(application.Options{
		Name:        "Actuarigo",
		Description: "Version " + d.version,
		Logger:      slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		// The system's quit goes ahead once a close was let through; else
		// it closes the window, which asks (closing).
		ShouldQuit: func() bool {
			if l.decided() {
				return true
			}
			go func() {
				defer func() {
					if r := recover(); r != nil {
						fmt.Fprintln(os.Stderr, "actuarigo-gui: internal error closing the window:", r)
					}
				}()
				d.win.Close()
			}()
			return false
		},
		// A panic in Wails' event loop is logged; the window stays up.
		PanicHandler: func(p *application.PanicDetails) {
			fmt.Fprintf(os.Stderr, "actuarigo-gui: internal error in the window: %v\n%s\n", p.Error, p.StackTrace)
		},
		// A failure Wails would exit on (no WebView2 on Windows) opens the
		// browser instead (D6).
		ErrorHandler: func(err error) {
			var fatal *application.FatalError
			if errors.As(err, &fatal) {
				l.fallback(err)
			}
			fmt.Fprintln(os.Stderr, "actuarigo-gui:", err)
		},
	})
	if runtime.GOOS == "windows" && !hasWebView2(d.app) {
		return errors.New("Edge's WebView2 is not installed")
	}
	if runtime.GOOS == "darwin" {
		d.menuMu.Lock()
		d.app.Menu.Set(macMenu(d.file))
		d.menuMu.Unlock()
	}
	d.win = d.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     windowTitle("", false),
		URL:       url,
		Width:     windowWidth,
		Height:    windowHeight,
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
		// Zoom, as in a browser (DW2a): Edge's own on Windows, whose
		// WebView2 has it (Ctrl with plus, minus, zero and the wheel);
		// the keys on the Mac, whose WebView has none (zoomKeys).
		ZoomControlEnabled: runtime.GOOS == "windows",
		KeyBindings:        zoomKeys(),
		JS:                 pageReadyJS(),
	})
	d.win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !l.closing() {
			e.Cancel()
		}
	})
	if runtime.GOOS == "darwin" {
		// Open Recent read again when Actuarigo becomes the active app
		// (CL3 item 6): Wails v3.1.0 tells nothing when the File menu opens.
		// (A panic here is Wails' PanicHandler's, logged.)
		d.app.Event.OnApplicationEvent(events.Mac.ApplicationDidBecomeActive, func(*application.ApplicationEvent) { l.activated() })
	}
	d.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		d.startMenu()
		if s := d.app.Screen.GetPrimary(); s != nil {
			if w, h := fitWindow(s.WorkArea.Width, s.WorkArea.Height); w != windowWidth || h != windowHeight {
				d.win.SetSize(w, h)
				d.win.Center()
			}
		}
	})
	return d.app.Run()
}

// zoomKeys are the Mac's zoom keys: Cmd with = or + (shift =) zooms in,
// with - out, with 0 back to actual size, through a browser's steps
// (zoomStep). None on Windows, where the WebView zooms itself.
func zoomKeys() map[string]func(application.Window) {
	if runtime.GOOS != "darwin" {
		return nil
	}
	in := func(w application.Window) { w.SetZoom(zoomStep(w.GetZoom(), true)) }
	out := func(w application.Window) { w.SetZoom(zoomStep(w.GetZoom(), false)) }
	return map[string]func(application.Window){
		"Cmd+=":       in,
		"Cmd+Shift+=": in,
		"Cmd+-":       out,
		"Cmd+0":       func(w application.Window) { w.SetZoom(1) },
	}
}

// hasWebView2 is whether Edge's WebView2, which the window needs on
// Windows, is installed (its version is blank when not).
func hasWebView2(app *application.App) bool {
	v, _ := app.Env.Info().PlatformInfo["WebView2"].(string)
	return v != ""
}

// pageReadyJS is run in the page each time it has loaded (the window's
// JS option, which needs no script of the page's own): it tells Wails the
// page is ready, so the window's ExecJS (pageScript) runs scripts in it.
// Wails waits for its own runtime's ready message before it runs any, and
// the page, served by the program's own server, does not load Wails'
// runtime; without this, a File menu item's script would wait for ever
// (MF2b step 0). Only the Mac has the File menu, so only the Mac sends it.
func pageReadyJS() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	return `window.webkit && window.webkit.messageHandlers && window.webkit.messageHandlers.external && window.webkit.messageHandlers.external.postMessage("wails:runtime:ready");`
}

// macMenu is the Mac's menus (P6): the application menu (About Actuarigo
// with the version, Quit), File (MF2b, the entries fileMenu describes),
// Edit, which also makes the editing keys work in the window, and Window.
func macMenu(file []menuEntry) *application.Menu {
	m := application.NewMenu()
	app := m.AddSubmenu("Actuarigo")
	app.AddRole(application.About)
	app.AddSeparator()
	app.AddRole(application.Quit)
	addEntries(m.AddSubmenu("File"), file)
	edit := m.AddSubmenu("Edit")
	edit.AddRole(application.Undo)
	edit.AddRole(application.Redo)
	edit.AddSeparator()
	edit.AddRole(application.Cut)
	edit.AddRole(application.Copy)
	edit.AddRole(application.Paste)
	edit.AddRole(application.SelectAll)
	win := m.AddSubmenu("Window")
	win.AddRole(application.Minimise)
	win.AddRole(application.Zoom)
	return m
}

// addEntries draws menu entries into m.
func addEntries(m *application.Menu, entries []menuEntry) {
	for _, e := range entries {
		switch {
		case e.separator:
			m.AddSeparator()
		case e.isSub:
			addEntries(m.AddSubmenu(e.label), e.sub)
		default:
			item := m.Add(e.label).SetEnabled(!e.disabled)
			if e.key != "" {
				item.SetAccelerator(e.key)
			}
			if run := e.run; run != nil {
				item.OnClick(func(*application.Context) { run() })
			}
		}
	}
}

// setFileMenu keeps the File menu and, once the application runs, draws
// the Mac's menus again with it, on the main thread. Not on Windows.
func (d *desktop) setFileMenu(items []menuEntry) {
	if runtime.GOOS != "darwin" {
		return
	}
	d.menuMu.Lock()
	d.file = items
	live := d.live
	d.menuMu.Unlock()
	if live {
		application.InvokeAsync(d.drawMenu)
	}
}

// startMenu marks the application running and draws the latest File menu
// (one set while it started would otherwise be missed).
func (d *desktop) startMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	d.menuMu.Lock()
	d.live = true
	d.menuMu.Unlock()
	application.InvokeAsync(d.drawMenu)
}

// drawMenu sets the Mac's menus from the File menu kept.
func (d *desktop) drawMenu() {
	d.menuMu.Lock()
	file := d.file
	d.menuMu.Unlock()
	d.app.Menu.Set(macMenu(file))
}

// pageScript runs js in the page (ExecJS; queued by Wails until the page
// has said it is ready, pageReadyJS).
func (d *desktop) pageScript(js string) {
	if d.win != nil {
		d.win.ExecJS(js)
	}
}

func (d *desktop) ask(message string) bool {
	answer := make(chan bool, 1)
	dlg := d.app.Dialog.Question().SetTitle("Actuarigo").SetMessage(message)
	dlg.AddButton("Quit").OnClick(func() { answer <- true })
	keep := dlg.AddButton("Keep open").OnClick(func() { answer <- false })
	dlg.SetDefaultButton(keep)
	dlg.SetCancelButton(keep)
	dlg.Show()
	select {
	case a := <-answer:
		return a
	default: // closed with neither: keep open
		return false
	}
}

// pick is the system's Open dialog over the window (DW4): a file, or a
// folder for mode "dir", opened at dir. It is called on the server's
// request goroutine. Wails shows it on the main thread and returns at
// once: on the Mac an NSOpenPanel sheet on the window (beginSheetModal-
// ForWindow, so the event loop keeps running), on Windows the Common Item
// Dialog owned by the window (modal, with its own message loop); only this
// goroutine waits for the answer, so the page's other requests go on. The
// Mac's panel shows no title, so the title is its message too. Cancel is
// "": an empty answer on the Mac, Wails' "cancelled by user" error on
// Windows (its cfd.ErrorCancelled, in an internal package).
func (d *desktop) pick(title, mode, dir string) (string, error) {
	dlg := d.app.Dialog.OpenFile().
		CanChooseFiles(mode != "dir").
		CanChooseDirectories(mode == "dir").
		SetTitle(title).
		SetMessage(title).
		AttachToWindow(d.win)
	if dir != "" {
		dlg.SetDirectory(dir)
	}
	path, err := dlg.PromptForSingleSelection()
	if err != nil && err.Error() == "cancelled by user" {
		return "", nil
	}
	return path, err
}

func (d *desktop) setTitle(title string) {
	if d.win != nil {
		d.win.SetTitle(title)
	}
}

func (d *desktop) quit() { d.app.Quit() }
