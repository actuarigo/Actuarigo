package drift

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The metamorphic identities: each changes the golden inputs in a way that
// must not move (or must move in a known way) the outputs, runs both, and
// compares the CSVs as the golden test does. A relation that fails on main
// is a finding: it is kept as t.Skip("known: ...") with its first
// differing cell, so that it fails loudly once fixed and forgotten.

// variant is a copy of the golden inputs to change, at the same depth below
// a copy of tables/, so that the inputs' table paths still resolve.
type variant struct {
	dir string // the inputs
}

func newVariant(t *testing.T) variant {
	t.Helper()
	root := t.TempDir()
	v := variant{dir: filepath.Join(root, "testdata", "golden", "inputs")}
	if err := copyDir(inputsDir, v.dir); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(tablesDir, filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	return v
}

// copyDir copies every file under src to dst.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		q := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(q), 0o755); err != nil {
			return err
		}
		return os.WriteFile(q, b, 0o644)
	})
}

func (v variant) path(f string) string { return filepath.Join(v.dir, f) }

func (v variant) read(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(v.path(f))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (v variant) write(t *testing.T, f, body string) {
	t.Helper()
	if err := os.WriteFile(v.path(f), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// setLineKey sets a line's key in a projection file's text: the golden
// projections write each line as "  - name: X" and its keys below it at
// four spaces.
func (v variant) setLineKey(t *testing.T, projectionFile, line, key, value string) {
	t.Helper()
	lines := strings.Split(v.read(t, projectionFile), "\n")
	in, done := false, false
	for i, l := range lines {
		if name, ok := strings.CutPrefix(l, "  - name: "); ok {
			in = strings.TrimSpace(strings.SplitN(name, "#", 2)[0]) == line
			continue
		}
		if in && strings.HasPrefix(l, "    "+key+": ") {
			lines[i] = "    " + key + ": " + value
			done = true
		}
	}
	if !done {
		t.Fatalf("%s: no key %s on line %s", projectionFile, key, line)
	}
	v.write(t, projectionFile, strings.Join(lines, "\n"))
}

// setTopKey sets a top-level key of a projection file's text.
func (v variant) setTopKey(t *testing.T, projectionFile, key, value string) {
	t.Helper()
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `: .*$`)
	raw := v.read(t, projectionFile)
	if !re.MatchString(raw) {
		t.Fatalf("%s: no key %s", projectionFile, key)
	}
	v.write(t, projectionFile, re.ReplaceAllString(raw, key+": "+value))
}

// run runs a golden run on the variant into a temporary folder, after
// changing its options with opts (may be nil).
func (v variant) run(t *testing.T, r goldenRun, opts func(*runner.Options)) string {
	t.Helper()
	out, err := v.tryRun(t, r, opts)
	if err != nil {
		t.Fatalf("run %s: %v", r.name, err)
	}
	return out
}

// tryRun is run, returning the run's error.
func (v variant) tryRun(t *testing.T, r goldenRun, opts func(*runner.Options)) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), r.name)
	o := r.options(v.dir, out)
	if opts != nil {
		opts(&o)
	}
	return out, run(o)
}

// knownFindings are the relations that fail on main, by relation, then
// what failed (a feature, a run, a line), or a prefix of it: the finding,
// with its first differing cell or the error. A known finding is skipped; once it passes, the test
// fails until it is removed here.
//
// Only real findings go here: a relation that should hold and does not.
// Expected rounding or a required key is not one; fix the test instead.
var knownFindings = map[string]string{}

// check reports a relation's result: diff is "" when it holds.
func check(t *testing.T, key, diff string) {
	t.Helper()
	known, isKnown := "", false
	for k, v := range knownFindings {
		if strings.HasPrefix(key, k) {
			known, isKnown = v, true
		}
	}
	switch {
	case diff == "" && isKnown:
		t.Errorf("%s holds now: remove its known finding (%s) from knownFindings", key, known)
	case diff != "" && isKnown:
		t.Skipf("known: %s\n%s", known, diff)
	case diff != "":
		t.Errorf("%s:\n%s", key, diff)
	}
}

// goldenLines are a golden run's lines of business as its projection
// file gives them (not the _nb lines the runner adds).
func goldenLines(t *testing.T, dir string, r goldenRun) []projection.Line {
	t.Helper()
	s, err := projection.LoadSettings(filepath.Join(dir, r.projection))
	if err != nil {
		t.Fatal(err)
	}
	return s.Lines
}

// lineNames are the names of the lines and of their new business lines.
func lineNames(lines []projection.Line) string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Name)
		if l.NewBusiness != "" {
			out = append(out, l.Name+"_nb")
		}
	}
	return strings.Join(out, ",")
}

// provenance are the columns that name or hash an input file: a variant's
// files differ from the golden ones by construction.
func provenance(_, column string) bool {
	return strings.HasSuffix(column, "_sha256") || column == "basis_sources" || column == "basis_name" || column == "source_file"
}

// tolerance is the comparison of two runs of one build: byte for byte
// under amd64, numbers at relTol elsewhere.
func tolerance() float64 {
	if exact {
		return 0
	}
	return relTol
}

// ---- 1. Off == absent -------------------------------------------------

// noOffValue are the registry's features that give no None: off, their
// keys are left out of the file (the GUI's rule), so off is absent by
// construction and there is nothing to run. Listed so that a feature that
// gains or loses a None is noticed here.
var noOffValue = []string{"post_level_term", "premium_bonus", "front_end_load", "dynamic_lapse", "cash_values", "death_benefit_options", "mva", "glwb",
	"secondary_guarantees", "premium_load_at_target", "limited_death_benefit", "dividends", "dividend_interest_adjustment", "riders", "policy_loans", "chargebacks"}

// For each feature of the GUI's registry (internal/gui/schema.go) and each
// golden basis that holds it: the basis with the feature's keys at their
// None values projects as the basis with the keys left out.
func TestOffEqualsAbsent(t *testing.T) {
	t.Parallel()
	var none []string
	for _, f := range gui.Features() {
		if len(f.None) == 0 {
			none = append(none, f.Name)
			continue
		}
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			offEqualsAbsent(t, f)
		})
	}
	if !slices.Equal(none, noOffValue) {
		t.Errorf("features with no off value (None) are %v, the test lists %v: update noOffValue", none, noOffValue)
	}
	t.Logf("features with no off value (off is the keys left out, nothing to compare): %s", strings.Join(none, ", "))
}

func offEqualsAbsent(t *testing.T, f gui.Feature) {
	absent, off := newVariant(t), newVariant(t)
	ran := false
	for _, r := range goldenRuns {
		for _, l := range goldenLines(t, absent.dir, r) {
			doc, _, _, err := yamlx.LoadMergedWith(l.Assumptions, yamlx.Options{PathKeys: assumptions.PathKeys, Moves: assumptions.Moves})
			if err != nil {
				t.Fatal(err)
			}
			var keys []string
			for _, k := range f.Keys {
				if at(doc, k) != nil {
					keys = append(keys, k)
				}
			}
			if len(keys) == 0 {
				continue
			}
			ran = true
			base, _ := filepath.Rel(absent.dir, l.Assumptions)
			child := l.Name + "_" + f.Name + ".yaml"
			gone, offs := map[string]any{}, map[string]any{}
			for _, k := range keys {
				setDotted(gone, k, nil)
				setDotted(offs, k, offValue(at(doc, k), k, f.None))
			}
			for _, c := range []struct {
				v    variant
				keys map[string]any
			}{{absent, gone}, {off, offs}} {
				body, err := yaml.Marshal(c.keys)
				if err != nil {
					t.Fatal(err)
				}
				c.v.write(t, child, "format_version: 2\nextends: "+base+"\n"+string(body))
				c.v.setLineKey(t, r.projection, l.Name, "assumptions", child)
			}
			lines := lineNames([]projection.Line{l})
			t.Run(r.name+"/"+l.Name, func(t *testing.T) {
				opts := func(o *runner.Options) { o.Lines, o.Financials, o.Sensitivities = lines, "none", "" }
				var d string
				want, errA := absent.tryRun(t, r, opts)
				got, errO := off.tryRun(t, r, opts)
				switch {
				case errA != nil && errO != nil && fromInputs(errA.Error()) == fromInputs(errO.Error()):
					t.Logf("both are rejected alike, so they agree: %v", fromInputs(errA.Error()))
				case errA != nil || errO != nil:
					d = fmt.Sprintf("the keys left out: %v\nat their off values: %v", errA, errO)
				default:
					diff, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true})
					if err != nil {
						t.Fatal(err)
					}
					if diff != "" {
						d = fmt.Sprintf("at its off values (%v), differs from the keys left out:\n%s", f.None, diff)
					}
				}
				check(t, "off == absent/"+f.Name+"/"+r.name+"/"+l.Name, d)
			})
		}
	}
	if !ran {
		t.Logf("%s: no golden basis holds it", f.Name)
	}
}

// at is the node at a dotted key, or nil.
func at(doc *yamlx.Node, key string) *yamlx.Node {
	n := doc
	for _, k := range strings.Split(key, ".") {
		if n = n.Get(k); n == nil {
			return nil
		}
	}
	if n.Kind == yamlx.NullNode {
		return nil
	}
	return n
}

// setDotted sets a dotted key in a nested map.
func setDotted(m map[string]any, key string, v any) {
	parts := strings.Split(key, ".")
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
}

// offValue is what a child file writes at key, over the base's node there,
// so that the merged file has the feature's None values under key and
// nothing else: a map merges key by key, so every base key that None does
// not set is written null (removed).
func offValue(base *yamlx.Node, key string, none map[string]any) any {
	if v, ok := none[key]; ok {
		return replaceWith(base, v)
	}
	segs := map[string]bool{}
	for k := range none {
		if rest, ok := strings.CutPrefix(k, key+"."); ok {
			segs[strings.SplitN(rest, ".", 2)[0]] = true
		}
	}
	if len(segs) == 0 {
		return nil
	}
	m := map[string]any{}
	if base != nil && base.Kind == yamlx.MapNode {
		for _, k := range base.Keys {
			m[k] = offValue(base.Get(k), key+"."+k, none)
		}
	}
	for s := range segs {
		if _, ok := m[s]; !ok {
			m[s] = offValue(nil, key+"."+s, none)
		}
	}
	return m
}

// replaceWith is v written over the base's node: a map merges, so the base
// keys v does not have are written null.
func replaceWith(base *yamlx.Node, v any) any {
	vm, ok := v.(map[string]any)
	if !ok || base == nil || base.Kind != yamlx.MapNode {
		return v
	}
	m := map[string]any{}
	for k, x := range vm {
		m[k] = replaceWith(base.Get(k), x)
	}
	for _, k := range base.Keys {
		if _, ok := vm[k]; !ok {
			m[k] = nil
		}
	}
	return m
}

// improvementPastHorizon is a last_year after every golden projection's
// last calendar year: improvement then stops nowhere the runs reach.
const improvementPastHorizon = 2300

// mortality.improvement.last_year has no off value in the registry (absent
// is no limit), so its "none value == key absent" is a year past the
// horizon: every golden improvement given last_year 2300 projects as the
// golden inputs, which leave it out.
func TestImprovementLastYearPastHorizon(t *testing.T) {
	t.Parallel()
	golden := goldenOutputs(t)
	v := newVariant(t)
	files, err := filepath.Glob(v.path("*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	last := strconv.Itoa(improvementPastHorizon)
	flowRe := regexp.MustCompile(`(base_year: \d+)\}`)
	blockRe := regexp.MustCompile(`(?m)^( +)(base_year: \d+.*)$`)
	n := 0
	for _, f := range files {
		f = filepath.Base(f)
		raw := v.read(t, f)
		set := flowRe.ReplaceAllString(raw, "$1, last_year: "+last+"}")
		set = blockRe.ReplaceAllString(set, "$1$2\n${1}last_year: "+last)
		if set != raw {
			n += strings.Count(set, "last_year: "+last)
			v.write(t, f, set)
		}
	}
	if n == 0 {
		t.Fatal("no golden improvement found to set last_year on")
	}
	t.Logf("last_year %d set on %d improvements", improvementPastHorizon, n)
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			got := v.run(t, r, nil)
			d, err := treeDiff(filepath.Join(golden, r.name), got, comparison{tol: tolerance(), ignore: provenance, paths: true})
			if err != nil {
				t.Fatal(err)
			}
			check(t, "improvement last_year/"+r.name, d)
		})
	}
}

// ---- 2. Scale by k ----------------------------------------------------

// inforceMoney classifies every field of the in-force catalog
// (projection.FieldNames): true for an amount of money, scaled by k; false
// for anything else (counts, ages, dates, rates, codes, shares). A field
// the catalog gains fails the test until it is classified here.
var inforceMoney = map[string]bool{
	"benefit_type": false, "deferral_months": false, "rated_years": false,
	"face": true, "modal_premium": true, "annuity_payment": true, "account_value": true, "minimum_cash_value": true,
	"target_premium": true, "surrender_charge_face": true, "initial_face": true, "payments_to_date": true, "strategy_values": true,
	"pua_face": true, "dividend_accumulations": true, "premium_credit": true, "shadow_account_value": true,
	"sg_premiums_paid": true, "sg_minimum_due": true, "sg_specified_premium": true, "sg_deficit": true,
	"glwb_benefit_base": true, "guaranteed_fund": true, "increased_face": true, "modal_premium_by_policy_year": true,
	"loan_balance": true, "commission_paid": true, "premiums_paid": true, "premium_face": true, "loan_collateral": true, "glwb_guaranteed_amount": true, "glwb_roll_up_base": true, "grace_arrears_fees": true, "grace_arrears_coi": true,
	"eti_amount": true, "eti_endowment": true, "premium_credit_held": true, // the rolled snapshot's (VB01_3e)
	"glwb_withdrawing_values": true, "glwb_withdrawing_base": true, "glwb_withdrawing_amount": true, // a carried GLWB pool (VB01_13c)
	"glwb_withdrawing_roll_up_base": true, "glwb_withdrawing_minimum_cash_value": true,
	"glwb_withdrawing_policies": false, // a count of policies
	// month:amount[:life|:certain];...: the amounts are money (scaleLumps).
	"lump_sums":               true,
	"face_change_policy_year": false, "face_before_change": true,
	// NAME=amount: a face for accidental death and term riders, a benefit
	// for a fixed claim cost rider, money all; but a share of the face for
	// accelerated CI, which the golden lines do not attach.
	"riders": true, "rider_amounts": true,

	"id": false, "block": false, "plan_code": false, "sex": false, "issue_age": false, "issue_date": false, "face_growth": false,
	"policy_count": false, "premium_mode": false, "pay_years": false, "rop": false, "rop_years": false,
	"rop_interest": false, "rop_paid_on": false, "rop_pct": false, "graded": false, "graded_pcts": false, "coverage_years": false, "coverage_to_age": false,
	"uw_class": false, "smoker": false, "cohort": false, "plt_to_age": false, "annuity_form": false,
	"annuity_frequency": false, "certain_years": false, "temporary_years": false, "credited_rate": false,
	"db_option": false, "joint_sex": false, "joint_issue_age": false,
	"survivor_pct": false, "reduce_on": false, "annuitant_status": false, "payment_timing": false,
	"first_payment_date": false, "cola_rate": false, "cola_type": false, "refund_type": false,
	"deferral_death_benefit": false, "impairment_basis": false, "underwritten_life_expectancy": false, "medical_le_reduction": false, "payment_basis": false, "treaty": false, "strategies": false, "strategy_current_rates": false,
	"term_months_elapsed": false, "strategy_term_returns_to_date": false, "dividend_option": false,
	"sg_status": false, "premium_pattern": false, "strategy_premium_allocation": false,
	"glwb_withdrawals_started": false, "glwb_start_age": false, "glwb_rider": false, "rider_life_sex": false,
	"rider_life_issue_age": false, "loan_rate": false, "eti_expiry_month": false, "glwb_roll_up_years": false, "sg_lost_guarantees": false, "sg_failed_last_test": false, "grace_months_in_default": false, "glwb_utilization_reached": false, "strategy_average_sum": false, "strategy_average_months": false, "strategy_average_start": false,
}

func TestInforceMoneyCoversCatalog(t *testing.T) {
	names := projection.FieldNames()
	for _, n := range names {
		if _, ok := inforceMoney[n]; !ok {
			t.Errorf("in-force field %s is not in inforceMoney: say whether it is an amount of money (scaled by the scale-by-k relation)", n)
		}
	}
	for n := range inforceMoney {
		if !slices.Contains(names, n) {
			t.Errorf("inforceMoney lists %s, which the catalog does not have", n)
		}
	}
}

// layoutColumns reads an in-force layout's field columns and list
// separators.
func layoutColumns(t *testing.T, path string) (columns, separators map[string]string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var l struct {
		Fields map[string]struct {
			Column    *string `yaml:"column"`
			Separator *string `yaml:"separator"`
		} `yaml:"fields"`
	}
	if err := yaml.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	columns, separators = map[string]string{}, map[string]string{}
	for name, f := range l.Fields {
		if f.Column == nil {
			continue
		}
		columns[name] = *f.Column
		separators[name] = "|"
		if f.Separator != nil {
			separators[name] = *f.Separator
		}
	}
	return columns, separators
}

// scaleCSV multiplies the money columns of a CSV (an in-force file, or a
// sales plan's cells, both read through the layout) by k.
func scaleCSV(t *testing.T, path, layout string, k float64) {
	t.Helper()
	columns, seps := layoutColumns(t, layout)
	rows := readCSVFile(t, path)
	for field, col := range columns {
		j := slices.Index(rows[0], col)
		if j < 0 || !inforceMoney[field] {
			continue
		}
		for _, r := range rows[1:] {
			r[j] = scaleCell(t, field, r[j], seps[field], k)
		}
	}
	writeCSVFile(t, path, rows)
}

// scaleCell scales an amount, each amount of a list, or each rider's
// NAME=amount.
func scaleCell(t *testing.T, field, cell, sep string, k float64) string {
	t.Helper()
	if field == "lump_sums" {
		return scaleLumps(t, cell, k)
	}
	parts := []string{cell}
	if field == "riders" || field == "rider_amounts" || strings.HasSuffix(field, "_values") || strings.HasPrefix(field, "sg_") || field == "shadow_account_value" || field == "modal_premium_by_policy_year" {
		parts = strings.Split(cell, sep)
	}
	for i, p := range parts {
		name, amount, named := strings.Cut(p, "=")
		if !named {
			name, amount = "", p
		}
		if strings.TrimSpace(amount) == "" {
			continue
		}
		x, err := strconv.ParseFloat(strings.TrimSpace(amount), 64)
		if err != nil {
			if field == "riders" || field == "rider_amounts" {
				continue // a rider without an amount (Y, N)
			}
			t.Fatalf("%s: %q is not a number", field, p)
		}
		s := strconv.FormatFloat(x*k, 'f', -1, 64)
		if named {
			s = name + "=" + s
		}
		parts[i] = s
	}
	return strings.Join(parts, sep)
}

// scaleLumps scales the amounts of a lump_sums cell (projection.ParseLumpSums:
// month:amount, optionally :life or :certain, separated by ;).
func scaleLumps(t *testing.T, cell string, k float64) string {
	t.Helper()
	if strings.TrimSpace(cell) == "" {
		return cell
	}
	entries := strings.Split(cell, ";")
	for i, e := range entries {
		parts := strings.Split(strings.TrimSpace(e), ":")
		if len(parts) < 2 {
			t.Fatalf("lump_sums: %q is not month:amount", e)
		}
		x, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err != nil {
			t.Fatalf("lump_sums: %q is not a number", parts[1])
		}
		parts[1] = strconv.FormatFloat(x*k, 'f', -1, 64)
		entries[i] = strings.Join(parts, ":")
	}
	return strings.Join(entries, ";")
}

func readCSVFile(t *testing.T, path string) [][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readCSV(b)
	if err != nil || len(rows) == 0 {
		t.Fatalf("%s: %v", path, err)
	}
	return rows
}

func writeCSVFile(t *testing.T, path string, rows [][]string) {
	t.Helper()
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if err := w.WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assetFile reports the files only a run with an asset portfolio writes.
func assetFile(f string) bool {
	b := filepath.Base(f)
	return strings.HasPrefix(b, "asset_") || b == "alm_metrics.csv"
}

// assetColumns are scenario_summary.csv's statement and asset portfolio
// columns, blank in a run without statements.
var assetColumns = []string{"end_capital_and_surplus", "end_market_value", "end_cash", "realized_gains_total", "duration_gap_t0"}

// statements are the files only a run with statements writes.
func statements(file string) bool {
	b := filepath.Base(file)
	return strings.HasPrefix(b, "income_statement") || strings.HasPrefix(b, "balance_sheet")
}

// basisMoney are the keys of liability assumption and treaty files whose
// values are amounts of money (a number, a list of them, or varies-by
// rules of them), by their last part; everything else in those files is a
// rate, a share, a count or a code. A new money key that is not here makes
// the scale-by-k relation fail on the columns it feeds. An expense item's
// rate is money when it is charged per policy (perPolicyItem); per_policy_annual
// is a treaty's fee.
var basisMoney = []string{"per_policy_annual", "policy_fee", "policy_fee_monthly", "annual_fee",
	"specified_premium_annual", "excess_of_retention", "art_policy_fee_annual", "level_policy_fee_annual", "policy_fee_annual"}

// Every amount of money in the inputs × k (the in-force files, a sales
// plan's cells and amounts, the bases' and treaties' amounts, basisMoney):
// every amount of money in the outputs × k, everything else (counts, rates,
// dates) unchanged. k = 2 doubles exactly in binary, so each output column
// must be either the golden one or exactly twice it (to the decimals a cell
// is written with). The asset portfolio does not scale: the alm run is
// compared without statements.
func TestScaleByK(t *testing.T) {
	t.Parallel()
	const k = 2.0
	golden := goldenOutputs(t)
	v := newVariant(t)
	done := map[string]bool{}
	scaleBasis := func(path string) string {
		out := strings.TrimSuffix(path, ".yaml") + "_x2.yaml"
		if !done[path] {
			done[path] = true
			scaleYAML(t, path, out, k, true)
		}
		return filepath.Base(out)
	}
	for _, r := range goldenRuns {
		for _, l := range goldenLines(t, v.dir, r) {
			if !done[l.Inforce] {
				scaleCSV(t, l.Inforce, l.InforceLayout, k)
				done[l.Inforce] = true
			}
			if l.NewBusiness != "" && !done[l.NewBusiness] {
				done[l.NewBusiness] = true
				scalePlan(t, l.NewBusiness, l.InforceLayout, k)
			}
			for _, f := range l.ReinsurancePaths() {
				if !done[f] {
					done[f] = true
					scaleYAML(t, f, f, k, false)
				}
			}
			v.setLineKey(t, r.projection, l.Name, "assumptions", scaleBasis(l.Assumptions))
		}
		if r.sensitivities != "" {
			// Each override extends a base, now the scaled one, and its
			// own amounts are scaled.
			re := regexp.MustCompile(`(?m)^\s+[A-Za-z0-9_]+: (sens/[A-Za-z0-9_./-]+\.yaml)$`)
			for _, m := range re.FindAllStringSubmatch(v.read(t, r.sensitivities), -1) {
				var o map[string]any
				if err := yaml.Unmarshal([]byte(v.read(t, m[1])), &o); err != nil {
					t.Fatal(err)
				}
				ext, _ := o["extends"].(string)
				o["extends"] = strings.TrimSuffix(ext, ".yaml") + "_x2.yaml"
				body, err := yaml.Marshal(scaleMoney(t, o, "", k))
				if err != nil {
					t.Fatal(err)
				}
				v.write(t, m[1], string(body))
			}
		}
	}
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			var opts func(*runner.Options)
			skip := func(string) bool { return false }
			ignore := func(string) bool { return false }
			if r.name == "alm" {
				opts = func(o *runner.Options) { o.Financials = "none" }
				skip = func(f string) bool { return statements(f) || assetFile(f) }
				ignore = func(c string) bool { return slices.Contains(assetColumns, c) }
			}
			got := v.run(t, r, opts)
			d, err := scaledDiff(filepath.Join(golden, r.name), got, k, skip, ignore)
			if err != nil {
				t.Fatal(err)
			}
			check(t, "scale by k/"+r.name, d)
		})
	}
}

// scaleYAML writes the file at path, merged with the bases it extends
// (basis: a liability assumptions file), with its basisMoney amounts × k,
// to out.
func scaleYAML(t *testing.T, path, out string, k float64, basis bool) {
	t.Helper()
	opts := yamlx.Options{}
	if basis {
		opts = yamlx.Options{PathKeys: assumptions.PathKeys, Moves: assumptions.Moves}
	}
	doc, _, _, err := yamlx.LoadMergedWith(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	m := scaleMoney(t, plain(t, doc), "", k)
	body, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "format_version:") {
		body = append([]byte("format_version: 2\n"), body...)
	}
	if err := os.WriteFile(out, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

// plain is a merged YAML tree as Go values.
func plain(t *testing.T, n *yamlx.Node) any {
	t.Helper()
	switch n.Kind {
	case yamlx.MapNode:
		m := map[string]any{}
		for i, k := range n.Keys {
			m[k] = plain(t, n.Values[i])
		}
		return m
	case yamlx.SeqNode:
		out := []any{}
		for _, it := range n.Items {
			out = append(out, plain(t, it))
		}
		return out
	case yamlx.NullNode:
		return nil
	}
	if n.IsStr {
		return n.Str
	}
	var v any
	if err := yaml.Unmarshal([]byte(n.Raw), &v); err != nil {
		t.Fatalf("%s:%d: %v", n.File, n.Line, err)
	}
	return v
}

// scaleMoney scales the values at the basisMoney keys of a tree.
func scaleMoney(t *testing.T, v any, key string, k float64) any {
	switch x := v.(type) {
	case map[string]any:
		if (key == "expenses.items" || key == "commissions.items") && perPolicyItem(x, key) {
			for _, kk := range []string{"rate", "rate_by_policy_year"} {
				if vv, ok := x[kk]; ok {
					x[kk] = scaleAmounts(t, vv, kk, k)
				}
			}
			return v
		}
		for kk, vv := range x {
			if kk == "items" && (key == "expenses" || key == "commissions") {
				x[kk] = scaleMoney(t, vv, key+".items", k)
				continue
			}
			if slices.Contains(basisMoney, kk) {
				x[kk] = scaleAmounts(t, vv, kk, k)
			} else {
				x[kk] = scaleMoney(t, vv, kk, k)
			}
		}
	case []any:
		for i := range x {
			x[i] = scaleMoney(t, x[i], key, k)
		}
	}
	return v
}

// perPolicyItem reports whether an expense or commission item is charged
// per policy (charged_on per_policy, or blank on an expense: a blank
// commission base is premium): its rate is an amount of money.
func perPolicyItem(item map[string]any, key string) bool {
	on, _ := item["charged_on"].(string)
	return on == "per_policy" || (on == "" && key == "expenses.items")
}

// scaleAmounts scales an amount, a list of amounts, or varies-by rules'
// values.
func scaleAmounts(t *testing.T, v any, key string, k float64) any {
	switch x := v.(type) {
	case uint64:
		return float64(x) * k
	case int64:
		return float64(x) * k
	case float64:
		return x * k
	case []any:
		for i := range x {
			x[i] = scaleAmounts(t, x[i], key, k)
		}
		return x
	case map[string]any:
		if val, ok := x["value"]; ok {
			x["value"] = scaleAmounts(t, val, key, k)
			return x
		}
	}
	t.Fatalf("%s: %v (%T) is not an amount", key, v, v)
	return nil
}

// scalePlan scales a sales plan: its cells' money columns and, when it
// counts in money (size: face or annual_premium), its issue amounts.
func scalePlan(t *testing.T, path, layout string, k float64) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Cells string `yaml:"cells"`
		Size  string `yaml:"size"`
	}
	if err := yaml.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	scaleCSV(t, filepath.Join(filepath.Dir(path), plan.Cells), layout, k)
	if plan.Size == "face" || plan.Size == "annual_premium" {
		re := regexp.MustCompile(`(policies_per_month: )([0-9.]+)`)
		body := re.ReplaceAllStringFunc(string(raw), func(m string) string {
			p := re.FindStringSubmatch(m)
			x, _ := strconv.ParseFloat(p[2], 64)
			return p[1] + strconv.FormatFloat(x*k, 'f', -1, 64)
		})
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// scaledDiff compares a run on the scaled inputs with the golden run: in
// each file, each column is either unchanged or × k, the first nonzero
// cell deciding which. It reports, by file, the first column that is
// neither.
func scaledDiff(want, got string, k float64, skip func(string) bool, ignore func(column string) bool) (string, error) {
	files, err := csvFiles(want)
	if err != nil {
		return "", err
	}
	var out []string
	for _, f := range slices.DeleteFunc(files, skip) {
		a, err := os.ReadFile(filepath.Join(want, f))
		if err != nil {
			return "", err
		}
		b, err := os.ReadFile(filepath.Join(got, f))
		if err != nil {
			return "", fmt.Errorf("%s: %w", f, err)
		}
		ra, _ := readCSV(a)
		rb, _ := readCSV(b)
		if len(ra) != len(rb) {
			out = append(out, fmt.Sprintf("%s: %d rows, golden %d", f, len(rb), len(ra)))
			continue
		}
		if d := scaledFileDiff(f, ra, rb, k, ignore); d != "" {
			out = append(out, d)
		}
	}
	return strings.Join(out, "\n"), nil
}

func scaledFileDiff(name string, ra, rb [][]string, k float64, ignore func(column string) bool) string {
	header := ra[0]
	// A key/value file (load_report.csv) has a column per row: its mode
	// is the row's.
	keyed := slices.Equal(header, []string{"section", "key", "value"})
	mode := map[string]int{} // by column: 0 undecided, 1 unchanged, 2 scaled, -1 reported
	var bad []string
	for i := 1; i < len(ra); i++ {
		for j := 0; j < len(header) && j < len(ra[i]) && j < len(rb[i]); j++ {
			col := header[j]
			if keyed {
				col = ra[i][0] + "/" + ra[i][1]
			}
			x, y := ra[i][j], rb[i][j]
			if x == y || provenance(name, header[j]) || ignore(header[j]) || mode[col] < 0 {
				continue
			}
			if x, y = fromInputs(x), fromInputs(y); x == y || sha256Hex.MatchString(x) && sha256Hex.MatchString(y) {
				continue
			}
			slack := 0.0
			if strings.HasSuffix(header[j], "_delta") {
				// A sensitivity's change from the base is a small difference
				// of large amounts: its error is theirs, so it is compared to
				// relTol of the row's largest amount.
				slack = relTol * rowMax(rb[i])
			}
			same, scaled, numbers := cellScaled(x, y, k, slack)
			m := mode[col]
			switch {
			case !numbers:
			case same && scaled:
				continue
			case m == 0 && same:
				mode[col] = 1
				continue
			case m == 0 && scaled:
				mode[col] = 2
				continue
			case m == 1 && same, m == 2 && scaled:
				continue
			}
			want := map[int]string{0: "the same or × k", 1: "the same (as the column's first nonzero cell)", 2: "× k (as the column's first nonzero cell)"}[m]
			bad = append(bad, fmt.Sprintf("%s row %d (%s), column %s: golden %s, scaled %s, want %s", name, i, ra[i][0], header[j], x, y, want))
			mode[col] = -1
		}
	}
	if len(bad) == 0 {
		return ""
	}
	if len(bad) > 3 {
		bad = append(bad[:3], fmt.Sprintf("... and %d more columns", len(bad)-3))
	}
	return strings.Join(bad, "\n")
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// rowMax is the largest absolute number in a row.
func rowMax(row []string) float64 {
	m := 0.0
	for _, c := range row {
		if f, err := strconv.ParseFloat(c, 64); err == nil {
			m = math.Max(m, math.Abs(f))
		}
	}
	return m
}

// cellScaled compares a golden cell x with the scaled run's y: whether y
// is the same, whether it is × k (both, for zeros), element by element for
// a list (a|b|c), within the cells' rounding plus slack; numbers is false
// when they are not numbers.
func cellScaled(x, y string, k, slack float64) (same, scaled, numbers bool) {
	xs, ys := strings.Split(x, "|"), strings.Split(y, "|")
	if len(xs) != len(ys) {
		return false, false, true
	}
	same, scaled = true, true
	for i := range xs {
		if xs[i] == ys[i] && strings.TrimSpace(xs[i]) == "" {
			continue
		}
		fx, err1 := strconv.ParseFloat(xs[i], 64)
		fy, err2 := strconv.ParseFloat(ys[i], 64)
		if err1 != nil || err2 != nil {
			return false, false, false
		}
		round := halfUnits(xs[i]) + halfUnits(ys[i])
		same = same && math.Abs(fy-fx) <= round+relTol*math.Abs(fy)+slack
		scaled = scaled && math.Abs(fy-k*fx) <= k*halfUnits(xs[i])+halfUnits(ys[i])+relTol*math.Abs(fy)+slack
	}
	return same, scaled, true
}

// halfUnits is the rounding a number written with a number of decimals
// carries: half a unit of its last decimal (0 for a number written in
// full, with no fixed decimals).
func halfUnits(s string) float64 {
	_, dec, ok := strings.Cut(s, ".")
	if !ok || len(dec) < 6 {
		return 0
	}
	return 0.5 * math.Pow(10, -float64(len(dec)))
}

// ---- 3. Split a policy ------------------------------------------------

// splitIgnore are the columns that count records, not policies: a split
// record is two.
func splitIgnore(_, column string) bool {
	return column == "records" || provenance("", column)
}

// recordFiles are the files written per record or model point, or about
// the records read: a split record is two rows there.
func recordFiles(f string) bool {
	b := filepath.Base(f)
	return b == "policy_summary.csv" || b == "model_point_groups.csv" || b == "load_report.csv"
}

// One record of c policies projects as two identical records of c/2 each:
// grouped (they group into one model point) and seriatim (two model
// points). c/2 + c/2 = c and the flows scale exactly with the count (a
// halving is exact in binary), so the totals must be identical. The first
// record of every line is split; the grouped run is compared with the
// golden run, the seriatim run with the golden inputs run seriatim.
func TestSplitPolicy(t *testing.T) {
	t.Parallel()
	golden := goldenOutputs(t)
	split, whole := newVariant(t), newVariant(t)
	done := map[string]bool{}
	for _, r := range goldenRuns {
		for _, l := range goldenLines(t, split.dir, r) {
			if done[l.Inforce] {
				continue
			}
			done[l.Inforce] = true
			columns, _ := layoutColumns(t, l.InforceLayout)
			rows := readCSVFile(t, l.Inforce)
			id, count := slices.Index(rows[0], columns["id"]), slices.Index(rows[0], columns["policy_count"])
			if id < 0 || count < 0 {
				t.Fatalf("%s: no id or policy_count column", l.Inforce)
			}
			c, err := strconv.ParseFloat(rows[1][count], 64)
			if err != nil {
				t.Fatal(err)
			}
			a, b := slices.Clone(rows[1]), slices.Clone(rows[1])
			a[count] = strconv.FormatFloat(c/2, 'f', -1, 64)
			b[count] = a[count]
			b[id] += "_SPLIT"
			writeCSVFile(t, l.Inforce, slices.Concat(rows[:1], [][]string{a, b}, rows[2:]))
		}
	}
	cmp := comparison{tol: tolerance(), skip: recordFiles, ignore: splitIgnore, paths: true}
	for _, r := range goldenRuns {
		// The asset portfolio does not see the records: the alm run is
		// compared without statements, which halves its time.
		var opts func(*runner.Options)
		c := cmp
		if r.name == "alm" {
			opts = func(o *runner.Options) { o.Financials = "none" }
			c.skip = func(f string) bool { return recordFiles(f) || statements(f) || assetFile(f) }
			c.ignore = func(f, col string) bool { return splitIgnore(f, col) || slices.Contains(assetColumns, col) }
		}
		t.Run(r.name+"/grouped", func(t *testing.T) {
			t.Parallel()
			d, err := treeDiff(filepath.Join(golden, r.name), split.run(t, r, opts), c)
			if err != nil {
				t.Fatal(err)
			}
			check(t, "split/grouped/"+r.name, d)
		})
		t.Run(r.name+"/seriatim", func(t *testing.T) {
			t.Parallel()
			seriatim := func(o *runner.Options) {
				o.Seriatim = true
				if opts != nil {
					opts(o)
				}
			}
			var want string
			var wantErr error
			ran := make(chan struct{})
			go func() {
				defer close(ran)
				want, wantErr = whole.tryRun(t, r, seriatim)
			}()
			got := split.run(t, r, seriatim)
			<-ran
			if wantErr != nil {
				t.Fatal(wantErr)
			}
			d, err := treeDiff(want, got, c)
			if err != nil {
				t.Fatal(err)
			}
			check(t, "split/seriatim/"+r.name, d)
		})
	}
}

// ---- 4. Horizon prefix ------------------------------------------------

// shortHorizon is each run's shorter horizon, in years: the golden runs
// are 15 years, the alm run 10, the av run 11.
var shortHorizon = map[string]int{"main": 10, "par": 10, "alm": 5, "wl": 10, "plt": 10, "av": 5, "iul_loans": 5, "rates": 10, "us_stat": 10, "items": 5}

// horizonColumns are the monthly columns that may differ between a short
// run and the first months of a long one, by why. The PV of future cash
// flows reserve (pv_cash_flows) discounts the flows to the horizon, so it
// and what is carried from it differ from the first month on; nothing else
// does (an endowment maturing beyond the short horizon is simply not
// reached; no product pays anything out at the horizon).
var horizonColumns = map[string]string{
	"reserve_eom":                    "pv_cash_flows reserves discount to the horizon",
	"net_reserves":                   "the reserve, net of the ceded reserve",
	"reserve_net_of_all_reinsurance": "the reserve, net of the ceded reserve",
	"reserve_net_of_coinsurance":     "the reserve, net of the coinsurance ceded reserve",
	"modco_reserve_held":             "the modco ceded share of the reserve",
	"recapture_payment":              "the ceded reserve paid back on a recapture",
	"recapture_payments":             "the ceded reserve paid back on a recapture",
	"initial_premium":                "the ceded reserve paid at a treaty's inception",
	"initial_premiums":               "the ceded reserve paid at a treaty's inception",
	"ceding_commission":              "a share of the ceded reserve at a treaty's inception",
	"ceding_commissions":             "a share of the ceded reserve at a treaty's inception",
	"ceded_reserves":                 "the ceded share of the reserve",
	"ceded_reserve_bom":              "the ceded share of the reserve",
	"ceded_reserve_eom":              "the ceded share of the reserve",
}

// A shorter horizon's monthly totals are the longer run's first months.
func TestHorizonPrefix(t *testing.T) {
	t.Parallel()
	golden := goldenOutputs(t)
	v := newVariant(t)
	for _, r := range goldenRuns {
		v.setTopKey(t, r.projection, "horizon_years", strconv.Itoa(shortHorizon[r.name]))
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			got := v.run(t, r, nil)
			d, err := prefixDiff(filepath.Join(golden, r.name), got, shortHorizon[r.name]*12)
			if err != nil {
				t.Fatal(err)
			}
			check(t, "horizon/"+r.name, d)
		})
	}
}

// monthlyFiles are the files of monthly totals, keyed by the columns before
// month.
func monthlyFile(f string) bool {
	b := filepath.Base(f)
	return b == "aggregate_cashflows.csv" || b == "reinsurance_cashflows.csv"
}

// prefixDiff compares the short run's monthly files with the long run's
// rows for the same months: every column but horizonColumns must be the
// same. It reports, for each column that differs, the file and the first
// month it does.
func prefixDiff(long, short string, months int) (string, error) {
	files, err := csvFiles(short)
	if err != nil {
		return "", err
	}
	type first struct {
		file  string
		month int
		row   string
		a, b  string
	}
	differs := map[string]first{}
	for _, f := range files {
		if !monthlyFile(f) {
			continue
		}
		a, err := os.ReadFile(filepath.Join(long, f))
		if err != nil {
			return "", err
		}
		b, err := os.ReadFile(filepath.Join(short, f))
		if err != nil {
			return "", err
		}
		ra, _ := readCSV(a)
		rb, _ := readCSV(b)
		header := rb[0]
		mc := slices.Index(header, "month")
		if mc < 0 || !slices.Equal(header, ra[0]) {
			return fmt.Sprintf("%s: header differs, or no month column", f), nil
		}
		byKey := map[string][]string{}
		for _, r := range ra[1:] {
			byKey[strings.Join(r[:mc+1], ",")] = r
		}
		for _, r := range rb[1:] {
			key := strings.Join(r[:mc+1], ",")
			l, ok := byKey[key]
			if !ok {
				return fmt.Sprintf("%s: row %s not in the long run", f, key), nil
			}
			m, _ := strconv.Atoi(r[mc])
			for j := mc + 1; j < len(header); j++ {
				if !cellEqual(l[j], r[j], tolerance()) {
					if d, seen := differs[header[j]]; !seen || m < d.month {
						differs[header[j]] = first{f, m, key, l[j], r[j]}
					}
				}
			}
		}
	}
	var out []string
	for _, c := range slices.Sorted(maps.Keys(differs)) {
		if _, ok := horizonColumns[c]; ok {
			continue
		}
		d := differs[c]
		out = append(out, fmt.Sprintf("%s, column %s: first differs in month %d of %d (%s): long run %s, short %s", d.file, c, d.month, months, d.row, d.a, d.b))
	}
	return strings.Join(out, "\n"), nil
}

// ---- 5. Order independence --------------------------------------------

// The in-force files reversed: the same totals (Workers 1, the same batch
// size), at a relative 1e-12 (cellEqual). Files written per record list
// the records in file order: left out.
func TestOrderIndependence(t *testing.T) {
	t.Parallel()
	golden := goldenOutputs(t)
	v := newVariant(t)
	done := map[string]bool{}
	for _, r := range goldenRuns {
		for _, l := range goldenLines(t, v.dir, r) {
			if done[l.Inforce] {
				continue
			}
			done[l.Inforce] = true
			rows := readCSVFile(t, l.Inforce)
			body := rows[1:]
			slices.Reverse(body)
			writeCSVFile(t, l.Inforce, slices.Concat(rows[:1], body))
		}
	}
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			got := v.run(t, r, nil)
			d, err := treeDiff(filepath.Join(golden, r.name), got, comparison{tol: relTol, skip: recordFiles, ignore: provenance, paths: true})
			if err != nil {
				t.Fatal(err)
			}
			// Totals are summed in record order, so reversed records can
			// move the last digit; the relation holds at relTol, which is
			// what it tests.
			check(t, "order/"+r.name, d)
		})
	}
}

// ---- Neutral operators == absent ---------------------------------------

// For each golden run: every number key a line's basis sets (a plain
// number, a list, a rule list, a from_inforce read; assumptions.
// NumericKeys) at {times: 1}, then at {plus: 0}, in a file over the line's
// assumptions, projects as that file with no key at all (16b): an
// operator that changes nothing changes no output, bit for bit.
func TestNeutralOperatorsEqualAbsent(t *testing.T) {
	t.Parallel()
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			absent, times, plus := newVariant(t), newVariant(t), newVariant(t)
			lines := goldenLines(t, absent.dir, r)
			for _, l := range lines {
				doc, _, _, err := yamlx.LoadMergedWith(l.Assumptions, assumptions.Options(nil))
				if err != nil {
					t.Fatal(err)
				}
				var keys []string
				for _, k := range assumptions.NumericKeys() {
					if !strings.Contains(k.Key, "[]") && at(doc, k.Key) != nil {
						keys = append(keys, k.Key)
					}
				}
				base, _ := filepath.Rel(absent.dir, l.Assumptions)
				child := l.Name + "_neutral.yaml"
				for _, c := range []struct {
					v  variant
					op string
				}{{absent, ""}, {times, "{times: 1}"}, {plus, "{plus: 0}"}} {
					body := "format_version: 2\nextends: " + base + "\n"
					if c.op != "" {
						m := map[string]any{}
						for _, k := range keys {
							setDotted(m, k, "OP")
						}
						text, err := yaml.Marshal(m)
						if err != nil {
							t.Fatal(err)
						}
						body += strings.ReplaceAll(string(text), "OP", c.op)
					}
					c.v.write(t, child, body)
					c.v.setLineKey(t, r.projection, l.Name, "assumptions", child)
				}
			}
			opts := func(o *runner.Options) { o.Sensitivities = "" }
			want := absent.run(t, r, opts)
			for name, v := range map[string]variant{"times 1": times, "plus 0": plus} {
				got := v.run(t, r, opts)
				diff, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true})
				if err != nil {
					t.Fatal(err)
				}
				check(t, "neutral operators/"+name+"/"+r.name, diff)
			}
		})
	}
}

// The reporting flag's guarantee (VB01_1a; EB2a: the key is valuations:):
// a model whose projection files list a valuation (a valid valuation file of
// no basis) writes the same outputs as the model without the key, on every
// golden run. A reporting spec that moves any projection output with the
// flag on and no basis turned on fails here.
//
// The run log line ("Reporting is on for this model ...") is printed by the
// CLI, not written to a file here, and the engine never reads the key, so
// run_inputs.csv carries no extra row either; the comparison is the plain
// one used by the other identities (paths: the copies are in two folders).
func TestValuationsOffEqualsAbsent(t *testing.T) {
	t.Parallel()
	for _, r := range goldenRuns {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			absent, on := newVariant(t), newVariant(t)
			on.write(t, "valuation.yaml", "format_version: 1\n")
			raw := on.read(t, r.projection)
			on.write(t, r.projection, "valuations: [{name: v, file: valuation.yaml}]\n"+raw)
			if st, err := projection.LoadSettings(on.path(r.projection)); err != nil || !st.ReportingOn() {
				t.Fatalf("the variant's valuations key is not read: %v, %v", st.Reporting, err)
			}
			want := absent.run(t, r, nil)
			got := on.run(t, r, nil)
			diff, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true})
			if err != nil {
				t.Fatal(err)
			}
			check(t, "reporting off == absent/"+r.name, diff)
		})
	}
}
