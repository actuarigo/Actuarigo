//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// premiumsRows are a Premiums page's rows: whether the premiums paid to
// date is drawn, the heading of its group, whether it is a sub-row, and
// whether any row of the page is labelled Single premium or the scheduled
// premium is drawn.
type premiumsRows struct {
	Paid, Sub, Single, Scheduled bool
	Group                        string
}

// premiumsPage opens a line's Premiums page, waits for its read-back and
// reads its rows.
func (e *env) premiumsPage(line string) premiumsRows {
	e.t.Helper()
	e.open("/product/" + line + "/premiums")
	e.wait(`!!document.querySelector("[data-readback-for]:not(.pending)")`)
	return e.premiumsRowsNow()
}

func (e *env) premiumsRowsNow() premiumsRows {
	e.t.Helper()
	var r premiumsRows
	e.js(`(() => { const p = document.querySelector("[data-inforce=premiums_paid]"), g = p && p.closest(".kgroup");
		return { Paid: !!p, Sub: !!p && p.classList.contains("sub"), Group: g ? g.dataset.block || "" : "",
			Single: [...document.querySelectorAll("#main .lbl, #main .fname")].some(l => /^\s*Single premium\s*$/.test(l.textContent)),
			Scheduled: !!document.querySelector("[data-scheduled-premium]") }; })()`, &r)
	return r
}

// premiumsPaidShot is a full-page screenshot of the page into E2E_SHOTS.
func (e *env) premiumsPaidShot(name string) {
	e.t.Helper()
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	e.js(`document.querySelectorAll(".toast").forEach(t => t.remove())`, nil) // an earlier save's
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.FullScreenshot(&buf, 100)); err != nil {
		e.t.Logf("screenshot %s: %v", name, err)
		return
	}
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
}

// Premiums right on every product (UI02_3c, CB1): no Premiums page shows
// the premiums paid to date, which are on Current balances, whatever the
// premium type; a deferred annuity has no Single premium row (the single
// premium is a new-sales input), its scheduled premium and mode added
// under Flexible.
func TestPremiumsPaidEveryProduct(t *testing.T) {
	e := newEnv(t)
	onBalances := func(e *env, line string) {
		e.t.Helper()
		e.open("/product/" + line + "/balances")
		e.wait(`!!document.querySelector("#main [data-inforce=premiums_paid]")`)
	}
	for _, line := range []string{"fda", "fia"} {
		type_ := map[string]string{"fda": "account_value.premium_type", "fia": "fixed_indexed_annuity.premium_type"}[line]
		e.open("/product/" + line + "/premiums")
		e.wait(`!!document.querySelector("[id='field-` + type_ + `'] [role=radiogroup]")`)
		e.pick("[id='field-"+type_+"']", "Single")
		e.wait(`!document.querySelector("[data-scheduled-premium]")`)
		if r := e.premiumsRowsNow(); r.Paid || r.Single || r.Scheduled {
			t.Errorf("%s single: %+v; want no premiums paid to date, no single premium, no scheduled premium", line, r)
		}
		e.wait(`!!document.querySelector("[data-readback-for]:not(.pending)")`)
		var words string
		e.js(`document.querySelector("[data-readback-for]").textContent`, &words)
		if !strings.Contains(words, "premiums paid to date") || strings.Contains(words, "single premium from the in-force file") {
			t.Errorf("%s single, the read-back: %q", line, words)
		}
		e.premiumsPaidShot("UI02_3c_premiums_" + line + "_single")
		e.pick("[id='field-"+type_+"']", "Flexible")
		e.wait(`!!document.querySelector("[data-scheduled-premium]") && !!document.querySelector("[id='field-premium.mode'] [data-varied]")`)
		if r := e.premiumsRowsNow(); r.Paid || r.Single || !r.Scheduled {
			t.Errorf("%s flexible: %+v; want the scheduled premium and its mode, no premiums paid to date", line, r)
		}
		e.wait(`!!document.querySelector("[data-readback-for]:not(.pending)") && document.querySelector("[data-readback-for]").textContent.trim() !== ""`)
		e.premiumsPaidShot("UI02_3c_premiums_" + line + "_flexible")
		e.noErrors("premiums " + line)
		e.save() // the page left with no changes pending
		// Saved and opened again: still the scheduled premium.
		if r := e.premiumsPage(line); r.Paid || !r.Scheduled || r.Single {
			t.Errorf("%s flexible, reopened: %+v", line, r)
		}
		onBalances(e, line)
	}
	for _, line := range []string{"ul", "iul", "iswl", "term", "endowment", "preneed"} {
		if r := e.premiumsPage(line); r.Paid || r.Single {
			t.Errorf("%s: %+v; want no premiums paid to date on Premiums", line, r)
		}
		e.premiumsPaidShot("UI02_3c_premiums_" + line)
		e.noErrors("premiums " + line)
		onBalances(e, line)
	}
	// Whatever the premium type: term's premium from a rate per 1,000.
	e.open("/product/term/premiums")
	e.wait(`!!document.querySelector("[id='field-premium.type'] [role=radiogroup]")`)
	e.pick("[id='field-premium.type']", "Rate per 1,000")
	e.wait(`!document.querySelector("[data-scheduled-premium]")`)
	if r := e.premiumsRowsNow(); r.Paid || r.Single {
		t.Errorf("term, a rate per 1,000: %+v", r)
	}
	e.premiumsPaidShot("UI02_3c_premiums_term_rate")
	e.save()
	w := newParEnv(t)
	if r := w.premiumsPage("wl"); r.Paid || r.Single {
		t.Errorf("whole life: %+v", r)
	}
	w.premiumsPaidShot("UI02_3c_premiums_whole_life")
	w.noErrors("premiums whole life")
	onBalances(w, "wl")
}
