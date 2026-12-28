package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// absProjection writes the test projection with every path absolute, the
// line's assumptions (name: file) swapped where given.
func absProjection(t *testing.T, swap map[string]string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	body := mustReadFile(t, td+"/projection.yaml")
	for _, k := range []string{"modelpoints", "inforce/", "liability_", "fda_three", "reserves/", "reinsurance_", "interest_scenarios"} {
		body = strings.ReplaceAll(body, ": "+k, ": "+td+"/"+k)
	}
	for line, file := range swap {
		at := strings.Index(body, "- name: "+line+"\n")
		i := at + strings.Index(body[at:], "assumptions: ")
		j := i + strings.IndexByte(body[i:], '\n')
		body = body[:i] + "assumptions: " + file + body[j:]
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	os.WriteFile(p, []byte(body), 0o644)
	return withFixtureScenarios(t, p)
}

// rowsWithout is a CSV's rows with the named columns blanked.
func rowsWithout(t *testing.T, path string, cols ...string) [][]string {
	t.Helper()
	rows := readCSV(t, path)
	for _, c := range cols {
		for i, h := range rows[0] {
			if h == c {
				for _, r := range rows {
					r[i] = ""
				}
			}
		}
	}
	return rows
}

// An all-lines file is a per-line override on every line, bit for bit: a
// sensitivity with one all-lines file has the results of one giving each
// line its own override file setting the same values. A key a line's
// product does not take is left out for it, with a warning.
func TestAllLinesSensitivity(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("sens/all_lapse_up_10.yaml", "format_version: 2\nlapse:\n  scalar: 1.10\npaid_up_lapse:\n  scalar: 1.10\n")
	write("sens/all_pul.yaml", "format_version: 2\npaid_up_lapse:\n  scalar: 1.10\n")
	each := "  - name: each\n    lines:\n"
	for line, file := range map[string]string{"preneed": "liability_assumptions.yaml", "whole_life": "liability_assumptions_wl.yaml",
		"term": "liability_assumptions_term.yaml", "preneed_re": "liability_assumptions.yaml", "fda_re": "fda_three_scenarios.yaml"} {
		body := "extends: " + td + "/" + file + "\nlapse:\n  scalar: 1.10\n"
		if line != "fda_re" {
			body += "paid_up_lapse:\n  scalar: 1.10\n"
		}
		write("sens/"+line+".yaml", body)
		each += "      " + line + ": sens/" + line + ".yaml\n"
	}
	write("sens/wl_own.yaml", "extends: "+td+"/liability_assumptions_wl.yaml\nlapse:\n  scalar: 0.80\n")
	write("sens/wl_alone.yaml", "extends: "+td+"/liability_assumptions_wl.yaml\nlapse:\n  scalar: 0.80\npaid_up_lapse:\n  scalar: 1.10\n")
	sens := write("sensitivities.yaml", "sensitivities:\n  - name: all\n    all_lines: sens/all_lapse_up_10.yaml\n"+each+
		"  - name: pul\n    all_lines: sens/all_pul.yaml\n"+
		"  - name: own\n    all_lines: sens/all_lapse_up_10.yaml\n    lines:\n      whole_life: sens/wl_own.yaml\n"+
		"  - name: alone\n    lines:\n      whole_life: sens/wl_alone.yaml\n")
	o := sensOptions(t)
	o.Projection, o.Sensitivities, o.LoadReport = withFixtureScenarios(t, absProjection(t, nil)), sens, true
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	lines := []string{"preneed", "whole_life", "term", "preneed_re", "fda_re"}
	out := func(parts ...string) string { return filepath.Join(append([]string{o.Out}, parts...)...) }
	for _, l := range lines {
		for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
			sameFile(t, out("sensitivities/each", l, f), out("sensitivities/all", l, f))
		}
	}
	for _, f := range []string{"aggregate_cashflows.csv", "income_statement_annual.csv", "balance_sheet_annual.csv"} {
		sameFile(t, out("sensitivities/each", f), out("sensitivities/all", f))
	}
	// The bases differ in name (each line's own +all), files and hash only.
	ignore := []string{"basis_name", "basis_sha256", "basis_sources", "basis_format_version"}
	if x, y := rowsWithout(t, out("sensitivities/each/aggregate_summary.csv"), ignore...), rowsWithout(t, out("sensitivities/all/aggregate_summary.csv"), ignore...); !reflect.DeepEqual(x, y) {
		for i := range x {
			if !reflect.DeepEqual(x[i], y[i]) {
				t.Errorf("aggregate_summary.csv differs beyond the basis\n%v\n%v\n%v", x[0], x[i], y[i])
			}
		}
	}
	if !strings.Contains(mustReadFile(t, out("sensitivities/all/aggregate_summary.csv")), "+all") {
		t.Error("the lines' basis names should end +all")
	}

	// The FDA takes no paid-up surrenders: pul leaves its key the base's
	// (VB01_3a), so it reuses the base's results (written into its folder
	// from the base's result, VB01_11a, with the load report's "not
	// applied" row) and the log says so.
	sameFile(t, out("fda_re/aggregate_cashflows.csv"), out("sensitivities/pul/fda_re/aggregate_cashflows.csv"))
	if r := mustReadFile(t, out("sensitivities/pul/fda_re/load_report.csv")); !strings.Contains(r, "warning,sensitivity,pul: not applied to fda_re (it does not take paid_up_lapse)") {
		t.Errorf("fda_re load report:\n%s", r)
	}
	for _, want := range []string{"pul: not applied to fda_re (it does not take paid_up_lapse)", "line        fda_re  reused\n", "line        whole_life  projected (overlay changed)\n"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log should say %q:\n%s", want, log.String())
		}
	}

	// A line's own override wins over the all-lines file: own's whole life is
	// its override over the all-lines file (lapse 0.80, paid-up 1.10).
	for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
		sameFile(t, out("sensitivities/alone/whole_life", f), out("sensitivities/own/whole_life", f))
	}

	sum := readCSV(t, out("sensitivity_summary.csv"))
	n := 0
	for _, r := range sum[1:] {
		if r[0] == "all" {
			n++
			if r[3] != "Y" {
				t.Errorf("all should re-project %s", r[2])
			}
		}
	}
	if n != len(lines)+1 {
		t.Errorf("%d rows for all, want one per line and ALL", n)
	}
}

// A non-neutral value of a line's own the all-lines file replaces is said,
// in the run log and by AllLinesEffects; a relative table path in the file
// is relative to it.
func TestAllLinesReplaced(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	term := filepath.Join(dir, "term_base.yaml")
	os.WriteFile(term, []byte("extends: "+td+"/liability_assumptions_term.yaml\nlapse:\n  scalar: 1.20\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	// The preneed table, by a path relative to the all-lines file's folder.
	rel, _ := filepath.Rel(filepath.Join(dir, "sens"), filepath.Join(td, "tables/2015_preneed_basic_male_alb.csv"))
	os.WriteFile(filepath.Join(dir, "sens/all.yaml"), []byte("lapse:\n  scalar: 1.10\nmortality:\n  scalar: 1.00\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens/table.yaml"), []byte("mortality:\n  table: "+rel+"\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens.yaml"), []byte("sensitivities:\n  - name: lapse_up_10\n    all_lines: sens/all.yaml\n  - name: table\n    all_lines: sens/table.yaml\n"), 0o644)
	o := sensOptions(t)
	o.Projection, o.Sensitivities = withFixtureScenarios(t, absProjection(t, map[string]string{"term": term})), filepath.Join(dir, "sens.yaml")
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	want := "lapse_up_10: term's lapse.scalar was 1.20 in its assumptions; this sensitivity sets 1.10"
	if !strings.Contains(log.String(), want) {
		t.Errorf("the log should say %q:\n%s", want, log.String())
	}
	if strings.Contains(log.String(), "preneed's mortality.scalar") || strings.Contains(log.String(), "preneed's lapse.scalar") {
		t.Errorf("only a non-neutral value is said to be replaced:\n%s", log.String())
	}
	if _, err := os.Stat(filepath.Join(o.Out, "sensitivities/table/preneed/aggregate_cashflows.csv")); err != nil {
		t.Errorf("the table sensitivity should run: %v", err)
	}

	effects, err := AllLinesEffects(filepath.Join(dir, "sens/all.yaml"), []projection.Line{
		{Name: "term", Product: projection.ProductTerm, Assumptions: term},
		{Name: "annuity", Product: projection.ProductSPIA, Assumptions: td + "/liability_assumptions_spia.yaml"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Term's mortality scalar varies by issue age.
	if got := effects[0].Replaced; !reflect.DeepEqual(got, []ReplacedValue{{Key: "lapse.scalar", Was: "1.20", Sets: "1.10"}, {Key: "mortality.scalar", Was: "varying by policy", Sets: "1.00"}}) {
		t.Errorf("term replaced %v", got)
	}
	if got := effects[1].NotApplied; !reflect.DeepEqual(got, []string{"lapse"}) {
		t.Errorf("spia not applied %v", got)
	}
}

// An all-lines file names no base and no basis, has only liability
// assumption keys, and each is taken by some line of the run.
func TestAllLinesErrors(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	for _, c := range []struct{ file, want string }{
		{"extends: " + td + "/liability_assumptions.yaml\nlapse:\n  scalar: 1.1\n", "extends is not allowed in an all-lines file"},
		{"basis_name: x\nlapse:\n  scalar: 1.1\n", "basis_name is not allowed in an all-lines file"},
		{"bogus: 1\n", "bogus"},
		{"lapse:\n  scalar: [{sex: female, value: 1.1}, {from_base: true}]\n", "from_base is not allowed in an all-lines file"},
		{"universal_life:\n  coi:\n    scalar: 1.1\n", "no line in this run takes universal_life.coi.scalar"},
	} {
		os.WriteFile(filepath.Join(dir, "all.yaml"), []byte(c.file), 0o644)
		p := filepath.Join(dir, "sens.yaml")
		os.WriteFile(p, []byte("sensitivities:\n  - name: a\n    all_lines: all.yaml\n"), 0o644)
		o := sensOptions(t)
		o.Sensitivities = p
		if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v, want %q\n%s", err, c.want, c.file)
		}
	}
}

// An all-lines operator scales each line's own value: lapse.scalar
// {times: 1.1} over a line whose own scalar is 1.20 (term) and lines that
// leave it at its default 1 gives each line's results on its own scalar ×
// 1.1, bit for bit as an override setting that number. The summary's labels
// are those of any all-lines sensitivity; the run log says what each
// operator resolved to.
func TestAllLinesOperator(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	term := write("term_base.yaml", "extends: "+td+"/liability_assumptions_term.yaml\nlapse:\n  scalar: 1.20\n")
	write("sens/all_lapse_x.yaml", "format_version: 2\nlapse:\n  scalar: {times: 1.1}\n")
	own, times := 1.2, 1.1
	each := "  - name: each\n    lines:\n"
	for line, file := range map[string]string{"preneed": td + "/liability_assumptions.yaml", "whole_life": td + "/liability_assumptions_wl.yaml",
		"term": term, "preneed_re": td + "/liability_assumptions.yaml", "fda_re": td + "/fda_three_scenarios.yaml"} {
		scalar := "1.1"
		if line == "term" {
			scalar = yamlx.FormatNumber(own * times)
		}
		write("sens/"+line+".yaml", "extends: "+file+"\nlapse:\n  scalar: "+scalar+"\n")
		each += "      " + line + ": sens/" + line + ".yaml\n"
	}
	sens := write("sensitivities.yaml", "sensitivities:\n  - name: ops\n    all_lines: sens/all_lapse_x.yaml\n"+each)
	o := sensOptions(t)
	o.Projection, o.Sensitivities = withFixtureScenarios(t, absProjection(t, map[string]string{"term": term})), sens
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	out := func(parts ...string) string { return filepath.Join(append([]string{o.Out}, parts...)...) }
	for _, l := range []string{"preneed", "whole_life", "term", "preneed_re", "fda_re"} {
		for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
			sameFile(t, out("sensitivities/each", l, f), out("sensitivities/ops", l, f))
		}
	}
	for _, want := range []string{
		"operators   term  lapse.scalar 1.20 × 1.1 = " + yamlx.FormatNumber(own*times),
		"operators   preneed  lapse.scalar 1 × 1.1 = 1.1 (the default; the base does not set it)",
		"ops: term's lapse.scalar was 1.20 in its assumptions; this sensitivity makes it " + yamlx.FormatNumber(own*times),
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log should say %q:\n%s", want, log.String())
		}
	}
	sum := readCSV(t, out("sensitivity_summary.csv"))
	if !reflect.DeepEqual(sum[0][:6], []string{"sensitivity", "scenario", "line", "reprojected", "extends_line_base", "basis_name"}) {
		t.Errorf("summary header %v", sum[0][:6])
	}
	for _, r := range sum[1:] {
		if r[0] == "ops" && r[2] == "term" && (r[3] != "Y" || r[4] != "" || !strings.HasSuffix(r[5], "+ops")) {
			t.Errorf("ops term row labels %v", r[:6])
		}
	}

	effects, err := AllLinesEffects(filepath.Join(dir, "sens/all_lapse_x.yaml"), []projection.Line{
		{Name: "term", Product: projection.ProductTerm, Assumptions: term},
		{Name: "preneed", Product: projection.ProductPreneed, Assumptions: td + "/liability_assumptions.yaml"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := effects[0].Replaced; len(got) != 1 || got[0].Was != "1.20" || got[0].Op != "× 1.1" || got[0].Result != yamlx.FormatNumber(own*times) {
		t.Errorf("term %+v", got)
	}
	if got := effects[1].Replaced; len(got) != 1 || got[0].Was != "its default" || got[0].Result != "its default × 1.1" {
		t.Errorf("preneed %+v", got)
	}
}

// allLinesStopsModel is a model of a UL, an FDA and an ISWL product in two
// entities, and the options of a run of it.
func allLinesStopsModel(t *testing.T, sens string) (dir string, o Options) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir = t.TempDir()
	line := func(name, product, inforce string) string {
		return "  - {name: " + name + ", product: " + product + ", inforce: " + inforce + ", inforce_layout: " + td + "/inforce/actuarigo_standard.yaml, assumptions: " + td + "/liability_assumptions_" + product + ".yaml}\n"
	}
	for name, text := range map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" +
			"structure: {entities: entities.yaml, blocks: blocks.yaml}\nlines_of_business:\n" +
			line("ul", "ul", td+"/modelpoints_ul.csv") + line("fda", "fda", td+"/modelpoints_fda.csv") +
			line("iswl", "iswl", td+"/modelpoints_iswl.csv") + line("ul_new", "ul", "not_yet.csv"),
		"entities.yaml": "format_version: 1\nentities:\n  - {name: annuities}\n  - {name: life}\n",
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: one, entity: annuities, fungibility: pooled, lines: [fda, ul_new]}\n" +
			"  - {name: two, entity: life, fungibility: pooled, lines: [ul, iswl]}\n",
		"sensitivities.yaml": sens,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o = Options{Projection: withFixtureScenarios(t, filepath.Join(dir, "projection.yaml")), Sensitivities: filepath.Join(dir, "sensitivities.yaml"), Nonforfeiture: "none", Financials: "none"}
	if _, err := projection.LoadSettings(o.Projection); err != nil {
		t.Fatal(err)
	}
	return dir, o
}

// An every-product file stops the run only over the products and in the
// sensitivities the run loads, and each reason says whether the keys asked
// about bring it.
func TestAllLinesStops(t *testing.T) {
	const (
		onPremium = "commissions:\n  items:\n    - {name: Sales, charged_on: premium, rate_by_policy_year: [0.05]}\n"
		noFloor   = "interest_sensitive_whole_life:\n  accumulation_rate:\n    - {value: {stub: {rate: 0.045}, renewal: {rate: 0.04}}}\n"
		withFloor = "interest_sensitive_whole_life:\n  accumulation_rate:\n    - {value: {stub: {rate: 0.045}, renewal: {rate: 0.04}, floor: 0.015}}\n"
		one       = "sensitivities:\n  - {name: a, all_lines: all.yaml}\n"
	)
	keys := []string{"interest_sensitive_whole_life.accumulation_rate", "interest_sensitive_whole_life.guaranteed_rate"}
	td, _ := filepath.Abs("../../testdata")
	for _, c := range []struct {
		name, file, sens string
		set              func(*Options)
		want             string // "line keys|rest", in order
	}{
		{"every product", onPremium, one, nil, "ul rest, ul_new rest"},
		{"only the FDA run", onPremium, one, func(o *Options) { o.Lines = "fda" }, ""},
		{"an entity, its product with no in-force file left out", onPremium, one, func(o *Options) { o.Select = &StructureSelection{Entities: "annuities"} }, ""},
		{"the other entity", onPremium, one, func(o *Options) { o.Select = &StructureSelection{Entities: "life"} }, "ul rest"},
		{"a sensitivity the run leaves out", onPremium, one + "  - {name: b, all_lines: other.yaml}\n", func(o *Options) { o.SensitivitiesRun = []string{"b"} }, ""},
		{"the sensitivity it runs", onPremium, one + "  - {name: b, all_lines: other.yaml}\n", func(o *Options) { o.SensitivitiesRun = []string{"a"}; o.Lines = "ul" }, "ul rest"},
		{"a key no line run takes", noFloor + "lapse: {scalar: 1.1}\n", one, func(o *Options) { o.Lines = "fda" }, "none takes interest_sensitive_whole_life.accumulation_rate"},
		{"no sensitivities", noFloor, one, func(o *Options) { o.Sensitivities = "" }, ""},
		{"no guaranteed minimum", noFloor, one, nil, "iswl keys"},
		{"the minimum given", withFloor, one, nil, ""},
		{"both, on their own products", noFloor + onPremium, one, func(o *Options) { o.Lines = "ul,iswl" }, "ul rest, iswl keys"},
		{"another key alone", "interest_sensitive_whole_life:\n  increase: nope\n", one, nil, "iswl rest"},
		{"the line's own override mends it", noFloor, "sensitivities:\n  - {name: a, all_lines: all.yaml, lines: {iswl: mends.yaml}}\n", nil, ""},
		{"an override that does not load without the file", noFloor, "sensitivities:\n  - {name: a, all_lines: all.yaml, lines: {iswl: broken.yaml}}\n", nil, ""},
		{"a table not there yet, the page's to show", "mortality:\n  table: not_there.csv\n", one, nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, o := allLinesStopsModel(t, "format_version: 2\n"+c.sens)
			for name, text := range map[string]string{
				"all.yaml": c.file, "other.yaml": "format_version: 2\n",
				"mends.yaml":  "extends: " + td + "/liability_assumptions_iswl.yaml\ninterest_sensitive_whole_life:\n  increase: credited_to_fund\n",
				"broken.yaml": "extends: " + td + "/liability_assumptions_iswl.yaml\ninterest_sensitive_whole_life:\n  guaranteed_rate: 0.5\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.set != nil {
				c.set(&o)
			}
			file := filepath.Join(dir, "all.yaml")
			var got []string
			stops, err := AllLinesStops(o, file, file, keys)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range stops {
				if x.Untaken != "" {
					got = append(got, "none takes "+x.Untaken)
					continue
				}
				got = append(got, x.Line+map[bool]string{true: " keys", false: " rest"}[x.FromKeys])
			}
			if s := strings.Join(got, ", "); s != c.want {
				t.Errorf("got %q, want %q (%v)", s, c.want, stops)
			}
		})
	}
}

// What AllLinesStops says of a crediting change is what the run's own check
// says (Check, on the same options): the statements a line is credited on,
// the run's and the sensitivity's own, its treaties and its bases count, not
// its assumptions alone (ACT-171).
func TestAllLinesStopsAsTheRun(t *testing.T) {
	fda := func(renewal string) string {
		return "account_value:\n  crediting:\n    - {value: {stub: {rate: 0.04}, renewal: " + renewal + "}}\n"
	}
	const (
		gross = "{earned_rate: {income: gross}}"
		net   = "{earned_rate: {income: net}}"
	)
	for _, c := range []struct {
		name, file, financials, own string // own: the sensitivity's financials
		want                        string // "" for none, else in the one reason, which the crediting brings
	}{
		{"a given rate", fda("{rate: 0.04}"), "none", "", ""},
		{"earned, gross, on a fixed rate", fda(gross), "nier.yaml", "", "crediting earned_rate income gross"},
		{"earned, net, on a fixed rate", fda(net), "nier.yaml", "", ""},
		{"earned, no statements", fda(net), "none", "", "choose financial statements"},
		{"earned, on the sensitivity's own statements", fda(net), "none", "nier.yaml", ""},
		{"earned, gross, on the sensitivity's own fixed rate", fda(gross), "none", "nier.yaml", "crediting earned_rate income gross"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sens := "format_version: 2\nsensitivities:\n  - {name: a, all_lines: all.yaml"
			if c.own != "" {
				sens += ", financials: " + c.own
			}
			dir, o := allLinesStopsModel(t, sens+"}\n")
			for name, text := range map[string]string{"all.yaml": c.file, "nier.yaml": "format_version: 3\ninvestment_income: nier\nnier: 0.05\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			o.Lines = "fda"
			if o.Financials = c.financials; c.financials != "none" {
				o.Financials = filepath.Join(dir, c.financials)
			}
			file := filepath.Join(dir, "all.yaml")
			got, err := AllLinesStops(o, file, file, []string{"account_value.crediting"})
			if err != nil {
				t.Fatal(err)
			}
			run := Check(o)
			if c.want == "" {
				if len(got) > 0 || run != nil {
					t.Errorf("stops %v, the run's check %v, want neither", got, run)
				}
				return
			}
			if len(got) != 1 || !got[0].FromKeys || !strings.Contains(got[0].Err.Error(), c.want) {
				t.Errorf("stops %v, want the crediting's %q", got, c.want)
			}
			if run == nil || !strings.Contains(run.Error(), c.want) {
				t.Errorf("the run's check says %v, want %q", run, c.want)
			}
		})
	}
}

// Where a setting the lines are set up on does not load, the check says so
// rather than pass, and still says a key no line takes.
func TestAllLinesStopsUnchecked(t *testing.T) {
	for _, c := range []struct {
		name, sens string
		set        func(*Options)
		want       string
	}{
		{"the run's statements", "", func(o *Options) { o.Financials = "gone.yaml" }, "gone.yaml"},
		{"the run's nonforfeiture basis", "", func(o *Options) { o.Nonforfeiture = "gone.yaml" }, "gone.yaml"},
		{"the sensitivity's own statements", ", financials: gone.yaml", func(*Options) {}, "gone.yaml"},
		{"statements naming another projection's product", "", func(o *Options) { o.Financials = "by_line.yaml" }, "nier_by_line names other"},
		{"statements on the portfolios of a model with none", "", func(o *Options) { o.Financials = "pool.yaml" }, "selects no portfolios"},
		{"the sensitivity's, on them", ", financials: pool.yaml", func(*Options) {}, "selects no portfolios"},
		{"a portfolio the model does not have", "", func(o *Options) { o.Portfolios = "gone" }, "gone"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, o := allLinesStopsModel(t, "format_version: 2\nsensitivities:\n  - {name: a, all_lines: all.yaml"+c.sens+"}\n")
			file := filepath.Join(dir, "all.yaml")
			if err := os.WriteFile(file, []byte("interest_sensitive_whole_life:\n  increase: nope\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			for name, text := range map[string]string{
				"by_line.yaml": "format_version: 3\ninvestment_income: nier\nnier: 0.05\nnier_by_line: {other: 0.04}\n",
				"pool.yaml":    "format_version: 3\ninvestment_income: asset_portfolio\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			o.Lines = "fda"
			c.set(&o)
			for _, f := range []string{"by_line.yaml", "pool.yaml"} {
				if o.Financials == f {
					o.Financials = filepath.Join(dir, f)
				}
			}
			got, err := AllLinesStops(o, file, file, nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want %q", err, c.want)
			}
			if run := Check(o); run == nil || !strings.Contains(run.Error(), c.want) {
				t.Errorf("the run's check says %v, want %q", run, c.want)
			}
			if len(got) != 1 || got[0].Untaken != "interest_sensitive_whole_life.increase" {
				t.Errorf("stops %v, want the key no line takes, once", got)
			}
		})
	}
}

// A product the projection's statements refuse without the file is passed
// over: the run stops on that, whatever the file changes.
func TestAllLinesStopsAlreadyRefused(t *testing.T) {
	dir, o := allLinesStopsModel(t, "format_version: 2\nsensitivities:\n  - {name: a, all_lines: all.yaml}\n")
	td, _ := filepath.Abs("../../testdata")
	earned := func(guarantee int) string {
		return fmt.Sprintf("account_value:\n  crediting:\n    - {value: {guarantee_months: %d, stub: {rate: 0.04}, renewal: {earned_rate: {income: gross}}}}\n", guarantee)
	}
	model, err := os.ReadFile(o.Projection)
	if err != nil {
		t.Fatal(err)
	}
	own := strings.Replace(string(model), td+"/liability_assumptions_fda.yaml", "fda_gross.yaml", 1)
	if own == string(model) {
		t.Fatal("the model does not name the FDA's assumptions")
	}
	for name, text := range map[string]string{
		"fda_gross.yaml": "extends: " + td + "/liability_assumptions_fda.yaml\n" + earned(12),
		"nier.yaml":      "format_version: 3\ninvestment_income: nier\nnier: 0.05\n",
		"all.yaml":       earned(24),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "all.yaml")
	o.Lines, o.Financials = "fda", filepath.Join(dir, "nier.yaml")
	keys := []string{"account_value.crediting"}
	if got, err := AllLinesStops(o, file, file, keys); err != nil || len(got) != 1 {
		t.Fatalf("on a product that runs: %v, %v, want one stop", got, err)
	}
	if err := os.WriteFile(o.Projection, []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := AllLinesStops(o, file, file, keys); err != nil || len(got) > 0 {
		t.Errorf("on one refused already: %v, %v, want neither", got, err)
	}
	if run := Check(o); run == nil || !strings.Contains(run.Error(), "income gross") {
		t.Errorf("the run's check says %v, want the refusal", run)
	}
}
