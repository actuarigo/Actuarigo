//go:build e2e && sweep

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every section and sub-page of every product: turning each feature off
// and on again and saving leaves its file byte-identical.
func TestProductPagesRoundTripAndFeatures(t *testing.T) {
	e := newEnv(t)
	for line, file := range lines {
		p := filepath.Join(e.td, file)
		before, _ := os.ReadFile(p)
		e.open("/product/" + line)
		// Every section's switches, and its sub-pages' (a sub-page's row on
		// another sub-page leads to a sibling: the minimum cash value).
		var pages []string
		e.js(`[...document.querySelectorAll("#rail nav.list a")].map(a => a.dataset.section)`, &pages)
		seen := map[string]bool{}
		for i := 0; i < len(pages); i++ {
			e.toSection(pages[i])
			var subs []string
			e.js(`[...document.querySelectorAll("#main a[data-sub]")].map(a => a.dataset.sub)`, &subs)
			for _, sub := range subs {
				if pg := strings.SplitN(pages[i], "/", 2)[0] + "/" + sub; !seen[pg] {
					seen[pg] = true
					pages = append(pages, pg)
				}
			}
			var n int
			e.js(`document.querySelectorAll(".feature .switch input, [data-master] .switch input").length`, &n)
			for k := 0; k < n; k++ {
				// Off (confirming a list's removal), then on.
				e.js(fmt.Sprintf(`(async () => {
					const sw = () => document.querySelectorAll(".feature .switch input, [data-master] .switch input")[%d];
					const wait = () => new Promise(r => setTimeout(r, 60));
					if (!sw()) return false;
					sw().click(); await wait();
					const ok = [...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Turn off"); if (ok) { ok.click(); await wait(); }
					if (sw()) sw().click(); await wait();
					return true; })()`, k), nil)
			}
		}
		e.save()
		if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
			t.Errorf("%s: turning every feature off and on changed the file:\n%s", line, firstDiff(before, after))
			os.WriteFile(p, before, 0o644)
		}
		e.noErrors(line)
	}
}
