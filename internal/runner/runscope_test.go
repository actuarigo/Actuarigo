package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// scopeModel writes a projection of three shipped test lines (preneed,
// whole life, term) in two entities: block trad (preneed, term) in e1,
// block wl (whole_life) in e2. It returns the projection's path.
func scopeModel(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := func(name, product, inforce, basis string) string {
		return "  - name: " + name + "\n    product: " + product + "\n    inforce: " + filepath.Join(td, inforce) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, basis) + "\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		line("preneed", "preneed", "modelpoints.csv", "liability_assumptions.yaml") +
		line("whole_life", "whole_life", "modelpoints_wl.csv", "liability_assumptions_wl.yaml") +
		line("term", "term", "modelpoints_term.csv", "liability_assumptions_term.yaml") +
		"structure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	for n, c := range map[string]string{
		"projection.yaml": body,
		"entities.yaml":   "format_version: 1\nentities:\n  - {name: e1, label: Reinsurer A}\n  - {name: e2}\n",
		"blocks.yaml": "format_version: 1\nblocks:\n" +
			"  - {name: trad, entity: e1, fungibility: pooled, lines: [preneed, term]}\n" +
			"  - {name: wl, entity: e2, fungibility: pooled, lines: [whole_life]}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "projection.yaml")
}

func scopeOptions(t testing.TB, projection, out string) Options {
	return Options{Projection: withPVReserves(t, projection), Out: out, Nonforfeiture: "none", Financials: "none", Workers: 1}
}

// loadedLines are the names of the lines load selects for o.
func loadedLines(t *testing.T, o Options) ([]string, shared) {
	t.Helper()
	sh, lines, err := load(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	return lineNames(lines), sh
}

// sameTrees fails unless two output folders hold the same CSVs, byte for
// byte, but for the files named in except (which both must hold).
func sameTrees(t *testing.T, want, got string, except ...string) {
	t.Helper()
	w, g := csvTree(t, want), csvTree(t, got)
	if len(w) == 0 {
		t.Fatal("no files written")
	}
	for f, b := range w {
		if gb, ok := g[f]; ok && slices.Contains(except, f) {
			continue
		} else if !ok {
			t.Errorf("%s: written only by the list", f)
		} else if !bytes.Equal(b, gb) {
			t.Errorf("%s differs", f)
		}
	}
	for f := range g {
		if _, ok := w[f]; !ok {
			t.Errorf("%s: written only by the selection", f)
		}
	}
}

// entities: [e1] runs exactly what lines: [preneed, term] runs.
func TestSelectByEntityEqualsList(t *testing.T) {
	verifyInputs = false // the structure files are not recorded in run_inputs.csv (VB01_3c's flag)
	defer func() { verifyInputs = true }()
	p := scopeModel(t)
	list := scopeOptions(t, p, filepath.Join(t.TempDir(), "list"))
	list.Lines = "preneed,term"
	if log, err := runCapture(t, list); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	byEntity := scopeOptions(t, p, filepath.Join(t.TempDir(), "entity"))
	byEntity.Select = &StructureSelection{Entities: "e1"}
	log, err := runCapture(t, byEntity)
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if want := "Selected by entity: Reinsurer A (2 products, 0 portfolios)\n"; strings.Count(log, want) != 1 {
		t.Errorf("run log: want %q once:\n%s", want, log)
	}
	sameTrees(t, list.Out, byEntity.Out)
}

// A union of blocks: and lines: that overlap runs each line once, in
// model order; a selection by entity holds the entity's blocks.
func TestSelectUnion(t *testing.T) {
	p := scopeModel(t)
	o := scopeOptions(t, p, "")
	o.Select = &StructureSelection{Blocks: "trad"}
	o.Lines = "term,whole_life"
	got, sh := loadedLines(t, o)
	if want := []string{"preneed", "whole_life", "term"}; !slices.Equal(got, want) {
		t.Errorf("lines %v, want %v", got, want)
	}
	if want := "Selected by block: trad; by product: term, whole_life (3 products, 0 portfolios)"; sh.selected != want {
		t.Errorf("opening %q, want %q", sh.selected, want)
	}
	o = scopeOptions(t, p, "")
	o.Select = &StructureSelection{Entities: "e2", Blocks: "wl, trad"}
	if got, _ := loadedLines(t, o); !slices.Equal(got, []string{"preneed", "whole_life", "term"}) {
		t.Errorf("lines %v", got)
	}
	o = scopeOptions(t, p, "")
	o.Select = &StructureSelection{Entities: " ", Blocks: ""}
	if got, sh := loadedLines(t, o); len(got) != 3 || sh.selected != "" {
		t.Errorf("a blank selection: lines %v, opening %q", got, sh.selected)
	}
}

// A named entity or block the model does not have selects nothing and
// never stops the run: the run log says so (the Entities page may have
// removed it). So does a block in no entity.
func TestSelectUnknownName(t *testing.T) {
	p := scopeModel(t)
	for _, c := range []struct {
		sel   StructureSelection
		want  string
		lines int
	}{
		{StructureSelection{Blocks: "Deal 7"}, "block Deal 7 is not one of the model's blocks: it selects nothing", 0},
		{StructureSelection{Entities: "e1,bermuda"}, "entity bermuda is not one of the model's entities: it selects nothing", 2},
	} {
		o := scopeOptions(t, p, "")
		o.Select = &c.sel
		sh, lines, err := load(o, nil)
		if err != nil || len(lines) != c.lines || !slices.Contains(sh.notes, c.want) {
			t.Errorf("%+v: %v, %d lines, notes %q, want %q", c.sel, err, len(lines), sh.notes, c.want)
		}
	}

	set := &projection.Settings{Lines: []projection.Line{{Name: "a"}, {Name: "b"}}}
	set.Structure = &projection.Structure{
		Entities: []projection.Entity{{Name: "e1", Label: "e1"}, {Name: "e2", Label: "e2"}},
		Blocks: []projection.Block{{Name: "one", Entity: "e1", Lines: []string{"a"}}, {Name: "unassigned", Lines: []string{"b"}},
			{Name: "empty", Entity: "e2"}},
	}
	if sc, err := resolveScope(Options{Select: &StructureSelection{Blocks: "unassigned"}}, set); err != nil || len(sc.lines) != 0 ||
		!slices.Equal(sc.notes, []string{"block unassigned is not one of the model's blocks: it selects nothing"}) {
		t.Errorf("a block in no entity: %+v %v", sc, err)
	}
	sc, err := resolveScope(Options{Select: &StructureSelection{Entities: "e1"}}, set)
	if err != nil || !slices.Equal(lineNames(sc.lines), []string{"a"}) {
		t.Errorf("entity e1: %v %v (a line in no entity is never selected by entity)", sc, err)
	}
	if sc, err := resolveScope(Options{Select: &StructureSelection{Blocks: "empty"}}, set); err != nil || len(sc.lines) != 0 {
		t.Errorf("block empty: %v %v", sc, err)
	}
}

// A selection holding no product runs: the run log says it holds none,
// nothing is projected, and the run finishes with its empty totals.
func TestSelectNoProducts(t *testing.T) {
	p := scopeModel(t)
	blocks := filepath.Join(filepath.Dir(p), "blocks.yaml")
	if err := os.WriteFile(blocks, []byte("format_version: 1\nblocks:\n"+
		"  - {name: trad, entity: e1, fungibility: pooled, lines: [preneed, term, whole_life]}\n"+
		"  - {name: wl, entity: e2, fungibility: pooled}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := scopeOptions(t, p, filepath.Join(t.TempDir(), "out"))
	o.Select = &StructureSelection{Entities: "e2"}
	log, err := runCapture(t, o)
	if err != nil || !strings.Contains(log, "This projection selects entity e2, which holds no products: there is nothing to project.") ||
		!strings.Contains(log, "0 lines, 0 policies") {
		t.Errorf("%v\n%s", err, log)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "run_manifest.yaml")); err != nil {
		t.Errorf("the run wrote no manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, IncompleteFile)); err == nil {
		t.Error("the run is marked incomplete")
	}
}

// lines: [none] (NoLines) selects no products, never every one: the run
// projects nothing, as an entity holding none does, and the scope model
// resolves to no lines.
func TestSelectNoLines(t *testing.T) {
	p := scopeModel(t)
	o := scopeOptions(t, p, filepath.Join(t.TempDir(), "out"))
	o.Lines = NoLines
	log, err := runCapture(t, o)
	if err != nil || !strings.Contains(log, "This projection selects no products: there is nothing to project.") ||
		!strings.Contains(log, "0 lines, 0 policies") {
		t.Errorf("%v\n%s", err, log)
	}
	m, err := LoadScopeModel(p)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := m.Resolve(Options{Lines: NoLines}); err != nil || len(r.Lines) != 0 {
		t.Errorf("resolved %v, %v", r, err)
	}
	if r, err := m.Resolve(Options{Lines: NoLines + ",term"}); err != nil || !slices.Equal(r.Lines, []string{"term"}) {
		t.Errorf("none beside term resolved %v, %v", r, err)
	}
}

// A treaty file that does not load on a product the selection leaves out
// never stops the run (the product cedes to no deal for the selection, the
// run log saying so); on a product it holds, or as the deal a named block
// comes from, it does. A product the selection brings in whose assumptions
// file is missing is left out with a note; named in lines:, it stops.
func TestSelectAroundFilesThatDoNotLoad(t *testing.T) {
	d := ebsDerived(t)
	text, err := os.ReadFile(d)
	if err != nil {
		t.Fatal(err)
	}
	// spia's treaty file is gone: spia cedes to no deal.
	broken := strings.Replace(string(text), "reinsurance: deal_7.yaml", "reinsurance: gone_deal.yaml", 1)
	if broken == string(text) {
		t.Fatal("the fixture's spia line does not name deal_7.yaml")
	}
	if err := os.WriteFile(d, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	o := scopeOptions(t, d, "")
	o.Select = &StructureSelection{Blocks: "deal_7"}
	sh, lines, err := load(o, nil)
	if err != nil || !slices.Equal(lineNames(lines), []string{"fda"}) ||
		!slices.ContainsFunc(sh.notes, func(n string) bool {
			return strings.HasPrefix(n, "product spia is in no deal's block for this selection, because its treaty file does not load: ")
		}) {
		t.Errorf("deal_7 beside a broken treaty: %v, lines %v, notes %q", err, lineNames(lines), sh.notes)
	}
	o.Select = &StructureSelection{Blocks: "gone_deal"}
	if _, _, err := load(o, nil); err == nil || !strings.HasPrefix(err.Error(), "This projection selects block gone_deal, which comes from the deal file gone_deal.yaml, and that file does not load: ") {
		t.Errorf("the block of the broken deal file: %v", err)
	}
	o.Select, o.Lines = &StructureSelection{Blocks: "deal_7"}, "spia"
	if _, _, err := load(o, nil); err == nil {
		t.Error("a selected product whose treaty file does not load did not stop the run")
	}
	// fda's assumptions file is gone: the selection leaves fda out.
	if err := os.WriteFile(d, text, 0o644); err != nil {
		t.Fatal(err)
	}
	set, err := projection.LoadSettings(d)
	if err != nil {
		t.Fatal(err)
	}
	var fda string
	for _, l := range set.Lines {
		if l.Name == "fda" {
			fda = l.Assumptions
		}
	}
	if err := os.Rename(fda, fda+".away"); err != nil {
		t.Fatal(err)
	}
	o = scopeOptions(t, d, "")
	o.Select = &StructureSelection{Blocks: "deal_7"}
	sh, lines, err = load(o, nil)
	if err != nil || !slices.Equal(lineNames(lines), []string{"spia"}) ||
		!slices.ContainsFunc(sh.notes, func(n string) bool { return strings.HasPrefix(n, "product fda is left out: ") }) {
		t.Errorf("fda with no assumptions file: %v, lines %v, notes %q", err, lineNames(lines), sh.notes)
	}
	// spia's in-force file is gone too: the selection holds no product
	// that loads, and still does not stop.
	for _, l := range set.Lines {
		if l.Name == "spia" {
			if err := os.Rename(l.Inforce, l.Inforce+".away"); err != nil {
				t.Fatal(err)
			}
		}
	}
	sh, lines, err = load(o, nil)
	if err != nil || len(lines) != 0 || !slices.ContainsFunc(sh.notes, func(n string) bool { return strings.HasPrefix(n, "product spia is left out: ") }) {
		t.Errorf("spia with no in-force file: %v, lines %v, notes %q", err, lineNames(lines), sh.notes)
	}
	o.Lines, o.Out = "fda", filepath.Join(t.TempDir(), "out")
	o.Nonforfeiture, o.Financials = "none", "none"
	if log, err := runCapture(t, o); err == nil {
		t.Errorf("a product named in lines: whose assumptions file is missing did not stop the run:\n%s", log)
	}
}

// ebsDerived is the reporting EBS fixture without its blocks file: deal_7
// (funds withheld on portfolio fw_7, ceded by spia and fda) is then a
// block derived from the deal file (VB01_2c). It returns the projection.
func ebsDerived(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "testdata/reporting/ebs")
	if err := os.CopyFS(dir, os.DirFS("../../testdata/reporting/ebs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mustAbs(t, "../../tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "projection.yaml")
	text := readFile(t, p)
	old := "structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}"
	if !strings.Contains(text, old) {
		t.Fatal("the fixture's structure line moved")
	}
	text = strings.Replace(text, old, "structure: {entities: entities.yaml, segments: segments.yaml}", 1)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// blocks: [deal_7], a block derived from a deal file, selects the deal's
// lines and its assets portfolio: the run equals the hand-written list.
func TestSelectDerivedDealBlock(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	p := ebsDerived(t)
	fin := filepath.Join(filepath.Dir(p), "financials.yaml")
	opts := func(out string) Options {
		return Options{Projection: p, Out: filepath.Join(t.TempDir(), out), Nonforfeiture: "none", Financials: fin, Strategy: "synthetic_strategy", Workers: 1}
	}
	o := opts("block")
	o.Select = &StructureSelection{Blocks: "deal_7"}
	got, sh := loadedLines(t, o)
	if !slices.Equal(got, []string{"spia", "fda"}) {
		t.Fatalf("lines %v", got)
	}
	if sh.pool == nil || len(sh.pool.Portfolios) != 1 || sh.pool.Portfolios[0].Name != "fw_7" {
		t.Fatalf("pool %+v", sh.pool)
	}
	if b := sh.structure.BlockOf("spia"); b == nil || b.Name != "deal_7" || !b.Derived {
		t.Fatalf("spia's block %+v: the fixture's deal block is not derived", b)
	}
	log, err := runCapture(t, o)
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if !strings.Contains(log, "Selected by block: deal_7 (2 products, 1 portfolio)\n") {
		t.Errorf("run log:\n%s", log)
	}
	list := opts("list")
	list.Lines, list.Portfolios = "spia,fda", "fw_7"
	if log, err := runCapture(t, list); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	sameTrees(t, list.Out, o.Out)

	// By entity: every line and the portfolio.
	o = opts("")
	o.Out = ""
	o.Select = &StructureSelection{Entities: "reinsurer_a"}
	if got, sh := loadedLines(t, o); !slices.Equal(got, []string{"spia", "fda", "term", "wl"}) || sh.pool == nil || len(sh.pool.Portfolios) != 1 {
		t.Errorf("entity: lines %v, pool %+v", got, sh.pool)
	}
}

// A block whose segment holds part of a portfolio (where) selects the
// whole portfolio; the run log says so once, and the structure's
// findings (InspectStructure, the Structure page) carry it as a warn.
func TestSelectSplitPortfolio(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	holdings := strings.Split(strings.TrimSpace(readFile(t, "../../testdata/earned_portfolio/assets/holdings.csv")), "\n")
	out := holdings[0] + ",segment\n"
	for _, r := range holdings[1:] {
		out += r + ",gen\n"
	}
	dir := earnedModel(t, map[string]string{
		"assets/holdings.csv": out,
		"formats/assets/starter_bonds.yaml": readFile(t, "../../testdata/earned_portfolio/formats/assets/starter_bonds.yaml") +
			"  segment: {column: segment}\n",
	})
	p := structuredEarned(t, dir, "split", "",
		"format_version: 1\nblocks:\n  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [fia, iul]}\n",
		"format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter], where: {segment: gen}}\n")
	o := earnedOptions(dir, filepath.Join(t.TempDir(), "split"))
	o.Projection = p
	o.Select = &StructureSelection{Blocks: "general"}
	const sentence = "starter is split by its segment column; this run holds the whole portfolio"
	in, err := InspectStructure(o)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(in.Findings, FindingWarn, sentence) {
		t.Errorf("findings %+v", in.Findings)
	}
	log, err := runCapture(t, o)
	if err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
	if strings.Count(log, sentence) != 1 {
		t.Errorf("run log: want %q once:\n%s", sentence, log)
	}
	if !strings.Contains(log, "Selected by block: general (2 products, 1 portfolio)\n") {
		t.Errorf("run log:\n%s", log)
	}
}

// The run file's entities: and blocks: load strictly with its other keys,
// become Options.Select, and are written only when set.
func TestRunFileSelectKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.yaml")
	if err := os.WriteFile(path, []byte("projection: projection.yaml\nentities: [reinsurer_a]\nblocks: [deal_7, deal_9]\nlines: [term]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rf, err := LoadRunFile(path)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(path)
	if o.Select == nil || o.Select.Entities != "reinsurer_a" || o.Select.Blocks != "deal_7,deal_9" || o.Lines != "term" {
		t.Errorf("options %+v", o.Select)
	}
	text, err := RunFileText(path, rf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "entities:\n- reinsurer_a\n") || !strings.Contains(string(text), "blocks:\n- deal_7\n- deal_9\n") {
		t.Errorf("written:\n%s", text)
	}
	plain, err := RunFileText(path, DefaultRunFile())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "entities") || strings.Contains(string(plain), "blocks") {
		t.Errorf("written without a selection:\n%s", plain)
	}
	if DefaultRunFile().Options(path).Select != nil {
		t.Error("a run file without a selection selects by structure")
	}
	if err := os.WriteFile(path, []byte("projection: projection.yaml\nentity: [reinsurer_a]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRunFile(path); err == nil {
		t.Error("an unknown key loaded")
	}
}

// ScopeModel.Resolve selects what a run's load selects (ST3b): by entity,
// by block, by both with lines, by lines alone and everything; a deal's
// derived block brings its portfolio, reached through that block.
func TestScopeModelResolvesAsLoad(t *testing.T) {
	p := scopeModel(t)
	m, err := LoadScopeModel(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, sel := range []struct {
		sel   *StructureSelection
		lines string
	}{
		{&StructureSelection{Entities: "e1"}, ""}, {&StructureSelection{Blocks: "wl"}, ""}, {&StructureSelection{Blocks: "wl"}, "term"},
		{nil, "term,preneed"}, {nil, ""},
	} {
		o := scopeOptions(t, p, "")
		o.Select, o.Lines = sel.sel, sel.lines
		want, _ := loadedLines(t, o)
		got, err := m.Resolve(o)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Lines, want) || got.ByStructure != (sel.sel != nil) {
			t.Errorf("%+v %q: resolved %+v, a run loads %v", sel.sel, sel.lines, got, want)
		}
	}
	// A block the model does not have selects nothing, as in a run.
	o := scopeOptions(t, p, "")
	o.Select = &StructureSelection{Blocks: "nope"}
	if r, err := m.Resolve(o); err != nil || len(r.Lines) != 0 || len(r.Missing) != 1 {
		t.Errorf("an unknown block: %+v %v", r, err)
	}

	d := ebsDerived(t)
	m, err = LoadScopeModel(d)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.Resolve(Options{Select: &StructureSelection{Blocks: "deal_7"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Lines, []string{"spia", "fda"}) || !slices.Equal(got.Portfolios, []string{"fw_7"}) || got.From["fw_7"] != "deal_7" {
		t.Errorf("deal_7: %+v", got)
	}
}

// On the ST4 group model (a deal with its own assets in one entity, a
// portfolio split between two blocks of the other), a selection of one
// entity runs: the other entity's segments hold none of the run's lines,
// so their portfolios being left out does not stop it; and it runs what
// the same lines and portfolios listed by hand run.
func TestSelectEntityLeavesOtherSegments(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	model := "../../testdata/structure/group/projection.yaml"
	fin := "../../testdata/structure/group/financials.yaml"
	for _, c := range []struct{ entity, lines, portfolios string }{
		{"us_sub", "term,term_nb,us_annuity", "us_bonds"},
		{"reinsurer_a", "spia,fda", "fw_7"},
	} {
		byEntity := scopeOptions(t, model, filepath.Join(t.TempDir(), "entity"))
		byEntity.Financials, byEntity.Strategy = fin, "synthetic_strategy"
		byEntity.Select = &StructureSelection{Entities: c.entity}
		if log, err := runCapture(t, byEntity); err != nil {
			t.Fatalf("%s: %v\n%s", c.entity, err, log)
		}
		list := scopeOptions(t, model, filepath.Join(t.TempDir(), "list"))
		list.Financials, list.Strategy = fin, "synthetic_strategy"
		list.Lines, list.Portfolios = c.lines, c.portfolios
		if log, err := runCapture(t, list); err != nil {
			t.Fatalf("%s listed: %v\n%s", c.entity, err, log)
		}
		// The selection's structure is the whole model's (deal_7 is a
		// block whichever entity is run); the list's is of its own lines.
		sameTrees(t, list.Out, byEntity.Out, "structure_summary.csv")
		sum, err := os.ReadFile(filepath.Join(byEntity.Out, "structure_summary.csv"))
		if err != nil || !strings.Contains(string(sum), "block,deal_7,reinsurer_a,standalone,") {
			t.Errorf("%s: structure_summary.csv has no deal_7 block (%v):\n%s", c.entity, err, sum)
		}
		// The structure files are inputs of the run: Home sees them change.
		inputs, err := os.ReadFile(filepath.Join(byEntity.Out, "run_inputs.csv"))
		for _, f := range []string{"entities.yaml", "blocks.yaml", "segments.yaml"} {
			if err != nil || !strings.Contains(string(inputs), "structure,") || !strings.Contains(string(inputs), f) {
				t.Errorf("%s: run_inputs.csv does not list %s as a structure file (%v)", c.entity, f, err)
			}
		}
		if log, _ := runCapture(t, byEntity); strings.Contains(log, "line spia is in no entity") {
			t.Errorf("%s: the run log says spia is in no entity:\n%s", c.entity, log)
		}
	}
}
