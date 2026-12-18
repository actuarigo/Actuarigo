package assumptions

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// hedgeBasis loads the product's fixture (fia or iul) with hedge (the
// block's lines, two spaces in) added to its block.
func hedgeBasis(t *testing.T, product, hedge string) (*Basis, error) {
	t.Helper()
	file, block := "liability_assumptions_fia.yaml", "fixed_indexed_annuity:\n"
	if product == "iul" {
		file, block = "liability_assumptions_iul.yaml", "indexed_universal_life:\n"
	}
	text := renewalFixture(t, file)
	if !strings.Contains(text, block) {
		t.Fatalf("%s has no %s", file, block)
	}
	if product == "iul" { // its own tables are relative to testdata
		td, _ := filepath.Abs("../testdata")
		text = regexp.MustCompile(`table: ([a-z0-9_]+\.csv)`).ReplaceAllString(text, "table: "+td+"/$1")
	}
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(strings.Replace(text, block, block+hedge, 1)), 0o644)
	return loadFixture(t, path)
}

// hedgeOf is the loaded block's hedge, on either product.
func hedgeOf(b *Basis) Hedge {
	if b.IndexedUniversalLife != nil {
		return b.IndexedUniversalLife.Indexed.Hedge
	}
	return b.FixedIndexedAnnuity.Hedge
}

// The hedge block loads on both products, read by one function: blank is
// off; cash_flows turns it on; term_in_progress_payoff adds the payoff of
// the options held at the valuation date; a policy's basis carries it.
func TestLoadHedge(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, c := range []struct {
			name, hedge string
			want        Hedge
		}{
			{"absent", "", Hedge{}},
			{"blank", "  hedge:\n", Hedge{}},
			{"empty", "  hedge: {}\n", Hedge{}},
			{"off", "  hedge: {cash_flows: false}\n", Hedge{}},
			{"on", "  hedge: {cash_flows: true}\n", Hedge{CashFlows: true}},
			{"on, not included", "  hedge: {cash_flows: true, term_in_progress_payoff: false}\n", Hedge{CashFlows: true}},
			{"on, included", "  hedge: {cash_flows: true, term_in_progress_payoff: true}\n", Hedge{CashFlows: true, TermInProgressPayoff: true}},
			{"on, as the page writes it", "  hedge:\n    cash_flows: \"true\"\n    term_in_progress_payoff: \"true\"\n", Hedge{CashFlows: true, TermInProgressPayoff: true}},
		} {
			b, err := hedgeBasis(t, product, c.hedge)
			if err != nil {
				t.Errorf("%s %s: %v", product, c.name, err)
				continue
			}
			if got := hedgeOf(b); got != c.want {
				t.Errorf("%s %s: hedge %+v, want %+v", product, c.name, got, c.want)
			}
			pb, err := b.For(Policy{Sex: Male, IssueAge: 50})
			if err != nil {
				t.Fatalf("%s %s: %v", product, c.name, err)
			}
			var got Hedge
			if product == "fia" {
				got = pb.FixedIndexedAnnuity.Hedge
			} else {
				got = pb.IndexedUniversalLife.Indexed.Hedge
			}
			if got != c.want {
				t.Errorf("%s %s: the policy's hedge %+v, want %+v", product, c.name, got, c.want)
			}
		}
	}
}

// The hedge block's errors, the same on both products, each naming the
// product's block: the payoff of the options held at the valuation date
// with the hedge off, an unknown key, a value that is not true or false.
func TestLoadHedgeRejected(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		key := map[string]string{"fia": "fixed_indexed_annuity", "iul": "indexed_universal_life"}[product]
		for _, c := range []struct{ hedge, want string }{
			{"  hedge: {term_in_progress_payoff: true}\n", key + ": hedge.term_in_progress_payoff is not read: the hedge's cash flows are off"},
			{"  hedge: {cash_flows: false, term_in_progress_payoff: true}\n", key + ": hedge.term_in_progress_payoff is not read"},
			{"  hedge: {cash_flows: true, notional: 1}\n", `unknown field "notional"`},
			{"  hedge: {cash_flows: maybe}\n", `"maybe" must be true or false`},
		} {
			_, err := hedgeBasis(t, product, c.hedge)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: want %q, got %v", product, c.want, err)
			}
		}
	}
}
