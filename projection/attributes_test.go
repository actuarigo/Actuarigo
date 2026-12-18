package projection

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

const (
	attrLayout = "../testdata/inforce_attributes_layout.yaml"
	attrCSV    = "../testdata/inforce_attributes.csv"
	attrBasis  = "../testdata/liability_assumptions_attributes.yaml"
)

// attrRecords are the attribute fixture's records.
func attrRecords(t *testing.T) []ModelPoint {
	t.Helper()
	return readFile(t, ProductTerm, attrLayout, attrCSV)
}

func loadBasisFile(t *testing.T, path string) *assumptions.Basis {
	t.Helper()
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sameProjection checks two results are the same, column by column.
func sameProjection(t *testing.T, what string, a, b Result) {
	t.Helper()
	if !reflect.DeepEqual(floatColumns(&a.Flows), floatColumns(&b.Flows)) || a.PV != b.PV {
		t.Errorf("%s: the projections differ (PV of outgo less premiums %v and %v)", what, a.PV.OutgoLessPremiums(), b.PV.OutgoLessPremiums())
	}
}

// The layout's attributes: read as text, trimmed, a blank cell its default.
func TestInforceAttributesRead(t *testing.T) {
	l, err := LoadInforceLayout(attrLayout)
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Attributes(); !slices.Equal(got, []string{"channel", "lapse_adj", "mort_adj", "mort_table"}) {
		t.Errorf("Attributes() = %v", got)
	}
	if got := l.AttributeSource("mort_adj"); got != "column MortAdj" {
		t.Errorf("AttributeSource = %q", got)
	}
	mps := attrRecords(t)
	byID := map[string]ModelPoint{}
	for _, mp := range mps {
		byID[mp.ID] = mp
	}
	if got := byID["T20_M50_Q"].Attrs; !reflect.DeepEqual(got, map[string]string{"mort_table": "GI", "channel": "direct", "mort_adj": "", "lapse_adj": "1.0"}) {
		t.Errorf("T20_M50_Q attributes %v (a blank channel is the default, direct)", got)
	}
	m35 := byID["T20_M35_M"]
	if got := m35.Policy().Attrs["mort_table"]; got != "GI" {
		t.Errorf("Policy().Attrs: %q", got)
	}
	// A layout without attributes gives none (the golden copy of the
	// standard layout declares none).
	for _, mp := range readFile(t, ProductTerm, "../testdata/golden/inputs/inforce/actuarigo_standard.yaml", "../testdata/modelpoints_term.csv") {
		if mp.Attrs != nil {
			t.Fatalf("%s: attributes %v from a layout that declares none", mp.ID, mp.Attrs)
		}
	}
}

func TestInforceAttributesLayoutErrors(t *testing.T) {
	raw, err := os.ReadFile(attrLayout)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ attrs, want string }{
		"case":       {"  MortTable: {column: MortTable}\n", "lower snake case"},
		"field name": {"  plan_code: {column: MortTable}\n", `"plan_code" is an in-force field's name`},
		"reserved":   {"  default: {column: MortTable}\n", "reserved rule key"},
		"no source":  {"  extra: {default: x}\n", "attributes.extra: give exactly one of column, position, start/length, or value"},
		"bad key":    {"  extra: {column: X, values: {a: b}}\n", "values"},
	} {
		p := filepath.Join(t.TempDir(), "layout.yaml")
		os.WriteFile(p, append(raw, []byte(c.attrs)...), 0o644)
		_, err := LoadInforceLayout(p)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want mention of %q", name, err, c.want)
		}
	}
	// A header without the attribute's column: the attribute reads blank,
	// and the reader says so.
	l, err := LoadInforceLayout(attrLayout)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(attrCSV)
	ir, err := NewInforceReader(strings.NewReader(strings.Replace(string(data), "MortAdj", "Adj", 1)), l)
	if err != nil {
		t.Fatalf("missing column: %v", err)
	}
	if a := ir.Absent(); len(a) != 1 || a[0] != (AbsentColumn{Name: "mort_adj", Attribute: true, Heading: "MortAdj"}) {
		t.Errorf("absent %+v", a)
	}
}

// Identity: rules on attributes give the same projection as the same
// records split into plan codes with rules on plan; and each record's
// mortality table and lapse scalar are those of its attributes.
func TestAttributeRulesIdentity(t *testing.T) {
	tables := func(name string) string { return mustAbs(t, "../testdata/tables/"+name) }
	byPlan := writeBasis(t, "liability_assumptions_term.yaml", fmt.Sprintf(`lapse:
  scalar:
    - {plan: [GI_bank, SI_bank, FU_bank], value: 1.2}
    - {value: 1.0}
mortality:
  table:
    - {plan: [GI_bank, GI_direct], sex: male, value: %s}
    - {plan: [GI_bank, GI_direct], value: %s}
    - {sex: male, value: %s}
    - {value: %s}
`, tables("2015_preneed_basic_male_alb.csv"), tables("2015_preneed_basic_female_alb.csv"), tables("ssa_2015_period_male_alb.csv"), tables("ssa_2015_period_female_alb.csv")), nil)
	attrs := engineFor(t, loadBasisFile(t, attrBasis), ProductTerm)
	plans := engineFor(t, byPlan, ProductTerm)
	for _, mp := range attrRecords(t) {
		a, err := attrs.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		split := mp
		split.PlanCode, split.Attrs = mp.Attrs["mort_table"]+"_"+mp.Attrs["channel"], nil
		b, err := plans.Project(split)
		if err != nil {
			t.Fatal(err)
		}
		sameProjection(t, mp.ID, a, b)
		wantTable := "ssa_2015_period"
		if mp.Attrs["mort_table"] == "GI" {
			wantTable = "2015_preneed_basic"
		}
		wantLapse := 1.0
		if mp.Attrs["channel"] == "bank" {
			wantLapse = 1.2
		}
		if !strings.Contains(a.Summary.MortalityTable, wantTable) || a.Summary.LapseScalar != wantLapse {
			t.Errorf("%s (%v): mortality table %s, lapse scalar %v; want %s, %v", mp.ID, mp.Attrs, a.Summary.MortalityTable, a.Summary.LapseScalar, wantTable, wantLapse)
		}
	}
}

// Attributes the basis uses split groups; the others are carried and do
// not.
func TestGroupAttributes(t *testing.T) {
	e := engineFor(t, loadBasisFile(t, attrBasis), ProductTerm)
	mps := attrRecords(t)
	base := mps[0]
	other := func(id string, change func(map[string]string)) ModelPoint {
		mp := base
		mp.ID, mp.Attrs = id, map[string]string{}
		for k, v := range base.Attrs {
			mp.Attrs[k] = v
		}
		change(mp.Attrs)
		return mp
	}
	used := other("used", func(a map[string]string) { a["mort_table"] = "SI" })
	unused := other("unused", func(a map[string]string) { a["mort_adj"] = "1.3" })
	g, err := e.Group(NewSliceSource([]ModelPoint{base, used, unused}), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for {
		mp, err := g.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		ids = append(ids, fmt.Sprintf("%s:%d", mp.ID, mp.Records))
	}
	if want := []string{base.ID + ":2", "used:1"}; !slices.Equal(ids, want) {
		t.Errorf("groups %v, want %v (a used attribute splits, an unused one merges)", ids, want)
	}
}

// from_inforce on a scalar: three records with mort_adj 0.9, 1.0 and blank
// (default 1.0) project as runs with mortality.scalar 0.9, 1.0 and 1.0.
func TestFromInforceIdentity(t *testing.T) {
	fromCol := engineFor(t, writeBasis(t, "liability_assumptions_attributes.yaml", "mortality:\n  scalar: {from_inforce: mort_adj, default: 1.0}\n", nil), ProductTerm)
	base := attrRecords(t)[1]
	for _, c := range []struct {
		adj    string
		scalar string
	}{{"0.9", "0.9"}, {"1.0", "1.0"}, {"", "1.0"}} {
		mp := base
		mp.Attrs = map[string]string{"mort_table": base.Attrs["mort_table"], "channel": base.Attrs["channel"], "mort_adj": c.adj, "lapse_adj": ""}
		got, err := fromCol.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		flat := engineFor(t, writeBasis(t, "liability_assumptions_attributes.yaml", "mortality:\n  scalar: "+c.scalar+"\n", nil), ProductTerm)
		want, err := flat.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		if g, w := got.PV.OutgoLessPremiums(), want.PV.OutgoLessPremiums(); math.Abs(g-w) > 1e-12*math.Abs(w) {
			t.Errorf("mort_adj %q: PV %v, want %v", c.adj, g, w)
		}
		sameProjection(t, "mort_adj "+c.adj, got, want)
		if got.Summary.MortalityScalar != want.Summary.MortalityScalar {
			t.Errorf("mort_adj %q: scalar %v, want %v", c.adj, got.Summary.MortalityScalar, want.Summary.MortalityScalar)
		}
	}
}

// Per-rule from_inforce mixed with value rules, and codes, which give the
// same projection as the rules they stand for.
func TestFromInforceRulesAndCodes(t *testing.T) {
	values := engineFor(t, loadBasisFile(t, "../testdata/liability_assumptions_attributes_values.yaml"), ProductTerm)
	rules := engineFor(t, loadBasisFile(t, attrBasis), ProductTerm)
	codes := engineFor(t, writeBasis(t, "liability_assumptions_attributes.yaml", "lapse:\n  scalar: {from_inforce: channel, codes: {bank: 1.2}, default: 1.0}\n", nil), ProductTerm)
	for _, mp := range attrRecords(t) {
		v, err := values.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		want := 1.0
		if mp.Attrs["channel"] == "bank" {
			want = 1.2
			if s := mp.Attrs["lapse_adj"]; s != "" {
				fmt.Sscan(s, &want)
			}
		}
		if v.Summary.LapseScalar != want {
			t.Errorf("%s: lapse scalar %v, want %v", mp.ID, v.Summary.LapseScalar, want)
		}
		a, err := rules.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		c, err := codes.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		sameProjection(t, mp.ID+": codes and rules", a, c)
	}
}

// A record whose attribute no rule takes, or whose value fails the
// loader's check, is a record error: a rejected row under reject_rows, and
// a stop naming its line otherwise.
func TestAttributeRecordErrors(t *testing.T) {
	data, err := os.ReadFile(attrCSV)
	if err != nil {
		t.Fatal(err)
	}
	// T30_M35_A: mort_adj -0.5 (mortality.scalar must not be negative).
	text := strings.Replace(string(data), ",SI,bank,0.95,1.2", ",SI,bank,-0.5,1.2", 1)
	l, err := LoadInforceLayout(attrLayout)
	if err != nil {
		t.Fatal(err)
	}
	b := writeBasis(t, "liability_assumptions_attributes.yaml", `mortality:
  scalar: {from_inforce: mort_adj, default: 1.0}
lapse:
  scalar: {from_inforce: mort_table, codes: {GI: 1.0, SI: 1.1}}
`, nil)
	read := func(reject bool) ([]string, []string, error) {
		ir, err := NewInforceReader(strings.NewReader(text), l)
		if err != nil {
			t.Fatal(err)
		}
		if err := ir.SetProduct(ProductTerm); err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(b)
		var reasons []string
		if reject {
			ir.Reject = func(r Rejection) {
				reasons = append(reasons, fmt.Sprintf("%d: %s", r.Line, r.Reason))
			}
		}
		var ids []string
		for {
			mp, err := ir.Next()
			if err == io.EOF {
				return ids, reasons, nil
			}
			if err != nil {
				return ids, reasons, err
			}
			ids = append(ids, mp.ID)
		}
	}
	ids, reasons, err := read(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 6 || len(reasons) != 2 {
		t.Fatalf("accepted %v, rejected %v", ids, reasons)
	}
	for _, want := range []string{`6: T30_M35_A: mortality.scalar: in-force attribute mort_adj = "-0.5": mortality.scalar = -0.5 must not be negative`,
		`9: T2065_M55_A: lapse.scalar: in-force attribute mort_table = "FU" is not in codes, and there is no default`} {
		if !slices.Contains(reasons, want) {
			t.Errorf("rejected %q, want %q", reasons, want)
		}
	}
	if _, _, err := read(false); err == nil || !strings.Contains(err.Error(), "in-force line 6: T30_M35_A: mortality.scalar") {
		t.Errorf("without reject_rows: %v", err)
	}
}

// The warning: an attribute read by from_inforce with many values makes
// grouping close to seriatim.
func TestAttributeSpreadWarning(t *testing.T) {
	e := engineFor(t, writeBasis(t, "liability_assumptions_attributes.yaml", "lapse:\n  scalar: {from_inforce: lapse_adj, default: 1.0}\n", nil), ProductTerm)
	base := attrRecords(t)[0]
	group := func(values func(i int) string) []string {
		var mps []ModelPoint
		for i := range 100 {
			mp := base
			mp.ID = fmt.Sprintf("R%d", i)
			mp.Attrs = map[string]string{"mort_table": "GI", "channel": "direct", "mort_adj": "", "lapse_adj": values(i)}
			mps = append(mps, mp)
		}
		g, err := e.Group(NewSliceSource(mps), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for {
			if _, err := g.Next(); err != nil {
				break
			}
		}
		return g.Stats().Warnings
	}
	warns := group(func(i int) string { return fmt.Sprintf("%.2f", 0.5+float64(i)/100) })
	if len(warns) != 1 || !strings.Contains(warns[0], "grouping is close to seriatim because lapse.scalar reads in-force attribute lapse_adj (more than 50 distinct values in 100 records)") {
		t.Errorf("100 distinct values: %v", warns)
	}
	if warns := group(func(i int) string { return []string{"0.9", "1.1"}[i%2] }); len(warns) != 0 {
		t.Errorf("2 distinct values: %v", warns)
	}
}

// New business cells read the line's layout: their attributes too, checked
// against the basis as an in-force record's are.
func TestCellsAttributes(t *testing.T) {
	l, err := LoadInforceLayout(attrLayout)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(attrCSV)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		cols := strings.Split(line, ",")
		cols = append(cols[1:4], cols[5:]...) // no id or issue_date
		w := "1"
		if i == 0 {
			w = "weight"
		}
		b.WriteString(strings.Join(append(cols, w), ",") + "\n")
	}
	cells, err := ReadCells(strings.NewReader(b.String()), l, ProductTerm, loadBasisFile(t, attrBasis))
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 8 || cells[0].ModelPoint.Attrs["mort_table"] != "GI" || cells[2].ModelPoint.Attrs["channel"] != "direct" {
		t.Errorf("cells' attributes: %d cells, %v %v", len(cells), cells[0].ModelPoint.Attrs, cells[2].ModelPoint.Attrs)
	}
	// A code no rule takes is the cell's error.
	_, err = ReadCells(strings.NewReader(strings.Replace(b.String(), ",GI,", ",XX,", 1)), l, ProductTerm, loadBasisFile(t, attrBasis))
	if err == nil || !strings.Contains(err.Error(), "cells line 2") || !strings.Contains(err.Error(), "mortality.table: no rule matches") {
		t.Errorf("a bad code: %v", err)
	}
}
