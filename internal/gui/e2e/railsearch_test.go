//go:build e2e

package e2e

import (
	"testing"

	"github.com/chromedp/chromedp"
)

// The rail's search box keeps the focus while you type: a word typed key
// by key lands whole, on a product page (whose rail is drawn again as the
// search narrows the form) and on a Help document.
func TestRailSearchKeepsFocus(t *testing.T) {
	e := newEnv(t)
	for _, page := range []string{"/product/term", "/help/docs/README.md"} {
		e.open(page)
		e.wait(`!!document.getElementById("search")`)
		if err := chromedp.Run(e.ctx, chromedp.Click("#search", chromedp.ByQuery), chromedp.KeyEvent("mortality table")); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Value   string `json:"value"`
			Focused bool   `json:"focused"`
		}
		e.js(`(() => { const s = document.getElementById("search"); return { value: s.value, focused: document.activeElement === s }; })()`, &got)
		if got.Value != "mortality table" || !got.Focused {
			t.Errorf("%s: typing into the rail search gives %q (focused %v)", page, got.Value, got.Focused)
		}
	}
}
