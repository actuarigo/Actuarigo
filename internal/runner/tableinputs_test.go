package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// tableFields are the dotted keys under shape (a loader's file struct) whose
// value can be read from a table: every number per policy or holding.
// numbers also takes plain numbers, for an item that reads any of its number
// leaves per policy (a treaty).
func tableFields(shape any, numbers bool) []string {
	var out []string
	var walk func(at string, x reflect.Type)
	walk = func(at string, x reflect.Type) {
		for x.Kind() == reflect.Pointer || x.Kind() == reflect.Slice {
			x = x.Elem()
		}
		if x.Kind() != reflect.Struct {
			return
		}
		for i := range x.NumField() {
			f := x.Field(i)
			tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if tag == "" || tag == "-" {
				continue
			}
			key := strings.TrimPrefix(at+"."+tag, ".")
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			switch {
			case strings.HasPrefix(ft.Name(), "Varying[") || strings.HasPrefix(ft.Name(), "HoldingRules["):
				out = append(out, key)
			case numbers && (ft.Kind() == reflect.Float64 || ft.Kind() == reflect.Int):
				out = append(out, key)
			default:
				walk(key, ft)
			}
		}
	}
	walk("", reflect.TypeOf(shape))
	slices.Sort(out)
	return out
}

// runTables runs o into a new folder, with the store st ("" for none), and
// returns the folder and the lines projected.
func runTables(t *testing.T, o Options, st string) (string, []string) {
	t.Helper()
	out := t.TempDir()
	projected, _ := storeRun(t, o, out, st, true)
	return out, projected
}

// treatyModel writes a one-line preneed model ceded under the treaty body
// (in reinsurance.yaml, or as files gives it) and returns its options.
func treatyModel(t *testing.T, treaty string, files map[string]string) (string, Options) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	all := map[string]string{
		"reinsurance.yaml": "format_version: 2\ntreaties:\n  - {name: t1, " + strings.ReplaceAll(treaty, "TD", td) + "}\n",
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n" +
			"  - {name: pn, product: preneed, inforce: " + td + "/modelpoints.csv, inforce_layout: " + td + "/inforce/actuarigo_standard.yaml, assumptions: " +
			td + "/liability_assumptions.yaml, reserve_method: pv_cash_flows, reinsurance: reinsurance.yaml}\n",
	}
	for name, body := range files {
		all[name] = body
	}
	for name, body := range all {
		writeTable(t, filepath.Join(dir, name), body)
	}
	return dir, Options{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none", PolicySummary: true, Workers: 1}
}

func writeTable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func bySex(x float64) string { return fmt.Sprintf("sex,value\nM,%v\nF,%v\n", x, x) }

// editTable checks a table a run reads: listed in run_inputs.csv as a table;
// unchanged, the stored result is used; changed from its body to edited, it
// is not, and the run writes what a run with no store writes, not what the
// first wrote.
func editTable(t *testing.T, o Options, table, edited string) {
	t.Helper()
	st := filepath.Join(t.TempDir(), "store")
	first, ran := runTables(t, o, st)
	if len(ran) != 1 {
		t.Fatalf("the first run projected %v", ran)
	}
	_, roles := readInputs(t, first)
	wantRoles(t, roles, filepath.Dir(table), map[string]string{filepath.Base(table): "table"})
	if _, ran := runTables(t, o, st); len(ran) != 0 {
		t.Errorf("nothing changed: projected %v again, not read from the store", ran)
	}
	writeTable(t, table, edited)
	second, ran := runTables(t, o, st)
	if len(ran) != 1 {
		t.Errorf("%s changed: the stored result was used", filepath.Base(table))
	}
	plain, _ := runTables(t, o, "")
	sameTreeKeys(t, second, plain, true)
	const cash = "pn/reinsurance_cashflows.csv"
	if mustReadFile(t, filepath.Join(first, cash)) == mustReadFile(t, filepath.Join(plain, cash)) {
		t.Errorf("the change to %s moves nothing: the case shows nothing", filepath.Base(table))
	}
}

// TestTreatyTablesInRunInputs: every number of a treaty that can come from a
// table (ACT-481). An edit to the table is never answered from the result
// store, and run_inputs.csv lists it (verifyInputs also fails a run that
// opens a file it does not list).
func TestTreatyTablesInRunInputs(t *testing.T) {
	const coins = "form: coinsurance, allowance_pct_of_premium_by_policy_year: [], "
	const yrt = "form: yrt, quota_share: 0.5, nar_basis: death_benefit, "
	cases := map[string]struct {
		treaty   string // TABLE its table
		from, to float64
	}{
		"quota_share":                                    {coins + "quota_share: TABLE", 0.1, 0.9},
		"excess_of_retention":                            {coins + "excess_of_retention: TABLE", 200, 800},
		"layer_limit":                                    {coins + "layer_limit: TABLE", 200, 800},
		"recapture_after_policy_year":                    {coins + "quota_share: 0.5, recapture_after_policy_year: TABLE", 12, 14},
		"recapture_fee":                                  {coins + "quota_share: 0.5, recapture_after_policy_year: 12, recapture_fee: TABLE", 1, 50},
		"recapture_fee_pct_of_ceded_reserve":             {coins + "quota_share: 0.5, recapture_after_policy_year: 12, recapture_fee_pct_of_ceded_reserve: TABLE", 0.1, 0.5},
		"initial_ceding_commission":                      {coins + "quota_share: 0.5, effective: 2026-06-30, initial_ceding_commission: TABLE", 1, 50},
		"initial_ceding_commission_pct_of_ceded_reserve": {coins + "quota_share: 0.5, effective: 2026-06-30, initial_ceding_commission_pct_of_ceded_reserve: TABLE", 0.1, 0.5},
		"per_policy_annual":                              {yrt + "rates: 1.5, per_policy_annual: TABLE", 1, 9},
		"rates":                                          {yrt + "rates: TABLE", 1, 9},
		"allowance_pct_of_premium_by_policy_year":        {"form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: TABLE", 0.1, 0.6},
	}
	// A modco rate takes one value for every policy, never a table.
	notTables := []string{"modco_rate.rate", "modco_rate.scalar", "modco_rate.spread"}
	for _, key := range tableFields(reinsurance.FileShape(), true) {
		key = strings.TrimPrefix(key, "treaties.")
		if _, ok := cases[key]; !ok && !slices.Contains(notTables, key) {
			t.Errorf("treaties[].%s: a number with no case here", key)
		}
	}
	run := func(name, treaty, from, to string) {
		t.Run(name, func(t *testing.T) {
			dir, o := treatyModel(t, treaty, map[string]string{"t.csv": from})
			editTable(t, o, filepath.Join(dir, "t.csv"), to)
		})
	}
	for key, c := range cases {
		from, to := bySex(c.from), bySex(c.to)
		if strings.HasPrefix(key, "allowance") {
			from, to = fmt.Sprintf("policy_year,rate\n1,%v\n", c.from), fmt.Sprintf("policy_year,rate\n1,%v\n", c.to)
		}
		run(key, strings.Replace(c.treaty, "TABLE", "{from_table: t.csv}", 1), from, to)
	}
	// The numbers inside rates, a rule's own table, and a table of a name
	// that reads as a number.
	run("rates.rate", yrt+"rates: {rate: {from_table: t.csv}}", bySex(1), bySex(9))
	run("rates.scalar", yrt+"rates: {table: TD/yrt_rates_made_up.csv, scalar: {from_table: t.csv}}", bySex(1), bySex(9))
	run("a rule's table", coins+"quota_share: [{sex: male, from_table: t.csv}, {value: 0.1}]", bySex(0.1), bySex(0.9))
	t.Run("a number for a name", func(t *testing.T) {
		dir, o := treatyModel(t, coins+`quota_share: {from_table: "2026"}`, map[string]string{"2026": bySex(0.1)})
		editTable(t, o, filepath.Join(dir, "2026"), bySex(0.9))
	})
	// A base in another folder names its tables next to itself, through any
	// chain: a file of the same name beside a file extending it is not read.
	t.Run("through extends", func(t *testing.T) {
		dir, o := treatyModel(t, "", map[string]string{
			"reinsurance.yaml": "extends: mid/mid.yaml\n",
			"mid/mid.yaml":     "extends: ../pool/base.yaml\n",
			"pool/base.yaml":   "format_version: 2\ntreaties:\n  - {name: t1, " + coins + "quota_share: {from_table: t.csv}}\n",
			"pool/t.csv":       bySex(0.1),
			"t.csv":            bySex(0.7),
			"mid/t.csv":        bySex(0.7),
		})
		out, _ := runTables(t, o, "")
		_, roles := readInputs(t, out)
		for _, decoy := range []string{"t.csv", "mid/t.csv"} {
			if role, ok := roles[filepath.Join(dir, decoy)]; ok {
				t.Errorf("%s beside an extending file was read (%s)", decoy, role)
			}
		}
		editTable(t, o, filepath.Join(dir, "pool/t.csv"), bySex(0.9))
	})
}

// overrideModel is treatyModel for a treaty with no allowance of its own and
// a line that overrides it (override).
func overrideModel(t *testing.T, treaty, override string, files map[string]string) (string, Options) {
	t.Helper()
	dir, o := treatyModel(t, treaty+", allowance_pct_of_premium_by_policy_year: []", files)
	body := mustReadFile(t, o.Projection)
	with := strings.Replace(body, "reinsurance: reinsurance.yaml}", "reinsurance: [{file: reinsurance.yaml, allowance_overrides: {t1: "+override+"}}]}", 1)
	if with == body {
		t.Fatal("the model names no reinsurance.yaml")
	}
	writeTable(t, o.Projection, with)
	return dir, o
}

// TestAllowanceOverrideTables: a line's allowance override read from a table
// (ACT-482: it ran as no allowance) writes the ceded flows of the same
// values typed; the table is listed, and an edit to it is never answered
// from the result store.
func TestAllowanceOverrideTables(t *testing.T) {
	const (
		coins   = "form: coinsurance, quota_share: 0.5"
		all     = "policy_year,rate\n1,0.6\n2,0.1\n"
		sexes   = "sex,policy_year,rate\nM,1,0.6\nM,2,0.1\nF,1,0.3\nF,2,0.05\n"
		edited  = "policy_year,rate\n1,0.9\n2,0.2\n"
		edited2 = "sex,policy_year,rate\nM,1,0.9\nM,2,0.2\nF,1,0.3\nF,2,0.05\n"
		bySex   = "[{sex: male, value: [0.6, 0.1]}, {value: [0.3, 0.05]}]"
	)
	for name, c := range map[string]struct {
		treaty, override, typed string
		table, edited           string
		files                   map[string]string
	}{
		"by policy year":  {coins, "{from_table: t.csv}", "[0.6, 0.1]", all, edited, nil},
		"by sex and year": {coins, "{from_table: t.csv}", bySex, sexes, edited2, nil},
		"a rule's table":  {coins, "[{sex: male, from_table: t.csv}, {value: [0.3, 0.05]}]", bySex, all, edited, nil},
		"modco":           {"form: modco, modco_rate: 0.04, quota_share: 0.5", "{from_table: t.csv}", "[0.6, 0.1]", all, edited, nil},
		"a treaty built policy by policy": {"form: coinsurance, quota_share: {from_table: q.csv}", "{from_table: t.csv}", "[0.6, 0.1]", all, edited,
			map[string]string{"q.csv": bySex05}},
		"a treaty file that extends another": {coins, "{from_table: t.csv}", "[0.6, 0.1]", all, edited, map[string]string{
			"reinsurance.yaml": "extends: pool/base.yaml\n",
			"pool/base.yaml":   "format_version: 2\ntreaties:\n  - {name: t1, " + coins + ", allowance_pct_of_premium_by_policy_year: []}\n",
			"pool/t.csv":       "policy_year,rate\n1,0.7\n", // the override's is next to the projection
		}},
	} {
		t.Run(name, func(t *testing.T) {
			_, typed := overrideModel(t, c.treaty, c.typed, c.files)
			want, _ := runTables(t, typed, "")
			dir, o := overrideModel(t, c.treaty, c.override, c.files)
			writeTable(t, filepath.Join(dir, "t.csv"), c.table)
			sameCeded(t, o, want)
			if _, roles := readInputs(t, func() string { out, _ := runTables(t, o, ""); return out }()); roles[filepath.Join(dir, "pool/t.csv")] != "" {
				t.Error("a table beside the treaty file was read")
			}
			// The model given by a relative path, from another folder.
			sub := filepath.Join(dir, "elsewhere")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(sub)
			rel := o
			rel.Projection = "../projection.yaml"
			sameCeded(t, rel, want)
			editTable(t, rel, filepath.Join(dir, "t.csv"), c.edited)
			writeTable(t, filepath.Join(dir, "t.csv"), c.table)
			editTable(t, o, filepath.Join(dir, "t.csv"), c.edited)
		})
	}
	// A projection that extends one in another folder: the base's table is
	// next to the base, not the file of its name beside the child.
	t.Run("through extends", func(t *testing.T) {
		_, typed := overrideModel(t, coins, "[0.6, 0.1]", nil)
		want, _ := runTables(t, typed, "")
		dir, o := overrideModel(t, coins, "{from_table: t.csv}", map[string]string{
			"t.csv":            all,
			"plans/child.yaml": "extends: ../projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\n",
			"plans/t.csv":      edited,
		})
		o.Projection = filepath.Join(dir, "plans/child.yaml")
		sameCeded(t, o, want)
		t.Chdir(dir)
		o.Projection = "plans/child.yaml"
		sameCeded(t, o, want)
		editTable(t, o, filepath.Join(dir, "t.csv"), edited)
	})
}

var bySex05 = bySex(0.5)

// sameCeded checks o writes want's ceded flows and policy results, an
// allowance among them.
func sameCeded(t *testing.T, o Options, want string) {
	t.Helper()
	got, _ := runTables(t, o, "")
	for _, f := range []string{"pn/reinsurance_cashflows.csv", "pn/policy_summary.csv", "aggregate_cashflows.csv"} {
		if mustReadFile(t, filepath.Join(got, f)) != mustReadFile(t, filepath.Join(want, f)) {
			t.Errorf("%s (%s): not the same as with the values typed", f, o.Projection)
		}
	}
}

// Two lines that name one treaty file, each with its own override table: a
// line's run reads and keys its own, and the shared treaty is left as it is.
func TestAllowanceOverrideTablesByLine(t *testing.T) {
	dir, o := overrideModel(t, "form: coinsurance, quota_share: 0.5", "{from_table: a.csv}", map[string]string{
		"a.csv": "policy_year,rate\n1,0.6\n", "b.csv": "policy_year,rate\n1,0.2\n"})
	body := mustReadFile(t, o.Projection)
	i := strings.Index(body, "  - {name: pn,")
	second := strings.NewReplacer("name: pn,", "name: pn2,", "a.csv", "b.csv").Replace(body[i:])
	third := strings.NewReplacer("name: pn,", "name: pn3,", "[{file: reinsurance.yaml, allowance_overrides: {t1: {from_table: a.csv}}}]", "reinsurance.yaml").Replace(body[i:])
	writeTable(t, o.Projection, body+second+third)
	st := filepath.Join(t.TempDir(), "store")
	runTables(t, o, st)
	if _, ran := runTables(t, o, st); len(ran) != 0 {
		t.Errorf("nothing changed: projected %v", ran)
	}
	writeTable(t, filepath.Join(dir, "b.csv"), "policy_year,rate\n1,0.6\n") // now a.csv's bytes
	got, ran := runTables(t, o, st)
	if !slices.Equal(ran, []string{"pn2"}) {
		t.Errorf("pn2's table changed: projected %v", ran)
	}
	plain, _ := runTables(t, o, "")
	sameTreeKeys(t, got, plain, true)
	ceded := func(line string) string {
		return mustReadFile(t, filepath.Join(got, line, "reinsurance_cashflows.csv"))
	}
	if ceded("pn") != ceded("pn2") || ceded("pn") == ceded("pn3") {
		t.Error("the lines' allowances are not their own")
	}
}

// Two tables of a line that hold the same bytes are each in its key: a
// change that makes one equal to another table's, or swaps two, is seen.
func TestTreatyTablesOfTheSameBytes(t *testing.T) {
	treaty := "form: yrt, nar_basis: death_benefit, rates: {from_table: a.csv}, per_policy_annual: {from_table: b.csv}, quota_share: {from_table: c.csv}"
	dir, o := treatyModel(t, treaty, map[string]string{"a.csv": bySex(1), "b.csv": bySex(1), "c.csv": bySex(0.5)})
	st := filepath.Join(t.TempDir(), "store")
	for _, step := range []map[string]string{
		{},
		{"b.csv": bySex(0.5)},
		{"a.csv": bySex(0.5), "b.csv": bySex(1)},
	} {
		for name, body := range step {
			writeTable(t, filepath.Join(dir, name), body)
		}
		got, ran := runTables(t, o, st)
		if len(ran) != 1 {
			t.Errorf("%v: the stored result was used", step)
		}
		plain, _ := runTables(t, o, "")
		sameTreeKeys(t, got, plain, true)
	}
}

// TestAssetTablesInRunInputs: every value of an asset class's, a portfolio's
// and a strategy's file that can come from a table lists the table in
// run_inputs.csv (verifyInputs also fails a run that opens a file it does
// not list): in the file, in a base in another folder, and in a
// sensitivity's file over a class with a file and one without.
func TestAssetTablesInRunInputs(t *testing.T) {
	const strategy = "extends: core.yaml\nbought_assets: "
	cases := map[string]string{ // the file's keys, TABLE the table read
		"class investment_expense":                  "investment_expense: TABLE\n",
		"class defaults.rate":                       "defaults: {rate: TABLE}\n",
		"class calls.threshold":                     "calls: {threshold: TABLE}\n",
		"class extension.trigger":                   "extension: {trigger: TABLE, share: [{kind: mortgages, value: 0.5}], months: [{kind: mortgages, value: 24}]}\n",
		"class extension.share":                     "extension: {trigger: [{kind: mortgages, value: 0.01}], share: TABLE, months: [{kind: mortgages, value: 24}]}\n",
		"class extension.months":                    "extension: {trigger: [{kind: mortgages, value: 0.01}], share: [{kind: mortgages, value: 0.5}], months: TABLE}\n",
		"class extension.refinance_term_years":      "extension: {trigger: [{kind: mortgages, value: 0.01}], share: [{kind: mortgages, value: 0.5}], months: [{kind: mortgages, value: 24}], refinance_term_years: TABLE}\n",
		"class prepayment.cpr":                      "prepayment: {cpr: TABLE}\n",
		"portfolio sale_priority":                   "ratings: {scheme: letters}\ndefaults: {method: par_decrement}\nsale_priority: TABLE\n",
		"strategy bought_assets.investment_expense": strategy + "{investment_expense: TABLE}\n",
		"strategy bought_assets.defaults.rate":      strategy + "{defaults: {rate: TABLE}}\n",
		"strategy bought_assets.sale_priority":      strategy + "{sale_priority: TABLE}\n",
	}
	for kind, shape := range map[string]any{"class": assets.ClassFileShape(), "portfolio": assets.PortfolioFileShape(), "strategy": assets.StrategyFileShape()} {
		for _, key := range tableFields(shape, false) {
			if _, ok := cases[kind+" "+key]; !ok {
				t.Errorf("%s %s: a value read from a table with no case here", kind, key)
			}
		}
	}
	const byRating = "rating,value\nAAA,0.001\nAA,0.001\nA,0.001\nBBB,0.001\nBB,0.001\n"
	check := func(t *testing.T, dir string, o Options, tables ...string) {
		t.Helper()
		o.Out = t.TempDir()
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		_, roles := readInputs(t, o.Out)
		for _, f := range tables {
			wantRoles(t, roles, dir, map[string]string{f: "table"})
		}
	}
	for name, body := range cases {
		table := byRating
		switch {
		case strings.HasSuffix(name, "sale_priority"):
			table = "kind,value\nbonds,2\n"
		case strings.HasSuffix(name, "months"), strings.HasSuffix(name, "years"):
			table = "kind,value\nmortgages,24\n"
		case strings.Contains(name, "extension"), strings.HasSuffix(name, "cpr"):
			table = "kind,value\nmortgages,0.1\n"
		}
		kind, _, _ := strings.Cut(name, " ")
		file := map[string]string{"class": "bonds_class.yaml", "portfolio": "assumptions.yaml", "strategy": "tabled.yaml"}[kind]
		for _, form := range []string{"", "in a base", "a rule's own"} {
			based := form == "in a base"
			t.Run(name+" "+form, func(t *testing.T) {
				dir := poolModel(t)
				at := "tables/t.csv"
				own := strings.Replace(body, "TABLE", "{from_table: tables/t.csv}", 1)
				if form == "a rule's own" {
					own = strings.Replace(body, "TABLE", "[{kind: [bonds, mortgages], from_table: tables/t.csv}]", 1)
				}
				if based {
					at = "base/tables/t.csv"
					writeTable(t, filepath.Join(dir, "base/base.yaml"), strings.Replace(own, "core.yaml", "../core.yaml", 1))
					own = "extends: base/base.yaml\n"
				}
				writeTable(t, filepath.Join(dir, file), own)
				writeTable(t, filepath.Join(dir, at), table)
				if strings.HasSuffix(name, "sale_priority") { // the pool's and the strategy's come together
					if kind == "portfolio" {
						writeTable(t, filepath.Join(dir, "tabled.yaml"), strategy+"{sale_priority: 1}\n")
					} else {
						writeTable(t, filepath.Join(dir, "assumptions.yaml"), "ratings: {scheme: letters}\ndefaults: {method: par_decrement}\nsale_priority: 1\n")
					}
				}
				o := poolOptions(t, dir)
				if kind == "strategy" || strings.HasSuffix(name, "sale_priority") {
					proj := filepath.Join(dir, "projection.yaml")
					writeTable(t, proj, strings.Replace(mustReadFile(t, proj), "asset_strategies:\n", "asset_strategies:\n  - {name: tabled, file: tabled.yaml}\n", 1))
					o = poolOptions(t, dir)
					o.Strategy = "tabled"
				}
				check(t, dir, o, at)
			})
		}
	}
	for _, c := range []struct{ classFile, value string }{
		{", assumptions: bonds_class.yaml", "{from_table: tables/t.csv}"},
		{"", "{from_table: tables/t.csv}"},
		{", assumptions: bonds_class.yaml", "[{rating: A, from_table: tables/t.csv}, {from_base: true}]"},
		{"", "[{rating: [AAA, AA, A, BBB, BB], from_table: tables/t.csv}, {value: 0.001}]"},
	} {
		classFile := c.classFile
		t.Run("a sensitivity over a class"+classFile+" "+c.value, func(t *testing.T) {
			dir := poolModel(t)
			proj := filepath.Join(dir, "projection.yaml")
			writeTable(t, proj, strings.ReplaceAll(mustReadFile(t, proj), ", assumptions: bonds_class.yaml", classFile))
			writeTable(t, filepath.Join(dir, "sens/up.yaml"), "investment_expense: "+c.value+"\n")
			writeTable(t, filepath.Join(dir, "sens/tables/t.csv"), byRating)
			over := "all_portfolios: sens/up.yaml"
			if strings.Contains(c.value, "from_base") { // which an every-portfolio file cannot say
				over = "portfolios: {treaty_a_fw: sens/up.yaml}"
				writeTable(t, filepath.Join(dir, "sens/up.yaml"), "extends: ../assumptions.yaml\ninvestment_expense: "+c.value+"\n")
			}
			writeTable(t, filepath.Join(dir, "sensitivities.yaml"), "sensitivities:\n  - {name: up, "+over+"}\n")
			o := poolOptions(t, dir)
			o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
			check(t, dir, o, "sens/tables/t.csv")
			// The model opened by a relative path reads the same table.
			t.Chdir(dir)
			for _, p := range []*string{&o.Projection, &o.Financials, &o.Sensitivities} {
				rel, err := filepath.Rel(dir, *p)
				if err != nil {
					t.Fatal(err)
				}
				*p = rel
			}
			check(t, dir, o, "sens/tables/t.csv")
		})
	}
}

// A base's table that is only where it was once looked for, beside the file
// extending it, is an error naming both places.
func TestBaseTableOnlyBesideChild(t *testing.T) {
	dir, o := treatyModel(t, "", map[string]string{
		"reinsurance.yaml": "extends: pool/base.yaml\n",
		"pool/base.yaml":   "format_version: 2\ntreaties:\n  - {name: t1, form: coinsurance, allowance_pct_of_premium_by_policy_year: [], quota_share: {from_table: t.csv}}\n",
		"t.csv":            bySex(0.1),
	})
	err := Run(context.Background(), o)
	if want := "the file " + filepath.Join(dir, "pool/t.csv") + " cannot be found (a file of that name is at " + filepath.Join(dir, "t.csv") + ": a table is looked for next to the file that names it)"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%v, want %q", err, want)
	}
}

// Three rate tables of a reserve basis, two with the same bytes: the third
// changed to match the other is seen by the line's key.
func TestRateTablesOfTheSameBytes(t *testing.T) {
	root := copyTree(t)
	us := filepath.Join(root, "testdata/us_stat")
	table, nf := mustReadFile(t, filepath.Join(us, "ny_table_a.csv")), mustReadFile(t, filepath.Join(us, "ny_table_a_nf.csv"))
	writeTable(t, filepath.Join(us, "third.csv"), table)
	basis := mustReadFile(t, filepath.Join(us, "r1_basis.yaml"))
	writeTable(t, filepath.Join(us, "three.yaml"), strings.Replace(basis, "  ny_table_a_nf: ny_table_a_nf.csv\n", "  ny_table_a_nf: ny_table_a_nf.csv\n  third: third.csv\n", 1))
	proj := filepath.Join(root, "testdata/three_tables.yaml")
	writeTable(t, proj, "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: wl, product: whole_life, inforce: modelpoints_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_wl.yaml, reserve_method: us_stat, statutory_basis: us_stat/three.yaml}\n")
	key := func() string {
		k, _ := lcfKeyOf(t, root, "wl", func(o *Options) { o.Projection, o.Nonforfeiture, o.Financials = proj, "none", "none" }, 0)
		return string(k.Hash())
	}
	before := key()
	writeTable(t, filepath.Join(us, "third.csv"), nf)
	if key() == before {
		t.Error("a rate table changed to another's bytes: the key is the same")
	}
}

// A second edit of the same size, with the modification time left as it was,
// is seen when it comes soon after the first: a file changed within racyFile
// is hashed each time, and a segment read from one is loaded again.
func TestSameSizeEditAtOnce(t *testing.T) {
	lcfStoreAnyBuild = true
	defer func() { lcfStoreAnyBuild = false }()
	s, err := openLCFStore(t.TempDir(), io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "t.csv")
	sum := func(body string, at time.Time) string {
		t.Helper()
		writeTable(t, path, body)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		h, err := s.sum(path)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	now := time.Now()
	if sum(bySex(0.1), now) == sum(bySex(0.9), now) {
		t.Error("a same-size edit at the same time gives the first hash")
	}
	// An older file's hash is recorded: the store still saves the reading.
	old := now.Add(-time.Hour)
	if sum(bySex(0.1), old) != sum(bySex(0.9), old) {
		t.Error("a file unchanged by size and time is hashed again")
	}
}

// A table an every-product sensitivity and a line's own sensitivity name is
// in the key of what they project: an edit to it is not answered from the
// store.
func TestSensitivityTablesInKey(t *testing.T) {
	for _, over := range []string{"all_lines: up.yaml", "lines: {pn: up.yaml}"} {
		t.Run(over, func(t *testing.T) {
			dir, o := treatyModel(t, "form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []", map[string]string{
				"sensitivities.yaml": "sensitivities:\n  - {name: up, " + over + "}\n",
				"up.yaml":            "lapse: {scalar: {from_table: t.csv}}\n",
				"t.csv":              bySex(1.5),
			})
			if strings.HasPrefix(over, "lines") {
				base, err := filepath.Abs("../../testdata/liability_assumptions.yaml")
				if err != nil {
					t.Fatal(err)
				}
				writeTable(t, filepath.Join(dir, "up.yaml"), "extends: "+base+"\nlapse: {scalar: {from_table: t.csv}}\n")
			}
			o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
			st := filepath.Join(t.TempDir(), "store")
			runTables(t, o, st)
			if _, ran := runTables(t, o, st); len(ran) != 0 {
				t.Errorf("nothing changed: projected %v", ran)
			}
			writeTable(t, filepath.Join(dir, "t.csv"), bySex(0.5))
			got, ran := runTables(t, o, st)
			if len(ran) != 1 {
				t.Errorf("the sensitivity's table changed: projected %v, want the line once", ran)
			}
			plain, _ := runTables(t, o, "")
			sameTreeKeys(t, got, plain, true)
		})
	}
}

// A liability table whose name reads as a number is a file too: listed, and
// found next to a base in another folder.
func TestLiabilityTableNamedByNumber(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir, o := treatyModel(t, "form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []", map[string]string{
		"pool/base.yaml": "extends: " + td + "/liability_assumptions.yaml\nlapse: {scalar: {from_table: \"2026\"}}\n",
		"pool/2026":      bySex(1.5),
		"own.yaml":       "extends: pool/base.yaml\n",
	})
	proj := filepath.Join(dir, "projection.yaml")
	writeTable(t, proj, strings.Replace(mustReadFile(t, proj), td+"/liability_assumptions.yaml", "own.yaml", 1))
	out, _ := runTables(t, o, "")
	_, roles := readInputs(t, out)
	wantRoles(t, roles, filepath.Join(dir, "pool"), map[string]string{"2026": "table"})
}
