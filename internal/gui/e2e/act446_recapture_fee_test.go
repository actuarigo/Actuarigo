//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// ACT-446: a treaty's recapture fee typed, picked as a table or read from
// a column with no recapture year or date was shown on the page, left out
// of the file by Save without a word, and Default once reopened. The
// loader takes such a fee and does not use it (reinsurance/treaty.go): the
// page keeps it in the file, and says once, at the fee, that it is not used.

const (
	act446Pct    = `#treaty-page [data-row="recapture_fee_pct_of_ceded_reserve"]`
	act446Year   = `#treaty-page [data-row="recapture_after_policy_year"] input`
	act446Date   = `#treaty-page [data-row="recapture_date"] input`
	act446Unused = `#treaty-page [data-recapture-fee-unused]`

	act446NoYear = "The recapture fee is not used until a recapture year or date is given."
	act446YRTPct = "A recapture fee as a share of the ceded reserve is not used on a YRT treaty: it cedes no reserve."
)

// act446Env is the item-source model with neither the coinsurance nor the
// funds withheld treaty recaptured, each always in force.
func act446Env(t *testing.T) *env {
	t.Helper()
	e := newItemSrcEnv(t)
	for _, f := range []string{"reinsurance_preneed.yaml", "reinsurance_fda.yaml"} {
		e.write(f, strings.NewReplacer("    recapture_after_policy_year: 10\n", "", "    effective: valuation_date\n", "").Replace(e.readFile(f)))
	}
	return e
}

// write writes the model's file name.
func (e *env) write(name, text string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.td, name), []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// act446Said checks the page says want once ("" for nothing) of a fee held
// that is not used, and shows no error.
func (e *env) act446Said(where, want string) {
	e.t.Helper()
	time.Sleep(400 * time.Millisecond) // the engine's check of the treaty as entered (250 ms after an edit)
	e.quietPage()
	var got struct{ Said, Red []string }
	e.js(`({ Said: [...document.querySelectorAll('`+act446Unused+`')].map((x) => x.textContent), Red: [...document.querySelectorAll("#treaty-page .note.err, #treaty-page .errtext, .banner.bad")].map((x) => x.textContent).filter(Boolean) })`, &got)
	n := 0
	if want != "" {
		n = 1
	}
	if len(got.Said) != n || len(got.Red) != 0 || n == 1 && got.Said[0] != want {
		e.t.Errorf("%s: says %q, errors %q, want said %q", where, got.Said, got.Red, want)
	}
}

// On a treaty of each form, each fee from each source, with no recapture:
// what the page shows before Save is in the file, which loads, and on the
// page reopened, with the one line; a recapture given takes the line away
// and keeps the fee, and cleared again brings it back. On YRT a fee as a
// share of the ceded reserve is not used with one either, and that is said.
func TestAct446RecaptureFeeKept(t *testing.T) {
	e := act446Env(t)
	for _, p := range []isPage{
		{"treaty", "rpre", "treaty:coins_mp5_50", "#treaty-page", "reinsurance_preneed.yaml"},
		{"treaty", "rpre", "treaty:yrt_xs_600", "#treaty-page", "reinsurance_preneed.yaml"},
		{"treaty", "fdare", "treaty:modco_spda_80", "#treaty-page", "reinsurance_fda.yaml"},
	} {
		start, name := e.readFile(p.file), strings.TrimPrefix(p.route, "treaty:")
		for _, key := range []string{"recapture_fee", "recapture_fee_pct_of_ceded_reserve"} {
			for i, source := range []string{"typed", "table", "column", "rules3"} {
				where := p.route + " " + key + " " + source
				sel := `#treaty-page [data-row="` + key + `"]`
				v := srcKindOf(key)
				e.isOpen(p, false)
				e.act446Said(where+", no fee", "")
				want, used := key+": 0.05", "" // used: what is said with a recapture
				if key != "recapture_fee" && strings.Contains(p.route, "yrt") {
					used = act446YRTPct
				}
				switch source {
				case "typed":
					e.typeIn(sel+" input", "0.05")
				case "table":
					e.srcSet(sel, source, v)
					want = key + ": {from_table: " + v.table + "}"
				case "column":
					e.srcSet(sel, source, v)
					want = key + ": {from_inforce: " + v.column + "}"
				case "rules3":
					e.srcSet(sel, source, v)
					want = key + ": [{sex: female, value: "
				}
				src, text := e.srcShown(sel)
				e.act446Said(where+", before Save", act446NoYear)
				check := func(when, unused string) {
					if msg := e.treatySave(); msg != "" {
						t.Fatalf("%s, %s: not saved: %s", where, when, msg)
					}
					if b := treatyBlock(e.readFile(p.file), name); !strings.Contains(b, want) {
						t.Errorf("%s, %s: the file has no %q:\n%s", where, when, want, b)
					}
					if _, err := reinsurance.Load(filepath.Join(e.td, p.file)); err != nil {
						t.Errorf("%s, %s: the saved file does not load: %v", where, when, err)
					}
					e.isOpen(p, false)
					if s, x := e.srcShown(sel); s != src || x != text && source != "rules3" { // the summary counts the "everyone else" rule only once reopened
						t.Errorf("%s, %s: before Save %s %q, reopened %s %q", where, when, src, text, s, x)
					}
					e.act446Said(where+", "+when+", reopened", unused)
				}
				check("no recapture", act446NoYear)
				box, given := act446Year, "7"
				if i == 1 {
					box, given = act446Date, "2031-12-31"
				}
				e.typeIn(box, given)
				e.act446Said(where+", recapture given", used)
				check("recapture given", used)
				e.typeIn(box, "")
				e.act446Said(where+", recapture cleared", act446NoYear)
				check("recapture cleared", act446NoYear)
				if b := treatyBlock(e.readFile(p.file), name); strings.Contains(b, "recapture_after") || strings.Contains(b, "recapture_date") {
					t.Errorf("%s: recapture cleared:\n%s", where, b)
				}
				e.write(p.file, start)
				e.reload()
			}
		}
	}
	e.noErrors("ACT-446")
}

// The same on Takes effect: a ceding commission given, then Always. The
// commission is taken out, and the row says so once; a start chosen again
// brings it back, and it saves.
func TestAct446AlwaysSaysTheCommissionIsLeftOut(t *testing.T) {
	e := act446Env(t)
	p := isPage{"treaty", "rpre", "treaty:coins_mp5_50", "#treaty-page", "reinsurance_preneed.yaml"}
	const sel = `#treaty-page [data-row="initial_ceding_commission"]`
	start := e.readFile(p.file)
	for _, source := range []string{"typed", "table", "column"} {
		v := srcKindOf("initial_ceding_commission")
		said := func() int {
			var n int
			e.js(`document.querySelector("#treaty-page").textContent.split("ceding commission is used only with a start").length - 1`, &n)
			return n
		}
		e.isOpen(p, false)
		e.seg("Takes effect", "valuation_date")
		if source == "typed" {
			e.typeIn(sel+" input", "12")
		} else {
			e.srcSet(sel, source, v)
		}
		src, text := e.srcShown(sel)
		if n := said(); n != 0 {
			t.Errorf("%s, with a start: said %d times", source, n)
		}
		e.seg("Takes effect", "always")
		if s, x := e.srcShown(sel); s != "Default" || x != "" || said() != 1 {
			t.Errorf("%s, Always: shows %s %q, said %d times", source, s, x, said())
		}
		e.seg("Takes effect", "valuation_date")
		if s, x := e.srcShown(sel); s != src || x != text || said() != 0 {
			t.Errorf("%s, a start again: shows %s %q, had %s %q, said %d times", source, s, x, src, text, said())
		}
		if msg := e.treatySave(); msg != "" {
			t.Fatalf("%s: not saved: %s", source, msg)
		}
		if b := treatyBlock(e.readFile(p.file), "coins_mp5_50"); !strings.Contains(b, "initial_ceding_commission:") {
			t.Errorf("%s: not in the file:\n%s", source, b)
		}
		e.isOpen(p, false)
		e.seg("Takes effect", "always")
		if msg := e.treatySave(); msg != "" {
			t.Fatalf("%s: Always not saved: %s", source, msg)
		}
		if b := treatyBlock(e.readFile(p.file), "coins_mp5_50"); strings.Contains(b, "ceding_commission") || strings.Contains(b, "effective") {
			t.Errorf("%s: Always left:\n%s", source, b)
		}
		e.isOpen(p, false)
		if n := said(); n != 0 {
			t.Errorf("%s, Always reopened: said %d times", source, n)
		}
		e.write(p.file, start)
	}
	e.noErrors("ACT-446, Always")
}

// How two of a treaty's inputs go together, one from a table, a column or
// rules: the file is saved as entered, and the page lists what is wrong, once
// and at the treaty, in the words the typed form is refused in. The file saved
// without a word before, and the run stopped at its first policy.
func TestAct446SourcePairsListed(t *testing.T) {
	e := act446Env(t)
	p := isPage{"treaty", "rpre", "treaty:coins_mp5_50", "#treaty-page", "reinsurance_preneed.yaml"}
	e.isOpen(p, false)
	start := e.readFile(p.file)
	for _, c := range []struct {
		key, want string
		before    func()
	}{
		{"initial_ceding_commission", "set Takes effect to the valuation date or a date", func() {}},
		{"initial_ceding_commission_pct_of_ceded_reserve", "set Takes effect to the valuation date or a date", func() {}},
		{"recapture_fee", "give Recapture fee or Recapture fee (% of ceded reserve), not both", func() {
			e.typeIn(act446Year, "7")
			e.typeIn(act446Pct+" input", "0.02")
		}},
	} {
		typed := ""
		for _, source := range []string{"typed", "table", "column", "rules3"} {
			where := c.key + " " + source
			e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); return true; })`, nil)
			e.reload()
			e.isOpen(p, false)
			c.before()
			sel := `#treaty-page [data-row="` + c.key + `"]`
			if source == "typed" {
				e.typeIn(sel+" input", "0.05")
			} else {
				e.srcSet(sel, source, srcKindOf(c.key))
			}
			msg := e.treatySave()
			if source == "typed" {
				if !strings.Contains(msg, c.want) || strings.Contains(msg, "effective") || strings.Contains(msg, "treaties[") || strings.Contains(msg, "recapture_") {
					t.Errorf("%s: the page says %q, want %q", where, msg, c.want)
				}
				if now := e.readFile(p.file); now != start {
					t.Errorf("%s: the refused save changed the file", where)
				}
				typed = strings.TrimPrefix(msg, "✕Not saved:")
				continue
			}
			if msg != "" {
				t.Fatalf("%s: not saved: %s", where, msg)
			}
			if b := treatyBlock(e.readFile(p.file), "coins_mp5_50"); !strings.Contains(b, c.key+":") {
				t.Errorf("%s: not in the file:\n%s", where, b)
			}
			listed := func(when string) {
				time.Sleep(400 * time.Millisecond) // the engine's check of the treaty as entered
				e.quietPage()
				var got []string
				e.js(`[...document.querySelectorAll("#treaty-page [data-engine-error]")].map((x) => x.textContent)`, &got)
				if len(got) != 1 || got[0] != typed {
					t.Errorf("%s, %s: listed %q, want once %q", where, when, got, typed)
				}
			}
			listed("saved")
			e.reload()
			e.isOpen(p, false)
			listed("reopened")
			e.write(p.file, start)
		}
	}
	e.noErrors("ACT-446, sources")
}
