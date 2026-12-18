package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/goccy/go-yaml"
)

// UC1a: records a reserve method refuses, added to entity a of the
// two-entity fixture (testdata/reporting/us_stat_two_entities), on its
// shortened valuation (a 3-year horizon).

// unvaluedCase is one of UC1a §1's additions to entity a.
type unvaluedCase struct {
	name  string
	block string // the block the records are in
	line  string // the line added
	add   func(t *testing.T, dir string)
}

// addLine appends a line to the fixture copy's projection file.
func addLine(t *testing.T, dir, yaml string) {
	t.Helper()
	path := filepath.Join(dir, "projection.yaml")
	raw := readText(t, path)
	raw = strings.Replace(raw, "asset_portfolios:\n", yaml+"asset_portfolios:\n", 1)
	write(t, path, raw)
}

// addBlock adds a block of entity a holding line, on its own segment and
// portfolio (a copy of the a_ulsg block's holdings).
func addBlock(t *testing.T, dir, block, line string) {
	t.Helper()
	hold := strings.ReplaceAll(readText(t, filepath.Join(dir, "assets/holdings_a_ulsg.csv")), "a_ulsg_", block+"_")
	write(t, filepath.Join(dir, "assets/holdings_"+block+".csv"), hold)
	path := filepath.Join(dir, "blocks.yaml")
	write(t, path, readText(t, path)+"  - {name: "+block+", entity: a, fungibility: pooled, segment: s_"+block+", strategy: synthetic_strategy, lines: ["+line+"]}\n")
	path = filepath.Join(dir, "segments.yaml")
	write(t, path, readText(t, path)+"  - {name: s_"+block+", entity: a, portfolios: [p_"+block+"]}\n")
	path = filepath.Join(dir, "projection.yaml")
	raw := readText(t, path)
	raw = strings.Replace(raw, "asset_strategies:\n", "  - name: p_"+block+"\n    assumptions: ../ebs/assets/assumptions.yaml\n    classes:\n"+
		"      - {name: p_"+block+", file: assets/holdings_"+block+".csv, layout: ../ebs/assets/layout.yaml, assumptions: ../ebs/assets/class_assumptions.yaml}\n"+
		"asset_strategies:\n", 1)
	write(t, path, raw)
}

// copyRecords writes src's header and rows (relative to the repository)
// to the fixture copy's inforce/name, each issue date replaced by issued.
func copyRecords(t *testing.T, dir, src, name, issued string, rows int) {
	t.Helper()
	repo, _ := filepath.Abs("../..")
	raw, err := os.ReadFile(filepath.Join(repo, src))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	head := strings.Split(lines[0], ",")
	col := -1
	for i, h := range head {
		if h == "issue_date" {
			col = i
		}
	}
	out := []string{lines[0]}
	for _, ln := range lines[1:] {
		if strings.HasPrefix(ln, "#") || len(out) > rows {
			continue
		}
		f := strings.Split(ln, ",")
		f[col] = issued
		out = append(out, strings.Join(f, ","))
	}
	write(t, filepath.Join(dir, "inforce", name), strings.Join(out, "\n")+"\n")
}

var unvaluedCases = []unvaluedCase{
	{name: "iul", block: "a_iul", line: "a_iul", add: func(t *testing.T, dir string) {
		// Its fixed strategy only: a model with index scenarios cannot run
		// VM-20's named scenario sets (each set's count is not the index
		// file's), so the basis reads none.
		head := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,db_option,target_premium,surrender_charge_face,strategies,strategy_values,strategy_current_rates,term_months_elapsed,strategy_premium_allocation,sg_status,shadow_account_value,sg_premiums_paid,sg_minimum_due,sg_specified_premium,premium_pattern,uw_class,smoker,cohort\n"
		rows := "IUL_M45_2021,IUL1,M,45,2021-06-01,250000,30,annual,50,3000,,A,2500,,FIXED,14500.00,,,,,,,,,,standard,nonsmoker,test\n" +
			"IUL_F40_2021,IUL1,F,40,2021-05-15,200000,25,annual,55,2600,,A,2400,,FIXED,6000.00,,,,,,,,,,standard,nonsmoker,test\n" +
			"IUL_M55_2021,IUL1,M,55,2021-09-01,150000,10,annual,40,3200,,A,2600,,FIXED,9000.00,,,,,,,,,,standard,nonsmoker,test\n"
		write(t, filepath.Join(dir, "inforce", "a_iul.csv"), head+rows)
		raw := readText(t, "../../testdata/golden/inputs/liability_assumptions_iul.yaml")
		i, j := strings.Index(raw, "  strategies:\n"), strings.Index(raw, "    - name: FIXED ")
		k := strings.Index(raw, "    - name: FIXED_MKT")
		raw = raw[:i] + "  strategies:\n" + raw[j:k] + "  default_premium_allocation: {FIXED: 1}\n  charge_source: pro_rata\n"
		// Valued (UC2b): no secondary guarantee, a guaranteed COI table.
		raw = raw[:strings.Index(raw, "  # One shadow account")] + raw[strings.Index(raw, "  strategies:\n"):]
		raw = strings.Replace(strings.Replace(raw, "  when_guaranteed_zero_av_by_policy_year: [0.01]\n", "", 1), "  scalar_while_guaranteed: 0.9\n", "", 1)
		raw = strings.Replace(raw, "    table: ul_coi_select_ultimate.csv\n", "    table: ul_coi_select_ultimate.csv\n    guaranteed_table: ul_coi_select_ultimate.csv\n", 1)
		write(t, filepath.Join(dir, "iul_fixed.yaml"), strings.ReplaceAll(strings.ReplaceAll(raw, "table: ul_", "table: ../../golden/inputs/ul_"), "table: ulsg_", "table: ../../golden/inputs/ulsg_"))
		addLine(t, dir, "  - {name: a_iul, product: iul, inforce: inforce/a_iul.csv, inforce_layout: ../../inforce/actuarigo_iul.yaml, assumptions: iul_fixed.yaml}\n")
		addBlock(t, dir, "a_iul", "a_iul")
	}},
	{name: "iswl", block: "a_iswl", line: "a_iswl", add: func(t *testing.T, dir string) {
		copyRecords(t, dir, "testdata/golden/inputs/modelpoints_iswl.csv", "a_iswl.csv", "2021-07-01", 3)
		addLine(t, dir, "  - {name: a_iswl, product: iswl, inforce: inforce/a_iswl.csv, inforce_layout: ../../inforce/actuarigo_iswl.yaml, assumptions: ../../golden/inputs/liability_assumptions_iswl.yaml}\n")
		addBlock(t, dir, "a_iswl", "a_iswl")
	}},
	{name: "ul without a guarantee", block: "a_ulsg", line: "a_ul", add: func(t *testing.T, dir string) {
		copyRecords(t, dir, "testdata/us_stat/fixture_ul.csv", "a_ul.csv", "2021-09-01", 1)
		write(t, filepath.Join(dir, "ul_no_sg.yaml"), "format_version: 2\nextends: ../vm20/ulsg.yaml\nbasis_name: ul_no_sg\nuniversal_life:\n  secondary_guarantees: []\n")
		addLine(t, dir, "  - {name: a_ul, product: ul, inforce: inforce/a_ul.csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ul_no_sg.yaml}\n")
		path := filepath.Join(dir, "blocks.yaml")
		write(t, path, strings.Replace(readText(t, path), "lines: [a_ulsg]}", "lines: [a_ulsg, a_ul]}", 1))
	}},
	{name: "ul with two guarantees", block: "a_ulsg", line: "a_ul2", add: func(t *testing.T, dir string) {
		copyRecords(t, dir, "testdata/us_stat/fixture_vm20_ulsg.csv", "a_ul2.csv", "2021-03-01", 1)
		path := filepath.Join(dir, "inforce", "a_ul2.csv")
		write(t, path, strings.Replace(readText(t, path), "USG_FULL_M45", "USG2_M45", 1))
		write(t, filepath.Join(dir, "ul_two_sg.yaml"), "format_version: 2\nextends: ../vm20/ulsg.yaml\nbasis_name: ul_two_sg\nuniversal_life:\n  secondary_guarantees:\n"+
			"    - {name: spec, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"+
			"    - {name: spec_85, kind: specified_premium, to_age: 85, specified_premium_annual: 2000, catch_up: not_allowed}\n")
		addLine(t, dir, "  - {name: a_ul2, product: ul, inforce: inforce/a_ul2.csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ul_two_sg.yaml}\n")
		path = filepath.Join(dir, "blocks.yaml")
		write(t, path, strings.Replace(readText(t, path), "lines: [a_ulsg]}", "lines: [a_ulsg, a_ul2]}", 1))
	}},
	{name: "fda with an mva", block: "a_fda", line: "a_fda", add: func(t *testing.T, dir string) {
		copyRecords(t, dir, "testdata/us_stat/fixture_fda.csv", "a_fda.csv", "2015-04-01", 2)
		write(t, filepath.Join(dir, "fda_mva.yaml"), "format_version: 2\nextends: ../../us_stat/d1_fda.yaml\nbasis_name: fda_mva\naccount_value:\n  contract:\n    market_value_adjustment:\n"+
			"      period_months: 60\n      renews: true\n      market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}\n      floor: -0.10\n      cap: 0.10\n")
		addLine(t, dir, "  - {name: a_fda, product: fda, inforce: inforce/a_fda.csv, inforce_layout: ../../inforce/actuarigo_fda.yaml, assumptions: fda_mva.yaml, reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml}\n")
		addBlock(t, dir, "a_fda", "a_fda")
	}},
	{name: "fda with a partly started glwb cell", block: "a_glwb", line: "a_glwb", add: func(t *testing.T, dir string) {
		// A rolled snapshot's record of a cell part of whose GLWB
		// withdrawals have started, now valued by CARVM (UF2c).
		write(t, filepath.Join(dir, "inforce", "a_glwb.csv"), "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort,glwb_benefit_base,glwb_withdrawals_started,glwb_guaranteed_amount,glwb_utilization_reached\n"+
			"GLWB_PART_F60,MYGA5,F,60,2016-01-31,10,single,1,100000.00,90000.00,,usstat,150000.00,N,,0.25\n")
		write(t, filepath.Join(dir, "glwb_layout.yaml"), readText(t, "../../testdata/us_stat/glwb/glwb_layout.yaml")+"  glwb_utilization_reached: {column: glwb_utilization_reached}\n")
		addLine(t, dir, "  - {name: a_glwb, product: fda, inforce: inforce/a_glwb.csv, inforce_layout: glwb_layout.yaml, assumptions: ../../us_stat/glwb/glwb_fda.yaml, reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml}\n")
		addBlock(t, dir, "a_glwb", "a_glwb")
	}},
	{name: "ulsg ceded on yrt", block: "a_ulsg", line: "a_ul3", add: func(t *testing.T, dir string) {
		// Universal life with a secondary guarantee on a line ceding on
		// yearly renewable term (valued since UF3a).
		write(t, filepath.Join(dir, "inforce", "a_ul3.csv"), "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,target_premium,surrender_charge_face,uw_class,smoker,cohort\n"+
			"YRT_M45,UL1,M,45,2021-03-01,250000,10,annual,2,60000,118000,,A,2400,,,nonsmoker,vm20\n"+
			"YRT_F50,UL1,F,50,2022-06-01,300000,15,annual,50,2400,3800,,A,2400,,,nonsmoker,vm20\n")
		addLine(t, dir, "  - {name: a_ul3, product: ul, inforce: inforce/a_ul3.csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ../vm20/ulsg.yaml, reinsurance: ../../us_stat/fixture_vm20_reinsurance.yaml}\n")
		path := filepath.Join(dir, "blocks.yaml")
		write(t, path, strings.Replace(readText(t, path), "lines: [a_ulsg]}", "lines: [a_ulsg, a_ul3]}", 1))
	}},
	{name: "ul with option b in a vm20 block", block: "a_ulsg", line: "r_ul_db_b", add: func(t *testing.T, dir string) {
		// A 2015 universal life record with death benefit option B, which
		// its line's own legacy method refuses, in a block whose other
		// records are VM-20's: the line is emptied one record at a time.
		write(t, filepath.Join(dir, "inforce", "r_ul_db_b.csv"), "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,target_premium,surrender_charge_face,uw_class,smoker,cohort\n"+
			"UL_B_M45,UL1,M,45,2015-06-01,250000,20,annual,55,3000,12000,,B,2400,,,nonsmoker,test\n")
		addLine(t, dir, "  - {name: r_ul_db_b, product: ul, inforce: inforce/r_ul_db_b.csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ../vm20/ulsg.yaml, reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml}\n")
		path := filepath.Join(dir, "blocks.yaml")
		write(t, path, strings.Replace(readText(t, path), "lines: [a_ulsg]}", "lines: [a_ulsg, r_ul_db_b]}", 1))
	}},
}

// TestUnvaluedBaseline (UC1a §1, step 0): what a first close of each case
// does. Logged, not asserted; set UC1A_BASELINE to run it.
func TestUnvaluedBaseline(t *testing.T) {
	if os.Getenv("UC1A_BASELINE") == "" {
		t.Skip("UC1A_BASELINE not set")
	}
	for _, c := range unvaluedCases {
		if w := os.Getenv("UC1A_CASE"); w != "" && w != c.name {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			m, dir := twoEntities(t)
			shortened(t, dir)
			c.add(t, dir)
			f := folderOf(t, m, "a_stat")
			p, err := f.New(m, "2026-01-31", "")
			if err != nil {
				t.Logf("NEW FAILED: %v", err)
				return
			}
			start := time.Now()
			res, err := p.Run(context.Background())
			t.Logf("run %v err=%v", time.Since(start), err)
			if res == nil {
				return
			}
			t.Logf("FAILED (%d): %s", len(res.Failed), strings.Join(res.Failed, "\n  "))
			t.Logf("OPEN (%d):\n  %s", len(res.Open), strings.Join(res.Open, "\n  "))
			t.Logf("INFORMATION:\n  %s", strings.Join(informationLines(t, p), "\n  "))
			nodes := []string{"us_stat/reserve_entity/entity=a", "us_stat/reserve/block=" + c.block, "us_stat/vm20_reserve/block=" + c.block,
				"us_stat/legacy_reserve/block=" + c.block, "us_stat/vm20_reserve/block=a_ulsg", "us_stat/vm20_reserve/block=a_term", "us_stat/vm20_reserve/block=a_wl"}
			for _, n := range nodes {
				o, err := readNode(p.Dir, n)
				if err != nil {
					t.Logf("%s: %v", n, err)
					continue
				}
				t.Logf("%s: not computed %q scalars %+v", n, o.NotComputed, o.Scalars)
			}
			files, _ := filepath.Glob(filepath.Join(p.Dir, ResultsFolder, "*.scalars.yaml"))
			var nc []string
			for _, file := range files {
				raw := readText(t, file)
				if i := strings.Index(raw, "not_computed: "); i >= 0 {
					ln, _, _ := strings.Cut(raw[i:], "\n")
					nc = append(nc, filepath.Base(file)+": "+ln)
				}
			}
			sort.Strings(nc)
			byWhy := map[string]int{}
			for _, x := range nc {
				_, why, _ := strings.Cut(x, ": not_computed: ")
				byWhy[why]++
			}
			t.Logf("NOT COMPUTED (%d nodes):", len(nc))
			for why, n := range byWhy {
				t.Logf("  %d × %s", n, why)
			}
		})
	}
}

// unvaluedRun is a first close of entity a's shortened valuation, signed:
// its results, its requirements file and its balances.
type unvaluedRun struct {
	p        *Period
	res      *RunResult
	info     []string
	req      requirementsFile
	balances map[string]float64 // "<block>/<name>" (block "" for the entity's)
	vm20     map[string]string  // policy → its VM-20 reserve, after and before reinsurance
}

// unvaluedClose runs and signs a first close of entity a on the
// shortened fixture with c added (nil: as it is).
func unvaluedClose(t *testing.T, c *unvaluedCase) unvaluedRun {
	t.Helper()
	m, dir := twoEntities(t)
	shortened(t, dir)
	if c != nil {
		c.add(t, dir)
	}
	f, p, res := firstClose(t, m, "a_stat")
	if len(res.Open) > 0 {
		t.Fatalf("open: %v", res.Open)
	}
	out := unvaluedRun{p: p, res: res, info: informationLines(t, p), balances: map[string]float64{}, vm20: map[string]string{}}
	if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(p.Dir, RequirementsFile))), &out.req); err != nil {
		t.Fatal(err)
	}
	for _, r := range vm20Rows(t, p) {
		out.vm20[r["policy"]] = r["reserve"] + " " + r["reserve_pre_reinsurance"]
	}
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
	return out
}

// unvaluedWant is what a §1 case's close says: its sentence ("" for a
// record valued), the block's counts, and whether every record of the
// block is left out (its reserve zero, §4.2).
type unvaluedWant struct {
	unvaluedCase
	sentence, reason, method string
	count, valued            int
	whole                    bool
}

// TestUnvaluedRecords (UC1a §4.1, §4.2): each of §1's cases added to entity
// a. Each close finishes and signs; the records a reserve method refuses
// are left out, counted and said once in words (a line whose product the
// VM-20 net premium reserve has no method for); every other
// record's value is the fixture's without them, to the last digit; a block
// all of whose records are refused has a reserve of zero that says so, and
// the entity's reserve is its other blocks'. A universal life record with
// no secondary guarantee is valued (UC1b), and so are interest-sensitive
// whole life (UC2a) and a fixed deferred annuity with a market value
// adjustment (UC2e).
func TestUnvaluedRecords(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	base := unvaluedClose(t, nil)
	if len(base.req.Records) == 0 {
		t.Fatal("the close counts no records")
	}
	for _, c := range []unvaluedWant{
		{unvaluedCases[0], "", "", "", 0, 0, false}, // valued (UC2b)
		{unvaluedCases[1], "", "", "", 0, 0, false}, // UC2a: interest-sensitive whole life is valued
		{unvaluedCases[2], "", "", "", 0, 0, false},
		{unvaluedCases[3], "", "", "", 0, 0, false}, // valued (UF3a)
		{unvaluedCases[4], "", "", "", 0, 0, false}, // valued since UC2e
		{unvaluedCases[5], "", "", "", 0, 0, false}, // valued since UF2c
		{unvaluedCases[6], "", "", "", 0, 0, false}, // valued (UF3a)
		{unvaluedCases[7], "1 universal life record issued 2015-06-01 is not valued: Actuarigo has no AG 38 Step 2 for universal life with a secondary guarantee with a specified amount plus fund death benefit.",
			"Actuarigo has no AG 38 Step 2 for universal life with a secondary guarantee with a specified amount plus fund death benefit", "legacy formula reserves", 1, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := unvaluedClose(t, &c.unvaluedCase)
			checkUnvalued(t, base, got, c, "us_stat", []string{"us_stat/reserve_entity/entity=a", "us_stat/reserve_pre_entity/entity=a"})
			if c.sentence == "" && (c.line == "a_fda" || c.line == "a_glwb") {
				if v := got.balances[c.block+"/reserve"]; !(v > 0) {
					t.Errorf("the fixed deferred annuity line %s is not valued: block reserve %v", c.line, v)
				}
				return
			}
			if c.sentence == "" {
				// Valued: the record has its VM-20 reserve.
				ids := map[string][]string{
					"iswl": {"ISWL_LEVEL_F35"}, "iul": {"IUL_M45_2021"},
					"ul with two guarantees": {"USG2_M45"}, "ulsg ceded on yrt": {"YRT_M45", "YRT_F50"},
				}[c.name]
				if len(ids) == 0 {
					ids = []string{"UL_SG_M45"}
				}
				for _, id := range ids {
					if v, ok := got.vm20[id]; !ok || strings.HasPrefix(v, "0 ") {
						t.Errorf("the %s record %s is not valued: %q", c.name, id, v)
					}
				}
				return
			}
			if !c.whole {
				return
			}
			o := nodeOut(t, got.p.Dir, "us_stat/reserve/block="+c.block)
			if o.NotComputed != "" || len(o.Scalars) != 1 || o.Scalars[0].Value != 0 || !slices.ContainsFunc(o.Notes, func(n string) bool { return strings.HasSuffix(n, c.sentence) }) {
				t.Errorf("block %s's reserve %+v", c.block, o)
			}
			if v, ok := got.balances[c.block+"/reserve"]; !ok || v != 0 {
				t.Errorf("block %s's balance %v (%v)", c.block, v, ok)
			}
		})
	}
}

// checkUnvalued checks a case's close (got) against the fixture's (base):
// finished with nothing failed; the sentence said once in the information
// and as one records-not-valued entry naming the entity's reserve among
// its readers; the block's counts by reserve method; every value of the
// fixture the same to the last digit (for a case whose records are valued,
// every block's but the case's, and not the entity's); the entity nodes
// the fixture's when the records are left out.
func checkUnvalued(t *testing.T, base, got unvaluedRun, c unvaluedWant, basis string, entityNodes []string) {
	t.Helper()
	if len(got.res.Failed) > 0 {
		t.Errorf("failed: %v", got.res.Failed)
	}
	n := 0
	for _, ln := range got.info {
		if c.sentence != "" && ln == c.sentence {
			n++
		}
	}
	var entry *RequirementEntry
	for i, e := range got.req.Entries {
		if e.Kind == "not_valued" {
			if entry != nil {
				t.Errorf("a second records-not-valued entry %+v", e)
			}
			entry = &got.req.Entries[i]
		}
	}
	switch {
	case c.sentence == "" && entry != nil:
		t.Errorf("records not valued: %+v", entry)
	case c.sentence != "" && n != 1:
		t.Errorf("the information says %q %d times:\n%s", c.sentence, n, strings.Join(got.info, "\n"))
	case c.sentence != "" && (entry == nil || entry.Category != "information" || entry.Text != c.sentence || !slices.Contains(entry.Nodes, entityNodes[0])):
		t.Errorf("the records-not-valued entry %+v", entry)
	case entry != nil:
		t.Logf("read by %v", entry.Nodes)
	}
	if c.sentence != "" {
		var row *compile.RecordCount
		for i, r := range got.req.Records {
			if r.Block == c.block && r.Method == c.method && r.Basis == basis {
				row = &got.req.Records[i]
			}
		}
		if row == nil || row.Valued != c.valued || !slices.Equal(row.NotValued, []compile.NotValuedCount{{Count: c.count, Reason: c.reason}}) {
			t.Errorf("block %s's counts %+v (all %+v)", c.block, row, got.req.Records)
		}
	}
	for k, v := range base.balances {
		if c.sentence == "" && (strings.HasPrefix(k, c.block+"/") || strings.HasPrefix(k, "/")) {
			continue
		}
		if got.balances[k] != v {
			t.Errorf("balance %s: %v, the fixture's %v", k, got.balances[k], v)
		}
	}
	if c.sentence != "" {
		if len(got.vm20) != len(base.vm20) {
			t.Errorf("VM-20 reserves of %d policies, the fixture's %d", len(got.vm20), len(base.vm20))
		}
		for _, node := range entityNodes {
			if g, w := scalar(t, got.p.Dir, node), scalar(t, base.p.Dir, node); g != w || w <= 0 {
				t.Errorf("%s %v, the fixture's %v", node, g, w)
			}
		}
	}
	for pol, v := range base.vm20 {
		if got.vm20[pol] != v && (c.sentence != "" || !strings.HasPrefix(pol, "USG")) {
			t.Errorf("policy %s's VM-20 reserve %q, the fixture's %q", pol, got.vm20[pol], v)
		}
	}
}

// TestUnvaluedRecordsEBS (UC1a §4.4): an EBS valuation (a copy of
// testdata/reporting/ebs) with a fixed deferred annuity line carrying a
// market value adjustment beside the general block's term and whole life,
// on a US statutory CARVM reserve basis of its own. UC1a built it for a
// contract that basis refused; since UC2e the basis values it: the close
// finishes and signs, nothing is left out, and every value outside the
// line's block and the entity is the fixture's, to the last digit.
func TestUnvaluedRecordsEBS(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ebsClose := func(add bool) unvaluedRun {
		t.Helper()
		model, setup, dir := ebsFixture(t)
		if add {
			root := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
			for _, d := range []string{"us_stat", "inforce"} {
				if err := os.Symlink(filepath.Join(repo, "testdata", d), filepath.Join(root, "testdata", d)); err != nil {
					t.Fatal(err)
				}
			}
			for _, tbl := range []string{"USA_Mortality/2012_iam_period_anb.csv", "USA_Mortality/1980_cso_ultimate_alb.csv", "USA_Mortality/2017_cso_loaded_anb.csv", "USA_Improvements/scale_g2_anb.csv"} {
				copyFile(t, filepath.Join(repo, "tables", tbl), filepath.Join(root, "tables", tbl))
			}
			copyRecords(t, dir, "testdata/us_stat/fixture_fda.csv", "fda_mva.csv", "2015-04-01", 2)
			write(t, filepath.Join(dir, "fda_mva.yaml"), "format_version: 2\nextends: ../../us_stat/d1_fda.yaml\nbasis_name: fda_mva\naccount_value:\n  contract:\n    market_value_adjustment:\n"+
				"      period_months: 60\n      renews: true\n      market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}\n      floor: -0.10\n      cap: 0.10\n")
			path := filepath.Join(dir, "projection.yaml")
			write(t, path, strings.Replace(readText(t, path), "asset_portfolios:\n",
				"  - {name: fda_mva, product: fda, inforce: inforce/fda_mva.csv, inforce_layout: ../../inforce/actuarigo_fda.yaml, assumptions: fda_mva.yaml, reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml}\nasset_portfolios:\n", 1))
			path = filepath.Join(dir, "blocks.yaml")
			write(t, path, strings.Replace(readText(t, path), "lines: [term, wl]}", "lines: [term, wl, fda_mva]}", 1))
		}
		folder := open(t, setup, model)
		p, err := folder.New(model, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		res, err := p.Run(context.Background())
		if err != nil || len(res.Open) > 0 {
			t.Fatalf("EBS close: open %v, failed %v: %v", res.Open, res.Failed, err)
		}
		out := unvaluedRun{p: p, res: res, info: informationLines(t, p), balances: map[string]float64{}, vm20: map[string]string{}}
		if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(p.Dir, RequirementsFile))), &out.req); err != nil {
			t.Fatal(err)
		}
		if err := p.Sign("A. Actuary"); err != nil {
			t.Fatalf("sign-off waits: %v", err)
		}
		if p, err = folder.Get("2026-01-31"); err != nil {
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
		return out
	}
	base, got := ebsClose(false), ebsClose(true)
	if len(base.balances) == 0 {
		t.Fatal("the fixture's close has no balances")
	}
	// Valued since UC2e: nothing failed or left out; the general block's
	// values move, and so do the entity's and the deals' (the risk margin
	// is shared out over them); every other value is the fixture's.
	if len(got.res.Failed) > 0 {
		t.Errorf("failed: %v", got.res.Failed)
	}
	for _, e := range got.req.Entries {
		if e.Kind == "not_valued" {
			t.Errorf("records not valued: %+v", e)
		}
	}
	moved := false
	for k, v := range base.balances {
		switch {
		case strings.HasPrefix(k, "general/"):
			moved = moved || got.balances[k] != v
		case strings.HasPrefix(k, "/"), strings.HasPrefix(k, "deal_"):
		case got.balances[k] != v:
			t.Errorf("balance %s: %v, the fixture's %v", k, got.balances[k], v)
		}
	}
	if !moved {
		t.Error("the general block's balances do not move: the fixed deferred annuity records are not valued")
	}
}
