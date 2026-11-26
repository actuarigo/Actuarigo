//go:build e2e

package e2e

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/chromedp/chromedp"
)

// The browser fallback's note (DW1): when the window could not start and
// the page opened in the browser, Home shows one quiet note saying so;
// closed, it does not show again this session (back on Home, nor after a
// reload). The server without the fallback shows none (TestHome's Home).
func TestWindowFallbackNote(t *testing.T) {
	e := newEnvSetUp(t, e2eProjection, nil, func(s *gui.Server) { s.OpenedInBrowser() })
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-window-note").length === 1 && document.getElementById("home-window-note").textContent.includes("Actuarigo opened in your browser because its own window could not start on this computer.")`)
	var others int
	e.js(`document.querySelectorAll("#banners .banner, .tag.warn").length`, &others)
	if others != 0 {
		t.Errorf("the fallback added %d banners or warning tags beside its note", others)
	}
	if !e.act(`(() => { const x = document.querySelector("#home-window-note button.x"); if (!x) return false; x.click(); return true; })()`) {
		t.Fatal("the note has no close button")
	}
	e.wait(`!document.getElementById("home-window-note")`)

	// Another page and back to Home: still closed.
	e.open("/liabilities/products")
	e.open("/home")
	e.wait(`document.getElementById("home-summary")`)
	var shown bool
	e.js(`!!document.getElementById("home-window-note")`, &shown)
	if shown {
		t.Error("the note shows again on Home after it was closed")
	}
	// A reload: still closed for the session.
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil {
		t.Fatal(err)
	}
	e.wait(`location.hash === "#/home" && document.getElementById("home-summary")`)
	e.js(`!!document.getElementById("home-window-note")`, &shown)
	if shown {
		t.Error("the note shows again after a reload")
	}
	e.noErrors("the fallback note")
}
