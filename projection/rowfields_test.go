package projection

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// badRowFixture is one file of testdata/inforce_bad: a small in-force file
// whose last row a check rejects, the line it is read on, and what the
// rejection must say.
type badRowFixture struct {
	Product string `yaml:"product"`
	// Basis is a liability basis under testdata the reader checks the
	// records against (SetBasis), when the check needs one.
	Basis string `yaml:"basis"`
	// Specs replace or add a field's layout entry (a code table, a scale,
	// a constant); every other header column maps to the field of its name.
	Specs map[string]string `yaml:"specs"`
	// Attributes are header columns that are in-force attributes.
	Attributes []string `yaml:"attributes"`
	Rows       string   `yaml:"rows"`
	// Reason is the rejection's text, as it was before rejections named
	// their fields (it must not move); Fields what it names.
	Reason string   `yaml:"reason"`
	Fields []string `yaml:"fields"`
	// Values are the raw values of the named fields, where the test checks
	// them.
	Values map[string]string `yaml:"values"`
}

// fixtureValuation is the valuation date the fixtures are read at (the
// duration 0 check).
var fixtureValuation = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// readBadFixture reads a fixture's rows and returns the fixture and its
// rejections.
func readBadFixture(t *testing.T, path string) (badRowFixture, []Rejection) {
	t.Helper()
	var fx badRowFixture
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := yamlx.Parse(raw, path, &fx); err != nil {
		t.Fatal(err)
	}
	header := strings.Split(strings.SplitN(fx.Rows, "\n", 2)[0], ",")
	var b strings.Builder
	b.WriteString("name: bad row fixture\nfile: {type: delimited, header: true}\nfields:\n")
	specs := map[string]string{}
	for _, h := range header {
		if !strings.HasPrefix(h, "@") {
			specs[h] = "{column: " + h + "}"
			if h == "issue_date" || h == "first_payment_date" {
				specs[h] = "{column: " + h + ", date_format: YYYY-MM-DD}"
			}
		}
	}
	for k, v := range fx.Specs {
		specs[k] = v
	}
	names := make([]string, 0, len(specs))
	for k := range specs {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		b.WriteString("  " + k + ": " + specs[k] + "\n")
	}
	if len(fx.Attributes) > 0 {
		b.WriteString("attributes:\n")
		for _, a := range fx.Attributes {
			b.WriteString("  " + a + ": {column: \"@" + a + "\"}\n")
		}
	}
	l, err := ParseInforceLayout([]byte(b.String()), path+" (layout)")
	if err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	ir, err := NewInforceReader(strings.NewReader(fx.Rows), l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(fx.Product); err != nil {
		t.Fatal(err)
	}
	if fx.Basis != "" {
		basis, err := assumptions.LoadBasis(filepath.Join("..", "testdata", fx.Basis))
		if err != nil {
			t.Fatal(err)
		}
		ir.SetBasis(basis)
	}
	ir.SetValuationDate(fixtureValuation)
	var got []Rejection
	ir.Reject = func(r Rejection) { got = append(got, r) }
	for {
		if _, err := ir.Next(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	return fx, got
}

func badRowFixtures(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob("../testdata/inforce_bad/*.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures (%v)", err)
	}
	return paths
}

// Every check that can reject a row says which fields it is about, in a
// message whose text did not move when the fields were added: each fixture
// in testdata/inforce_bad is rejected once, on its last row, with its
// reason and fields.
func TestRejectionFields(t *testing.T) {
	for _, path := range badRowFixtures(t) {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".yaml"), func(t *testing.T) {
			fx, got := readBadFixture(t, path)
			if len(got) != 1 {
				t.Fatalf("%d rejections %+v, want 1", len(got), got)
			}
			r := got[0]
			if r.Reason != fx.Reason {
				t.Errorf("reason\n %q\nwant\n %q", r.Reason, fx.Reason)
			}
			if !reflect.DeepEqual(r.Fields, fx.Fields) {
				t.Errorf("fields %q, want %q", r.Fields, fx.Fields)
			}
			for k, v := range fx.Values {
				if r.Values[k] != v {
					t.Errorf("value of %s %q, want %q (values %q)", k, r.Values[k], v, r.Values)
				}
			}
		})
	}
}

// The coverage guard: no fixture's rejection has nil Fields. A new check
// that can reject a row needs a fixture in testdata/inforce_bad (one small
// file, see badRowFixture); a check that names no fields then fails here.
func TestRejectionsNameFields(t *testing.T) {
	for _, path := range badRowFixtures(t) {
		_, got := readBadFixture(t, path)
		if len(got) == 0 {
			t.Errorf("%s: no row rejected", path)
		}
		for _, r := range got {
			if r.Fields == nil {
				t.Errorf("%s: line %d rejected naming no field: %s", path, r.Line, r.Reason)
			}
		}
	}
}

// FieldError keeps the message and the chain.
func TestFieldError(t *testing.T) {
	base := errors.New("X: graded is off, so graded_pcts must be blank")
	err := fieldErr(base, "graded", "graded_pcts")
	var fe *FieldError
	if err.Error() != base.Error() || !errors.Is(err, base) || !errors.As(err, &fe) || !reflect.DeepEqual(fe.Fields, []string{"graded", "graded_pcts"}) {
		t.Fatalf("%v %+v", err, fe)
	}
	if fieldErr(nil, "x") != nil {
		t.Fatal("fieldErr(nil) is not nil")
	}
}
