package period

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// The UC3 sweep's fixture (testdata/reporting/us_stat_all_products, its
// README.md): US statutory over every product the rule table names, on one
// legal entity, a block for each product, records either side of VM-20's
// dates, and the combinations no single UC spec tested; a 3-year horizon,
// every election blank, nothing typed the program supplies.

// allProducts is the UC3 fixture (testdata/reporting/us_stat_all_products)
// in a temporary model folder (the rest of testdata and the tables linked
// beside it, as its paths read them); it returns the model and the
// fixture's folder.
func allProducts(t *testing.T) (Model, string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata", "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, d := range []string{"ebs", "us_stat_two_entities"} {
		if err := os.Symlink(filepath.Join(repo, "testdata/reporting", d), filepath.Join(root, "testdata/reporting", d)); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/us_stat_all_products")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(repo, "testdata/reporting/us_stat_all_products"))); err != nil {
		t.Fatal(err)
	}
	return Model{Projection: filepath.Join(dir, "projection.yaml"), Reserves: "none", Nonforfeiture: "none", Financials: "none"}, dir
}

// allProductsSources are, for each line of the fixture, the projection
// file (relative to the repository's testdata) and line of the spec that
// added its records and method, run on its own there (UC3 §2.3); "" for a
// line whose records are the fixture's own (ul: its 2015 issues; its VM-20
// records are fixture_vm20_ul's, compared below).
var allProductsSources = map[string][2]string{
	"term":            {"reporting/us_stat_two_entities/projection.yaml", "a_term"},
	"wl":              {"us_stat/projection_us_stat.yaml", "us_wl"},
	"endowment":       {"us_stat/projection_us_stat.yaml", "us_endowment"},
	"preneed":         {"us_stat/projection_us_stat.yaml", "us_preneed"},
	"ulsg":            {"us_stat/projection_us_stat.yaml", "us_ul"},
	"ul":              {"", ""},
	"iul":             {"us_stat/fixture_iul_reserve.yaml", "us_iul_reserve"},
	"iswl":            {"us_stat/fixture_iswl.yaml", "us_iswl"},
	"spia":            {"us_stat/projection_us_stat.yaml", "us_spia"},
	"fda":             {"us_stat/projection_us_stat.yaml", "us_fda"},
	"fda_mva":         {"us_stat/fixture_fda_mva.yaml", "us_fda_mva_none"},
	"fda_glwb":        {"us_stat/glwb/projection_glwb.yaml", "us_glwb"},
	"fda_cif":         {"us_stat/combinations/projection_combinations.yaml", "us_fda_cif"},
	"fda_mva_glwb":    {"us_stat/combinations/projection_combinations.yaml", "us_fda_mva_glwb"},
	"fda_cif_mva":     {"us_stat/combinations/projection_combinations.yaml", "us_fda_cif_mva"},
	"fia":             {"us_stat/projection_us_stat.yaml", "us_fia"},
	"fia_glwb":        {"us_stat/combinations/projection_combinations.yaml", "us_fia_glwb"},
	"fia_glwb_income": {"us_stat/combinations/projection_combinations.yaml", "us_fia_glwb_income"},
}

// allProductsBlocks are the fixture's blocks and their lines.
var allProductsBlocks = map[string][]string{
	"term": {"term"}, "wl": {"wl", "endowment"}, "preneed": {"preneed"}, "ul": {"ulsg", "ul"}, "iul": {"iul"}, "iswl": {"iswl"},
	"spia": {"spia"}, "fda": {"fda", "fda_mva", "fda_glwb", "fda_cif", "fda_mva_glwb", "fda_cif_mva"}, "fia": {"fia", "fia_glwb", "fia_glwb_income"},
}

// vm20Line reports whether a line's product has VM-20 rows in the rule
// table; its records issued from 2020 are VM-20's (every election blank),
// the rest legacy.
func vm20Line(product string) bool {
	return slices.Contains([]string{"term", "whole_life", "endowment", "ul", "iul", "iswl"}, product)
}

var vm20From = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// legacyRecord and vm20Record keep a line's legacy and VM-20 records.
func legacyRecord(product string) func(*projection.ModelPoint) bool {
	return func(mp *projection.ModelPoint) bool { return !vm20Line(product) || mp.IssueDate.Before(vm20From) }
}

func vm20Record(mp *projection.ModelPoint) bool { return !mp.IssueDate.Before(vm20From) }

// chapterBasisProjection writes the VM-20 chapter's net premium reserve
// basis as the chapter writes it (the template, the valuation's seed, the
// Moody's averages beside it, the shipped 2017 CSO) and a copy of the
// fixture's projection whose VM-20 lines are reserved on it, for running
// those lines' VM-20 records on their own on the chapter's basis.
func chapterBasisProjection(t *testing.T, dir string) string {
	t.Helper()
	writeChapterBasis(t, dir, "")
	raw := readText(t, filepath.Join(dir, "projection.yaml"))
	head, rest, _ := strings.Cut(raw, "lines_of_business:\n")
	// The valuation and the structure name every line; this copy holds
	// the VM-20 lines only and is run line by line.
	var kept []string
	for _, ln := range strings.Split(head, "\n") {
		if !strings.HasPrefix(ln, "valuations:") && !strings.HasPrefix(ln, "  - {name: us_stat_all") && !strings.HasPrefix(ln, "structure:") {
			kept = append(kept, ln)
		}
	}
	head = strings.Join(kept, "\n")
	body, tail, _ := strings.Cut(rest, "asset_portfolios:\n")
	var lines []string
	for _, entry := range strings.Split(body, "  - name: ")[1:] {
		product := strings.TrimSpace(strings.SplitN(strings.SplitN(entry, "product: ", 2)[1], "\n", 2)[0])
		if !vm20Line(product) {
			continue
		}
		var kept []string
		for _, ln := range strings.Split(entry, "\n") {
			switch {
			case strings.HasPrefix(ln, "    reserves: "):
				kept = append(kept, "    reserves: npr_basis/reserves.yaml")
			case strings.HasPrefix(strings.TrimSpace(ln), "#"):
			default:
				kept = append(kept, ln)
			}
		}
		lines = append(lines, "  - name: "+strings.TrimRight(strings.Join(kept, "\n"), "\n")+"\n")
	}
	return write(t, filepath.Join(dir, "projection_npr.yaml"), head+"lines_of_business:\n"+strings.Join(lines, "")+"asset_portfolios:\n"+tail)
}

func writeChapterBasis(t *testing.T, dir, optionMarkets string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	nb := filepath.Join(dir, "npr_basis")
	tmpl := readText(t, filepath.Join(repo, "regimes/us_stat/vm20/reserves/vm20_npr.template.yaml"))
	write(t, filepath.Join(nb, "basis.yaml"), strings.NewReplacer("{{seed}}", "{year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}", "{{series_sha256}}", "test", "{{option_pricing}}", optionMarkets).Replace(tmpl))
	copyFile(t, filepath.Join(repo, "testdata/us_stat/moodys_june30.csv"), filepath.Join(nb, "moodys.csv"))
	copyFile(t, filepath.Join(repo, "tables/USA_Mortality/2017_cso_loaded_anb.csv"), filepath.Join(nb, "2017_cso_loaded_anb.csv"))
	write(t, filepath.Join(nb, "reserves.yaml"), "method: us_stat\nvaluation_basis: basis.yaml\n")
}

// allProductsClose is a signed first close of the fixture: UC1a's
// unvaluedRun and the VM-20 rows by policy.
type allProductsClose struct {
	unvaluedRun
	rows []map[string]string
}

// lineRecords are the IDs of a line's in-force records that keep keeps
// (nil: every record), read through the line's own reader.
func lineRecords(t *testing.T, proj, line string, keep func(*projection.ModelPoint) bool) []string {
	t.Helper()
	m, err := runner.LoadModel(runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	rejected, err := m.Records(line, func(mp *projection.ModelPoint) error {
		if keep == nil || keep(mp) {
			out = append(out, mp.ID)
		}
		return nil
	})
	if err != nil || len(rejected) > 0 {
		t.Fatalf("line %s: %v, rejected %v", line, err, rejected)
	}
	return out
}

// allProductsRun is a first close of the fixture (with add applied, nil:
// as it is), run and signed: its results, requirements, information,
// balances and VM-20 rows.
func allProductsRun(t *testing.T, add func(t *testing.T, dir string)) (allProductsClose, Model, string) {
	t.Helper()
	m, dir := allProducts(t)
	if add != nil {
		add(t, dir)
	}
	f, p, res := firstClose(t, m, "us_stat_all")
	if len(res.Open) > 0 {
		t.Fatalf("open: %v", res.Open)
	}
	out := readAllProductsClose(t, p, res)
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("sign-off waits: %v", err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	out.p = p
	rows, err := ReadBalances(filepath.Join(p.Dir, BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		out.balances[r.Block+"/"+r.Name] = r.Value
	}
	return out, m, dir
}

func readAllProductsClose(t *testing.T, p *Period, res *RunResult) allProductsClose {
	t.Helper()
	out := allProductsClose{unvaluedRun: unvaluedRun{p: p, res: res, info: informationLines(t, p), balances: map[string]float64{}, vm20: map[string]string{}}}
	if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(p.Dir, RequirementsFile))), &out.req); err != nil {
		t.Fatal(err)
	}
	out.rows = vm20Rows(t, p)
	for _, r := range out.rows {
		out.vm20[r["policy"]] = r["reserve"] + " " + r["reserve_pre_reinsurance"]
	}
	return out
}

// TestUSStatAllProducts (UC3 §2): a first close of the fixture. Every
// record is valued: nothing is counted or said not valued. Each block's
// legacy reserve is its lines' legacy records' reserves from the product's
// own method, and each line's equals the same records run on their own on
// the projection of the spec that added them; every VM-20 record has a net
// premium reserve from the chapter, and each line's equals its VM-20
// records run on their own on the chapter's basis (and, for the universal
// life records with no secondary guarantee, on UC1b's fixture line). Every
// output carries the unvetted notice.
func TestUSStatAllProducts(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	run, m, dir := allProductsRun(t, nil)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	products := map[string]string{}
	for _, l := range settings.Lines {
		products[l.Name] = l.Product
	}
	if len(products) != len(allProductsSources) {
		t.Fatalf("the fixture's lines %v, the test's %v", products, allProductsSources)
	}

	// §2.1: every record is valued; nothing is counted or said not valued.
	valued := 0
	for _, r := range run.req.Records {
		valued += r.Valued
		if len(r.NotValued) > 0 {
			t.Errorf("block %s, %s: records not valued %+v", r.Block, r.Method, r.NotValued)
		}
	}
	records := 0
	for line := range products {
		records += len(lineRecords(t, m.Projection, line, nil))
	}
	if valued != records || records == 0 {
		t.Errorf("%d records valued, the fixture holds %d", valued, records)
	}
	for _, e := range run.req.Entries {
		if e.Kind == "not_valued" {
			t.Errorf("records not valued: %+v", e)
		}
	}
	for _, ln := range run.info {
		if strings.Contains(ln, "not valued") {
			t.Errorf("the information says %q", ln)
		}
	}

	// §2.2 and §2.3, legacy: each line's legacy reserve is its legacy
	// records' reserve by the product's own method, run on the fixture's
	// projection and on the spec's own; a block's is its lines'.
	for block, lines := range allProductsBlocks {
		got := lineReserves(t, run.p.Dir, "us_stat/legacy.reserve_pre/block="+block)
		sum := 0.0
		for _, line := range lines {
			keep := legacyRecord(products[line])
			want := todaysTotal(t, m.Projection, line, keep).OpeningReserve
			if got[line] != want || !(want > 0) {
				t.Errorf("block %s line %s: legacy reserve %v, its legacy records' us_stat reserve %v", block, line, got[line], want)
			}
			if src := allProductsSources[line]; src[0] != "" {
				own := todaysTotal(t, filepath.Join(repo, "testdata", src[0]), src[1], keep).OpeningReserve
				if !near(got[line], own) {
					t.Errorf("line %s: legacy reserve %v, the same records on their own (%s, line %s) %v", line, got[line], src[0], src[1], own)
				}
			}
			sum += got[line]
		}
		if b := run.balances[block+"/legacy_reserve_pre"]; !near(b, sum) {
			t.Errorf("block %s: legacy reserve before reinsurance %v, its lines' %v", block, b, sum)
		}
	}

	// §2.2 and §2.3, VM-20: every VM-20 record has a net premium reserve
	// from the chapter, and each line's equals its VM-20 records run on
	// their own on the chapter's basis.
	nprProj := chapterBasisProjection(t, dir)
	byLine := map[string]float64{}
	seen := map[string]bool{}
	var optionBNPR float64
	for _, r := range run.rows {
		npr := number(t, r["npr_pre_reinsurance"])
		byLine[r["line"]] += npr
		if r["policy"] == "UL_DB_B_VM20" {
			optionBNPR = npr
		}
		seen[r["policy"]] = true
		if !(number(t, r["npr_pre_reinsurance"]) > 0) {
			t.Errorf("VM-20 record %s of %s: net premium reserve %s", r["policy"], r["line"], r["npr_pre_reinsurance"])
		}
	}
	vm20Records := 0
	for line, product := range products {
		if !vm20Line(product) {
			continue
		}
		want := todaysTotal(t, nprProj, line, vm20Record)
		if !near(byLine[line], want.OpeningReserve) || !(want.OpeningReserve > 0) {
			t.Errorf("line %s: VM-20 net premium reserve %v, its VM-20 records on their own on the chapter's basis %v", line, byLine[line], want.OpeningReserve)
		}
		ids := lineRecords(t, m.Projection, line, vm20Record)
		vm20Records += len(ids)
		for _, id := range ids {
			if !seen[id] {
				t.Errorf("VM-20 record %s of %s has no net premium reserve", id, line)
			}
		}
	}
	if len(run.rows) != vm20Records {
		t.Errorf("%d VM-20 rows, the fixture's VM-20 records %d", len(run.rows), vm20Records)
	}
	// UC1b's fixture line holds the universal life records with no
	// secondary guarantee issued from 2020 on a basis of the chapter's
	// table, series and seed.
	optionBLegacy := todaysTotal(t, m.Projection, "ul", func(mp *projection.ModelPoint) bool {
		return mp.ID == "R_UL_DB_B"
	}).OpeningReserve
	if !(optionBLegacy > 0 && optionBNPR > 0) {
		t.Errorf("specified amount plus fund: legacy reserve %v, VM-20 NPR %v", optionBLegacy, optionBNPR)
	}
	t.Logf("specified amount plus fund: legacy reserve %.8f, VM-20 NPR %.8f", optionBLegacy, optionBNPR)
	if own := todaysTotal(t, filepath.Join(repo, "testdata/us_stat/fixture_vm20_ul.yaml"), "us_vm20_ul", nil).OpeningReserve; !near(byLine["ul"]-optionBNPR, own) {
		t.Errorf("level UL: VM-20 net premium reserve %v, UC1b's fixture line's %v", byLine["ul"]-optionBNPR, own)
	}
	for block, lines := range allProductsBlocks {
		has := false
		for _, l := range lines {
			has = has || vm20Line(products[l])
		}
		if v := run.balances[block+"/vm20_reserve"]; has != (v > 0) {
			t.Errorf("block %s: VM-20 reserve %v", block, v)
		}
	}
	t.Logf("%d records valued, %d of them VM-20; entity VM-20 reserve before reinsurance %.2f", records, vm20Records, run.balances["/vm20_reserve_pre"])

	// §2.4: every output carries the notice.
	for _, file := range []string{BalancesFile, "vm20_reserves.csv", RequirementsFile} {
		if !strings.Contains(readText(t, filepath.Join(run.p.Dir, file)), usNotice) {
			t.Errorf("%s has no unvetted notice", file)
		}
	}
	files, _ := filepath.Glob(filepath.Join(run.p.Dir, ResultsFolder, "us_stat__*.scalars.yaml"))
	if len(files) == 0 {
		t.Fatal("no results")
	}
	for _, file := range files {
		raw := readText(t, file)
		if strings.Contains(raw, "\nscalars:\n  - ") && !strings.Contains(raw, usNotice) {
			t.Errorf("%s has values and no unvetted notice", filepath.Base(file))
		}
	}
}

// refusedAddition is one line refused/additions.yaml adds, to a block.
type refusedAddition struct {
	Case  string            `yaml:"case"`
	Block string            `yaml:"block"`
	Line  map[string]string `yaml:"line"`
}

type allProductsAdditions struct {
	Lines   []refusedAddition `yaml:"lines"`
	AsBuilt []refusedAddition `yaml:"as_built"`
}

func readAllProductsAdditions(t *testing.T, dir, name string) allProductsAdditions {
	t.Helper()
	var file allProductsAdditions
	if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(dir, name, "additions.yaml"))), &file); err != nil {
		t.Fatal(err)
	}
	return file
}

// addRefused selects the remaining refusals by default, or the named
// control from either additions file.
func addRefused(t *testing.T, dir, name string) map[string][]string {
	t.Helper()
	file := readAllProductsAdditions(t, dir, "refused")
	if name == "" {
		added := addAllProductsLines(t, dir, file.Lines)
		// Exercise refusal beside valid policies also on the same line.
		optionHead, row, _ := strings.Cut(readText(t, filepath.Join(dir, "refused/ul_option_c.csv")), "\n")
		inforce := filepath.Join(dir, "inforce/ul.csv")
		input := readText(t, inforce)
		inputHead, _, _ := strings.Cut(input, "\n")
		if inputHead != optionHead || strings.TrimSpace(row) == "" {
			t.Fatal("option C control must contain a row in the stock UL layout")
		}
		write(t, inforce, strings.TrimRight(input, "\n")+"\n"+row)
		return added
	}
	for _, a := range slices.Concat(file.Lines, file.AsBuilt, readAllProductsAdditions(t, dir, "uf4").Lines) {
		if a.Case == name {
			return addAllProductsLines(t, dir, []refusedAddition{a})
		}
	}
	t.Fatalf("no fixture addition for %s", name)
	return nil
}

func addAllProductsLines(t *testing.T, dir string, add []refusedAddition) map[string][]string {
	t.Helper()
	proj, blocks := readText(t, filepath.Join(dir, "projection.yaml")), readText(t, filepath.Join(dir, "blocks.yaml"))
	out := map[string][]string{}
	for _, a := range add {
		b, err := yaml.MarshalWithOptions(a.Line, yaml.Flow(true))
		if err != nil {
			t.Fatal(err)
		}
		proj = strings.Replace(proj, "asset_portfolios:\n", "  - "+strings.TrimSpace(string(b))+"\nasset_portfolios:\n", 1)
		var kept []string
		found := false
		for _, ln := range strings.Split(blocks, "\n") {
			if strings.HasPrefix(ln, "  - {name: "+a.Block+",") && strings.HasSuffix(ln, "]}") {
				ln = strings.TrimSuffix(ln, "]}") + ", " + a.Line["name"] + "]}"
				found = true
			}
			kept = append(kept, ln)
		}
		if !found {
			// A block of its own, of legacy records only.
			kept = append(kept[:len(kept)-1], "  - {name: "+a.Block+", entity: co, fungibility: pooled, lines: ["+a.Line["name"]+"]}", kept[len(kept)-1])
		}
		blocks = strings.Join(kept, "\n")
		out[a.Block] = append(out[a.Block], a.Line["name"])
	}
	write(t, filepath.Join(dir, "projection.yaml"), proj)
	write(t, filepath.Join(dir, "blocks.yaml"), blocks)
	return out
}

// allProductsRefused are the sentences UC3 §4's additions are said in,
// once each (refused/additions.yaml).
var allProductsRefused = []string{
	"1 fixed indexed annuity record issued 2024-01-31 is not valued: Actuarigo has no AG 35 CARVM reserve for fixed indexed annuity with a strategy on specified term returns.",
	"1 universal life record issued 2016-07-01 is not valued: Actuarigo has no AG 38 Step 2 for universal life with a secondary guarantee with a specified amount plus fund death benefit.",
	"1 universal life record issued 2021-03-01 is not valued: Actuarigo does not project death benefit option C.",
	"1 universal life record issued 2016-06-01 is not valued: Actuarigo values secondary guarantees on AG 38 Method I only.",
	"1 fixed indexed annuity record issued 2024-01-31 is not valued: Actuarigo has no AG 35 CARVM reserve for fixed indexed annuity with a GLWB rider whose roll-up follows indexed credits.",
	"1 fixed indexed annuity record issued 2024-02-01 is not valued: Actuarigo has no CARVM reserve for fixed indexed annuity with a GLWB rider whose income grows with credited interest.",
}

// TestUSStatAllProductsRefused (UC3 §4): the fixture with one record added
// for each refusal the series leaves (refused/additions.yaml). Each record
// is left out, counted in its block under its method and said once in one
// plain sentence; the close finishes and signs; every other value is the
// fixture's to the last digit. TestStatutoryCloseRefusesAG38MethodII checks
// Method II separately. TestUSStatAllProductsNotValuedAsBuilt covers
// the remaining UC3 cases.
func TestUSStatAllProductsRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	base, _, _ := allProductsRun(t, nil)
	var added map[string][]string
	got, _, _ := allProductsRun(t, func(t *testing.T, dir string) { added = addRefused(t, dir, "") })
	if len(got.res.Failed) > 0 {
		t.Errorf("failed: %v", got.res.Failed)
	}
	said := map[string]int{}
	for _, ln := range got.info {
		if strings.Contains(ln, "not valued") {
			said[ln]++
		}
	}
	for _, s := range allProductsRefused {
		if said[s] != 1 {
			t.Errorf("said %d times, want once: %q", said[s], s)
		}
		delete(said, s)
	}
	for s := range said {
		t.Errorf("said, and not one of the additions: %q", s)
	}
	// Counted: one record not valued per reason, by block and method; the
	// valued counts the fixture's.
	baseValued := map[string]int{}
	for _, r := range base.req.Records {
		baseValued[r.Block+"/"+r.Method] = r.Valued
	}
	notValued := 0
	for _, r := range got.req.Records {
		if r.Valued != baseValued[r.Block+"/"+r.Method] {
			t.Errorf("block %s, %s: %d valued, the fixture's %d", r.Block, r.Method, r.Valued, baseValued[r.Block+"/"+r.Method])
		}
		for _, n := range r.NotValued {
			if n.Count != 1 || !slices.ContainsFunc(allProductsRefused, func(s string) bool { return strings.HasSuffix(s, n.Reason+".") }) {
				t.Errorf("block %s, %s: not valued %+v", r.Block, r.Method, n)
			}
			if len(added[r.Block]) == 0 {
				t.Errorf("block %s holds no addition, and counts %+v", r.Block, n)
			}
			notValued += n.Count
		}
	}
	if notValued != len(allProductsRefused) {
		t.Errorf("%d records counted not valued, want %d", notValued, len(allProductsRefused))
	}
	// Every other value unchanged, to the last digit.
	for k, v := range base.balances {
		if got.balances[k] != v {
			t.Errorf("balance %s: %v, the fixture's %v", k, got.balances[k], v)
		}
	}
	for k, v := range got.balances {
		block, _, _ := strings.Cut(k, "/")
		if _, ok := base.balances[k]; !ok && (allProductsBlocks[block] != nil || v != 0) {
			t.Errorf("balance %s %v, which the fixture has not", k, v)
		}
	}
	if !maps.Equal(got.vm20, base.vm20) {
		t.Errorf("the VM-20 reserves by policy moved:\n%v\n%v", got.vm20, base.vm20)
	}
	for block := range allProductsBlocks {
		node := "us_stat/legacy.reserve_pre/block=" + block
		g, w := lineReserves(t, got.p.Dir, node), lineReserves(t, base.p.Dir, node)
		for _, l := range added[block] {
			if v, ok := g[l]; ok && v != 0 {
				t.Errorf("%s: the left-out line %s has a reserve %v", node, l, v)
			}
			delete(g, l)
		}
		if !maps.Equal(g, w) {
			t.Errorf("%s: %v, the fixture's %v", node, g, w)
		}
	}
}

// TestUSStatAllProductsIULSG values the former UC3 IUL refusals in the
// all-products close and checks every previously valued line.
func TestUSStatAllProductsIULSG(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	base, _, _ := allProductsRun(t, nil)
	got, _, _ := allProductsRun(t, func(t *testing.T, dir string) { addRefused(t, dir, "iul_sg") })
	const node = "us_stat/legacy.reserve_pre/block=iul"
	legacy := lineReserves(t, got.p.Dir, node)
	if legacy["r_iul_sg"] <= 0 {
		t.Errorf("indexed secondary guarantee legacy reserve: %v", legacy["r_iul_sg"])
	}
	delete(legacy, "r_iul_sg")
	if want := lineReserves(t, base.p.Dir, node); !maps.Equal(legacy, want) {
		t.Errorf("existing indexed legacy reserves moved: %v vs %v", legacy, want)
	}
	found := false
	for _, row := range got.rows {
		if row["policy"] == "R_IUL_SG_2021" {
			found = number(t, row["npr_pre_reinsurance"]) > 0
		}
	}
	if !found {
		t.Error("missing positive indexed secondary guarantee NPR for R_IUL_SG_2021")
	}
	delete(got.vm20, "R_IUL_SG_2021")
	if !maps.Equal(base.vm20, got.vm20) {
		t.Error("existing VM-20 reserves moved")
	}
	for block := range allProductsBlocks {
		if block == "iul" {
			continue
		}
		node := "us_stat/legacy.reserve_pre/block=" + block
		if !maps.Equal(lineReserves(t, base.p.Dir, node), lineReserves(t, got.p.Dir, node)) {
			t.Errorf("%s: existing legacy reserves moved", block)
		}
	}
	for _, r := range got.req.Records {
		if r.Block == "iul" && len(r.NotValued) > 0 {
			t.Errorf("indexed guarantees left out: %+v", r.NotValued)
		}
	}
}

// TestUSStatAllProductsNotValuedAsBuilt checks the product-load refusal
// and runs a close holding payout and deferred annuities that VM-22 must value.
func TestUSStatAllProductsNotValuedAsBuilt(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	t.Run("joint_glwb", func(t *testing.T) {
		m, dir := allProducts(t)
		addRefused(t, dir, "joint_glwb")
		f := folderOf(t, m, "us_stat_all")
		_, err := f.New(m, "2026-01-31", "")
		const reason = "joint is not yet supported (single life only)"
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("got %v, want a product-load refusal containing %q", err, reason)
		}
	})
	t.Run("vm22", func(t *testing.T) {
		// The control omits the three SPIA and one FDA records. The
		// election in the stock fixture routes all four to VM-22.
		filter := func(t *testing.T, dir, line string) {
			t.Helper()
			src := "../../us_stat/fixture_" + line + ".csv"
			raw := readText(t, filepath.Join(dir, src))
			lines := strings.Split(raw, "\n")
			kept := slices.DeleteFunc(lines, func(row string) bool { return strings.Contains(row, ",2026-01-01,") })
			dst := "inforce/scoped_" + line + ".csv"
			write(t, filepath.Join(dir, dst), strings.Join(kept, "\n"))
			p := filepath.Join(dir, "projection.yaml")
			write(t, p, strings.Replace(readText(t, p), src, dst, 1))
		}
		base, _, _ := allProductsRun(t, func(t *testing.T, dir string) {
			filter(t, dir, "spia")
			filter(t, dir, "fda")
		})
		m, dir := allProducts(t)
		v := filepath.Join(dir, "valuation.yaml")
		write(t, v, strings.Replace(readText(t, v), "closes: closes\n", "closes: closes\nsettings:\n  elections: {entities: {co: [vm22_early]}}\n", 1))
		_, p, result := firstClose(t, m, "us_stat_all")
		want := []string{
			"us_stat: 3 records of spia issued 2026-01-01 to 2026-01-01 are not valued: VM-22 is not available in this version; these contracts are valued under the legacy method only if the entity elects the transition",
			"us_stat: 1 records of fda issued 2026-01-01 to 2026-01-01 are not valued: VM-22 is not available in this version; these contracts are valued under the legacy method only if the entity elects the transition",
		}
		if !slices.Equal(result.Open, want) {
			t.Errorf("open requirements %q, want %q", result.Open, want)
		}
		got, err := p.CloseResults()
		if err != nil {
			t.Fatal(err)
		}
		if len(got.EntityNotValued) != 1 || got.EntityNotValued[0].Count != 4 ||
			got.EntityNotValued[0].Entity != "co" || !strings.Contains(got.EntityNotValued[0].Text, "VM-22 is not available") {
			t.Errorf("records not valued: %+v", got.EntityNotValued)
		}
		for block := range allProductsBlocks {
			for _, runNode := range []string{"us_stat/legacy.reserve_pre/block=", "us_stat/legacy.reserve/block="} {
				node := runNode + block
				if g, w := lineReserves(t, p.Dir, node), lineReserves(t, base.p.Dir, node); !maps.Equal(g, w) {
					t.Errorf("%s: %v, want %v", node, g, w)
				}
			}
		}
		if g, w := vm20Rows(t, p), base.rows; !slices.EqualFunc(g, w, maps.Equal[map[string]string]) {
			t.Error("the VM-20 rows moved when VM-22 business was added")
		}
	})
}

const uf2bFIAMVAOpening = 103049.048229

// TestUSStatAllProductsFIADesigns values the former indexed annuity
// refusals in one close and compares the other lines with the control.
func TestUSStatAllProductsFIADesigns(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	designs := []struct {
		name string
		line string
		want float64
	}{
		{"fia_average", "r_fia_avg", 102814.295167},
		{"fia_free", "r_fia_free", 103096.803189},
		{"fia_av_fee", "r_fia_avfee", 102823.271823},
		{"fia_change_in_fund", "r_fia_cif", 103048.162294},
		{"fia_mva", "r_fia_mva", uf2bFIAMVAOpening},
	}
	base, _, _ := allProductsRun(t, nil)
	got, _, _ := allProductsRun(t, func(t *testing.T, dir string) {
		for _, design := range designs {
			addRefused(t, dir, design.name)
		}
	})
	if len(got.res.Failed) != 0 {
		t.Fatalf("failed: %v", got.res.Failed)
	}
	for block := range allProductsBlocks {
		node := "us_stat/legacy.reserve_pre/block=" + block
		legacy := lineReserves(t, got.p.Dir, node)
		if block == "fia" {
			for _, design := range designs {
				reserve := legacy[design.line]
				if math.Abs(reserve-design.want) > 1e-6 {
					t.Errorf("%s reserve %.6f, want %.6f", design.line, reserve, design.want)
				}
				t.Logf("%s reserve %.6f", design.line, reserve)
				delete(legacy, design.line)
			}
		}
		if want := lineReserves(t, base.p.Dir, node); !maps.Equal(legacy, want) {
			t.Errorf("%s: existing legacy reserves moved: got %v, want %v", block, legacy, want)
		}
	}
	if !maps.Equal(base.vm20, got.vm20) {
		t.Error("existing VM-20 reserves moved")
	}
	for _, r := range got.req.Records {
		if r.Block == "fia" && len(r.NotValued) > 0 {
			t.Errorf("indexed annuities left out: %+v", r.NotValued)
		}
	}
}

// TestUSStatAllProductsMixedGLWB values the original mixed cell and checks
// the existing legacy and VM-20 reserves against the control close.
func TestUSStatAllProductsMixedGLWB(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	base, _, _ := allProductsRun(t, nil)
	got, _, _ := allProductsRun(t, func(t *testing.T, dir string) { addRefused(t, dir, "glwb_part") })
	if len(got.res.Failed) != 0 {
		t.Fatalf("failed: %v", got.res.Failed)
	}
	for block := range allProductsBlocks {
		node := "us_stat/legacy.reserve_pre/block=" + block
		legacy := lineReserves(t, got.p.Dir, node)
		if block == "fda" {
			const line = "r_glwb_part"
			if !(legacy[line] > 0) {
				t.Errorf("mixed GLWB reserve = %g, want a positive reserve", legacy[line])
			}
			t.Logf("mixed GLWB reserve %.6f", legacy[line])
			delete(legacy, line)
		}
		if want := lineReserves(t, base.p.Dir, node); !maps.Equal(legacy, want) {
			t.Errorf("%s: existing legacy reserves moved: got %v, want %v", block, legacy, want)
		}
	}
	if !maps.Equal(base.vm20, got.vm20) {
		t.Error("existing VM-20 reserves moved")
	}
	for _, r := range got.req.Records {
		if r.Block == "fda" && len(r.NotValued) > 0 {
			t.Errorf("fixed deferred annuities left out: %+v", r.NotValued)
		}
	}
}

// TestUSStatAllProductsULGuarantees values the UC3 UL records that used to
// be left out and compares all previously valued records with the base close.
func TestUSStatAllProductsULGuarantees(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	base, _, _ := allProductsRun(t, nil)
	got, _, _ := allProductsRun(t, func(t *testing.T, dir string) {
		addRefused(t, dir, "ul_two_sg")
		addRefused(t, dir, "ulsg_yrt")
	})
	want := map[string][2]string{
		"R_UL_TWO_SG": {"1130500.000000", "1130500.000000"},
		"R_ULSG_YRT":  {"106370.883888", "104831.220426"},
	}
	wantAdded := len(want)
	for _, row := range got.rows {
		policy := row["policy"]
		expected, added := want[policy]
		if !added {
			continue
		}
		gross, net := row["npr_pre_reinsurance"], row["minimum_npr"]
		if gross != expected[0] || net != expected[1] {
			t.Errorf("%s NPR before and after reinsurance: got %s and %s, want %s and %s", policy, gross, net, expected[0], expected[1])
		}
		t.Logf("%s gross NPR %s, credit %.6f, minimum NPR %s", policy, gross, number(t, gross)-number(t, net), net)
		delete(want, policy)
		delete(got.vm20, policy)
	}
	if len(want) != 0 {
		t.Errorf("missing VM-20 records: %v", want)
	}
	if !maps.Equal(got.vm20, base.vm20) {
		t.Errorf("existing VM-20 reserves changed: got %v, want %v", got.vm20, base.vm20)
	}
	for block := range allProductsBlocks {
		node := "us_stat/legacy.reserve_pre/block=" + block
		if !maps.Equal(lineReserves(t, got.p.Dir, node), lineReserves(t, base.p.Dir, node)) {
			t.Errorf("%s: existing legacy reserves changed", block)
		}
	}
	for key, value := range base.balances {
		block, _, _ := strings.Cut(key, "/")
		if block != "" && block != "ul" && got.balances[key] != value {
			t.Errorf("%s moved: got %v, want %v", key, got.balances[key], value)
		}
	}
	valuedUL := func(close allProductsClose) int {
		count := 0
		for _, row := range close.req.Records {
			if row.Block == "ul" && row.Method == "VM-20" {
				count += row.Valued
				if len(row.NotValued) != 0 {
					t.Errorf("UL records were left out: %+v", row.NotValued)
				}
			}
		}
		return count
	}
	if have, want := valuedUL(got), valuedUL(base)+wantAdded; have != want {
		t.Errorf("UL VM-20 records valued %d, want %d", have, want)
	}
}
