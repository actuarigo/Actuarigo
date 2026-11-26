//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// DW4: in the desktop window the file pickers are the system's own Open
// dialog (the server's gui.Picker), faked here on the test server.

// nativePicker is the window's Open dialog: it answers path and keeps what
// it was asked (title, mode, folder).
type nativePicker struct {
	mu    sync.Mutex
	path  string
	asked [][3]string
}

func (p *nativePicker) Pick(title, mode, dir string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, [3]string{title, mode, dir})
	return p.path, nil
}

func (p *nativePicker) answer(path string) {
	p.mu.Lock()
	p.path, p.asked = path, nil
	p.mu.Unlock()
}

func (p *nativePicker) got() [][3]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][3]string(nil), p.asked...)
}

// In-force files' Use another file… with the window's dialog: the file
// chosen there fills the line, opened at the line's file's folder, with no
// page browser shown; its Cancel changes nothing. With no dialog (a
// browser tab) the page's own browser opens as before.
func TestNativePicker(t *testing.T) {
	native := &nativePicker{}
	var srv *gui.Server
	e := newEnvSetUp(t, e2eProjection, nil, func(s *gui.Server) { srv = s; s.SetPicker(native) })
	home := filepath.Dir(e.td)
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_term.csv"))
	outside := filepath.Join(home, "native", "term_native.csv")
	os.MkdirAll(filepath.Dir(outside), 0o755)
	os.WriteFile(outside, raw, 0o644)

	e.open("/liabilities/inforce")
	card := func(file string) string { return `!!document.querySelector('.card.ifile[data-file="` + file + `"]')` }
	use := func(file string) {
		e.js(`[...document.querySelectorAll('.card.ifile[data-file="`+file+`"] button')].find((b) => b.textContent === "Use another file…").click()`, nil)
	}
	e.wait(card("modelpoints_term.csv"))
	// The page's own browser is noticed if it ever opens.
	e.js(`(() => { window.__pageBrowser = false; new MutationObserver(() => { if (document.querySelector("dialog .browser")) window.__pageBrowser = true; }).observe(document.body, { childList: true, subtree: true }); return true; })()`, nil)
	pageBrowser := func() bool {
		var b bool
		e.js(`window.__pageBrowser`, &b)
		return b
	}

	// Cancel: nothing changes.
	native.answer("")
	use("modelpoints_term.csv")
	for end := time.Now().Add(20 * time.Second); len(native.got()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the system's dialog was not asked")
		}
	}
	if got := native.got()[0]; got != [3]string{"In-force file for term", "file", e.td} {
		t.Errorf("the dialog was asked %q, want the line's title, a file, at %s", got, e.td)
	}
	e.wait(quiet + " && " + card("modelpoints_term.csv"))
	if pageBrowser() {
		t.Error("Cancel in the system's dialog opened the page's browser")
	}

	// A file chosen fills the line.
	native.answer(outside)
	use("modelpoints_term.csv")
	e.wait(card("term_native.csv"))
	if pageBrowser() {
		t.Error("the page's browser opened with the system's dialog there")
	}

	// No dialog: the page's own browser, as in a browser tab.
	srv.SetPicker(nil)
	use("term_native.csv")
	e.wait(`!!document.querySelector("dialog .browser .entry")`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click()`, nil)
	e.wait(`!document.querySelector("dialog") && ` + card("term_native.csv"))
	e.noErrors("native picker")
}
