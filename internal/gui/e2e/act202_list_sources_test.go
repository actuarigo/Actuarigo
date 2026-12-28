//go:build e2e

package e2e

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// listSources opens a page with an in-force field that holds a list, and
// checks its menu offers Default, Value and the columns, and neither Table
// nor Varies by, which a file format takes for no list.
func (e *env) listSources(page, key string) {
	e.t.Helper()
	e.open(page)
	got := e.menuOf(`[data-inforce-key="` + key + `"]`)
	for _, w := range []string{"default", "value"} {
		if !slices.Contains(got, w) {
			e.t.Errorf("%s: the menu has no %s: %v", key, w, got)
		}
	}
	var column bool
	e.clickSel(`[data-inforce-key="` + key + `"] .src`)
	e.wait(`!!document.querySelector(".kmenu button")`)
	e.js(`[...document.querySelectorAll(".kmenu button:not(:disabled)")].some((b) => b.textContent.includes("In-force column"))`, &column)
	e.js(`(document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })), true)`, nil)
	if !column {
		e.t.Errorf("%s: the menu offers no in-force column", key)
	}
	if slices.Contains(got, "drawer") || slices.Contains(got, "more:Varies by…") {
		e.t.Errorf("%s: the menu offers a source the format refuses: %v", key, got)
	}
}

// listValue picks Value for a list, tries bad (said at the field, nothing
// written), types good, and checks the format's text and the page opened
// again from it.
func (e *env) listValue(page, key, format, bad, good, want string) {
	e.t.Helper()
	field := `[data-inforce-key="` + key + `"]`
	before, _ := os.ReadFile(format)
	e.clickSel(field + " .src")
	e.wait(`!!document.querySelector('.kmenu button[data-value="value"]')`)
	e.clickSel(`.kmenu button[data-value="value"]`)
	e.wait(`!!document.querySelector('` + field + `[data-source=value] input')`)
	e.typeIn(field+" input", bad)
	e.wait(`[...document.querySelectorAll("[data-num-err]")].some((x) => x.textContent.includes("separated by |"))`)
	if now, _ := os.ReadFile(format); string(now) != string(before) {
		e.t.Errorf("%s: %q was written", key, bad)
	}
	e.typeIn(field+" input", good)
	waitFor(e.t, func() bool {
		now, _ := os.ReadFile(format)
		_, v, _ := strings.Cut(string(now), "\n  "+key+":")
		v, _, _ = strings.Cut(v, "\n")
		return strings.Trim(v, ` {}"`) == "value: "+want || strings.Trim(v, ` {}"`) == `value: "`+want
	})
	e.open("/home")
	e.open(page)
	e.wait(`!!document.querySelector('` + field + `[data-source=value] input')`)
	var back string
	e.js(`document.querySelector('`+field+` input').value`, &back)
	if back != want {
		e.t.Errorf("%s reopens at %q, want %q", key, back, want)
	}
}

// policiesOf are the policies a run reads from data through format.
func policiesOf(t *testing.T, format, data string) []*projection.ModelPoint {
	t.Helper()
	l, err := projection.LoadInforceLayout(format)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := projection.NewInforceReader(f, l)
	if err != nil {
		t.Fatal(err)
	}
	var out []*projection.ModelPoint
	for {
		mp, err := r.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		c := mp
		out = append(out, &c)
	}
}

// Fields that hold a list on preneed, term, universal life and fixed
// indexed annuity (ACT-202, K44): only the sources a file format takes for
// a list, and Value takes one, its entries separated by |.
func TestListFieldSources(t *testing.T) {
	e := newEnv(t)
	e.listSources("/product/term/features", "graded_pcts")
	e.listSources("/product/ulsg/features", "sg_lost_guarantees")
	e.listSources("/product/ulsg/features", "sg_failed_last_test")
	e.listSources("/product/fia/features", "strategy_premium_allocation")
	const page, key = "/product/preneed/premiums", "modal_premium_by_policy_year"
	e.listSources(page, key)

	// Names, as the assumptions give them.
	e.open("/home")
	e.listSources("/product/ulsg/features", "sg_lost_guarantees")
	e.listValue("/product/ulsg/features", "sg_lost_guarantees", filepath.Join(e.td, "inforce", "actuarigo_ulsg.yaml"), "nlg|", "nlg", "nlg")

	// One schedule for every policy, every other field read as before.
	e.edit("e2e_projection.yaml", "{name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml", "{name: preneed, product: preneed, inforce: own.csv, inforce_layout: inforce/own.yaml")
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints.csv"))
	rows := strings.Split(string(raw), "\n")
	i := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, "MP3A_M50,") }) // three annual premiums of 260
	data := filepath.Join(e.td, "own.csv")
	os.WriteFile(data, []byte(rows[0]+"\n"+rows[i]+"\n"), 0o644)
	std, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_standard.yaml"))
	own := filepath.Join(e.td, "inforce", "own.yaml")
	os.WriteFile(own, std, 0o644)
	e.open("/home")
	e.open(page)
	e.wait(`!!document.querySelector('[data-inforce-key="` + key + `"] .src')`)
	was := policiesOf(t, own, data)
	e.listValue(page, key, own, "260|abc", "260, 280, 300", "260|280|300")
	now := policiesOf(t, own, data)
	if len(now) != 1 {
		t.Fatalf("%d policies read", len(now))
	}
	for i, mp := range now {
		if !slices.Equal(mp.PremiumByPolicyYear, []float64{260, 280, 300}) {
			t.Fatalf("%s reads %v", mp.ID, mp.PremiumByPolicyYear)
		}
		if mp.PremiumByPolicyYear = was[i].PremiumByPolicyYear; !reflect.DeepEqual(mp, was[i]) {
			t.Fatalf("%s: another field changed", mp.ID)
		}
	}
	e.noErrors("list fields")
}
