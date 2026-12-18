package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Every product type has its own layout or is the fallback's, not both.
func TestLayoutProductsListed(t *testing.T) {
	for _, p := range projection.ProductTypes {
		_, own := productLayouts[p]
		if own == slices.Contains(fallbackProducts, p) {
			t.Errorf("%s: own layout %v, in fallbackProducts %v: want exactly one", p, own, slices.Contains(fallbackProducts, p))
		}
	}
	for p := range productLayouts {
		if !slices.Contains(projection.ProductTypes, p) {
			t.Errorf("productLayouts: %s is not a product type", p)
		}
	}
}

// placements counts where a layout places each key: a field, an in-force
// line aside.
func placements(l *pageLayout, product string) (map[string]int, []error) {
	n := map[string]int{}
	var errs []error
	var views []string
	l.walk(func(it layoutItem, _ string) {
		switch it.Kind {
		case itemField:
			n[it.Key]++
		case itemInforce:
			if !slices.Contains(projection.FieldNames(), it.Key) {
				errs = append(errs, fmt.Errorf("in-force line %s: not an in-force field", it.Key))
			}
		case itemReadBack:
			if !hasDescriber(it.Key) || len(it.Fields) == 0 {
				errs = append(errs, fmt.Errorf("read-back %s: no describer, or no fields", it.Key))
			}
			for _, k := range it.Fields {
				if _, ok := fieldByKey(k); !ok {
					errs = append(errs, fmt.Errorf("read-back %s: %s is not a field", it.Key, k))
				}
			}
		case itemView:
			// Another view of a field: placed by its field item, not here.
			views = append(views, it.Key)
		case itemSub:
		case itemCrumb:
			// A row set on another section's page: names no key.
			if it.Key != "" || it.Sub == "" || it.Label == "" {
				errs = append(errs, fmt.Errorf("crumb %+v: a label and a section, no key", it))
			}
		case itemFeature:
			if !slices.ContainsFunc(features, func(ft feature) bool { return ft.Name == it.Feature }) {
				errs = append(errs, fmt.Errorf("chunk %s: not a feature", it.Feature))
			}
		default:
			errs = append(errs, fmt.Errorf("item kind %q", it.Kind))
		}
	})
	for _, k := range views {
		if n[k] == 0 {
			errs = append(errs, fmt.Errorf("view of %s: the key is placed nowhere", k))
		}
	}
	return n, errs
}

// Declare once, test the rest: every key a product takes (the feature
// table, productsTaking) is placed exactly once by its layout, or listed
// in its NotOnPage with a reason; no layout places a key its product does
// not take. The fallback is checked for every product it serves too, and
// for no product (every key).
func TestLayoutsPlaceEveryKey(t *testing.T) {
	check := func(name string, l *pageLayout, product string) {
		n, errs := placements(l, product)
		for _, err := range errs {
			t.Errorf("%s: %v", name, err)
		}
		off := map[string]bool{}
		for _, x := range l.NotOnPage {
			if x.Reason == "" {
				t.Errorf("%s: %s is not on the page, with no reason", name, x.Key)
			}
			off[x.Key] = true
		}
		for _, it := range l.Header {
			n[it.Key]++
		}
		for _, f := range assumptionFields {
			taken := f.appliesTo(product)
			switch {
			case taken && off[f.Key] && n[f.Key] > 0:
				t.Errorf("%s: %s is placed and listed as not on the page", name, f.Key)
			case taken && !off[f.Key] && n[f.Key] != 1:
				t.Errorf("%s: %s placed %d times, want once", name, f.Key, n[f.Key])
			case !taken && (n[f.Key] > 0 || off[f.Key]):
				t.Errorf("%s: %s is placed, but the product does not take it", name, f.Key)
			}
		}
		for k := range n {
			if _, ok := fieldByKey(k); !ok {
				t.Errorf("%s: %s is not a field", name, k)
			}
		}
	}
	for _, p := range projection.ProductTypes {
		check(p, layoutFor(p), p)
		check(p+" (fallback)", fallbackLayout(p), p)
	}
	check("no product", fallbackLayout(""), "")
}

// Every ShownWhen names a value of a key the product takes, or a feature
// the product takes; a field a feature owns is in
// its chunk or shown only while it is on; a chunk's fields are its own.
func TestLayoutConditions(t *testing.T) {
	for _, p := range append(slices.Clone(projection.ProductTypes), "") {
		l := layoutFor(p)
		cond := func(where string, w *shownWhen) {
			if w == nil {
				return
			}
			switch {
			case w.Feature != "" && w.Key != "":
				t.Errorf("%s %s: a value or a feature, not both", p, where)
			case w.Key != "":
				// A value condition: the key is one the product takes.
				if p != "" && !productTakes(w.Key, p) || w.Value == "" {
					t.Errorf("%s %s: value condition %+v names a key the product does not take", p, where, *w)
				}
			case w.Feature != "":
				i := slices.IndexFunc(features, func(ft feature) bool { return ft.Name == w.Feature })
				if i < 0 || p != "" && !slices.Contains(features[i].Products, p) {
					t.Errorf("%s %s: feature %q is not one the product takes", p, where, w.Feature)
				}
			default:
				t.Errorf("%s %s: a condition on nothing", p, where)
			}
		}
		l.walk(func(it layoutItem, chunk string) {
			cond(it.Key, it.ShownWhen)
			cond(it.Key+" in years", it.GuaranteeYears)
			if it.Kind != itemField {
				return
			}
			f, _ := fieldByKey(it.Key)
			switch {
			case chunk != "" && f.Feature != chunk:
				t.Errorf("%s: %s is in the %s chunk but its feature is %q", p, it.Key, chunk, f.Feature)
			case it.Switches != "" && (!it.Rows || it.Switches != f.Feature):
				t.Errorf("%s: %s draws the switch of %q, but is not a rows widget of that feature's key", p, it.Key, it.Switches)
			case chunk == "" && f.Feature != "" && it.Switches == "" && (it.ShownWhen == nil || it.ShownWhen.Feature != f.Feature):
				t.Errorf("%s: %s is %s's but outside its chunk, and not shown only while it is on", p, it.Key, f.Feature)
			}
			if len(it.Options) > 0 && f.Kind == kindVNumber { // a number's named values (a pick: eti_election's 0 or 1)
				for _, o := range it.Options {
					if _, err := strconv.ParseFloat(o.Value, 64); err != nil || !it.Pick {
						t.Errorf("%s: %s: option %q is not a number drawn as a pick", p, it.Key, o.Value)
					}
				}
			} else if len(it.Options) > 0 {
				var vals []string
				for _, o := range it.Options {
					vals = append(vals, o.Value)
				}
				// The options the product takes, each once (premium.type's
				// rate per 1,000 on the traditional products only); a
				// yes/no's two answers, named for this page.
				want := f.Options
				if f.Kind == kindBool {
					want = []string{"true", "false"}
				}
				if slices.ContainsFunc(vals, func(v string) bool { return !slices.Contains(want, v) }) || len(slices.Compact(slices.Sorted(slices.Values(vals)))) != len(vals) {
					t.Errorf("%s: %s: option labels for %v, want some of %v, each once", p, it.Key, vals, want)
				}
			}
		})
	}
}

// Nothing is required (UI02_2a): a new product of every type with a
// layout opens with nothing listed, every blank-start key blank, and each
// chunk's feature switched on still blank lists nothing either.
func TestNothingRequired(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	for p := range productLayouts {
		d := apiGetDoc(t, s, docLiability, filepath.Join(td, p+".yaml"), p)
		if len(d.Errors) != 0 {
			t.Errorf("%s: a new product lists %v", p, d.Errors)
		}
		for _, k := range blankKeys(p) {
			if d.Values[k] != nil {
				t.Errorf("%s: %s starts at %v, want blank", p, k, d.Values[k])
			}
		}
	}
}

// A new FDA's file holds no contract, crediting or lapse values: only what
// the loader needs to parse a draft, and the inputs whose blank means
// none or that keep their defaults.
func TestBlankFDAHoldsNoValues(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "fda.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductFDA)
	req := reqFrom(withPath(d, path), projection.ProductFDA)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	doc := parsedDoc(readFile(t, path))
	// The free amount and its full-surrender switch show (and keep) the
	// loader's defaults; the rest start blank.
	for _, k := range []string{"account_value.crediting", "account_value.contract.surrender_charge_by_policy_year",
		"account_value.contract.policy_fee", "maturity_age", "lapse.rates_by_policy_year",
		"mortality.table", "account_value.contract.minimum_cash_value", "account_value.contract.market_value_adjustment", "account_value.contract.glwb"} {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new FDA writes %s: %v", k, v)
		}
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductFDA)
	for _, k := range blankKeys(projection.ProductFDA) {
		if again.Values[k] != nil {
			t.Errorf("reopened, %s holds %v, want blank", k, again.Values[k])
		}
	}
	if len(again.Errors) != 0 {
		t.Errorf("reopened, a blank FDA lists %v", again.Errors)
	}
}

// A feature switched on with its fields blank (minimum cash value) is
// written as its block, empty, reopens on, and nothing is listed (its
// blanks are none); switched off again, the block goes.
func TestBlankFeatureStaysOn(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "fda.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductFDA)
	req := reqFrom(withPath(d, path), projection.ProductFDA)
	req.Draft, req.On = true, []string{"minimum_cash_value"}
	apiSaveDoc(t, s, req)
	if v, ok := lookup(parsedDoc(readFile(t, path)), "account_value.contract.minimum_cash_value"); !ok || fmt.Sprint(v) != "map[]" {
		t.Fatalf("the block is %v (%v), want {}:\n%s", v, ok, readFile(t, path))
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductFDA)
	if !slices.Equal(again.On, []string{"minimum_cash_value"}) {
		t.Errorf("reopened, on %v", again.On)
	}
	if len(again.Errors) != 0 {
		t.Errorf("a blank minimum cash value lists %v", again.Errors)
	}
	req = reqFrom(withPath(again, path), projection.ProductFDA)
	req.On = nil
	apiSaveDoc(t, s, req)
	if _, ok := lookup(parsedDoc(readFile(t, path)), "account_value.contract.minimum_cash_value"); ok {
		t.Errorf("switched off, the block stays:\n%s", readFile(t, path))
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A new preneed's file holds no maturity age, mortality table or lapse
// rates (SPEC_38d): each is blank, none, never needed (SPEC_E1b, UI02_2a).
func TestBlankPreneedHoldsNoValues(t *testing.T) {
	td := t.TempDir()
	s := &Server{}
	path := filepath.Join(td, "preneed.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductPreneed)
	req := reqFrom(withPath(d, path), projection.ProductPreneed)
	req.Draft = true
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	raw := readFile(t, path)
	doc := parsedDoc(raw)
	for _, k := range []string{"maturity_age", "mortality.table", "lapse.rates_by_policy_year", "dividends", "policy_loans", "death_benefit", "cash_values"} {
		if v, ok := lookup(doc, k); ok {
			t.Errorf("a new preneed writes %s: %v", k, v)
		}
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductPreneed)
	if len(again.Errors) != 0 {
		t.Errorf("a new preneed lists %v:\n%s", again.Errors, raw)
	}
}

// Preneed's page is whole life's with its differences: the face pattern
// first under Benefits and maturity, the chargebacks a switch in their
// own group on Commissions, and the switched sections where they belong.
func TestPreneedLayout(t *testing.T) {
	l := layoutFor(projection.ProductPreneed)
	var titles []string
	for _, g := range l.Sections {
		titles = append(titles, g.Title)
	}
	if want := []string{"Policies", "Current balances", "Product features", "Premiums", "Dividends", "Mortality", "Lapse", "Loans", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}; !slices.Equal(titles, want) {
		t.Errorf("sections %v, want %v", titles, want)
	}
	// The face is on Current balances (CB1).
	benefits := l.Sections[2].Blocks[0]
	if benefits.Heading != "Benefits and maturity" || benefits.Items[0].Feature != "death_benefit_options" || benefits.Items[0].Items[0].Help != preneedDeathBenefitHelp ||
		benefits.Items[1].Key != "maturity_age" || !benefits.Items[1].BlankStart {
		t.Errorf("Benefits and maturity: %+v", benefits)
	}
	comm := l.Sections[8].Blocks
	if len(comm) != 3 || comm[0].Items[0].Key != commissionItemsKey || comm[1].Heading != "Chargebacks" || comm[1].Items[0].Feature != "chargebacks" {
		t.Errorf("Commissions: %+v", comm)
	}
	for key, want := range map[string]string{"dividends.method": "Dividends", "policy_loans.charged_rate": "Loans",
		"eti_election": "Product features", "riders": "Riders", "lapse.on_due_date": "Lapse", "paid_up_lapse.rates_by_policy_year": "Lapse"} {
		if got := l.sectionOf(key); got != want {
			t.Errorf("%s is in %q, want %q", key, got, want)
		}
	}
	var blank []string
	l.walk(func(it layoutItem, chunk string) {
		if it.BlankStart && chunk == "" {
			blank = append(blank, it.Key)
		}
	})
	if want := []string{"maturity_age", "eti_mortality_scalar", "premium.policy_fee_annual", "expenses.premium_tax", "mortality.table", "mortality.additive", "accidental_death_share", "lapse.rates_by_policy_year", "lapse.scalar", "lapse.additive", "paid_up_lapse.scalar", "paid_up_lapse.additive", "expenses.scale"}; !slices.Equal(blank, want) {
		t.Errorf("starting blank: %v, want %v", blank, want)
	}
	if got := l.labelOf("lapse.rates_by_policy_year"); got != "Lapse rate, by policy year" {
		t.Errorf("the lapse rates read %q", got)
	}
}

// UL's page (SPEC_38f, UI01_1): the crediting rules one block on Crediting
// rates (SPEC_V15), its account value bonus in it; SPEC_36's guaranteed
// maximums in the charges table; "How the policy form calculates" last on
// Modeling, none of its keys required.
func TestULLayout(t *testing.T) {
	l := layoutFor(projection.ProductUL)
	for _, k := range []string{"universal_life.crediting", "universal_life.account_value_bonus_pct_by_policy_year"} {
		if g := l.sectionOf(k); g != "Crediting rates" {
			t.Errorf("%s is in %q, want Crediting rates", k, g)
		}
	}
	// COI and charges (UI01_3c): the groups in the mockup's order, each
	// charge with its guaranteed maximum as one paired item, the COI
	// tables each a table source field with a page of its own, their rate
	// bases on those pages, and the charges' bases moved from Modeling.
	var charges layoutSection
	for _, s := range l.Sections {
		if s.ID == secCharges {
			charges = s
		}
	}
	var heads []string
	for _, b := range charges.Blocks {
		if b.Sub == "" {
			heads = append(heads, b.Heading)
		}
	}
	if want := []string{"Cost of insurance", "Premium load", "Monthly charges", "Read-back"}; !slices.Equal(heads, want) {
		t.Errorf("COI and charges' groups %v, want %v", heads, want)
	}
	pages := map[string]string{}
	for _, b := range charges.Blocks {
		if b.Sub != "" {
			pages[b.Sub] = b.TableOf
		}
	}
	if pages[subCOITable] != "universal_life.coi.table" || pages[subGuaranteedCOITable] != "universal_life.coi.guaranteed_table" || len(pages) != 2 {
		t.Errorf("the table pages: %v", pages)
	}
	items := map[string]layoutItem{}
	(&pageLayout{Sections: []layoutSection{charges}}).walk(func(it layoutItem, _ string) {
		if it.Kind == itemField {
			items[it.Key] = it
		}
	})
	for _, r := range chargeRows {
		cur, max := "universal_life."+r.Current, "universal_life."+r.Max
		if r.ID == rowCOI {
			if items[cur].TablePage != subCOITable || items[max].TablePage != subGuaranteedCOITable {
				t.Errorf("the COI tables' pages: %q, %q", items[cur].TablePage, items[max].TablePage)
			}
			continue
		}
		if items[cur].Widget != widgetPaired || items[cur].Max != max || !slices.Contains(items[cur].Draws, max) {
			t.Errorf("%s is not paired with %s: %+v", cur, max, items[cur])
		}
		if it, placed := items[max]; !placed || it.Widget != "" {
			t.Errorf("%s is not placed beside its pair: %+v", max, it)
		}
	}
	for k, want := range map[string]string{"universal_life.coi.rate_basis": "COI and charges", "universal_life.coi.guaranteed_rate_basis": "COI and charges",
		"universal_life.pct_of_av_on": "COI and charges", "universal_life.charges.per_1000_on": "COI and charges", "universal_life.nar_on": "Product features",
		// UI01_4a: the lapse mechanics moved from Modeling to Lapse.
		"universal_life.lapse_trigger": "Lapse", "universal_life.net_cash_value_trigger_from_policy_year": "Lapse", "universal_life.grace_period_months": "Lapse",
		"lapse.monthly_conversion": "Lapse"} {
		if g := l.sectionOf(k); g != want {
			t.Errorf("%s is in %q, want %q", k, g, want)
		}
	}
	lapse := pageLayout{Sections: []layoutSection{lapseSection(projection.ProductUL)}}
	lapse.walk(func(it layoutItem, _ string) {
		// A number left out loads at its default, so it starts blank and the page
		// shows that default muted (UI02_2d); a choice or a pick keeps its option.
		if f, _ := fieldByKey(it.Key); it.BlankStart && it.Key != "lapse.rates_by_policy_year" && !startsBlankNumber(f.Key) {
			t.Errorf("%s: a contract mechanic keeps its default, but starts blank", it.Key)
		}
	})
	if modeling := l.Sections[len(l.Sections)-1]; modeling.ID != secModeling || len(modeling.Blocks) != 1 {
		t.Errorf("Modeling holds %d blocks", len(modeling.Blocks))
	}
}

// A payout annuity's page (SPEC_38j): Mortality, Commissions, Expenses
// and Modeling between the page's own Policies and Reinsurance, the note
// on where its contract terms come from; the mortality table required.
func TestSPIALayout(t *testing.T) {
	l := layoutFor(projection.ProductSPIA)
	var ids []string
	for _, g := range l.Sections {
		ids = append(ids, g.ID)
	}
	if want := []string{secPolicies, secBalances, secMortality, secCommissions, secExpenses, secReinsurance, secValuation, secModeling}; !slices.Equal(ids, want) {
		t.Errorf("SPIA sections %v, want %v", ids, want)
	}
	if !strings.Contains(l.Note, "in-force file") {
		t.Errorf("SPIA note %q", l.Note)
	}
	if got := blankKeys(projection.ProductSPIA); !slices.Equal(got, []string{"mortality.table", "mortality.additive", "expenses.premium_tax", "expenses.scale"}) {
		t.Errorf("SPIA starts blank %v, want the mortality table and the numbers left out at their default", got)
	}
}

// Every product's sections are ids of the fixed list (sectionInfo), each
// once, in the ordering rule's order (SPEC_UI_v2 §3), Policies first and
// Modeling last; a switch heads only a section or a sub-page whose feature
// the product takes; a sub-page id is unique in its section.
func TestSectionOrder(t *testing.T) {
	rank := map[string]int{}
	for i, s := range sectionInfo {
		rank[s.ID] = i
	}
	for _, p := range append(slices.Clone(projection.ProductTypes), "") {
		l := layoutFor(p)
		last := -1
		for i, sec := range l.Sections {
			r, ok := rank[sec.ID]
			switch {
			case !ok:
				t.Errorf("%s: section %q is not one of the fixed list", p, sec.ID)
			case r <= last:
				t.Errorf("%s: section %q is out of the rule's order", p, sec.ID)
			case i == 0 && sec.ID != secPolicies, i == len(l.Sections)-1 && sec.ID != secModeling:
				t.Errorf("%s: section %q at %d", p, sec.ID, i)
			}
			last = r
			subs := map[string]bool{}
			for _, sw := range []string{sec.Switch} {
				own, page := pageSwitches[sw]
				if sw != "" && !(page && (p == "" || slices.Contains(own, p))) && !slices.ContainsFunc(features, func(ft feature) bool { return ft.Name == sw && (p == "" || slices.Contains(ft.Products, p)) }) {
					t.Errorf("%s: section %s's switch %q is not a feature the product takes", p, sec.ID, sw)
				}
			}
			// A sub-page of several groups (subPage) is its blocks in a
			// row, each with its title; a sub-page row (itemSub) leads to a
			// sub-page of its section.
			prev := ""
			for _, b := range sec.Blocks {
				if b.Sub != "" && subs[b.Sub] && !(b.Sub == prev && b.Title != "") {
					t.Errorf("%s: sub-page %s/%s twice", p, sec.ID, b.Sub)
				}
				subs[b.Sub] = true
				prev = b.Sub
			}
			for _, b := range sec.Blocks {
				for _, it := range b.Items {
					if it.Kind == itemSub && (it.Sub == "" || !subs[it.Sub]) {
						t.Errorf("%s: a row to sub-page %s/%s, which is not one", p, sec.ID, it.Sub)
					}
				}
				if b.Switch != "" && b.Sub == "" {
					t.Errorf("%s: a switch on a block of %s that is not a sub-page", p, sec.ID)
				}
			}
			if (sec.ID == secPolicies || sec.ID == secReinsurance) && len(sec.Blocks) > 0 {
				t.Errorf("%s: the page's own section %s holds blocks", p, sec.ID)
			}
		}
	}
}

// A master chunk sits in a section or sub-page its feature's switch
// heads; a switched section's or sub-page's blocks are drawn only while it
// is on.
func TestMasterChunks(t *testing.T) {
	for _, p := range projection.ProductTypes {
		for _, sec := range layoutFor(p).Sections {
			for _, b := range sec.Blocks {
				head := sec.Switch
				if b.Switch != "" {
					head = b.Switch
				}
				for _, it := range b.Items {
					if it.Kind == itemFeature && it.Master && it.Feature != head {
						t.Errorf("%s: %s's master chunk %s is not under its switch (%q)", p, sec.ID, it.Feature, head)
					}
				}
			}
		}
	}
}
