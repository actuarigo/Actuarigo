// Package invariants holds the invariant suite (SPEC_40i): pairs of runs
// whose answers must agree whatever the assumptions are, on in-force
// records generated from the golden lines (generate_test.go). An invariant
// needs no expected number, so it cannot inherit an error of the spec the
// engine was built from; a relation that fails is a finding. Test-only.
//
// The relations, one file each: the roll-forward (rollforward_test.go),
// the issue day (issueday_test.go), the heterogeneous split
// (split_test.go), grouped against seriatim (grouping_test.go), zero
// reinsurance (reinsurance_test.go), the closed block
// (closedblock_test.go) and the policy count scaling (scaling_test.go).
// A relation that fails on main is kept as a known finding (known_test.go)
// with its first differing cell, as internal/drift's metamorphic relations
// are.
//
// go test ./internal/invariants runs the pairwise record set (well under
// a minute); -invariants.full runs the exhaustive one, for a release.
package invariants

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

var full = flag.Bool("invariants.full", false, "run the exhaustive generated record set (a release check), not the pairwise one")

const (
	// inputsDir holds the golden inputs, the bases every generated line
	// runs on (testdata/golden/README.md).
	inputsDir   = "../../testdata/golden/inputs"
	expectedDir = "../../testdata/golden/expected"
	tablesDir   = "../../tables"
	// batch is every run's batch size: fixed, so that the order policies
	// are merged in does not depend on the default.
	batch = 100
	// horizonYears is every generated run's horizon: shorter than the
	// golden runs', which is all the relations need.
	horizonYears = 10
	// rollTiming is every generated run's cash_flow_timing (τ).
	rollTiming = 0.5
)

func TestMain(m *testing.M) {
	flag.Parse()
	// Every run here also checks the written-set flags.
	projection.SetVerifyWrittenSets(true)
	os.Exit(m.Run())
}

// ---- The golden lines, as templates -----------------------------------

// template is a golden line the generator builds records from: its bases
// (paths relative to the inputs folder) and its records, as field values.
type template struct {
	name                              string // the line's name in a generated projection (unique)
	run                               string // the golden run it is from (testdata/golden/expected/<run>)
	golden                            string // its name in that run
	product                           string
	basis, reinsurance, nonforfeiture string
	reserve                           projection.ReserveSetting // the golden line's, its statutory_basis relative
	// fields are the fields its golden layout maps, in catalog order.
	fields  []string
	records []record
	// states are the product states the generator may put a record in
	// (generate_test.go): only those the line's basis takes.
	states []string
	// modes are the premium modes a record may be given; nil keeps the
	// record's own.
	modes []string
	// spia is set on a payout annuity line: timing and frequency vary.
	spia bool
}

// record is one in-force record's fields, as text in engine form (dates
// YYYY-MM-DD), by field name.
type record map[string]string

func (r record) clone() record {
	out := make(record, len(r))
	for k, v := range r {
		out[k] = v
	}
	return out
}

// templateLine names a golden line and what the generator varies on it.
type templateLine struct {
	name, run, projection, golden string
	states                        []string
	modes                         []string
}

var periodic = []string{"annual", "semiannual", "quarterly", "monthly"}

// templateLines are the golden lines the suite builds on: every product,
// and each of the account value features the golden runs reach (loans,
// guarantees, GLWB, flexible premiums). Their states are those their bases
// take (generate_test.go's states).
var templateLines = []templateLine{
	{name: "preneed", run: "main", projection: "projection.yaml", golden: "preneed", states: []string{stLoanNear}, modes: append([]string{"single"}, periodic...)},
	{name: "term", run: "main", projection: "projection.yaml", golden: "term", modes: periodic},
	{name: "endowment", run: "main", projection: "projection.yaml", golden: "endowment", modes: periodic},
	{name: "spia", run: "main", projection: "projection.yaml", golden: "spia"},
	{name: "fda_glwb", run: "main", projection: "projection.yaml", golden: "fda", states: []string{stThinAV, stBelowDeductions, stBaseAboveAV, stGLWBStarted, stGLWBNotStarted}},
	{name: "ulsg", run: "main", projection: "projection.yaml", golden: "ulsg", states: []string{stThinAV, stBelowDeductions, stDeficit, stLoanNear}, modes: periodic},
	{name: "fia_glwb", run: "main", projection: "projection.yaml", golden: "fia", states: []string{stThinAV, stBelowDeductions, stBaseAboveAV, stGLWBStarted, stGLWBNotStarted}},
	{name: "fia_flex", run: "main", projection: "projection.yaml", golden: "fia_flex", states: []string{stThinAV, stBelowDeductions}, modes: periodic},
	{name: "iul", run: "main", projection: "projection.yaml", golden: "iul", states: []string{stThinAV, stBelowDeductions}, modes: periodic},
	{name: "iswl", run: "main", projection: "projection.yaml", golden: "iswl", states: []string{stThinAV, stBelowDeductions}, modes: periodic},
	{name: "wl_par", run: "par", projection: "projection_par.yaml", golden: "wl_par", modes: periodic},
	{name: "wl_bonus", run: "par", projection: "projection_par.yaml", golden: "wl_bonus", modes: periodic},
	{name: "wl", run: "wl", projection: "projection_wl.yaml", golden: "wl", modes: periodic},
	{name: "term_plt", run: "plt", projection: "projection_plt.yaml", golden: "term_plt", modes: periodic},
	{name: "fda_flex", run: "av", projection: "projection_av.yaml", golden: "fda_flex", states: []string{stThinAV, stBelowDeductions}, modes: periodic},
	{name: "ul", run: "av", projection: "projection_av.yaml", golden: "ul", states: []string{stThinAV, stBelowDeductions}, modes: periodic},
	{name: "iul_loans", run: "av", projection: "projection_av.yaml", golden: "iul", states: []string{stThinAV, stBelowDeductions, stLoanNear}, modes: periodic},
	{name: "iswl_loans", run: "av", projection: "projection_av.yaml", golden: "iswl", states: []string{stThinAV, stBelowDeductions, stLoanNear}, modes: periodic},
}

var (
	templatesOnce sync.Once
	templatesAll  []*template
	templatesErr  error
)

// templates reads the template lines' bases and records from the golden
// inputs, once.
func templates(t *testing.T) []*template {
	t.Helper()
	templatesOnce.Do(func() {
		for _, tl := range templateLines {
			tp, err := readTemplate(tl)
			if err != nil {
				templatesErr = fmt.Errorf("template %s: %w", tl.name, err)
				return
			}
			templatesAll = append(templatesAll, tp)
		}
	})
	if templatesErr != nil {
		t.Fatal(templatesErr)
	}
	return templatesAll
}

func templateNamed(t *testing.T, name string) *template {
	t.Helper()
	for _, tp := range templates(t) {
		if tp.name == name {
			return tp
		}
	}
	t.Fatalf("no template line %s", name)
	return nil
}

func readTemplate(tl templateLine) (*template, error) {
	s, err := projection.LoadSettings(filepath.Join(inputsDir, tl.projection))
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(inputsDir)
	if err != nil {
		return nil, err
	}
	rel := func(p string) string {
		if p == "" || p == "none" {
			return p
		}
		if !filepath.IsAbs(p) {
			p, _ = filepath.Abs(p)
		}
		r, err := filepath.Rel(abs, p)
		if err != nil {
			return p
		}
		return filepath.ToSlash(r)
	}
	for _, l := range s.Lines {
		if l.Name != tl.golden {
			continue
		}
		tp := &template{name: tl.name, run: tl.run, golden: tl.golden, product: l.Product,
			basis: rel(l.Assumptions), reinsurance: rel(l.ReinsuranceFile()), nonforfeiture: rel(l.Nonforfeiture),
			states: tl.states, modes: tl.modes, spia: l.Product == projection.ProductSPIA}
		tp.reserve = l.Reserve
		if l.Reserve.StatutoryBasis != "" {
			tp.reserve.StatutoryBasis = rel(l.Reserve.StatutoryBasis)
		}
		tp.fields, tp.records, err = readRecords(l.Inforce, l.InforceLayout)
		if err != nil {
			return nil, err
		}
		return tp, nil
	}
	return nil, fmt.Errorf("%s has no line %s", tl.projection, tl.golden)
}

// layoutField is a field of an in-force layout as the golden layouts write
// it: a column or a constant (none of them uses a code table or a scale;
// readRecords refuses one that does).
type layoutField struct {
	Column     *string `yaml:"column"`
	Value      any     `yaml:"value"`
	DateFormat string  `yaml:"date_format"`
	Values     any     `yaml:"values"`
	Scale      any     `yaml:"scale"`
	Separator  *string `yaml:"separator"`
}

// readRecords reads an in-force file through its layout into field values.
func readRecords(inforce, layoutPath string) ([]string, []record, error) {
	raw, err := os.ReadFile(layoutPath)
	if err != nil {
		return nil, nil, err
	}
	var l struct {
		Fields map[string]layoutField `yaml:"fields"`
	}
	if err := yaml.Unmarshal(raw, &l); err != nil {
		return nil, nil, err
	}
	var fields []string
	for _, n := range projection.FieldNames() {
		if f, ok := l.Fields[n]; ok {
			if f.Values != nil || f.Scale != nil || (f.Separator != nil && *f.Separator != "|") || (f.DateFormat != "" && f.DateFormat != "YYYY-MM-DD") {
				return nil, nil, fmt.Errorf("%s: field %s uses a code table, a scale, a separator or a date format the generator does not read", layoutPath, n)
			}
			fields = append(fields, n)
		}
	}
	rows, err := readCSVFile(inforce)
	if err != nil {
		return nil, nil, err
	}
	var out []record
	for _, row := range rows[1:] {
		r := record{}
		for _, n := range fields {
			f := l.Fields[n]
			if f.Column != nil {
				j := slices.Index(rows[0], *f.Column)
				if j < 0 {
					return nil, nil, fmt.Errorf("%s: no column %s", inforce, *f.Column)
				}
				r[n] = row[j]
			} else if f.Value != nil {
				r[n] = fmt.Sprint(f.Value)
			}
		}
		out = append(out, r)
	}
	return fields, out, nil
}

// ---- A model: a copy of the golden inputs to write generated files into

// model is the golden inputs linked into a temporary folder, at the same
// depth below tables/, so that the bases' table paths still resolve.
// Generated projections, layouts and in-force files are written into it
// (write replaces a link, never writes through it to testdata/).
type model struct {
	dir string
}

func newModel(t *testing.T) *model {
	t.Helper()
	root := t.TempDir()
	m := &model{dir: filepath.Join(root, "testdata", "golden", "inputs")}
	if err := linkDir(inputsDir, m.dir); err != nil {
		t.Fatal(err)
	}
	if err := linkDir(tablesDir, filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(m.dir, "gen"), 0o755); err != nil {
		t.Fatal(err)
	}
	return m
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

// linkDir links every file under src from the same place under dst.
func linkDir(src, dst string) error {
	abs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	return filepath.WalkDir(abs, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(abs, p)
		q := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(q), 0o755); err != nil {
			return err
		}
		return os.Symlink(p, q)
	})
}

func (m *model) path(f string) string { return filepath.Join(m.dir, filepath.FromSlash(f)) }

func (m *model) write(t *testing.T, f, body string) {
	t.Helper()
	p := m.path(f)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	// A golden input is linked: replace the link, never write through it.
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (m *model) read(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(m.path(f))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// genLine is a line of a generated projection: a template's bases (or
// others in their place) over generated records.
type genLine struct {
	tp      *template
	name    string // "" is the template's
	records []record
	// basis, reinsurance and reserveMethod replace the template's when
	// set ("none" for no reinsurance).
	basis, reinsurance, reserveMethod string
}

func (g genLine) lineName() string {
	if g.name != "" {
		return g.name
	}
	return g.tp.name
}

// projectionSpec is a generated projection file.
type projectionSpec struct {
	file      string // its name in the model folder
	valuation time.Time
	horizon   int // years; 0 is horizonYears
	// interest and index replace the golden scenario files when set.
	interest, index string
	lines           []genLine
}

// writeProjection writes a projection file, each line's layout and its
// in-force file into the model.
func (m *model) writeProjection(t *testing.T, p projectionSpec) {
	t.Helper()
	interest, index := "interest_scenarios_3.yaml", "index_scenarios.yaml"
	if p.interest != "" {
		interest = p.interest
	}
	if p.index != "" {
		index = p.index
	}
	horizon := p.horizon
	if horizon == 0 {
		horizon = horizonYears
	}
	stem := strings.TrimSuffix(p.file, ".yaml")
	var b strings.Builder
	fmt.Fprintf(&b, "# Generated by internal/invariants.\nvaluation_date: %s\nhorizon_years: %d\ntime_step: monthly\ncash_flow_timing: %v\n\n", p.valuation.Format(time.DateOnly), horizon, rollTiming)
	fmt.Fprintf(&b, "scenarios:\n  interest: %s\n  index: %s\n  run: 1\n\nlines_of_business:\n", interest, index)
	for _, l := range p.lines {
		name := l.lineName()
		inforce := "gen/" + stem + "_" + name + ".csv"
		layoutFile := "gen/" + stem + "_" + name + "_layout.yaml"
		fields := writeInforce(t, m.path(inforce), l.tp, l.records)
		m.write(t, layoutFile, layoutYAML(fields))
		basis, reins, reserve := l.tp.basis, l.tp.reinsurance, l.tp.reserve
		if l.basis != "" {
			basis = l.basis
		}
		if l.reinsurance != "" {
			reins = l.reinsurance
		}
		if l.reserveMethod != "" {
			reserve = projection.ReserveSetting{Method: l.reserveMethod}
		}
		fmt.Fprintf(&b, "  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n", name, l.tp.product, inforce, layoutFile, basis)
		if reins != "" && reins != "none" {
			fmt.Fprintf(&b, "    reinsurance: %s\n", reins)
		}
		for _, kv := range [][2]string{{"reserve_method", reserve.Method}, {"reserve_anchor", reserve.Anchor},
			{"reserve_anchor_missing_groups", reserve.AnchorMissingGroups}, {"statutory_basis", reserve.StatutoryBasis}} {
			if kv[1] != "" {
				fmt.Fprintf(&b, "    %s: %s\n", kv[0], kv[1])
			}
		}
		if l.tp.nonforfeiture != "" {
			fmt.Fprintf(&b, "    nonforfeiture: %s\n", l.tp.nonforfeiture)
		}
	}
	m.write(t, p.file, b.String())
}

// dateFields are the in-force fields that are dates.
var dateFields = map[string]bool{"issue_date": true, "first_payment_date": true}

// layoutYAML is a layout reading every field from the column of its name.
func layoutYAML(fields []string) string {
	var b strings.Builder
	b.WriteString("# Generated by internal/invariants: every field from the column of its name.\nname: \"generated\"\n\nfile:\n  type: delimited\n  delimiter: \",\"\n  header: true\n\nfields:\n")
	for _, f := range fields {
		if dateFields[f] {
			fmt.Fprintf(&b, "  %s: {column: %s, date_format: YYYY-MM-DD}\n", f, f)
		} else {
			fmt.Fprintf(&b, "  %s: {column: %s}\n", f, f)
		}
	}
	return b.String()
}

// writeInforce writes records as a CSV with a column per field
// (writeInforceFields). It returns the fields.
func writeInforce(t *testing.T, path string, tp *template, records []record) []string {
	t.Helper()
	fields := writeInforceFields(tp, records)
	rows := [][]string{fields}
	for _, r := range records {
		row := make([]string, len(fields))
		for j, f := range fields {
			row[j] = r[f]
		}
		rows = append(rows, row)
	}
	if err := writeCSVFile(path, rows); err != nil {
		t.Fatal(err)
	}
	return fields
}

// writeInforceFields are the columns of a generated in-force file: the
// template's fields and any other a record sets, in catalog order.
func writeInforceFields(tp *template, records []record) []string {
	set := map[string]bool{}
	for _, f := range tp.fields {
		set[f] = true
	}
	for _, r := range records {
		for f, v := range r {
			if v != "" {
				set[f] = true
			}
		}
	}
	var fields []string
	for _, n := range projection.FieldNames() {
		if set[n] {
			fields = append(fields, n)
		}
	}
	return fields
}

// runOpts are a generated run's options.
type runOpts struct {
	detail     bool   // every policy's monthly detail
	seriatim   bool   // no grouping
	financials string // "" is none
}

// run runs a generated projection into a temporary folder.
func (m *model) run(t *testing.T, projectionFile string, o runOpts) string {
	t.Helper()
	out, err := m.tryRun(t, projectionFile, o)
	if err != nil {
		t.Fatalf("run %s: %v", projectionFile, err)
	}
	return out
}

func (m *model) tryRun(t *testing.T, projectionFile string, o runOpts) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), strings.TrimSuffix(projectionFile, ".yaml"))
	opts := runner.Options{
		Projection:    m.path(projectionFile),
		Nonforfeiture: m.path("nonforfeiture/preneed_us_snfl.yaml"),
		Financials:    "none",
		Out:           out,
		PolicySummary: true,
		Seriatim:      o.seriatim,
		RejectRows:    true,
		Workers:       1,
		Batch:         batch,
		Log:           io.Discard,
	}
	if o.detail {
		opts.Detail = "all"
	}
	if o.financials != "" {
		opts.Financials = m.path(o.financials)
	}
	if err := runner.Check(opts); err != nil {
		return "", err
	}
	err := runner.Run(context.Background(), opts)
	keep(t, m, out)
	return out, err
}

// keep copies a run's output folder and the model's generated files under
// $INVARIANTS_KEEP/<test name>/ when that is set, to look into a finding.
func keep(t *testing.T, m *model, out string) {
	dir := os.Getenv("INVARIANTS_KEEP")
	if dir == "" {
		return
	}
	dst := filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "_"))
	if err := copyDir(out, filepath.Join(dst, filepath.Base(out))); err != nil {
		t.Logf("keep: %v", err)
	}
	if err := copyDir(m.path("gen"), filepath.Join(dst, "gen")); err != nil {
		t.Logf("keep: %v", err)
	}
}

// rejected counts each line's rejected records in a run's output
// (rejected_records.csv), by line.
func rejected(t *testing.T, out string) map[string]int {
	t.Helper()
	got := map[string]int{}
	files, _ := filepath.Glob(filepath.Join(out, "*", "rejected_records.csv"))
	for _, f := range files {
		rows, err := readCSVFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got[filepath.Base(filepath.Dir(f))] = len(rows) - 1
	}
	return got
}

// rejectReasons are the distinct reasons in a rejected_records.csv (at
// most three), with the first record rejected for each.
func rejectReasons(t *testing.T, path string) string {
	t.Helper()
	rows, err := readCSVFile(path)
	if err != nil {
		return err.Error()
	}
	rc := slices.Index(rows[0], "reason")
	if rc < 0 {
		rc = len(rows[0]) - 1
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range rows[1:] {
		reason := r[rc]
		if i := strings.Index(reason, ": "); i >= 0 && strings.Contains(reason[:i], "_") {
			reason = reason[i+2:]
		}
		if seen[reason] || len(out) == 3 {
			continue
		}
		seen[reason] = true
		out = append(out, r[0]+": "+r[rc])
	}
	return strings.Join(out, "; ")
}

// ---- Numbers -----------------------------------------------------------

func num(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return f
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
