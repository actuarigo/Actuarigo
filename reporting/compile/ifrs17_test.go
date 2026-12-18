package compile

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The built-in's products table has one row for each product type of the
// engine, each value one of the ifrs17: key's choices, and the rows the
// spec gives (IF1a §3.4); a missing, unknown or doubled row is an error.
func TestIFRS17ProductsTableCoversProducts(t *testing.T) {
	path := filepath.Join("..", "..", "regimes", "ifrs17", IFRS17ProductsFile)
	rows, err := LoadIFRS17Products(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(projection.ProductTypes) {
		t.Fatalf("%d rows for %d product types", len(rows), len(projection.ProductTypes))
	}
	want := map[string]string{"term": "none", "spia": "none", "whole_life": "cash_value", "endowment": "cash_value", "preneed": "cash_value",
		"ul": "account_value", "iswl": "account_value", "iul": "account_value", "fda": "account_value", "fia": "account_value"}
	for product, ic := range want {
		if rows[product].InvestmentComponent != ic {
			t.Errorf("%s: investment component %q, want %q", product, rows[product].InvestmentComponent, ic)
		}
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"missing": "product,coverage_units,investment_component\nterm,death_benefit,none\n",
		"unknown": "product,coverage_units,investment_component\nvariable_annuity,account_value,none\n",
		"choice":  "product,coverage_units,investment_component\nterm,face,none\n",
		"header":  "product,units,investment_component\n",
	} {
		file := write(t, dir, name+".csv", body)
		if _, err := LoadIFRS17Products(file); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// A line's facts read their blanks from the product's row and their
// cohorts' first two parts from the line's block and product type (IP1
// §4.1); lines sharing cohorts that give different finance income
// choices: the first in the model's order keeps its own, said in one line
// with no key (IP1 §4.4). A block by whole block shares its cohorts over
// product types; a line in no declared block is keyed by its entity and
// takes no block's choice.
func TestIFRS17LineFacts(t *testing.T) {
	products := map[string]IFRS17Product{"term": {"death_benefit", "none"}, "whole_life": {"death_benefit", "cash_value"}}
	lines := []projection.Line{{Name: "term", Product: "term"}, {Name: "wl", Product: "whole_life"}, {Name: "wl2", Product: "whole_life"}, {Name: "loose", Product: "whole_life"}}
	place := func(l string) (string, string, bool) {
		if l == "loose" {
			return "co", "co", false
		}
		return "general", "co", true
	}
	f := reporting.IFRS17{Lines: map[string]reporting.IFRS17Line{
		"term": {FinanceIncome: "oci"},
		"wl":   {FinanceIncome: "profit_or_loss", CoverageUnits: "policies"},
		"wl2":  {FinanceIncome: "oci"},
	}}
	facts, info := ifrs17Facts(f, products, lines, place)
	if facts[0].Block != "general" || facts[0].CohortProduct != "term" || facts[0].CoverageUnits != "death_benefit" || facts[0].InvestmentComponent != "none" || facts[0].FinanceIncome != "oci" {
		t.Errorf("term: %+v", facts[0])
	}
	if facts[1].FinanceIncome != "profit_or_loss" || facts[1].CoverageUnits != "policies" || facts[1].InvestmentComponent != "cash_value" {
		t.Errorf("wl: %+v", facts[1])
	}
	if facts[2].CohortProduct != "whole_life" || facts[2].FinanceIncome != "profit_or_loss" {
		t.Errorf("wl2: %+v", facts[2])
	}
	if facts[3].Block != "co" || facts[3].CohortProduct != "whole_life" {
		t.Errorf("loose: %+v", facts[3])
	}
	want := "wl and wl2 share cohorts, which take profit or loss for insurance finance income or expenses from wl: the choice of profit or loss and other comprehensive income for wl2 is not used."
	if len(info) != 1 || info[0] != want {
		t.Errorf("information %q, want %q", info, want)
	}
	// By whole block: one product part for the block, term's choice
	// first; the line in no block keeps its product type.
	f.Blocks = map[string]reporting.IFRS17Block{"general": {CohortsBy: reporting.IFRS17WholeBlock}, "co": {CohortsBy: reporting.IFRS17WholeBlock}}
	facts, info = ifrs17Facts(f, products, lines, place)
	for _, x := range facts[:3] {
		if x.CohortProduct != reporting.IFRS17WholeBlock || x.FinanceIncome != "oci" {
			t.Errorf("whole block %s: %+v", x.Line, x)
		}
	}
	if facts[3].CohortProduct != "whole_life" {
		t.Errorf("loose under whole block: %+v", facts[3])
	}
	want = "term and wl share cohorts, which take profit or loss and other comprehensive income for insurance finance income or expenses from term: the choice of profit or loss for wl is not used."
	if len(info) != 1 || info[0] != want {
		t.Errorf("whole block information %q, want %q", info, want)
	}
	// Out of scope: in no cohort's choice.
	f.Blocks = nil
	f.Lines["wl"] = reporting.IFRS17Line{OutOfScope: true}
	if _, info = ifrs17Facts(f, products, lines, place); len(info) != 0 {
		t.Errorf("out of scope: %q", info)
	}
}

// The built-in's table of what IFRS 17 does not cover (IF5 §4): a row for
// every product type of the engine (projection.ProductTypes) and the
// common row, each with a label and a text the basis's read-me repeats
// word for word; a missing, unknown, doubled or empty row is an error.
func TestIFRS17MissingTable(t *testing.T) {
	dir := filepath.Join("..", "..", "regimes", "ifrs17")
	rows, err := LoadIFRS17Missing(filepath.Join(dir, IFRS17MissingFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(projection.ProductTypes)+1 {
		t.Fatalf("%d rows for %d product types and the common row", len(rows), len(projection.ProductTypes))
	}
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(string(readme)), " ")
	for _, p := range append(slices.Clone(projection.ProductTypes), IFRS17MissingCommon) {
		r, ok := rows[p]
		if !ok {
			t.Errorf("%s: no row", p)
			continue
		}
		if !strings.Contains(flat, r.Missing) {
			t.Errorf("%s: the read-me does not repeat %q", p, r.Missing)
		}
		for _, text := range []string{IFRS17MissingLineText("x", r), IFRS17MissingCommonText(r)} {
			if strings.Contains(text, "_") {
				t.Errorf("%s: %q names a key", p, text)
			}
		}
	}
	tmp := t.TempDir()
	full := func(skip, extra string) string {
		var b strings.Builder
		b.WriteString("product,label,missing\ncommon,every product,x\n")
		for _, p := range projection.ProductTypes {
			if p != skip {
				b.WriteString(p + ",a product,y\n")
			}
		}
		return b.String() + extra
	}
	for name, body := range map[string]string{
		"missing": full("term", ""),
		"common":  strings.Replace(full("", ""), "common,every product,x\n", "", 1),
		"unknown": full("", "variable_annuity,va,z\n"),
		"twice":   full("", "term,term,again\n"),
		"empty":   full("", "")[:len(full("", ""))-len("iul,a product,y\n")] + "iul,,\n",
		"header":  "product,name,missing\n",
	} {
		if _, err := LoadIFRS17Missing(write(t, tmp, name+".csv", body)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	if _, err := LoadIFRS17Missing(write(t, tmp, "good.csv", full("", ""))); err != nil {
		t.Errorf("a full table: %v", err)
	}
}

// A cohort's label is read as held or issued by its shape: a block named
// held keeps its issued cohorts, with or without the entity part, and a
// treaty's cohort stays held.
func TestParseIFRS17CohortBlockNamedHeld(t *testing.T) {
	for label, want := range map[string]IFRS17Cohort{
		"held/term/2026/onerous/ifrs_co":        {Block: "held", Product: "term", IssueYear: "2026", Profitability: "onerous", Entity: "ifrs_co"},
		"held/term/2026/onerous":                {Block: "held", Product: "term", IssueYear: "2026", Profitability: "onerous"},
		"held/whole_block/2026/other":           {Block: "held", IssueYear: "2026", Profitability: "other"},
		"held/coins_term_50/2026/ifrs_co":       {Held: true, Block: "coins_term_50", IssueYear: "2026", Entity: "ifrs_co"},
		"held/coins_term_50/2026":               {Held: true, Block: "coins_term_50", IssueYear: "2026"},
		"held/term/2026/ifrs_co":                {Held: true, Block: "term", IssueYear: "2026", Entity: "ifrs_co"},
		"general/whole_life/2025/other/ifrs_co": {Block: "general", Product: "whole_life", IssueYear: "2025", Profitability: "other", Entity: "ifrs_co"},
	} {
		got, ok := ParseIFRS17Cohort(label)
		if !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", label, got, ok, want)
		}
	}
	if _, ok := ParseIFRS17Cohort("held/x"); ok {
		t.Error("held/x read as a cohort")
	}
	// A treaty named like a product type and an entity named like a
	// profitability label: the shape alone reads an issued cohort; the
	// model's treaties (or, with none known, its entities) say held. An
	// issued cohort of the block held, imported with no entity, stays
	// issued when the treaties are known.
	const odd = "held/term/2026/other"
	if c, _ := ParseIFRS17Cohort(odd); c.Held {
		t.Errorf("%s by its shape: %+v, want issued", odd, c)
	}
	heldWant := IFRS17Cohort{Held: true, Block: "term", IssueYear: "2026", Entity: "other"}
	for _, k := range []IFRS17Known{{Treaties: []string{"term"}}, {Entities: []string{"other"}}} {
		if c, ok := k.Parse(odd); !ok || c != heldWant {
			t.Errorf("%s with %+v: %+v, want %+v", odd, k, c, heldWant)
		}
	}
	if c, _ := (IFRS17Known{Treaties: []string{"coins_term_50"}}).Parse(odd); c.Held {
		t.Errorf("%s with another treaty: %+v, want issued", odd, c)
	}
	if got := heldTreatyOf("held/term/2026/onerous"); got != "term" {
		t.Errorf("the treaty of a held cohort whose entity is named onerous: %q", got)
	}
}

// The actuals repeat check reads a cohort as the close does: the
// program's full name for a cohort (with its entity) is the cohort its
// label in words names, so a row by each is a repeat; a name with no
// entity part, which the close takes for no cohort, is no repeat of the
// row by words.
func TestActualsCohortsAsTheClose(t *testing.T) {
	full := IFRS17NoBlock + "/spia/2026/other/" + projection.DefaultEntity
	short := IFRS17NoBlock + "/spia/2026/other"
	words := IFRS17CohortWords(full)
	of := ActualsCohorts(nil)
	if got := of("spia", full); got != words {
		t.Errorf("the full name: %q, want %q", got, words)
	}
	if got := of("spia", short); got != short {
		t.Errorf("a name with no entity: %q, want itself", got)
	}
	read := func(cohort string) error {
		text := strings.Join(ActualsHeader, ",") + "\nspia," + cohort + ",outstanding_claims,1\nspia," + words + ",outstanding_claims,1\n"
		_, _, err := ReadActualsCohorts(strings.NewReader(text), "actuals.csv", []string{"spia"}, of)
		return err
	}
	if err := read(full); err == nil {
		t.Error("the full name and the words: no repeat")
	}
	if err := read(short); err != nil {
		t.Errorf("a name with no entity and the words: %v", err)
	}
}

// A cohort sorted onerous is named by its words or by its words shown not
// onerous (IF4 I): both name it (ifrs17NamesCohort, IFRS17RowNames), and
// two actuals rows giving one item under the two names are a repeat; an
// Other cohort is not named by the shown words.
func TestActualsShownNotOnerousName(t *testing.T) {
	onerous := "general/whole_life/2026/onerous/" + projection.DefaultEntity
	other := "general/whole_life/2026/other/" + projection.DefaultEntity
	shown, ok := IFRS17NotOnerousWords(onerous)
	if !ok || shown != strings.TrimSuffix(IFRS17CohortWords(onerous), "Onerous")+IFRS17NotOnerous {
		t.Fatalf("shown %q %v", shown, ok)
	}
	if _, ok := IFRS17NotOnerousWords(other); ok {
		t.Error("an Other cohort has a not-onerous name")
	}
	for _, w := range []string{shown, IFRS17CohortWords(onerous)} {
		if !ifrs17NamesCohort(w, onerous) {
			t.Errorf("%q does not name %s", w, onerous)
		}
		if !IFRS17RowNames(BalanceRow{Block: "general", Entity: projection.DefaultEntity, Unit: w}, onerous) {
			t.Errorf("an opening balances row %q does not name %s", w, onerous)
		}
	}
	if ifrs17NamesCohort(shown, other) {
		t.Errorf("%q names %s", shown, other)
	}
	// Across closes (Results' chooser): either name is the same cohort.
	if !IFRS17SameCohortWords(shown, IFRS17CohortWords(onerous)) || !IFRS17SameCohortWords(IFRS17CohortWords(onerous), shown) || IFRS17SameCohortWords(shown, IFRS17CohortWords(other)) {
		t.Error("the same cohort's two names, or another cohort's")
	}
	text := strings.Join(ActualsHeader, ",") + "\nwl," + shown + ",claims,1\nwl," + IFRS17CohortWords(onerous) + ",claims,1\n"
	if _, _, err := ReadActualsCohorts(strings.NewReader(text), "actuals.csv", []string{"wl"}, ActualsCohorts(nil)); err == nil {
		t.Error("the two names of one cohort: no repeat")
	}
}

// The built-in IFRS 17 plan's grouping rule sets are found (issued and
// held), so a rolled payout state can be matched to its contract's cohort
// (carryRolledStates); another basis's rule sets are never touched.
func TestIFRS17RuleSetsOfBuiltin(t *testing.T) {
	reg := plan.NewRegistry()
	if err := Register(reg); err != nil {
		t.Fatal(err)
	}
	p, err := plan.LoadWith(filepath.Join("..", "..", "regimes", "ifrs17", "plan.yaml"), reg)
	if err != nil {
		t.Fatal(err)
	}
	got := ifrs17RuleSets([]*plan.Plan{p})
	if want := map[string]bool{"ifrs17_groups": false, "ifrs17_held_groups": true}; !maps.Equal(got, want) {
		t.Fatalf("rule sets %v, want %v", got, want)
	}
	p.Regime = "us_stat"
	if got := ifrs17RuleSets([]*plan.Plan{p}); len(got) != 0 {
		t.Fatalf("another basis's rule sets %v, want none", got)
	}
}
