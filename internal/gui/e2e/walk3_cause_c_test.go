//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// Third page walk, cause C (finding 27): two edits to one row of a
// strategy page, saved once, are both saved, in either order. A row's
// edit once wrote a copy of the list as the page was drawn, so the
// second edit put the first back.

// walk3Strategy is a strategy file as the tests read it back.
type walk3Strategy struct {
	Buckets []struct {
		Name      string    `yaml:"name"`
		Ratings   []string  `yaml:"ratings"`
		TermBand  []float64 `yaml:"term_band"`
		Templates []string  `yaml:"templates"`
	} `yaml:"buckets"`
	Templates []struct {
		Name      string  `yaml:"name"`
		TermYears float64 `yaml:"term_years"`
		Rating    string  `yaml:"rating"`
		Spread    float64 `yaml:"spread"`
	} `yaml:"templates"`
	Targets map[string]float64 `yaml:"targets"`
	Weights map[string]float64 `yaml:"weights"`
}

// w3s is values as text, a space between each.
func w3s(xs ...any) string { return strings.TrimSpace(fmt.Sprintln(xs...)) }

// walk3Save clicks Save and answers whether the page saved, allowing a
// slow save (a loaded machine) ten seconds more than saveClick does.
func (e *env) walk3Save() bool {
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.js(`(async () => { for (let i = 0; i < 100; i++) { if (document.getElementById("unsaved").classList.contains("hidden")) return true; await new Promise((r) => setTimeout(r, 100)); } return false; })()`, &saved)
	}
	return saved
}

// walk3Edit is one edit a person makes on the strategy page.
type walk3Edit struct {
	name string
	do   func(e *env)
}

func walk3Type(sel, value string) walk3Edit {
	return walk3Edit{sel + "=" + value, func(e *env) { e.typeIn(sel, value) }}
}

func walk3Click(sel string) walk3Edit {
	return walk3Edit{"click " + sel, func(e *env) { e.clickSel(sel) }}
}

// walk3Strategies adds a copy of text for each name as a strategy of the
// starter model's projection; it gives the files by name.
func walk3Strategies(t *testing.T, e *env, text string, names []string) map[string]string {
	t.Helper()
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(proj)
	i := strings.Index(string(raw), "asset_strategies:\n")
	if i < 0 {
		t.Fatalf("projection:\n%s", raw)
	}
	rest := string(raw[i+len("asset_strategies:\n"):])
	indent := rest[:len(rest)-len(strings.TrimLeft(rest, " "))]
	files := map[string]string{}
	var rows strings.Builder
	for _, n := range names {
		files[n] = filepath.Join(e.td, "strategies", n+".yaml")
		os.WriteFile(files[n], []byte(text), 0o644)
		rows.WriteString(indent + "- {name: " + n + ", file: strategies/" + n + ".yaml}\n")
	}
	os.WriteFile(proj, []byte(string(raw[:i])+"asset_strategies:\n"+rows.String()+rest), 0o644)
	return files
}

// TestWalk3TwoEditsOneRow: on Assets › Reinvestment strategies, two edits
// to one bucket of the Target mix, to one bond of What it buys, or to a
// bucket and a bond it buys, saved once, are both in the file, whichever
// was made first; a save with no edit changes no file.
func TestWalk3TwoEditsOneRow(t *testing.T) {
	cases := []struct {
		name  string
		a, b  walk3Edit
		check func(s walk3Strategy) string
	}{
		// Finding 27: a bucket's Ratings and Term to.
		{"ratings_term_to", walk3Type(`input[aria-label="Ratings of medium"]`, "A, BBB"), walk3Type(`input[aria-label="Term to of medium"]`, "11.5"),
			func(s walk3Strategy) string {
				return w3s(s.Buckets[1].Ratings, s.Buckets[1].TermBand)
			}},
		{"term_from_term_to", walk3Type(`input[aria-label="Term from of medium"]`, "6"), walk3Type(`input[aria-label="Term to of medium"]`, "11"),
			func(s walk3Strategy) string { return w3s(s.Buckets[1].TermBand) }},
		{"two_buys", walk3Click(`input[aria-label="short buys corp_bbb_5y"]`), walk3Click(`input[aria-label="short buys float_3m_5y"]`),
			func(s walk3Strategy) string {
				ts := append([]string{}, s.Buckets[0].Templates...)
				sort.Strings(ts)
				return w3s(ts)
			}},
		{"ratings_bucket_name", walk3Type(`#buckets-table tbody tr:nth-child(2) input[aria-label^="Ratings of "]`, "A"), walk3Type(`input[aria-label="Name of bucket 2"]`, "mid"),
			func(s walk3Strategy) string { return w3s(s.Buckets[1].Name, s.Buckets[1].Ratings, s.Targets["mid"]) }},
		// One bond of What it buys.
		{"bond_term_rating", walk3Type(`input[aria-label="Term of corp_a_10y"]`, "12"), walk3Type(`input[aria-label="Rating of corp_a_10y"]`, "AA"),
			func(s walk3Strategy) string { return w3s(s.Templates[0].TermYears, s.Templates[0].Rating) }},
		{"bond_rating_spread", walk3Type(`input[aria-label="Rating of corp_bbb_5y"]`, "A"), walk3Type(`input[aria-label="Spread of corp_bbb_5y"]`, "0.015"),
			func(s walk3Strategy) string { return w3s(s.Templates[1].Rating, s.Templates[1].Spread) }},
		// A bond's edit and adding or removing another bond.
		{"bond_rating_add", walk3Type(`input[aria-label="Rating of corp_a_10y"]`, "AA"), walk3Click(`#add-bond`),
			func(s walk3Strategy) string { return w3s(s.Templates[0].Rating, len(s.Templates)) }},
		{"bond_rating_remove", walk3Type(`input[aria-label="Rating of corp_a_10y"]`, "AA"), walk3Click(`button[aria-label="Remove float_3m_5y"]`),
			func(s walk3Strategy) string { return w3s(s.Templates[0].Rating, len(s.Templates)) }},
		// A bucket's ratings and renaming a bond it buys.
		{"ratings_bond_name", walk3Type(`input[aria-label="Ratings of short"]`, "BBB"), walk3Type(`input[aria-label="Name of bond 2"]`, "corp_bbb_6y"),
			func(s walk3Strategy) string {
				return w3s(s.Buckets[0].Ratings, s.Buckets[0].Templates, s.Weights["corp_bbb_6y"])
			}},
	}
	want := map[string]string{
		"ratings_term_to":     "[A BBB] [5 11.5]",
		"term_from_term_to":   "[6 11]",
		"two_buys":            "[float_3m_5y]",
		"ratings_bucket_name": "mid [A] 0.4",
		"bond_term_rating":    "12 AA",
		"bond_rating_spread":  "A 0.015",
		"ratings_bond_name":   "[BBB] [corp_bbb_6y] 0.3",
		"bond_rating_add":     "AA 5",
		"bond_rating_remove":  "AA 3",
	}
	// A save with no edit changes no file.
	t.Run("unchanged", func(t *testing.T) {
		e := starterModel(t)
		file := walk3Strategies(t, e, mixStrategy, []string{"w3c_unchanged"})["w3c_unchanged"]
		e.open("/strategy/w3c_unchanged")
		e.wait(`!!document.querySelector('#buckets-table tr[data-bucket="long"]')`)
		saved := e.walk3Save()
		if after, _ := os.ReadFile(file); !saved || string(after) != mixStrategy {
			t.Errorf("saved unchanged (%v), the file changed:\n%s", saved, after)
		}
		e.noErrors("unchanged strategy")
	})
	for _, c := range cases {
		for _, order := range []string{"ab", "ba"} {
			c, order := c, order
			t.Run(c.name+"_"+order, func(t *testing.T) {
				e := starterModel(t)
				name := "w3c_" + c.name + "_" + order
				file := walk3Strategies(t, e, mixStrategy, []string{name})[name]
				e.open("/strategy/" + name)
				e.wait(`!!document.querySelector('#buckets-table tr[data-bucket="long"]') && !!document.querySelector('#buys-table tr[data-row="corp_aa_30y"]')`)
				first, second := c.a, c.b
				if order == "ba" {
					first, second = c.b, c.a
				}
				first.do(e)
				second.do(e)
				saved := e.walk3Save()
				if !saved {
					t.Fatalf("%s, then %s: not saved: %s", first.name, second.name, e.banners())
				}
				raw, _ := os.ReadFile(file)
				var s walk3Strategy
				if err := yaml.Unmarshal(raw, &s); err != nil || len(s.Buckets) < 3 || len(s.Templates) < 3 {
					t.Fatalf("%v\n%s", err, raw)
				}
				if got := c.check(s); got != want[c.name] {
					t.Errorf("%s, then %s: saved %q, want %q", first.name, second.name, got, want[c.name])
				}
				e.noErrors("two edits to one row")
			})
		}
	}
}

// TestWalk3TwoEditsOneItemSensitivity: a sensitivity's variant of the
// projection's strategy, What it buys item by item: a bond's term and its
// rating, changed one after the other and saved once, are both in the
// variant, whichever was made first.
func TestWalk3TwoEditsOneItemSensitivity(t *testing.T) {
	for _, order := range []string{"ab", "ba"} {
		t.Run(order, func(t *testing.T) {
			e, model := sn3aEnv(t, "alm", `{name: "hold", strategy: "none"}`)
			e.open("/sensitivity/hold/strategy")
			e.wait(`!!document.getElementById("sens-strategy")`)
			e.js(`(() => { const s = document.querySelector("#sens-strategy select"); s.value = "*variant"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
			e.wait(`location.hash.startsWith("#/sensitivity/hold/strategy/") && document.querySelector("#sens-strategy") && document.querySelector("#sens-strategy").dataset.strategy === "*variant"`)
			variant := filepath.Join(model, "sens", "strategy_hold.yaml")
			e.open("/sensitivity/hold/strategy/buys")
			const g = "[data-item-groups=templates] .kgroup:first-of-type "
			term, rating := g+"[data-row='term_years']", g+"[data-row='rating']"
			e.wait(`!!document.querySelector("` + term + ` .num[data-source=base]") && !!document.querySelector("` + rating + ` [data-source=base]")`)
			edits := []func(){
				func() {
					e.sensPick(term, "value")
					e.wait(`!!document.querySelector("` + term + ` .num input")`)
					e.typeIn(term+" .num input", "7")
				},
				func() {
					e.sensPick(rating, "value")
					e.wait(`!!document.querySelector("` + rating + ` input")`)
					e.typeIn(rating+" input", "AA")
				},
			}
			if order == "ba" {
				edits[0], edits[1] = edits[1], edits[0]
			}
			edits[0]()
			edits[1]()
			if !e.walk3Save() {
				t.Fatalf("not saved: %s", e.banners())
			}
			raw, _ := os.ReadFile(variant)
			var s walk3Strategy
			if err := yaml.Unmarshal(raw, &s); err != nil || len(s.Templates) == 0 {
				t.Fatalf("variant: %v\n%s", err, raw)
			}
			if got := []any{s.Templates[0].TermYears, s.Templates[0].Rating}; !reflect.DeepEqual(got, []any{7.0, "AA"}) {
				t.Errorf("first bond saved %v, want [7 AA]:\n%s", got, raw)
			}
			e.noErrors("sensitivity strategy item")
		})
	}
}

// TestWalk3PerBondAfterBondEdit: a bond's rating or term changed under What
// it buys, then One bucket per bond, saved once: the bond's bucket takes
// the rating or term as changed (the shortcut read the bonds as the page
// was drawn, so the save was refused or kept the old term).
func TestWalk3PerBondAfterBondEdit(t *testing.T) {
	cases := []struct {
		name string
		edit walk3Edit
		want string
	}{
		{"rating", walk3Type(`input[aria-label="Rating of corp_a_10y"]`, "AA"), "corp_bbb_5y float_3m_5y corp_a_10y corp_aa_30y | [AA] [0 10]"},
		{"term", walk3Type(`input[aria-label="Term of corp_a_10y"]`, "4"), "corp_a_10y corp_bbb_5y float_3m_5y corp_aa_30y | [A] [0 4]"},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			e := starterModel(t)
			name := "w3c_perbond_" + c.name
			file := walk3Strategies(t, e, mixStrategy, []string{name})[name]
			e.open("/strategy/" + name)
			e.wait(`!!document.getElementById("per-bond") && !!document.querySelector('#buys-table tr[data-row="corp_aa_30y"]')`)
			c.edit.do(e)
			e.clickSel("#per-bond")
			e.dialogNext("one per bond")
			e.wait(`!!document.querySelector('#buckets-table tr[data-bucket="corp_aa_30y"]')`)
			if !e.walk3Save() {
				t.Fatalf("%s, then One bucket per bond: not saved: %s", c.edit.name, e.banners())
			}
			raw, _ := os.ReadFile(file)
			var s walk3Strategy
			if err := yaml.Unmarshal(raw, &s); err != nil {
				t.Fatalf("%v\n%s", err, raw)
			}
			var order []string
			mine := ""
			for _, b := range s.Buckets {
				order = append(order, b.Name)
				if b.Name == "corp_a_10y" {
					mine = w3s(b.Ratings, b.TermBand)
				}
			}
			if got := strings.Join(order, " ") + " | " + mine; got != c.want {
				t.Errorf("%s, then One bucket per bond: saved %q, want %q", c.edit.name, got, c.want)
			}
			e.noErrors("one bucket per bond")
		})
	}
}
