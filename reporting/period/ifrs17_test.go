package period

import (
	"context"
	"encoding/csv"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// ifrs17Fixture is the IFRS 17 fixture's model (sub "" the mixed model,
// "payout" the payout case, D1) in a temporary tree, its valuation and its
// folder.
func ifrs17Fixture(t *testing.T, sub string) (Model, reporting.Setup, string) {
	t.Helper()
	dir := filepath.Join(reportingFixture(t, "ifrs17"), sub)
	model := Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}
	return model, ifrs17Setup(t, model), dir
}

// ifrs17Setup loads the model's valuation as its files now read.
func ifrs17Setup(t *testing.T, model Model) reporting.Setup {
	t.Helper()
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	return setup
}

// ifrs17Close runs the model's first close (2026-01-31).
func ifrs17Close(t *testing.T, model Model) (*Folder, *Period, *RunResult) {
	t.Helper()
	f := open(t, ifrs17Setup(t, model), model)
	p, err := f.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return f, p, run
}

// ifrs17Requirements is a close's requirements.yaml.
func ifrs17Requirements(t *testing.T, p *Period) requirementsFile {
	t.Helper()
	var rf requirementsFile
	if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(p.Dir, RequirementsFile))), &rf); err != nil {
		t.Fatal(err)
	}
	return rf
}

// inforceFacts are an in-force file's record count, first and last issue
// dates and the sum of a column (the hand count, IF1a §5).
func inforceFacts(t *testing.T, path, sumColumn string) (n int, from, to string, sum float64) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	issue, col := slices.Index(rows[0], "issue_date"), slices.Index(rows[0], sumColumn)
	if issue < 0 {
		t.Fatalf("%s: no issue_date column in %v", path, rows[0])
	}
	for _, r := range rows[1:] {
		n++
		if from == "" || r[issue] < from {
			from = r[issue]
		}
		if r[issue] > to {
			to = r[issue]
		}
		if col >= 0 {
			v, err := yamlx.ParseFinite(r[col])
			if err != nil {
				t.Fatal(err)
			}
			sum += v
		}
	}
	return n, from, to, sum
}

// The IFRS 17 built-in runs on the payout case and on the mixed model:
// each close runs with nothing open, lists each in-scope line's records as
// not valued (said, never waited for), signs, verifies, re-opens and runs
// again (IF1a test 1).
func TestIFRS17BuiltIn(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		sub   string
		lines map[string]string // line: its in-force file
	}{
		{"payout", map[string]string{"spia": "inforce/spia.csv"}},
		{"", map[string]string{"term": "inforce/term.csv", "wl": "inforce/wl.csv", "spia": "inforce/spia.csv", "term_coins": "inforce/term_coins.csv"}},
	} {
		t.Run("fixture "+tc.sub, func(t *testing.T) {
			model, _, dir := ifrs17Fixture(t, tc.sub)
			f, p, run := ifrs17Close(t, model)
			if len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("open %v failed %v", run.Open, run.Failed)
			}
			// Every in-scope record is valued (IF2b): none is listed as not
			// valued, each group's fulfillment cash flows are computed (IF2a)
			// and the entity's are their sum.
			rf := ifrs17Requirements(t, p)
			for _, r := range rf.Records {
				for _, nv := range r.NotValued {
					if r.Basis == "ifrs17" && nv.Count > 0 {
						t.Errorf("records not valued: %+v", r)
					}
				}
			}
			for line := range tc.lines {
				if slices.ContainsFunc(rf.Information, func(s string) bool { return strings.Contains(s, "records of "+line) }) {
					t.Errorf("information lists records of %s: %q", line, rf.Information)
				}
			}
			entity := map[string]string{"payout": "payout_co", "": "ifrs_co"}[tc.sub]
			var units []string
			for _, u := range ifrs17GroupsOf(t, p) {
				if !slices.Contains(units, u) {
					units = append(units, u)
				}
			}
			if len(units) == 0 {
				t.Fatal("no groups")
			}
			sum := 0.0
			for _, u := range units {
				v := scalar(t, p.Dir, "ifrs17/fcf_current/unit="+u)
				if v == 0 {
					t.Errorf("group %s: fulfillment cash flows 0", u)
				}
				sum += v
			}
			if got := scalar(t, p.Dir, "ifrs17/fcf_current_entity/entity="+entity); math.Abs(got-sum) > 1e-6*math.Max(1, math.Abs(sum)) {
				t.Errorf("entity %s: %.2f, its groups' %.2f", entity, got, sum)
			}
			if !slices.ContainsFunc(rf.Information, func(s string) bool { return strings.Contains(s, yamlx.UnvettedNote) }) &&
				!strings.Contains(readText(t, filepath.Join(p.Dir, "run_log.txt")), yamlx.UnvettedNote) {
				t.Errorf("the close does not carry the unvetted note")
			}
			if tc.sub == "payout" {
				// The hand count (D1): 36 annuities issued during January
				// 2026, their single premiums the January actuals' premiums.
				n, from, to, premiums := inforceFacts(t, filepath.Join(dir, "inforce/spia.csv"), "premiums_paid")
				_, _, _, actual := ifrs17Actuals(t, filepath.Join(dir, "actuals/2026-01-31.csv"), "premiums")
				if n != 36 || from != "2026-01-02" || to != "2026-01-29" || fmt.Sprintf("%.2f", premiums) != "3107520.00" || fmt.Sprintf("%.2f", actual) != "3107520.00" {
					t.Errorf("the payout case's hand count: %d records %s to %s, premiums %.2f, actuals %.2f", n, from, to, premiums, actual)
				}
			}
			if err := p.Sign("tester"); err != nil {
				t.Fatal(err)
			}
			if v, err := f.Verify(ctx, "2026-01-31"); err != nil || len(v.Differ) > 0 {
				t.Fatalf("verify: %+v %v", v, err)
			}
			again, err := f.Reopen("2026-01-31", "a test re-opening")
			if err != nil {
				t.Fatal(err)
			}
			rerun, err := again.Run(ctx)
			if err != nil || len(rerun.Open) > 0 || len(rerun.Failed) > 0 {
				t.Fatalf("re-run: %+v %v", rerun, err)
			}
			if err := again.Sign("tester"); err != nil {
				t.Fatal(err)
			}
			if v, err := f.Verify(ctx, "2026-01-31"); err != nil || len(v.Differ) > 0 {
				t.Fatalf("verify after re-opening: %+v %v", v, err)
			}
		})
	}
}

// ifrs17Actuals is an actuals file's rows of item: their count and total
// (the file IF1c reads; line,cohort,item,amount).
func ifrs17Actuals(t *testing.T, path, item string) (n int, line, group string, sum float64) {
	t.Helper()
	raw := readText(t, path)
	var body []string
	for _, l := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(l, "#") && strings.TrimSpace(l) != "" {
			body = append(body, l)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows[1:] {
		if r[2] == item {
			v, err := yamlx.ParseFinite(r[3])
			if err != nil {
				t.Fatal(err)
			}
			n, line, group, sum = n+1, r[0], r[1], sum+v
		}
	}
	return n, line, group, sum
}

// A blank current discount curve is a requirement naming the setting, and
// sign-off waits for it (IF1a test 2; the GUI's words for it:
// TestIFRS17NoCurveWords in internal/gui).
func TestIFRS17NoCurve(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "payout")
	file := filepath.Join(dir, "valuations/ifrs17.yaml")
	write(t, file, strings.Replace(readText(t, file), "current_curve: ifrs_rf", "current_curve: ~", 1))
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) == 0 {
		t.Fatal("a blank current curve leaves nothing open")
	}
	rf := ifrs17Requirements(t, p)
	found := false
	for _, e := range rf.Entries {
		found = found || e.Category == "open" && e.Kind == "setting" && e.Ref == "current_curve"
	}
	if !found {
		t.Errorf("no open requirement names current_curve: %+v", rf.Entries)
	}
	if err := p.Sign("tester"); err == nil {
		t.Fatal("signed with no current curve")
	}
}

// A line marked out of scope is in no step's scope: its records are not
// in the requirements, and the close says so once (IF1a test 3).
func TestIFRS17OutOfScope(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	file := filepath.Join(dir, "valuations/ifrs17.yaml")
	write(t, file, readText(t, file)+"    spia: {in_scope: false}\n")
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	rf := ifrs17Requirements(t, p)
	said := 0
	for _, s := range rf.Information {
		if s == compile.IFRS17OutOfScopeText("spia") || strings.HasSuffix(s, ": "+compile.IFRS17OutOfScopeText("spia")) {
			said++
		}
		if strings.Contains(s, "records of spia") {
			t.Errorf("the SPIA's records are listed: %q", s)
		}
	}
	if said != 1 {
		t.Errorf("out of scope said %d times: %q", said, rf.Information)
	}
	for _, e := range rf.Entries {
		if strings.Contains(e.Text, "records of spia") {
			t.Errorf("an entry lists the SPIA's records: %+v", e)
		}
	}
	n := 0
	for _, r := range rf.Records {
		for _, nv := range r.NotValued {
			n += nv.Count
		}
	}
	if n != 0 {
		t.Errorf("%d records not valued, want 0 (term, wl and term_coins valued, spia out of scope)", n)
	}
	if _, projected := run.Report.Node("lcf/spia/scenario=0"); projected {
		t.Errorf("the SPIA out of scope is projected")
	}
}

// ifrs17FullKey gives every key of the ifrs17: key (IF1a §3).
const ifrs17FullKey = `ifrs17:
  lines:
    term: {in_scope: true, coverage_units: policies, investment_component: none, illiquidity_premium: 0.004, finance_income: oci, onerous_ra_load: 0.05}
    spia: {in_scope: false}
    wl: {}
  blocks:
    general: {cohorts_by: whole_block}
  groups:
    no_significant_risk_margin: 0.10
  opening: given
`

// Every key of the ifrs17: key and every setting of the basis round-trips
// through the loader and the setup readback with its blank; an unknown
// key, choice or line is an error naming it (IF1a test 4).
func TestValuationIFRS17Keys(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	file := filepath.Join(dir, "valuations/ifrs17.yaml")
	base := readText(t, file)
	base = base[:strings.Index(base, "ifrs17:\n")]
	write(t, file, base+ifrs17FullKey)
	setup := ifrs17Setup(t, model)
	k := setup.IFRS17
	term := k.Line("term")
	if term.OutOfScope || term.CoverageUnits != "policies" || term.InvestmentComponent != "none" ||
		term.IlliquidityPremium != 0.004 || term.FinanceIncome != "oci" || term.OnerousRALoad == nil || *term.OnerousRALoad != 0.05 {
		t.Errorf("term: %+v", term)
	}
	if !k.Line("spia").OutOfScope || !slices.Equal(k.OutOfScope(), []string{"spia"}) {
		t.Errorf("spia out of scope: %+v %v", k.Line("spia"), k.OutOfScope())
	}
	if k.CohortsBy("general") != reporting.IFRS17WholeBlock || k.CohortsBy("deal_t") != reporting.IFRS17CohortsByBlank {
		t.Errorf("blocks: %+v", k.Blocks)
	}
	if k.NoSignificantRiskMargin == nil || *k.NoSignificantRiskMargin != 0.10 || k.Opening != "given" {
		t.Errorf("groups and opening: %+v", k)
	}
	// Blanks: a line given nothing, a line not given, no key at all.
	blank := reporting.IFRS17Line{FinanceIncome: reporting.IFRS17FinanceIncomeBlank}
	if k.Line("wl") != blank || k.Line("term_coins") != blank {
		t.Errorf("blank lines: %+v %+v", k.Line("wl"), k.Line("term_coins"))
	}
	write(t, file, base)
	if none := ifrs17Setup(t, model).IFRS17; len(none.Lines) != 0 || none.NoSignificantRiskMargin != nil || none.Opening != reporting.IFRS17OpeningBlank {
		t.Errorf("no key: %+v", none)
	}
	// The blanks' text, declared on the loader's fields.
	for _, field := range []string{"in_scope", "coverage_units", "investment_component", "illiquidity_premium", "finance_income", "onerous_ra_load"} {
		f, ok := reflect.TypeOf(reporting.IFRS17LineShape()).FieldByNameFunc(func(n string) bool {
			sf, _ := reflect.TypeOf(reporting.IFRS17LineShape()).FieldByName(n)
			return strings.Split(sf.Tag.Get("yaml"), ",")[0] == field
		})
		if !ok || yamlx.BlankOf(f).Value == "" {
			t.Errorf("lines.%s declares no blank", field)
		}
	}
	// Errors name what is wrong.
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, want string }{
		{"ifrs17:\n  lines:\n    term: {flavor: red}\n", "flavor"},
		{"ifrs17:\n  lines:\n    term: {coverage_units: face}\n", `coverage_units: "face"`},
		{"ifrs17:\n  lines:\n    term: {finance_income: equity}\n", `finance_income: "equity"`},
		{"ifrs17:\n  lines:\n    term: {investment_component: surrender}\n", `investment_component: "surrender"`},
		{"ifrs17:\n  opening: restated\n", `opening: "restated"`},
		{"ifrs17:\n  groups: {margin: 0.1}\n", "margin"},
		{"ifrs17:\n  portfolios: {}\n", "portfolios"},
		{"ifrs17:\n  lines:\n    term: {portfolio: protection}\n", "portfolio"},
		{"ifrs17:\n  blocks:\n    general: {cohorts_by: line}\n", `cohorts_by: "line"`},
		{"ifrs17:\n  blocks:\n    general: {portfolio: x}\n", "portfolio"},
	} {
		write(t, file, base+tc.key)
		if _, err := LoadValuation(settings, ""); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want an error naming %s", tc.key, err, tc.want)
		}
	}
	// A line the model does not have: an error at the compile, naming it.
	write(t, file, base+"ifrs17:\n  lines:\n    nosuch: {in_scope: true}\n")
	f := open(t, ifrs17Setup(t, model), model)
	_, newErr := f.New(model, "2026-01-31", "")
	if newErr == nil {
		p, err := f.Get("2026-01-31")
		if err != nil {
			t.Fatal(err)
		}
		_, newErr = p.Run(context.Background())
	}
	if newErr == nil || !strings.Contains(newErr.Error(), compile.IFRS17UnknownProductText("nosuch")) {
		t.Errorf("an unknown line: %v", newErr)
	}
	// A block that is not one of the valuation's entities': the same.
	write(t, file, base+"ifrs17:\n  blocks:\n    nosuch: {cohorts_by: whole_block}\n")
	if err := os.RemoveAll(filepath.Join(dir, "valuations", "closes")); err != nil {
		t.Fatal(err)
	}
	f = open(t, ifrs17Setup(t, model), model)
	_, newErr = f.New(model, "2026-01-31", "")
	if newErr == nil {
		p, err := f.Get("2026-01-31")
		if err != nil {
			t.Fatal(err)
		}
		_, newErr = p.Run(context.Background())
	}
	if newErr == nil || !strings.Contains(newErr.Error(), compile.IFRS17UnknownBlockText("nosuch")) {
		t.Errorf("an unknown block: %v", newErr)
	}
	// Every setting with its label and blank, read back per member.
	write(t, file, base)
	setup = ifrs17Setup(t, model)
	plans, err := compile.LoadPlans(setup, compile.StoreBuiltins(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	values, err := compile.EffectiveStructureSettings(setup, plans[0], settings.Structure)
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]map[string]compile.SettingValue{}
	for _, v := range values {
		if !slices.ContainsFunc(plans[0].Settings, func(d plan.SettingDecl) bool { return d.Name == v.Declaration.Name }) {
			continue // a setting every plan has (the collar's), not the basis's own
		}
		if v.Declaration.Label == "" || v.Declaration.Blank == "" {
			t.Errorf("%s: label %q blank %q", v.Declaration.Name, v.Declaration.Label, v.Declaration.Blank)
		}
		if read[v.Declaration.Name] == nil {
			read[v.Declaration.Name] = map[string]compile.SettingValue{}
		}
		read[v.Declaration.Name][v.Member] = v
	}
	names := []string{"acquisition_expense_share", "coverage_units_discount", "current_curve", "maintenance_expense_share", "premium_experience",
		"ra_coc_rate", "ra_confidence_level", "ra_correlation", "ra_expense_shock", "ra_lapse_down_shock", "ra_lapse_up_shock", "ra_longevity_shock",
		"ra_method", "ra_mortality_shock", "ra_supplied"}
	if got := slices.Sorted(func(yield func(string) bool) {
		for n := range read {
			if !yield(n) {
				return
			}
		}
	}); !slices.Equal(got, names) {
		t.Errorf("settings %v, want %v", got, names)
	}
	for _, name := range []string{"ra_method", "ra_supplied", "maintenance_expense_share", "acquisition_expense_share"} {
		if read[name]["line=term"].Declaration.Per != "line" || len(read[name]) != 4 {
			t.Errorf("%s: not read per line: %+v", name, read[name])
		}
	}
	for name, want := range map[string]any{"current_curve": "ifrs_rf", "premium_experience": "future_service", "coverage_units_discount": "locked_in"} {
		if v := read[name][""]; !v.Set || v.Value != want {
			t.Errorf("%s: %+v, want %v", name, v, want)
		}
	}
	if v := read["ra_method"]["line=wl"]; !v.Set || v.Value != "stressed_pv" {
		t.Errorf("ra_method's blank: %+v", v)
	}
	if v := read["maintenance_expense_share"]["line=spia"]; !v.Set || fmt.Sprint(v.Value) != "1" {
		t.Errorf("maintenance_expense_share's blank: %+v", v)
	}
	for _, name := range []string{"ra_coc_rate", "ra_confidence_level"} {
		if v := read[name][""]; v.Set {
			t.Errorf("%s: set with nothing given: %+v", name, v)
		}
	}
	// A share outside [0, 1] for a line, and a supplied risk adjustment
	// giving both a share and an amount: errors naming the line.
	for _, tc := range []struct{ setting, want string }{
		{"  maintenance_expense_share: {default: 0.5, lines: {term: 1.5}}\n", "term"},
		{"  ra_supplied: {lines: {wl: {share: 0.05, amount: 100}}}\n", "wl"},
		{"  ra_supplied: {lines: {wl: {share: -0.05}}}\n", "wl"},
		{"  maintenance_expense_share: {lines: {nosuch: 0.5}}\n", "nosuch"},
	} {
		write(t, file, strings.Replace(base, "  current_curve: ifrs_rf\n", "  current_curve: ifrs_rf\n"+tc.setting, 1))
		s, err := LoadValuation(settings, "")
		if err == nil {
			_, err = compile.EffectiveStructureSettings(s, plans[0], settings.Structure)
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want an error naming %s", tc.setting, err, tc.want)
		}
	}
	write(t, file, strings.Replace(base, "  current_curve: ifrs_rf\n", "  current_curve: ifrs_rf\n  ra_supplied: {default: {amount: 0}, lines: {wl: {share: 0.05}}}\n", 1))
	s := ifrs17Setup(t, model)
	values, err = compile.EffectiveStructureSettings(s, plans[0], settings.Structure)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if v.Declaration.Name == "ra_supplied" && v.Member == "line=wl" && fmt.Sprint(v.Value) != "map[share:0.05]" {
			t.Errorf("ra_supplied for wl: %+v", v)
		}
		if v.Declaration.Name == "ra_supplied" && v.Member == "line=term" && fmt.Sprint(v.Value) != "map[amount:0]" {
			t.Errorf("ra_supplied for term: %+v", v)
		}
	}
}

// A setting that may vary by line reads a line's own value first, then
// its entity's, then the default; the blocks: shape reads as before
// (IF1a test 5).
func TestIFRS17SettingByLine(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	file := filepath.Join(dir, "valuations/ifrs17.yaml")
	base := readText(t, file)
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	read := func(value string) map[string]any {
		t.Helper()
		write(t, file, strings.Replace(base, "  current_curve: ifrs_rf\n", "  current_curve: ifrs_rf\n  maintenance_expense_share: "+value+"\n", 1))
		setup := ifrs17Setup(t, model)
		plans, err := compile.LoadPlans(setup, compile.StoreBuiltins(t.TempDir()))
		if err != nil {
			t.Fatal(err)
		}
		values, err := compile.EffectiveStructureSettings(setup, plans[0], settings.Structure)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]any{}
		for _, v := range values {
			if v.Declaration.Name == "maintenance_expense_share" {
				out[v.Member] = v.Value
			}
		}
		return out
	}
	got := read("{default: 0.8, lines: {term: 1.0}}")
	want := map[string]any{"line=term": 1.0, "line=wl": 0.8, "line=spia": 0.8, "line=term_coins": 0.8}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("by line: %v, want %v", got, want)
	}
	got = read("{default: 0.8, entities: {ifrs_co: 0.9}, lines: {term: 1.0}}")
	want = map[string]any{"line=term": 1.0, "line=wl": 0.9, "line=spia": 0.9, "line=term_coins": 0.9}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("by line over entity: %v, want %v", got, want)
	}
	// EBS's per-block lapse sigma reads as before.
	_, ebs, ebsDir := ebsFixture(t)
	ebsSettings, err := projection.LoadSettings(filepath.Join(ebsDir, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	plans, err := compile.LoadPlans(ebs, compile.StoreBuiltins(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	values, err := compile.EffectiveStructureSettings(ebs, plans[0], ebsSettings.Structure)
	if err != nil {
		t.Fatal(err)
	}
	sigma := map[string]any{}
	for _, v := range values {
		if v.Declaration.Name == "lapse_sigma" && v.Set {
			sigma[v.Member] = v.Value
		}
	}
	if fmt.Sprint(sigma) != "map[block=deal_7:0.1]" {
		t.Errorf("EBS lapse sigma: %v", sigma)
	}
}

// An account-value line whose portfolio takes OCI reads profit or loss
// and the close says so once; a payout line under OCI keeps it (IF4 test
// 4, D16).
func TestIFRS17AccountValueOCI(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, dir := allProducts(t)
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	lines := "ifrs17:\n  lines:\n    fda: {finance_income: oci}\n    spia: {finance_income: oci}\n"
	for _, l := range settings.Lines {
		if l.Name != "fda" && l.Name != "spia" {
			lines += "    " + l.Name + ": {in_scope: false}\n"
		}
	}
	write(t, filepath.Join(dir, "valuation.yaml"), "format_version: 1\nbasis: ifrs17\nentities: [co]\nhorizon_years: 3\ncloses: closes\nsettings: {current_curve: rf}\n"+
		"at_close:\n  2026-01-31: {market: ../us_stat_two_entities/market/2026-01-31.yaml}\n"+lines)
	_, p, run := ifrs17Close(t, model)
	if len(run.Failed) > 0 {
		t.Fatalf("failed %v", run.Failed)
	}
	rf := ifrs17Requirements(t, p)
	count := func(text string) (n int) {
		for _, s := range rf.Information {
			if s == text || strings.HasSuffix(s, ": "+text) {
				n++
			}
		}
		return n
	}
	if n := count(compile.IFRS17AccountValueOCIText("fda")); n != 1 {
		t.Errorf("the account-value line's text said %d times: %q", n, rf.Information)
	}
	if n := count(compile.IFRS17AccountValueOCIText("spia")); n != 0 {
		t.Errorf("the payout line is said to read profit or loss: %q", rf.Information)
	}
	groups := 0
	for _, r := range csvFileRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile)) {
		if r["product"] != compile.IFRS17ProductWords(projection.ProductFDA) {
			continue
		}
		groups++
		for _, col := range []string{"insurance_finance_expenses_oci", "oci_accumulated"} {
			if v, err := yamlx.ParseFinite(r[col]); err != nil || v != 0 {
				t.Errorf("fda group %v: %s %q, want 0", r, col, r[col])
			}
		}
	}
	if groups == 0 {
		t.Error("no fda cohort in ifrs17_cohorts.csv")
	}
}

// csvFileRows are a result CSV's rows (after its header comments) by
// column name.
func csvFileRows(t *testing.T, path string) []map[string]string {
	t.Helper()
	var body []string
	for _, ln := range strings.Split(readText(t, path), "\n") {
		if !strings.HasPrefix(ln, "#") {
			body = append(body, ln)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]string
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			m[h] = r[i]
		}
		out = append(out, m)
	}
	return out
}

// Cohorts inside blocks (IP1 §4, tests a and d): two blocks of one entity,
// each with a deferred annuity line, share no cohort, and each block's
// liability for remaining coverage is the sum of its own cohorts'; a
// deferred annuity line in no block is keyed by compile.IFRS17NoBlock in the block's
// place, by product type, and is in the entity's sum.
func TestIFRS17CohortsInBlocks(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, dir := allProducts(t)
	bpath := filepath.Join(dir, "blocks.yaml")
	btext := readText(t, bpath)
	const fdaBlock = "lines: [fda, fda_mva, fda_glwb, fda_cif, fda_mva_glwb, fda_cif_mva]}"
	if !strings.Contains(btext, fdaBlock) {
		t.Fatal("the fixture's fda block moved")
	}
	write(t, bpath, strings.Replace(btext, fdaBlock, "lines: [fda, fda_glwb, fda_mva_glwb, fda_cif_mva]}\n  - {name: fda_b, entity: co, fungibility: pooled, lines: [fda_mva]}", 1))
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	inScope := map[string]bool{"fda": true, "fda_mva": true, "fda_cif": true}
	lines := "ifrs17:\n  lines:\n"
	for _, l := range settings.Lines {
		if !inScope[l.Name] {
			lines += "    " + l.Name + ": {in_scope: false}\n"
		}
	}
	write(t, filepath.Join(dir, "valuation.yaml"), "format_version: 1\nbasis: ifrs17\nentities: [co]\nhorizon_years: 3\ncloses: closes\nsettings: {current_curve: rf}\n"+
		"at_close:\n  2026-01-31: {market: ../us_stat_two_entities/market/2026-01-31.yaml}\n"+lines)
	_, p, run := ifrs17Close(t, model)
	if len(run.Failed) > 0 || len(run.Open) > 0 {
		t.Fatalf("failed %v open %v", run.Failed, run.Open)
	}
	g, err := readGroups(filepath.Join(p.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	blockOf := map[string]string{"fda": "fda", "fda_mva": "fda_b", "fda_cif": compile.IFRS17NoBlock}
	cohortLines := map[string]map[string]bool{}
	for _, r := range g.Rows() {
		if r.Rules != "ifrs17_groups" {
			continue
		}
		if cohortLines[r.Unit] == nil {
			cohortLines[r.Unit] = map[string]bool{}
		}
		cohortLines[r.Unit][r.Line] = true
	}
	sums, count := map[string]float64{}, map[string]int{}
	for u, ls := range cohortLines {
		blocks := map[string]bool{}
		for l := range ls {
			blocks[blockOf[l]] = true
		}
		if len(blocks) != 1 {
			t.Errorf("%s holds lines of blocks %v", u, slices.Sorted(maps.Keys(blocks)))
			continue
		}
		b := slices.Collect(maps.Keys(blocks))[0]
		if want := b + "/fda/"; !strings.HasPrefix(u, want) || !strings.HasSuffix(u, "/co") {
			t.Errorf("%s: want %s…/co", u, want)
		}
		count[b]++
		sums[b] += scalar(t, p.Dir, "ifrs17/lrc/unit="+u)
		sums["entity"] += scalar(t, p.Dir, "ifrs17/lrc/unit="+u)
	}
	for _, b := range []string{"fda", "fda_b", compile.IFRS17NoBlock} {
		if count[b] == 0 {
			t.Errorf("no cohort in %s", b)
		}
	}
	for _, b := range []string{"fda", "fda_b"} {
		if got := scalar(t, p.Dir, "ifrs17/lrc_block/block="+b); math.Abs(got-sums[b]) > 1e-6*math.Max(1, math.Abs(got)) {
			t.Errorf("block %s: %.6f, its own cohorts %.6f", b, got, sums[b])
		}
	}
	if got := scalar(t, p.Dir, "ifrs17/lrc_entity/entity=co"); math.Abs(got-sums["entity"]) > 1e-6*math.Max(1, math.Abs(got)) {
		t.Errorf("entity co: %.6f, its cohorts %.6f", got, sums["entity"])
	}
}
