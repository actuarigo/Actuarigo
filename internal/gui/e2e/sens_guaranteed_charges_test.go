//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// Walk finding 43: on COI and charges (UL, IUL), a charge's row and its
// Guaranteed maximum row in a sensitivity, every product's and one
// product's: each row previews, saves, reopens and restores its own key,
// never the other's.

// guaranteedPair is a charge with a guaranteed maximum (charges.go
// chargeRows), after the block's prefix: its current key, its maximum's,
// the switch it is drawn under (split: the load split at target).
type guaranteedPair struct {
	name, cur, max string
	split, number  bool
}

// guaranteedPairs are the paired rows of COI and charges (the grid of
// finding 43), on UL and IUL alike.
var guaranteedPairs = []guaranteedPair{
	{"premium load", "charges.premium_load_by_policy_year", "charges.guaranteed.premium_load_by_policy_year", false, false},
	{"premium load up to target", "charges.premium_load_up_to_target_by_policy_year", "charges.guaranteed.premium_load_up_to_target_by_policy_year", true, false},
	{"premium load above target", "charges.premium_load_excess_by_policy_year", "charges.guaranteed.premium_load_excess_by_policy_year", true, false},
	{"charge per premium paid", "charges.per_premium_charge", "charges.guaranteed.per_premium_charge", false, true},
	{"policy fee", "charges.policy_fee_monthly", "charges.guaranteed.policy_fee_monthly", false, true},
	{"charge per 1,000 of face", "charges.per_1000_face_monthly_by_policy_year", "charges.guaranteed.per_1000_face_monthly_by_policy_year", false, false},
	{"charge on account value", "charges.pct_of_av_annual", "charges.guaranteed.pct_of_av_annual", false, true},
}

// guaranteedBlocks are the products with the pairs: their line and block.
var guaranteedBlocks = []struct{ line, block, file string }{
	{"ul", "universal_life", "liability_assumptions_ul.yaml"},
	{"iul", "indexed_universal_life", "liability_assumptions_iul.yaml"},
}

// guaranteedBase gives the UL and IUL fixtures every maximum (split:
// the load split at target in place of the single load, current and
// maximum), each maximum unlike its current charge.
func guaranteedBase(t *testing.T, e *env, split bool) {
	t.Helper()
	for _, b := range guaranteedBlocks {
		p := filepath.Join(e.td, b.file)
		raw, _ := os.ReadFile(p)
		s := string(raw)
		const load = "    premium_load_by_policy_year: [0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.04]\n"
		if !strings.Contains(s, load) || !strings.Contains(s, "  charges:\n") || strings.Contains(s, "    guaranteed:\n") {
			t.Fatalf("%s: not the fixture guaranteedBase knows", b.file)
		}
		max := "    guaranteed:\n      per_premium_charge: 1.5\n      policy_fee_monthly: 12\n      per_1000_face_monthly_by_policy_year: [0.08]\n      pct_of_av_annual: 0.0025\n"
		if split {
			s = strings.Replace(s, load, "    premium_load_up_to_target_by_policy_year: [0.05]\n    premium_load_excess_by_policy_year: [0.03]\n", 1)
			max += "      premium_load_up_to_target_by_policy_year: [0.07]\n      premium_load_excess_by_policy_year: [0.09]\n"
		} else {
			max += "      premium_load_by_policy_year: [0.10]\n"
		}
		s = strings.Replace(s, "  charges:\n", "  charges:\n"+max, 1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// guaranteedSens is one sensitivity over the fixtures: every product's
// (line "") or one product's; its file, as first written.
type guaranteedSens struct{ name, line, file string }

// guaranteedSensitivities adds the three sensitivities (every product, UL
// alone, IUL alone), each changing nothing yet, and two tables beside
// them: one number by sex, one list by policy year by sex.
func guaranteedSensitivities(t *testing.T, e *env) []guaranteedSens {
	t.Helper()
	os.MkdirAll(filepath.Join(e.td, "sens"), 0o755)
	os.WriteFile(filepath.Join(e.td, "sens", "max_flat.csv"), []byte("sex,value\nmale,0.013\nfemale,0.014\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "sens", "max_by_year.csv"), []byte("sex,policy_year,rate\nmale,1,0.11\nfemale,1,0.12\n"), 0o644)
	all := filepath.Join(e.td, "sens", "all_max.yaml")
	os.WriteFile(all, []byte("format_version: 2\n"), 0o644)
	e.addSens("every_max", "", all)
	out := []guaranteedSens{{"every_max", "", all}}
	for _, b := range guaranteedBlocks {
		f := filepath.Join(e.td, "sens", b.line+"_max.yaml")
		os.WriteFile(f, []byte("format_version: 2\n\nextends: ../"+b.file+"\n"), 0o644)
		e.addSens(b.line+"_max", b.line, f)
		out = append(out, guaranteedSens{b.line + "_max", b.line, f})
	}
	return out
}

// pairRow is the selector of a pair's row: its current (max false) or its
// Guaranteed maximum, for a block.
func pairRow(block string, p guaranteedPair, max bool) string {
	k := p.cur
	if max {
		k = p.max
	}
	return "[data-paired='" + block + "." + p.cur + "'] [data-varied='" + block + "." + k + "']"
}

// rowState is a row's source (its .num's data-source) and its text.
func (e *env) rowState(sel string) (string, string) {
	e.t.Helper()
	var r []string
	e.js(`(() => { const n = document.querySelector(`+jsString(sel+" .num[data-source]")+`); if (!n) return ["", ""]; const i = n.querySelector("input"); return [n.dataset.source, i ? i.value : ((n.querySelector(".txt") || {}).textContent || "")]; })()`, &r)
	return r[0], r[1]
}

// pickBase picks Base on a row, saying Use the base when asked (a row
// holding a typed value, rules or a table).
func (e *env) pickBase(sel string) {
	e.t.Helper()
	e.sensPick(sel, "base")
	var ok bool
	e.js(`(async () => {
		for (let i = 0; i < 20; i++) {
			const d = document.querySelector("dialog[open] .dfoot .primary");
			if (d) { d.click(); return true; }
			const n = document.querySelector(`+jsString(sel+" .num[data-source]")+`);
			if (n && n.dataset.source === "base") return true;
			await new Promise((r) => setTimeout(r, 50));
		}
		return false; })()`, &ok)
	// (A split load's last current back on Base is the split on Base: its
	// rows go where the base has it off.)
	e.wait(`(document.querySelector(` + jsString(sel+" .num[data-source]") + `) || {dataset: {source: "base"}}).dataset.source === "base"`)
}

// The previews each row shows on Base, by sensitivity kind ("every",
// "one"), block and pair name: the current's and the maximum's own.
// (Every product's UL reads its two lines, ul and ulsg, which differ on
// the maximums and the split: each product's own.)
var guaranteedPreviews = map[string]map[string]map[string][2]string{
	"every": {
		"universal_life": {
			"premium load": {"8%, 8%, 8%, …", "each product's own"}, "premium load up to target": {"each product's own", "each product's own"},
			"premium load above target": {"each product's own", "each product's own"}, "charge per premium paid": {"blank — runs as 0", "each product's own"},
			"policy fee": {"9", "each product's own"}, "charge per 1,000 of face": {"0.07, 0.07, 0.07, …", "each product's own"},
			"charge on account value": {"0.15%", "each product's own"},
		},
		"indexed_universal_life": {
			"premium load": {"8%, 8%, 8%, …", "10% every year"}, "premium load up to target": {"5% every year", "7% every year"},
			"premium load above target": {"3% every year", "9% every year"}, "charge per premium paid": {"blank — runs as 0", "1.5"},
			"policy fee": {"9", "12"}, "charge per 1,000 of face": {"0.07, 0.07, 0.07, …", "0.08 every year"},
			"charge on account value": {"0.1%", "0.25%"},
		},
	},
	"one": {
		"universal_life": {
			"premium load": {"By policy year · 2 steps", "0.1"}, "premium load up to target": {"0.05", "0.07"},
			"premium load above target": {"0.03", "0.09"}, "charge per premium paid": {"blank — runs as 0", "1.5"},
			"policy fee": {"9", "12"}, "charge per 1,000 of face": {"By policy year · 2 steps", "0.08"},
			"charge on account value": {"0.0015", "0.0025"},
		},
		"indexed_universal_life": {
			"premium load": {"By policy year · 2 steps", "0.1"}, "premium load up to target": {"0.05", "0.07"},
			"premium load above target": {"0.03", "0.09"}, "charge per premium paid": {"blank — runs as 0", "1.5"},
			"policy fee": {"9", "12"}, "charge per 1,000 of face": {"By policy year · 2 steps", "0.08"},
			"charge on account value": {"0.001", "0.0025"},
		},
	},
}

// kind is a sensitivity's kind in guaranteedPreviews.
func (s guaranteedSens) kind() string {
	if s.line == "" {
		return "every"
	}
	return "one"
}

// guaranteedCase is one pair on one product of one sensitivity.
type guaranteedCase struct {
	block string
	pair  guaranteedPair
}

// cases are a sensitivity's pairs on the base (split: the load split at
// target): every product's on UL and IUL, one product's on its own.
func (s guaranteedSens) cases(split bool) []guaranteedCase {
	var out []guaranteedCase
	for _, b := range guaranteedBlocks {
		if s.line != "" && s.line != b.line {
			continue
		}
		for _, p := range guaranteedPairs {
			if p.split == split {
				out = append(out, guaranteedCase{b.block, p})
			}
		}
	}
	return out
}

// skip are the cases a choice is made on: all of them (Default on both
// split currents is each part blank, the split kept: not the switch's Off).
func (s guaranteedSens) skip(split, max bool, ch guaranteedChoice) []guaranteedCase {
	return s.cases(split)
}

// openCharges opens a sensitivity's COI and charges afresh.
func (e *env) openCharges(s guaranteedSens) {
	e.t.Helper()
	e.open("/sensitivities/all")
	e.open(sensRoute(s.name, s.line, "charges"))
	e.wait(`!!document.querySelector("[data-paired]") && !!document.querySelector("[data-coi-max]")`)
}

// guaranteedEnv is the e2e model with the maximums (split: the load split
// at target) and the three sensitivities; the base files' bytes, checked
// unchanged when the test ends (decision 5).
func guaranteedEnv(t *testing.T, split bool) (*env, []guaranteedSens) {
	t.Helper()
	return guaranteedEnvWith(t, split, nil)
}

// guaranteedEnvWith is guaranteedEnv with each base file then edited.
func guaranteedEnvWith(t *testing.T, split bool, edit func(string) string) (*env, []guaranteedSens) {
	t.Helper()
	e := newEnv(t)
	guaranteedBase(t, e, split)
	if edit != nil {
		for _, b := range guaranteedBlocks {
			p := filepath.Join(e.td, b.file)
			raw, _ := os.ReadFile(p)
			os.WriteFile(p, []byte(edit(string(raw))), 0o644)
		}
	}
	base := map[string][]byte{}
	for _, b := range guaranteedBlocks {
		base[b.file], _ = os.ReadFile(filepath.Join(e.td, b.file))
	}
	t.Cleanup(func() {
		for f, was := range base {
			if now, _ := os.ReadFile(filepath.Join(e.td, f)); string(now) != string(was) {
				t.Errorf("a sensitivity's save wrote the base file %s", f)
			}
		}
	})
	return e, guaranteedSensitivities(t, e)
}

// leafOf is a key's value in a sensitivity file (a path under block),
// and whether the file has it.
func leafOf(t *testing.T, file, block, key string) (any, bool) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s does not parse: %v\n%s", file, err, raw)
	}
	var at any = doc[block]
	for _, p := range strings.Split(key, ".") {
		m, ok := at.(map[string]any)
		if !ok {
			return nil, false
		}
		if at, ok = m[p]; !ok {
			return nil, false
		}
	}
	return at, true
}

// TestSensGuaranteedPreview (finding 43, b): before any edit, on every
// product and on one product, each row of every pair is on Base and
// previews its own setting: the maximum's, never the current charge's.
// A maximum the base leaves blank (no maximum) previews as the product
// page says it: "blank — runs as none".
func TestSensGuaranteedPreview(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%v", split), func(t *testing.T) {
			e, sens := guaranteedEnv(t, split)
			for _, s := range sens {
				e.openCharges(s)
				for _, c := range s.cases(split) {
					want := guaranteedPreviews[s.kind()][c.block][c.pair.name]
					cs, ct := e.rowState(pairRow(c.block, c.pair, false))
					ms, mt := e.rowState(pairRow(c.block, c.pair, true))
					if cs != "base" || ct != want[0] {
						t.Errorf("%s %s %s: the current row %s %q, want base %q", s.name, c.block, c.pair.name, cs, ct, want[0])
					}
					if ms != "base" || mt != want[1] {
						t.Errorf("%s %s %s: the Guaranteed maximum row %s %q, want base %q", s.name, c.block, c.pair.name, ms, mt, want[1])
					}
				}
			}
			e.noErrors("guaranteed previews")
		})
	}
	t.Run("blank maximums", func(t *testing.T) {
		e, sens := guaranteedEnvWith(t, false, func(s string) string {
			return strings.Replace(strings.Replace(s, "      per_premium_charge: 1.5\n", "", 1), "      policy_fee_monthly: 12\n", "", 1)
		})
		blank := []guaranteedPair{guaranteedPairs[3], guaranteedPairs[4]}
		// The product page's words for a blank maximum.
		e.open("/product/ul/charges")
		e.wait(`!!document.querySelector("[data-paired]")`)
		var product string
		e.js(`(() => { const i = document.querySelector(`+jsString(pairRow("universal_life", blank[1], true)+" .num input")+`); return i ? i.value + "|" + i.placeholder : "no input"; })()`, &product)
		const words = "blank — runs as none"
		if product != "|"+words {
			t.Errorf("the product page's blank maximum reads %q, want %q", product, words)
		}
		for _, s := range sens {
			e.openCharges(s)
			for _, b := range guaranteedBlocks {
				if s.line != "" && s.line != b.line {
					continue
				}
				for _, p := range blank {
					if st, tx := e.rowState(pairRow(b.block, p, true)); st != "base" || tx != words {
						t.Errorf("%s %s %s: a blank maximum previews %s %q, want base %q", s.name, b.block, p.name, st, tx, words)
					}
				}
			}
		}
		e.noErrors("blank maximums")
	})
}

// guaranteedChoice is a choice a row's source menu offers, as the test
// makes it and as the file and the reopened row read it.
type guaranteedChoice struct {
	name   string
	source string // the reopened row's data-source
}

var guaranteedChoices = []guaranteedChoice{{"default", "default"}, {"value", "value"}, {"table", "table"}, {"varies", "varies"}}

// choose makes a choice on a row (number: a number's, else a list by
// policy year's), its value told apart by max (the maximum's 0.11 or
// 0.13, the current's 0.06 or 0.07: in every row's range).
func (e *env) choose(sel string, ch guaranteedChoice, number, max bool, dir string) {
	e.t.Helper()
	v := "0.06"
	if max {
		v = "0.11"
	}
	if number && max {
		v = "0.13"
	} else if number {
		v = "0.07"
	}
	switch ch.name {
	case "default":
		e.sensPick(sel, "default")
		e.wait(`document.querySelector(` + jsString(sel+" .num[data-source]") + `).dataset.source === "default"`)
	case "value":
		e.sensPick(sel, "value")
		e.wait(`!!document.querySelector(` + jsString(sel+" .num input") + `)`)
		e.typeIn(sel+" .num input", v)
	case "table":
		tb := "max_by_year.csv"
		if number {
			tb = "max_flat.csv"
		}
		e.chooseTable(sel, filepath.Join(dir, tb))
		e.wait(`document.querySelector(` + jsString(sel+" .num[data-source]") + `).dataset.source === "table"`)
	case "varies":
		e.sensPick(sel, "more:Varies by…")
		e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:sex']:not(:disabled)")`)
		e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:sex']")
		first := sel + " [data-branch='female']"
		e.wait(`!!document.querySelector(` + jsString(first) + `)`)
		e.sensPick(first, "value")
		e.wait(`!!document.querySelector(` + jsString(first+" .num input") + `)`)
		e.typeIn(first+" .num input", v)
	}
}

// chosenLeaf checks a file's value of a key for a choice (number: a
// number's).
func chosenLeaf(ch guaranteedChoice, number, max bool, v any) bool {
	want := 0.06
	if number && max {
		want = 0.13
	} else if number {
		want = 0.07
	} else if max {
		want = 0.11
	}
	num := func(x any) bool {
		f, ok := x.(float64)
		if !ok {
			if i, ok := x.(uint64); ok {
				f = float64(i)
			} else if i, ok := x.(int64); ok {
				f = float64(i)
			} else {
				return false
			}
		}
		return f == want
	}
	typed := func(x any) bool {
		if number {
			return num(x)
		}
		l, ok := x.([]any)
		return ok && len(l) == 1 && num(l[0])
	}
	switch ch.name {
	case "default":
		return v == nil
	case "value":
		return typed(v)
	case "table":
		m, ok := v.(map[string]any)
		return ok && len(m) == 1 && m["from_table"] != nil && strings.HasPrefix(fmt.Sprint(m["from_table"]), "max_")
	case "varies":
		l, ok := v.([]any)
		if !ok || len(l) == 0 {
			return false
		}
		r, ok := l[0].(map[string]any)
		return ok && r["sex"] == "female" && typed(r["value"])
	}
	return false
}

// seedFlatExtra gives a sensitivity a change of its own beside the charges (the
// flat extra on each product it changes) and saves it: the file's bytes
// then are what a Base restores (f).
func (e *env) seedFlatExtra(s guaranteedSens) []byte {
	e.t.Helper()
	e.openCharges(s)
	for _, b := range guaranteedBlocks {
		if s.line != "" && s.line != b.line {
			continue
		}
		sel := "[id='field-" + b.block + ".coi.flat_extra']"
		e.sensPick(sel, "value")
		e.wait(`!!document.querySelector(` + jsString(sel+" .num input") + `)`)
		e.typeIn(sel+" .num input", "0.5")
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.t.Fatalf("%s: the seed was not saved", s.name)
	}
	raw, _ := os.ReadFile(s.file)
	return raw
}

// guaranteedOneRow changes one row of every pair (max: the Guaranteed
// maximum, else the current) with each choice, on every product and one
// product: the file holds that row's key and nothing of its partner's;
// reopened, the row holds the choice and its partner is on Base with its
// own preview; Base on the row puts the file back byte for byte.
func guaranteedOneRow(t *testing.T, max bool) {
	// The bases: the single load with its pairs; the split base with the
	// split pairs; the single load with the split pairs, the switch turned
	// On first (nothing written by it), the walk's own case.
	for _, base := range []struct {
		name               string
		fixtureSplit, pair bool
	}{{"single", false, false}, {"split", true, true}, {"split over single", false, true}} {
		t.Run(base.name, func(t *testing.T) {
			over := base.pair && !base.fixtureSplit
			e, sens := guaranteedEnv(t, base.fixtureSplit)
			for _, s := range sens {
				orig := e.seedFlatExtra(s)
				for _, ch := range guaranteedChoices {
					where := fmt.Sprintf("%s %s %s", base.name, s.name, ch.name)
					e.openCharges(s)
					if over {
						e.clickSel("#feature-premium_load_at_target label[data-switch=on]")
						e.wait(`!!document.querySelector("[data-paired$='.charges.premium_load_excess_by_policy_year'] [data-varied]")`)
					}
					partner := map[string]string{}
					for _, c := range s.skip(base.pair, max, ch) {
						_, partner[c.block+c.pair.name] = e.rowState(pairRow(c.block, c.pair, !max))
						e.choose(pairRow(c.block, c.pair, max), ch, c.pair.number, max, filepath.Join(e.td, "sens"))
					}
					var saved bool
					e.js(saveClick, &saved)
					var msg string
					e.js(`[...document.querySelectorAll(".banner, .toast, .errtext")].map(x => x.textContent).filter(Boolean).join(" | ")`, &msg)
					if !saved || strings.Contains(msg, "does not load") {
						raw, _ := os.ReadFile(s.file)
						t.Fatalf("%s: saved %v: %s\n%s", where, saved, msg, raw)
					}
					raw, _ := os.ReadFile(s.file)
					for _, c := range s.skip(base.pair, max, ch) {
						mine, theirs := c.pair.cur, c.pair.max
						if max {
							mine, theirs = theirs, mine
						}
						if v, ok := leafOf(t, s.file, c.block, mine); !ok || !chosenLeaf(ch, c.pair.number, max, v) {
							t.Errorf("%s %s %s: %s is %v (written %v):\n%s", where, c.block, c.pair.name, mine, v, ok, raw)
						}
						if v, ok := leafOf(t, s.file, c.block, theirs); ok {
							t.Errorf("%s %s %s: the partner %s written: %v", where, c.block, c.pair.name, theirs, v)
						}
						// A maximum alone over the single load: the current load
						// stays the base's (nothing of it written).
						if max && over {
							if v, ok := leafOf(t, s.file, c.block, guaranteedPairs[0].cur); ok {
								t.Errorf("%s %s: the current single load written: %v", where, c.block, v)
							}
						}
					}
					e.openCharges(s)
					if base.pair {
						var sw string
						e.js(`document.querySelector("#feature-premium_load_at_target [data-sens-switch]").dataset.sensSwitch`, &sw)
						if over && sw != "on" || !over && sw == "off" {
							t.Errorf("%s: the split switch reopens %q", where, sw)
						}
					}
					for _, c := range s.skip(base.pair, max, ch) {
						if st, _ := e.rowState(pairRow(c.block, c.pair, max)); st != ch.source {
							t.Errorf("%s %s %s: reopened, the changed row is on %q, want %q", where, c.block, c.pair.name, st, ch.source)
						}
						other := partner[c.block+c.pair.name]
						if !over {
							want := guaranteedPreviews[s.kind()][c.block][c.pair.name]
							if other = want[1]; max {
								other = want[0]
							}
						}
						if st, tx := e.rowState(pairRow(c.block, c.pair, !max)); st != "base" || tx != other {
							t.Errorf("%s %s %s: reopened, its partner is %s %q, want base %q", where, c.block, c.pair.name, st, tx, other)
						}
					}
					if base.pair {
						e.runSens(s, base.fixtureSplit)
					}
					for _, c := range s.skip(base.pair, max, ch) {
						e.pickBase(pairRow(c.block, c.pair, max))
					}
					e.js(saveClick, &saved)
					if raw, _ := os.ReadFile(s.file); !reflect.DeepEqual(raw, orig) {
						t.Errorf("%s: Base on each row did not put the file back:\n%s\nwas:\n%s", where, raw, orig)
					}
				}
			}
			e.noErrors("guaranteed rows")
		})
	}
}

// TestSensGuaranteedMaxOnly (finding 43, c and f): the Guaranteed maximum
// alone, every choice; the current charge untouched; Default on each
// split maximum on its own.
func TestSensGuaranteedMaxOnly(t *testing.T) {
	guaranteedOneRow(t, true)
	guaranteedSplitDefault(t, true)
}

// TestSensGuaranteedCurrentOnly (finding 43, c's mirror): the current
// charge alone; the Guaranteed maximum untouched; Default on each split
// current on its own.
func TestSensGuaranteedCurrentOnly(t *testing.T) {
	guaranteedOneRow(t, false)
	guaranteedSplitDefault(t, false)
}

// guaranteedSplitDefault picks Default on each row of the load split at
// target on its own (max: each part's maximum, else each current part),
// over a split base, in each sensitivity: the save is not refused and the
// file loads (a blank part runs as its blank meaning: a current part a
// load of 0, a maximum's part no maximum), the file holds that row's key
// as ~ and nothing of its partner's, the row reopens on Default with the
// split still on, the sensitivity runs, and Base puts the file back byte
// for byte.
func guaranteedSplitDefault(t *testing.T, max bool) {
	t.Run("split default each row", func(t *testing.T) {
		e, sens := guaranteedEnv(t, true)
		def := guaranteedChoices[0]
		for _, s := range sens {
			orig := e.seedFlatExtra(s)
			for _, c := range s.cases(true) {
				where := fmt.Sprintf("%s %s %s (max %v)", s.name, c.block, c.pair.name, max)
				e.openCharges(s)
				row := pairRow(c.block, c.pair, max)
				e.choose(row, def, c.pair.number, max, "")
				var saved bool
				e.js(saveClick, &saved)
				var msg string
				e.js(`[...document.querySelectorAll(".banner, .toast")].map(x => x.textContent).join(" | ")`, &msg)
				raw, _ := os.ReadFile(s.file)
				if !saved || strings.Contains(msg, "does not load") {
					t.Errorf("%s: saved %v: %s\n%s", where, saved, msg, raw)
				}
				mine, theirs := c.pair.cur, c.pair.max
				if max {
					mine, theirs = theirs, mine
				}
				if v, ok := leafOf(t, s.file, c.block, mine); !ok || v != nil {
					t.Errorf("%s: %s is %v (written %v), want ~:\n%s", where, mine, v, ok, raw)
				}
				if v, ok := leafOf(t, s.file, c.block, theirs); ok {
					t.Errorf("%s: the partner %s written: %v", where, theirs, v)
				}
				e.openCharges(s)
				if st, _ := e.rowState(row); st != "default" {
					t.Errorf("%s: reopened on %q, want default", where, st)
				}
				var sw string
				e.js(`document.querySelector("#feature-premium_load_at_target [data-sens-switch]").dataset.sensSwitch`, &sw)
				var other string
				for _, p := range guaranteedPairs {
					if p.split && p.name != c.pair.name {
						other = pairRow(c.block, p, false)
					}
				}
				var drawn bool
				e.js(`!!document.querySelector(`+jsString(other)+`)`, &drawn)
				if sw == "off" || !drawn {
					t.Errorf("%s: the split switch reopens %q, its other part drawn %v", where, sw, drawn)
				}
				e.runSens(s, true)
				e.pickBase(row)
				e.js(saveClick, &saved)
				if raw, _ := os.ReadFile(s.file); !reflect.DeepEqual(raw, orig) {
					t.Errorf("%s: Base did not put the file back:\n%s\nwas:\n%s", where, raw, orig)
				}
			}
		}
		e.noErrors("split default each row")
	})
}

// TestSensGuaranteedBothRows (finding 43, d): a save changing both rows
// stores both: the per 1,000 charge's current and maximum; the four of
// the split premium load, the switch reopening as the page left it, over
// a base with the single load (the walk's case: the save leaves the
// single load and its maximum blank, ~, in place of the split, so the file
// loads and the sensitivities run) and over a base already split. Base on
// each row puts the file back byte for byte.
func TestSensGuaranteedBothRows(t *testing.T) {
	for _, split := range []bool{false, true} {
		t.Run(fmt.Sprintf("split=%v", split), func(t *testing.T) {
			e, sens := guaranteedEnv(t, split)
			for _, s := range sens {
				orig := e.seedFlatExtra(s)
				e.openCharges(s)
				var both []guaranteedCase
				for _, b := range guaranteedBlocks {
					if s.line != "" && s.line != b.line {
						continue
					}
					both = append(both, guaranteedCase{b.block, guaranteedPairs[5]}, guaranteedCase{b.block, guaranteedPairs[1]}, guaranteedCase{b.block, guaranteedPairs[2]})
				}
				if !split {
					e.clickSel("#feature-premium_load_at_target label[data-switch=on]")
					e.wait(`!!document.querySelector("[data-paired$='.charges.premium_load_excess_by_policy_year'] [data-varied]")`)
				}
				value := guaranteedChoices[1]
				for _, c := range both {
					e.choose(pairRow(c.block, c.pair, false), value, c.pair.number, false, "")
					e.choose(pairRow(c.block, c.pair, true), value, c.pair.number, true, "")
				}
				var saved bool
				e.js(saveClick, &saved)
				var msg string
				e.js(`[...document.querySelectorAll(".banner, .toast")].map(x => x.textContent).join(" | ")`, &msg)
				raw, _ := os.ReadFile(s.file)
				if !saved || strings.Contains(msg, "does not load") {
					t.Fatalf("%s: saved %v: %s\n%s", s.name, saved, msg, raw)
				}
				for _, c := range both {
					for _, max := range []bool{false, true} {
						k := c.pair.cur
						if max {
							k = c.pair.max
						}
						if v, ok := leafOf(t, s.file, c.block, k); !ok || !chosenLeaf(value, c.pair.number, max, v) {
							t.Errorf("%s %s: %s is %v (written %v):\n%s", s.name, c.block, k, v, ok, raw)
						}
					}
				}
				// Over the single load, the single load and its maximum are
				// written blank: the loader takes the split or the single load.
				for _, b := range guaranteedBlocks {
					if s.line != "" && s.line != b.line {
						continue
					}
					for _, k := range []string{guaranteedPairs[0].cur, guaranteedPairs[0].max} {
						v, ok := leafOf(t, s.file, b.block, k)
						if !split && (!ok || v != nil) {
							t.Errorf("%s %s: over the single load, %s is %v (written %v), want ~:\n%s", s.name, b.block, k, v, ok, raw)
						}
						if split && s.line != "" && ok {
							t.Errorf("%s %s: over a split base, %s written: %v", s.name, b.block, k, v)
						}
					}
				}
				e.openCharges(s)
				var sw string
				e.js(`document.querySelector("#feature-premium_load_at_target [data-sens-switch]").dataset.sensSwitch`, &sw)
				if sw != "on" {
					t.Errorf("%s: the split switch reopens %q, want on", s.name, sw)
				}
				for _, c := range both {
					for _, max := range []bool{false, true} {
						want := "0.06"
						if max {
							want = "0.11"
						}
						if st, tx := e.rowState(pairRow(c.block, c.pair, max)); st != "value" || tx != want {
							t.Errorf("%s %s %s (max %v): reopened %s %q, want value %q", s.name, c.block, c.pair.name, max, st, tx, want)
						}
					}
				}
				// The sensitivity runs (every product's over every UL and IUL
				// line; one product's over its own).
				e.runSens(s, split)
				// Base in either order: over the single load the currents first
				// (the walk's orphan order: the maximums keep the split on and
				// their rows, saved, reopened and run between), over the split
				// base the maximums first.
				order := []bool{true, false}
				if !split {
					order = []bool{false, true}
				}
				for i, max := range order {
					for _, c := range both {
						e.pickBase(pairRow(c.block, c.pair, max))
					}
					if i > 0 || split {
						continue
					}
					e.js(saveClick, &saved)
					e.js(`[...document.querySelectorAll(".banner, .toast")].map(x => x.textContent).join(" | ")`, &msg)
					if strings.Contains(msg, "does not load") {
						t.Errorf("%s: the currents back on Base: %s", s.name, msg)
					}
					e.openCharges(s)
					e.js(`document.querySelector("#feature-premium_load_at_target [data-sens-switch]").dataset.sensSwitch`, &sw)
					if sw != "on" {
						t.Errorf("%s: the currents back on Base, the switch reopens %q with the maximums the file's own", s.name, sw)
					}
					for _, c := range both {
						if st, tx := e.rowState(pairRow(c.block, c.pair, true)); st != "value" || tx != "0.11" {
							t.Errorf("%s %s %s: the maximum, its current on Base, reopened %s %q", s.name, c.block, c.pair.name, st, tx)
						}
					}
					e.runSens(s, split)
				}
				e.js(saveClick, &saved)
				if raw, _ := os.ReadFile(s.file); !reflect.DeepEqual(raw, orig) {
					t.Errorf("%s: Base on each row did not put the file back:\n%s\nwas:\n%s", s.name, raw, orig)
				}
			}
			e.noErrors("guaranteed both rows")
		})
	}
}

// runSens runs a sensitivity of the e2e model as the command line does
// (runner.Run on the run file, the sensitivities file named), over its
// lines: it must run.
func (e *env) runSens(s guaranteedSens, split bool) string {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Lines, o.Out = "ul,ulsg,iul", e.t.TempDir()
	if s.line != "" {
		o.Lines = s.line
	}
	// A sensitivities file naming this one alone (the model's names others,
	// over lines not run here).
	entry := "    lines:\n      " + s.line + ": " + filepath.Base(s.file) + "\n"
	if s.line == "" {
		entry = "    all_lines: " + filepath.Base(s.file) + "\n"
	}
	o.Sensitivities = filepath.Join(filepath.Dir(s.file), "run_"+s.name+".yaml")
	os.WriteFile(o.Sensitivities, []byte("format_version: 2\n\nsensitivities:\n  - name: "+s.name+"\n"+entry), 0o644)
	defer os.Remove(o.Sensitivities)
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Errorf("%s (split base %v): the run with the sensitivities failed: %v", s.name, split, err)
		return o.Out
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities", s.name)); err != nil {
		e.t.Errorf("%s: no results of the sensitivity: %v", s.name, err)
	}
	return o.Out
}

// columnSum is a column's total over a line's aggregate cash flows in a
// run's output (sens: the sensitivity's, "" the base's).
func columnSum(t *testing.T, out, sens, line, col string) float64 {
	t.Helper()
	p := filepath.Join(out, line, "aggregate_cashflows.csv")
	if sens != "" {
		p = filepath.Join(out, "sensitivities", sens, line, "aggregate_cashflows.csv")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	head := strings.Split(rows[0], ",")
	j := slices.Index(head, col)
	if j < 0 {
		t.Fatalf("%s: no column %s", p, col)
	}
	sum := 0.0
	for _, r := range rows[1:] {
		x, _ := strconv.ParseFloat(strings.Split(r, ",")[j], 64)
		sum += x
	}
	return sum
}

// splitSwitch is the split switch's state as drawn.
func (e *env) splitSwitch() string {
	e.t.Helper()
	var sw string
	e.js(`(document.querySelector("#feature-premium_load_at_target [data-sens-switch]") || {dataset: {}}).dataset.sensSwitch || ""`, &sw)
	return sw
}

// lineOf is the line a block's product runs on in the e2e model.
func lineOf(block string) string {
	for _, b := range guaranteedBlocks {
		if b.block == block {
			return b.line
		}
	}
	return ""
}

// TestSensGuaranteedSplitOwnSingle (review finding 2): over a base with no
// single premium load and no single maximum, a sensitivity that set them
// itself (6%, 11%) then gives the split its own values: the save writes
// the sensitivity's single load and single maximum ~ (the loader takes one
// or the other) and loads; Base on the split rows gives the 6% and 11%
// back, the file byte for byte. Given again, saved and reopened, the
// switch is on and the sensitivity runs. (Once reopened, the file no
// longer holds the earlier 6%: Base then gives the base's, none.)
func TestSensGuaranteedSplitOwnSingle(t *testing.T) {
	e, sens := guaranteedEnvWith(t, false, func(s string) string {
		s = strings.Replace(s, "    premium_load_by_policy_year: [0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.08, 0.04]\n", "", 1)
		return strings.Replace(s, "      premium_load_by_policy_year: [0.10]\n", "", 1)
	})
	for _, s := range sens {
		e.seedFlatExtra(s)
		var blocks []string
		for _, b := range guaranteedBlocks {
			if s.line == "" || s.line == b.line {
				blocks = append(blocks, b.block)
			}
		}
		e.openCharges(s)
		for _, b := range blocks {
			e.choose(pairRow(b, guaranteedPairs[0], false), guaranteedChoices[1], false, false, "")
			e.choose(pairRow(b, guaranteedPairs[0], true), guaranteedChoices[1], false, true, "")
		}
		var saved bool
		e.js(saveClick, &saved)
		own, _ := os.ReadFile(s.file)
		for _, b := range blocks {
			if v, ok := leafOf(t, s.file, b, guaranteedPairs[0].cur); !ok || !chosenLeaf(guaranteedChoices[1], false, false, v) {
				t.Fatalf("%s %s: the sensitivity's own single load not written:\n%s", s.name, b, own)
			}
		}
		up := guaranteedPairs[1]
		split := func() {
			e.openCharges(s)
			e.clickSel("#feature-premium_load_at_target label[data-switch=on]")
			e.wait(`!!document.querySelector("[data-paired$='.charges.premium_load_excess_by_policy_year'] [data-varied]")`)
			for _, b := range blocks {
				e.choose(pairRow(b, up, false), guaranteedChoices[1], false, false, "")
				e.choose(pairRow(b, up, true), guaranteedChoices[1], false, true, "")
			}
			e.js(saveClick, &saved)
			var msg string
			e.js(`[...document.querySelectorAll(".banner, .toast")].map(x => x.textContent).join(" | ")`, &msg)
			raw, _ := os.ReadFile(s.file)
			if !saved || strings.Contains(msg, "does not load") {
				t.Errorf("%s: saved %v: %s\n%s", s.name, saved, msg, raw)
			}
			for _, b := range blocks {
				for _, k := range []string{guaranteedPairs[0].cur, guaranteedPairs[0].max} {
					if v, ok := leafOf(t, s.file, b, k); !ok || v != nil {
						t.Errorf("%s %s: %s is %v (written %v), want ~ beside the split:\n%s", s.name, b, k, v, ok, raw)
					}
				}
			}
		}
		split()
		for _, b := range blocks {
			e.pickBase(pairRow(b, up, true))
			e.pickBase(pairRow(b, up, false))
		}
		e.js(saveClick, &saved)
		if raw, _ := os.ReadFile(s.file); !reflect.DeepEqual(raw, own) {
			t.Errorf("%s: Base on the split rows did not give the sensitivity's own single load back:\n%s\nwas:\n%s", s.name, raw, own)
		}
		split()
		e.openCharges(s)
		if sw := e.splitSwitch(); sw != "on" {
			t.Errorf("%s: the split switch reopens %q", s.name, sw)
		}
		e.runSens(s, false)
	}
	e.noErrors("split over the sensitivity's own single load")
}

// TestSensGuaranteedSplitDefaultBothOrOff (review finding 3): over the
// single load (8%) and single maximum (10%), Default on both split
// currents is each part blank, a load of 0, the single load still ~; the
// switch's Off brings the single load back. The same on the maximums:
// Default on both is no maximum, Off the base's. Each saved, reopened and
// run; the run's front-end loads say which.
func TestSensGuaranteedSplitDefaultBothOrOff(t *testing.T) {
	e, sens := guaranteedEnv(t, false)
	def := guaranteedChoices[0]
	for _, s := range sens {
		orig := e.seedFlatExtra(s)
		var blocks []string
		for _, b := range guaranteedBlocks {
			if s.line == "" || s.line == b.line {
				blocks = append(blocks, b.block)
			}
		}
		// The sensitivity as seeded, run: what Off must give back.
		ref := e.runSens(s, false)
		for _, max := range []bool{false, true} {
			where := fmt.Sprintf("%s (maximums %v)", s.name, max)
			// Default on both split rows.
			e.openCharges(s)
			e.clickSel("#feature-premium_load_at_target label[data-switch=on]")
			e.wait(`!!document.querySelector("[data-paired$='.charges.premium_load_excess_by_policy_year'] [data-varied]")`)
			for _, b := range blocks {
				for _, p := range guaranteedPairs[1:3] {
					e.choose(pairRow(b, p, max), def, false, max, "")
				}
			}
			var saved bool
			e.js(saveClick, &saved)
			var msg string
			e.js(`[...document.querySelectorAll(".banner, .toast")].map(x => x.textContent).join(" | ")`, &msg)
			raw, _ := os.ReadFile(s.file)
			if !saved || strings.Contains(msg, "does not load") {
				t.Errorf("%s: Default on both: saved %v: %s\n%s", where, saved, msg, raw)
			}
			for _, b := range blocks {
				for _, p := range guaranteedPairs[0:3] {
					k := p.cur
					if max {
						k = p.max
					}
					if v, ok := leafOf(t, s.file, b, k); !ok || v != nil {
						t.Errorf("%s %s: Default on both: %s is %v (written %v), want ~:\n%s", where, b, k, v, ok, raw)
					}
				}
			}
			e.openCharges(s)
			if sw := e.splitSwitch(); sw != "on" {
				t.Errorf("%s: Default on both: the switch reopens %q, want on", where, sw)
			}
			for _, b := range blocks {
				for _, p := range guaranteedPairs[1:3] {
					if st, _ := e.rowState(pairRow(b, p, max)); st != "default" {
						t.Errorf("%s %s %s: Default on both: reopened %q", where, b, p.name, st)
					}
				}
			}
			out := e.runSens(s, false)
			for _, b := range blocks {
				line := lineOf(b)
				loads, base := columnSum(t, out, s.name, line, "front_end_loads"), columnSum(t, ref, s.name, line, "front_end_loads")
				maxLoads, baseMax := columnSum(t, out, s.name, line, "front_end_loads_guaranteed"), columnSum(t, ref, s.name, line, "front_end_loads_guaranteed")
				switch {
				case !max && (loads != 0 || base <= 0):
					t.Errorf("%s %s: Default on both currents: front-end loads %v (the single load's %v), want 0", where, line, loads, base)
				case max && (loads != base || !(maxLoads < baseMax)):
					t.Errorf("%s %s: Default on both maximums: front-end loads %v (the single load's %v), maximum loads %v (the single maximum's %v): want the loads unchanged, no load maximum", where, line, loads, base, maxLoads, baseMax)
				}
				t.Logf("%s %s: Default on both: front-end loads %.2f (seeded, single load %.2f), maximum loads %.2f (single maximum %.2f)", where, line, loads, base, maxLoads, baseMax)
			}
			// The switch's Off.
			e.clickSel("#feature-premium_load_at_target label[data-switch=off]")
			e.js(`(async () => { for (let i = 0; i < 20; i++) { const d = document.querySelector("dialog[open] .dfoot .primary"); if (d) { d.click(); return true; } await new Promise((r) => setTimeout(r, 50)); } return false; })()`, nil)
			e.wait(`(document.querySelector("#feature-premium_load_at_target [data-sens-switch]") || {dataset: {}}).dataset.sensSwitch === "off"`)
			e.js(saveClick, &saved)
			raw, _ = os.ReadFile(s.file)
			for _, b := range blocks {
				k := guaranteedPairs[0].cur
				if max {
					k = guaranteedPairs[0].max
				}
				if v, ok := leafOf(t, s.file, b, k); ok {
					t.Errorf("%s %s: Off: %s written %v, want the base's:\n%s", where, b, k, v, raw)
				}
			}
			e.openCharges(s)
			if sw := e.splitSwitch(); sw != "off" {
				t.Errorf("%s: Off: the switch reopens %q", where, sw)
			}
			out = e.runSens(s, false)
			for _, b := range blocks {
				line := lineOf(b)
				loads, base := columnSum(t, out, s.name, line, "front_end_loads"), columnSum(t, ref, s.name, line, "front_end_loads")
				maxLoads, baseMax := columnSum(t, out, s.name, line, "front_end_loads_guaranteed"), columnSum(t, ref, s.name, line, "front_end_loads_guaranteed")
				if loads != base || maxLoads != baseMax {
					t.Errorf("%s %s: Off: front-end loads %v, maximum %v; the base's %v, %v", where, line, loads, maxLoads, base, baseMax)
				}
				t.Logf("%s %s: Off: front-end loads %.2f (base %.2f), maximum loads %.2f (base %.2f)", where, line, loads, base, maxLoads, baseMax)
			}
			// Base on the switch: the file back.
			e.clickSel("#feature-premium_load_at_target label[data-switch=base]")
			e.wait(`(document.querySelector("#feature-premium_load_at_target [data-sens-switch]") || {dataset: {}}).dataset.sensSwitch === "base"`)
			e.js(saveClick, &saved)
			if raw, _ := os.ReadFile(s.file); !reflect.DeepEqual(raw, orig) {
				t.Errorf("%s: Base on the switch did not put the file back:\n%s\nwas:\n%s", where, raw, orig)
			}
		}
	}
	e.noErrors("Default on both or Off")
}
