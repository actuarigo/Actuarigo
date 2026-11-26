package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// structFixture is a model of lines wl7, wl8 and wl9 over portfolios gen and
// tr07, with the default structure (built as projection.loadStructure does
// for a model that declares none). wl7 cedes to deal7.yaml (trust tr07).
func structFixture() (*projection.Settings, map[string]*reinsurance.Treaties) {
	set := &projection.Settings{
		Lines:      []projection.Line{{Name: "wl7"}, {Name: "wl8"}, {Name: "wl9"}},
		Portfolios: []projection.AssetPortfolio{{Name: "gen"}, {Name: "tr07"}},
	}
	set.Structure = &projection.Structure{
		Entities: []projection.Entity{{Name: "company"}},
		Blocks: []projection.Block{{Name: "general", Entity: "company", Fungibility: projection.FungibilityPooled, Segment: "general",
			Lines: []string{"wl7", "wl8", "wl9"}, LinesFrom: projection.LinesDefault}},
		Segments: []projection.Segment{{Name: "general", Entity: "company", Portfolios: []string{"gen", "tr07"}, Default: true}},
	}
	tr := map[string]*reinsurance.Treaties{
		"wl7": {Treaties: []*reinsurance.Treaty{{Name: "t", File: "/m/deal7.yaml", Deal: "Deal 7",
			Assets: &reinsurance.DealAssets{Kind: reinsurance.AssetsTrust, Portfolio: "tr07"}}}},
		"wl8": {Treaties: []*reinsurance.Treaty{{Name: "t", File: "/m/deal8.yaml", Deal: "Deal 8"}}},
	}
	return set, tr
}

func pool(bonds ...assets.Bond) *assets.Config { return &assets.Config{Bonds: bonds} }

func hasFinding(fs []Finding, level, sub string) bool {
	for _, f := range fs {
		if f.Level == level && strings.Contains(f.Text, sub) {
			return true
		}
	}
	return false
}

func TestDeriveDealBecomesBlock(t *testing.T) {
	set, tr := structFixture()
	st, fs := deriveStructure(set, tr, pool(
		assets.Bond{ID: "A", Portfolio: "gen", MarketValue: 100.10},
		assets.Bond{ID: "B", Portfolio: "tr07", MarketValue: 50.05}))
	b := st.BlockOf("wl7")
	if b == nil || !b.Derived || b.Name != "deal7" || b.Fungibility != projection.FungibilityStandalone || b.Segment != "tr07" ||
		b.LinesFrom != "from deal7.yaml · trust account" {
		t.Fatalf("deal block = %+v", b)
	}
	g := st.BlockOf("wl8")
	if g == nil || g.Derived || g.Name != "general" || g.LinesFrom != projection.LinesNotCeded || len(g.Lines) != 2 {
		t.Fatalf("general block = %+v", g)
	}
	if segs := st.SegmentOf("tr07"); len(segs) != 1 || !segs[0].Derived || segs[0].Name != "tr07" {
		t.Fatalf("tr07 segments = %+v", segs)
	}
	for _, f := range fs {
		if f.Level != FindingOK {
			t.Errorf("unexpected finding %+v", f)
		}
	}
	// The settings' own structure is untouched.
	if len(set.Structure.Blocks) != 1 {
		t.Error("the model's structure was changed")
	}
}

func TestDeriveDeclaredWins(t *testing.T) {
	set, tr := structFixture()
	set.Structure.Declared = true
	set.Structure.Blocks = append(set.Structure.Blocks, projection.Block{Name: "mine", Entity: "company", Fungibility: projection.FungibilityPooled,
		Segment: "general", Lines: []string{"wl7"}, LinesFrom: projection.LinesSetHere})
	set.Structure.Blocks[0].Lines = []string{"wl8", "wl9"}
	st, fs := deriveStructure(set, tr, nil)
	b := st.BlockOf("wl7")
	if b.Name != "mine" || b.LinesFrom != projection.LinesSetHere {
		t.Fatalf("declared block lost: %+v", b)
	}
	if st.BlockOf("deal7") != nil {
		t.Error("a deal block was made over a declared one")
	}
	if !hasFinding(fs, FindingWarn, "block mine holds trust tr07's lines but uses segment general") {
		t.Errorf("findings %+v", fs)
	}
}

func TestPartitionChecks(t *testing.T) {
	set, tr := structFixture()
	// Two deals with assets on one line.
	tr["wl7"].Treaties = append(tr["wl7"].Treaties, &reinsurance.Treaty{Name: "u", File: "/m/deal9.yaml", Deal: "Deal 9",
		Assets: &reinsurance.DealAssets{Kind: reinsurance.AssetsTrust, Portfolio: "gen"}})
	_, fs := deriveStructure(set, tr, nil)
	if !hasFinding(fs, FindingError, "line wl7 cedes to two deals with their own assets, deal7 and deal9: say its block in blocks.yaml") ||
		!hasFinding(fs, FindingError, "line wl7 is in no block") {
		t.Errorf("findings %+v", fs)
	}

	// A holding in a split portfolio matching no where.
	set, tr = structFixture()
	set.Structure.Declared = true
	set.Structure.Segments = []projection.Segment{
		{Name: "a", Entity: "company", Portfolios: []string{"gen", "tr07"}, Where: map[string]string{"segment": "x"}},
		{Name: "b", Entity: "company", Portfolios: []string{"gen", "tr07"}, Where: map[string]string{"segment": "y"}},
	}
	set.Structure.Blocks[0].Segment = "a"
	_, fs = deriveStructure(set, map[string]*reinsurance.Treaties{}, pool(assets.Bond{ID: "Z9", Portfolio: "gen", Segment: "q", MarketValue: 10}))
	if !hasFinding(fs, FindingError, "holding Z9 in gen (portfolio gen) is in no segment") ||
		!hasFinding(fs, FindingError, "market value of 0.00 but the portfolio's is 10.00") {
		t.Errorf("findings %+v", fs)
	}

	// Entities disagree; empty block and segment.
	set, tr = structFixture()
	set.Structure.Declared = true
	set.Structure.Entities = append(set.Structure.Entities, projection.Entity{Name: "other"})
	set.Structure.Segments[0].Entity = "other"
	set.Structure.Blocks = append(set.Structure.Blocks, projection.Block{Name: "empty", Entity: "company", LinesFrom: ""})
	_, fs = deriveStructure(set, map[string]*reinsurance.Treaties{}, pool(assets.Bond{ID: "A", Portfolio: "gen", MarketValue: 1}))
	if !hasFinding(fs, FindingError, "block general is in entity company but its segment general is in entity other") ||
		!hasFinding(fs, FindingWarn, "block empty has no lines") {
		t.Errorf("findings %+v", fs)
	}
	_, fs = deriveStructure(set, map[string]*reinsurance.Treaties{}, pool())
	if !hasFinding(fs, FindingWarn, "segment general has no holdings") {
		t.Errorf("findings %+v", fs)
	}
}

func TestReconcileToTheCent(t *testing.T) {
	set, tr := structFixture()
	set.Structure.Declared = true
	set.Structure.Segments = []projection.Segment{
		{Name: "a", Entity: "company", Portfolios: []string{"gen"}, Where: map[string]string{"segment": "x"}},
		{Name: "b", Entity: "company", Portfolios: []string{"gen"}, Where: map[string]string{"segment": "y"}},
		{Name: "t", Entity: "company", Portfolios: []string{"tr07"}},
	}
	set.Structure.Blocks[0].Segment = "a"
	good := pool(assets.Bond{ID: "1", Portfolio: "gen", Segment: "x", MarketValue: 0.1},
		assets.Bond{ID: "2", Portfolio: "gen", Segment: "y", MarketValue: 0.2}, assets.Bond{ID: "3", Portfolio: "tr07", MarketValue: 5})
	_, fs := deriveStructure(set, map[string]*reinsurance.Treaties{}, good)
	if !hasFinding(fs, FindingOK, "segments reconcile") {
		t.Errorf("findings %+v", fs)
	}
	_ = tr
}

func TestNoStructureNoFindings(t *testing.T) {
	set, tr := structFixture()
	delete(tr, "wl7")
	st, fs := deriveStructure(set, tr, pool(assets.Bond{ID: "A", Portfolio: "gen", MarketValue: 1}))
	if st != set.Structure || len(fs) != 0 {
		t.Errorf("structure changed or findings printed: %+v", fs)
	}
	if err := structureFailure(set, nil, []Finding{{FindingError, "x"}}); err != nil {
		t.Errorf("an undeclared model fails a run: %v", err)
	}
}

// D7 (VB01_11f): with no declared structure and no deal with assets, no
// structure check runs. An in-force block column valued x (not the invisible
// "general") loads as an ordinary attribute, and the run is byte-identical
// to the same file without the column mapped.
func TestNoStructureBlockColumnIsAttribute(t *testing.T) {
	dir := earnedModel(t, nil)
	want, got := earnedOptions(dir, filepath.Join(t.TempDir(), "plain")), earnedOptions(dir, filepath.Join(t.TempDir(), "blocked"))
	if log, err := runCapture(t, want); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	rows := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(dir, "fia_inforce.csv"))), "\n")
	withBlock := rows[0] + ",block\n"
	for _, r := range rows[1:] {
		withBlock += r + ",x\n"
	}
	for f, text := range map[string]string{
		"fia_inforce.csv":         withBlock,
		"fia_inforce_layout.yaml": readFile(t, filepath.Join(dir, "fia_inforce_layout.yaml")) + "  block: {column: block}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if log, err := runCapture(t, got); err != nil {
		t.Fatalf("a block column with no structure stops the run: %v\n%s", err, log)
	}
	a, b := csvTree(t, want.Out), csvTree(t, got.Out)
	delete(a, "run_inputs.csv") // the in-force file and its layout differ by construction
	delete(b, "run_inputs.csv")
	if len(a) < 5 {
		t.Fatalf("only %d files written", len(a))
	}
	for f, w := range a {
		if g, ok := b[f]; !ok {
			t.Errorf("%s: not written with the block column", f)
		} else if !bytes.Equal(dropSHA(w), dropSHA(g)) {
			t.Errorf("%s differs with the block column mapped", f)
		}
	}
	for f := range b {
		if _, ok := a[f]; !ok {
			t.Errorf("%s: written only with the block column", f)
		}
	}
}

func TestFailureWithDealAssets(t *testing.T) {
	set, tr := structFixture()
	deals := dealsWithAssets(set.Lines, tr)
	if len(deals) != 1 {
		t.Fatalf("deals %+v", deals)
	}
	if err := structureFailure(set, deals, []Finding{{FindingError, "boom"}}); err == nil {
		t.Error("an error finding did not fail a run with a deal with assets")
	}
}

// A deal's portfolio the run does not select is loaded for the holding
// checks (VB01_13a): the run selects gen only, deal7's portfolio tr07 is
// still checked, so its segment has holdings and reconciles.
func TestDealPortfolioCheckedWhenNotSelected(t *testing.T) {
	set, tr, selected := dealPortfolioFixture(t, tr07Holdings)
	for _, c := range []struct {
		name string
		pool *assets.PoolSpec
	}{{"gen selected", selected}, {"none selected", nil}} {
		sh := &shared{settings: *set, treaties: tr, pool: c.pool}
		if err := sh.deriveStructure(false); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		fs := sh.structureFindings
		if hasFinding(fs, FindingWarn, "segment tr07 has no holdings") || !hasFinding(fs, FindingOK, "every holding is in exactly one segment") {
			t.Errorf("%s: the deal's portfolio was not checked: %+v", c.name, fs)
		}
		if c.pool != nil && !hasFinding(fs, FindingOK, "segments reconcile to their portfolios' market value") {
			t.Errorf("%s: %+v", c.name, fs)
		}
	}
	// The run's own selection is unchanged.
	if len(selected.Portfolios) != 1 {
		t.Errorf("the run's selection grew: %+v", selected.Portfolios)
	}
}

// An unselected deal portfolio that does not load is a finding naming the
// deal, the portfolio and the error, its segment unchecked; never the
// run's failure (VB01_13a, owner). A deal on a line the run does not
// project (not in the run's treaties, -lines) is not loaded at all.
func TestUnselectedDealPortfolioFailsSoft(t *testing.T) {
	broken := strings.Replace(tr07Holdings, "120000,120000,121000", "lots,120000,121000", 1)
	set, tr, selected := dealPortfolioFixture(t, broken)
	sh := &shared{settings: *set, treaties: tr, pool: selected}
	if err := sh.deriveStructure(false); err != nil {
		t.Fatalf("the run failed on an unselected deal portfolio: %v", err)
	}
	fs := sh.structureFindings
	if !hasFinding(fs, FindingWarn, "deal deal7.yaml: portfolio tr07, which this run does not select, does not load (") ||
		!hasFinding(fs, FindingWarn, "): segment tr07 is unchecked") {
		t.Errorf("no finding for the broken portfolio: %+v", fs)
	}
	if hasFinding(fs, FindingWarn, "segment tr07 has no holdings") || hasFinding(fs, FindingError, "tr07") {
		t.Errorf("findings %+v", fs)
	}
	// The run's own pool broken stays fatal.
	sh = &shared{settings: *set, treaties: tr, pool: &assets.PoolSpec{Source: "p", ValuationDate: set.ValuationDate,
		Portfolios: []assets.PortfolioSpec{portfolioSpec(set.Portfolios[1])}}}
	if err := sh.deriveStructure(false); err == nil || !strings.Contains(err.Error(), "structure: the holdings do not load") {
		t.Errorf("the run's own broken pool: %v", err)
	}
	// wl7, the line ceding deal7, is not run: its treaties are not the
	// run's, so tr07 is never loaded (its broken file says nothing).
	// The structure is declared, so the checks run without the deal.
	notRun := map[string]*reinsurance.Treaties{"wl8": tr["wl8"]}
	declared := *set
	st := *set.Structure
	st.Declared = true
	declared.Structure = &st
	sh = &shared{settings: declared, treaties: notRun, pool: selected}
	if err := sh.deriveStructure(false); err != nil {
		t.Fatal(err)
	}
	if len(sh.structureFindings) == 0 {
		t.Fatal("the checks did not run")
	}
	if hasFinding(sh.structureFindings, FindingWarn, "does not load") {
		t.Errorf("a deal on a line not run was loaded: %+v", sh.structureFindings)
	}
}

// dealPortfolioFixture is structFixture with holdings files: gen (selected)
// and tr07 (deal7's, holdings tr07), both complete.
func dealPortfolioFixture(t *testing.T, tr07 string) (*projection.Settings, map[string]*reinsurance.Treaties, *assets.PoolSpec) {
	t.Helper()
	src := "../../testdata/earned_portfolio/"
	abs := func(p string) string {
		a, err := filepath.Abs(filepath.Join(src, p))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	dir := t.TempDir()
	tr07File, gen := filepath.Join(dir, "tr07.csv"), filepath.Join(dir, "gen.csv")
	if err := os.WriteFile(tr07File, []byte(tr07), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gen, []byte(strings.ReplaceAll(tr07Holdings, "\nH", "\nG")), 0o644); err != nil {
		t.Fatal(err)
	}
	set, tr := structFixture()
	set.ValuationDate = time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	layout := abs("formats/assets/starter_bonds.yaml")
	set.Portfolios = []projection.AssetPortfolio{
		{Name: "gen", Classes: []projection.AssetClass{{Name: "gen", File: gen, Layout: layout, Assumptions: abs("assets/bonds_assumptions.yaml")}}, Assumptions: abs("assets/portfolio_assumptions.yaml")},
		{Name: "tr07", Classes: []projection.AssetClass{{Name: "tr07", File: tr07File, Layout: layout, Assumptions: abs("assets/bonds_assumptions.yaml")}}, Assumptions: abs("assets/portfolio_assumptions.yaml")},
	}
	selected, _, err := selectPool(Options{Portfolios: "gen"}, *set)
	if err != nil {
		t.Fatal(err)
	}
	return set, tr, selected
}

func TestDeriveAdoptedSegmentRemainsOwned(t *testing.T) {
	set, tr := structFixture()
	set.Structure.Segments[0].Portfolios = []string{"gen"}
	set.Structure.Segments = append(set.Structure.Segments, projection.Segment{Name: "owned", Entity: "company", Portfolios: []string{"tr07"}})
	st, _ := deriveStructure(set, tr, nil)
	segs := st.SegmentOf("tr07")
	if len(segs) != 1 || segs[0].Name != "owned" || segs[0].Derived {
		t.Fatalf("explicit segment ownership lost: %+v", segs)
	}
	if block := st.BlockOf("wl7"); block == nil || !block.Derived || block.Segment != "owned" {
		t.Fatalf("derived deal block ownership lost: %+v", block)
	}
}
