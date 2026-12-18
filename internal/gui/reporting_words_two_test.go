package gui

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// US5 §2.4 and §2.6: what the two-entity acceptance fixture's first closes
// say (testdata/reporting/us_stat_two_entities: every gate's decision, the
// requirements, the information) reads in the page's words: no engine key,
// step id, category key or solve argument name is left. As built (horizons
// 60 and 50, every election blank): both closes finish. UC1a §4.3: with a
// three-year close, all supported universal life, indexed universal life,
// interest-sensitive whole life and market value adjustment fixtures are
// valued. The remaining refusals appear in the same plain words.
func TestUSStatTwoEntitiesMessagesHaveNoKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	key := regexp.MustCompile(`[a-z0-9]+_[a-z0-9_]+|[a-z0-9]+=[a-z0-9]|\bvm2[02]\b|\bfunction\b|\bsetting\.`)
	users := strings.NewReplacer("a_term", "", "a_ulsg", "", "a_wl", "", "b_term", "", "ulsg_and_wl", "", "a_iul", "", "a_iswl", "", "a_ul2", "", "a_fda", "", "a_ul3", "", "r_ul_db_b", "")
	file := regexp.MustCompile(`\S+\.(?:yaml|csv|txt)\b`)
	none := func(string) map[string][]string { return nil }
	var allNames []string // UC3: the all-products fixture's lines and blocks, the user's names
	for _, c := range []struct {
		name, valuation string
		edit            func(string)
		says            string
		fixture         string // blank: the two-entity fixture
	}{
		{"as built", "a_stat", func(string) {}, "", ""},
		{"as built", "b_stat", func(string) {}, "", ""},
		{"indexed universal life", "a_stat", func(dir string) { refusedBlock(t, dir, "iul") }, "", ""},         // valued (UC2b)
		{"interest-sensitive whole life", "a_stat", func(dir string) { refusedBlock(t, dir, "iswl") }, "", ""}, // UC2a: now valued
		{"universal life with two guarantees", "a_stat", func(dir string) { refusedBlock(t, dir, "ul2") }, "", ""},
		// Valued since UC2e: nothing is said not valued, and no message names a key.
		{"fixed deferred annuity with a market value adjustment", "a_stat", func(dir string) { refusedBlock(t, dir, "fda") }, "", ""},
		{"universal life with a guarantee ceded on yearly renewable term", "a_stat", func(dir string) { refusedBlock(t, dir, "ul_yrt") }, "", ""},
		{"universal life with death benefit option B beside VM-20 records", "a_stat", func(dir string) { refusedBlock(t, dir, "ul_db_b") },
			"1 universal life record issued 2015-06-01 is not valued: Actuarigo has no AG 38 Step 2 for universal life with a secondary guarantee with a specified amount plus fund death benefit.", ""},
		// UC3 §4: the all-products model uses the same plain wording.
		{"all products", "us_stat_all", func(dir string) { allNames = allProductsRefused(t, dir) }, "", "us_stat_all_products"},
	} {
		fixture, links := "us_stat_two_entities", []string{"ebs", "vm20"}
		if c.fixture != "" {
			fixture, links = c.fixture, []string{"ebs", "us_stat_two_entities"}
		}
		texts, plans := closeTexts(t, fixture, links, c.edit, c.valuation, none)
		users := users
		if c.fixture != "" {
			var pairs []string
			slices.SortFunc(allNames, func(a, b string) int { return len(b) - len(a) }) // the longest first
			for _, n := range allNames {
				pairs = append(pairs, n, "")
			}
			users = strings.NewReplacer(pairs...)
		}
		w := newReportingWords(plans)
		seen := map[string]bool{}
		said := false
		for _, in := range texts {
			got := w.plain(in)
			said = said || in == c.says && got == w.plain(c.says)
			if seen[got] {
				continue
			}
			seen[got] = true
			if k := key.FindString(file.ReplaceAllString(users.Replace(got), "")); k != "" {
				t.Errorf("%s %s: %q\n  reads %q, naming %s", c.name, c.valuation, in, got, k)
			}
		}
		if c.says != "" && !said {
			t.Errorf("%s %s: the close does not say %q", c.name, c.valuation, c.says)
		}
	}
}

// refusedBlock adds to the two-entity fixture at dir a block of entity a
// holding three records of product (iul or iswl) issued 2021, or two of a
// fixed deferred annuity with a market value adjustment issued 2015 (fda),
// on its own segment; or (ul2) a universal life record with two secondary
// guarantees in block a_ulsg; and runs entity a's shortened valuation (a
// 3-year horizon). The
// indexed universal life basis reads its fixed strategy only: a model with
// index scenarios cannot run VM-20's named scenario sets.
func refusedBlock(t *testing.T, dir, product string) {
	t.Helper()
	edit := func(name string, f func(string) string) {
		t.Helper()
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(f(string(raw))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	block := "a_" + product
	var line string
	switch product {
	case "iul":
		put("inforce/a_iul.csv", "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,db_option,target_premium,surrender_charge_face,strategies,strategy_values,strategy_current_rates,term_months_elapsed,strategy_premium_allocation,sg_status,shadow_account_value,sg_premiums_paid,sg_minimum_due,sg_specified_premium,premium_pattern,uw_class,smoker,cohort\n"+
			"IUL_M45_2021,IUL1,M,45,2021-06-01,250000,30,annual,50,3000,,A,2500,,FIXED,14500.00,,,,,,,,,,standard,nonsmoker,test\n"+
			"IUL_F40_2021,IUL1,F,40,2021-05-15,200000,25,annual,55,2600,,A,2400,,FIXED,6000.00,,,,,,,,,,standard,nonsmoker,test\n"+
			"IUL_M55_2021,IUL1,M,55,2021-09-01,150000,10,annual,40,3200,,A,2600,,FIXED,9000.00,,,,,,,,,,standard,nonsmoker,test\n")
		raw, err := os.ReadFile("../../testdata/golden/inputs/liability_assumptions_iul.yaml")
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		s = s[:strings.Index(s, "  strategies:\n")] + "  strategies:\n" + s[strings.Index(s, "    - name: FIXED "):strings.Index(s, "    - name: FIXED_MKT")] +
			"  default_premium_allocation: {FIXED: 1}\n  charge_source: pro_rata\n"
		// Valued (UC2b): no secondary guarantee, a guaranteed COI table.
		s = s[:strings.Index(s, "  # One shadow account")] + s[strings.Index(s, "  strategies:\n"):]
		s = strings.Replace(strings.Replace(s, "  when_guaranteed_zero_av_by_policy_year: [0.01]\n", "", 1), "  scalar_while_guaranteed: 0.9\n", "", 1)
		s = strings.Replace(s, "    table: ul_coi_select_ultimate.csv\n", "    table: ul_coi_select_ultimate.csv\n    guaranteed_table: ul_coi_select_ultimate.csv\n", 1)
		s = strings.ReplaceAll(strings.ReplaceAll(s, "table: ul_", "table: ../../golden/inputs/ul_"), "table: ulsg_", "table: ../../golden/inputs/ulsg_")
		put("iul_fixed.yaml", s)
		line = "  - {name: a_iul, product: iul, inforce: inforce/a_iul.csv, inforce_layout: ../../inforce/actuarigo_iul.yaml, assumptions: iul_fixed.yaml}\n"
	case "iswl":
		raw, err := os.ReadFile("../../testdata/golden/inputs/modelpoints_iswl.csv")
		if err != nil {
			t.Fatal(err)
		}
		rows := strings.Split(strings.TrimSpace(string(raw)), "\n")[:4]
		for i := 1; i < len(rows); i++ {
			f := strings.Split(rows[i], ",")
			f[4] = "2021-07-01" // issue_date
			rows[i] = strings.Join(f, ",")
		}
		put("inforce/a_iswl.csv", strings.Join(rows, "\n")+"\n")
		line = "  - {name: a_iswl, product: iswl, inforce: inforce/a_iswl.csv, inforce_layout: ../../inforce/actuarigo_iswl.yaml, assumptions: ../../golden/inputs/liability_assumptions_iswl.yaml}\n"
	case "ul2":
		// One record on a basis with two secondary guarantees, in block a_ulsg.
		raw, err := os.ReadFile("../../testdata/us_stat/fixture_vm20_ulsg.csv")
		if err != nil {
			t.Fatal(err)
		}
		rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
		put("inforce/a_ul2.csv", rows[0]+"\n"+strings.Replace(rows[1], "USG_FULL_M45", "USG2_M45", 1)+"\n")
		put("ul_two_sg.yaml", "format_version: 2\nextends: ../vm20/ulsg.yaml\nbasis_name: ul_two_sg\nuniversal_life:\n  secondary_guarantees:\n"+
			"    - {name: spec, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"+
			"    - {name: spec_85, kind: specified_premium, to_age: 85, specified_premium_annual: 2000, catch_up: not_allowed}\n")
		edit("projection.yaml", func(s string) string {
			s = strings.Replace(s, "asset_portfolios:\n", "  - {name: a_ul2, product: ul, inforce: inforce/a_ul2.csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ul_two_sg.yaml}\nasset_portfolios:\n", 1)
			return strings.Replace(s, "file: a/valuation.yaml}", "file: a/shortened.yaml}", 1)
		})
		edit("blocks.yaml", func(s string) string { return strings.Replace(s, "lines: [a_ulsg]}", "lines: [a_ulsg, a_ul2]}", 1) })
		return
	case "ul_yrt", "ul_db_b":
		// Universal life with a secondary guarantee ceded on yearly
		// renewable term (VM-20), or a 2015 record with death benefit option
		// B on its own legacy basis, in block a_ulsg.
		head := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,target_premium,surrender_charge_face,uw_class,smoker,cohort\n"
		name, rows, extra := "a_ul3", "YRT_M45,UL1,M,45,2021-03-01,250000,10,annual,2,60000,118000,,A,2400,,,nonsmoker,vm20\nYRT_F50,UL1,F,50,2022-06-01,300000,15,annual,50,2400,3800,,A,2400,,,nonsmoker,vm20\n", "reinsurance: ../../us_stat/fixture_vm20_reinsurance.yaml"
		if product == "ul_db_b" {
			name, rows, extra = "r_ul_db_b", "UL_B_M45,UL1,M,45,2015-06-01,250000,20,annual,55,3000,12000,,B,2400,,,nonsmoker,test\n", "reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml"
		}
		put("inforce/"+name+".csv", head+rows)
		edit("projection.yaml", func(s string) string {
			s = strings.Replace(s, "asset_portfolios:\n", "  - {name: "+name+", product: ul, inforce: inforce/"+name+".csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ../vm20/ulsg.yaml, "+extra+"}\nasset_portfolios:\n", 1)
			return strings.Replace(s, "file: a/valuation.yaml}", "file: a/shortened.yaml}", 1)
		})
		edit("blocks.yaml", func(s string) string { return strings.Replace(s, "lines: [a_ulsg]}", "lines: [a_ulsg, "+name+"]}", 1) })
		return
	case "fda":
		raw, err := os.ReadFile("../../testdata/us_stat/fixture_fda.csv")
		if err != nil {
			t.Fatal(err)
		}
		rows := strings.Split(strings.TrimSpace(string(raw)), "\n")[:3]
		for i := 1; i < len(rows); i++ {
			f := strings.Split(rows[i], ",")
			f[4] = "2015-04-01" // issue_date
			rows[i] = strings.Join(f, ",")
		}
		put("inforce/a_fda.csv", strings.Join(rows, "\n")+"\n")
		put("fda_mva.yaml", "format_version: 2\nextends: ../../us_stat/d1_fda.yaml\nbasis_name: fda_mva\naccount_value:\n  contract:\n    market_value_adjustment:\n"+
			"      period_months: 60\n      renews: true\n      market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}\n      floor: -0.10\n      cap: 0.10\n")
		line = "  - {name: a_fda, product: fda, inforce: inforce/a_fda.csv, inforce_layout: ../../inforce/actuarigo_fda.yaml, assumptions: fda_mva.yaml, reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml}\n"
	}
	edit("assets/holdings_a_ulsg.csv", func(s string) string {
		put("assets/holdings_"+block+".csv", strings.ReplaceAll(s, "a_ulsg_", block+"_"))
		return s
	})
	edit("blocks.yaml", func(s string) string {
		return s + "  - {name: " + block + ", entity: a, fungibility: pooled, segment: s_" + block + ", strategy: synthetic_strategy, lines: [" + block + "]}\n"
	})
	edit("segments.yaml", func(s string) string {
		return s + "  - {name: s_" + block + ", entity: a, portfolios: [p_" + block + "]}\n"
	})
	edit("projection.yaml", func(s string) string {
		s = strings.Replace(s, "asset_portfolios:\n", line+"asset_portfolios:\n", 1)
		s = strings.Replace(s, "asset_strategies:\n", "  - name: p_"+block+"\n    assumptions: ../ebs/assets/assumptions.yaml\n    classes:\n"+
			"      - {name: p_"+block+", file: assets/holdings_"+block+".csv, layout: ../ebs/assets/layout.yaml, assumptions: ../ebs/assets/class_assumptions.yaml}\n"+
			"asset_strategies:\n", 1)
		return strings.Replace(s, "file: a/valuation.yaml}", "file: a/shortened.yaml}", 1)
	})
}
