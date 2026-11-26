package gui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
)

// wordsText is a read-back's text.
func wordsText(ps []wordPart) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Text)
	}
	return b.String()
}

// A bond class's Principal, Coupon and Calls read-backs count what the file
// says, as the engine reads it: sinking funds (and the par they repay in
// the first year), the principal schedule file's assets, the callable bonds
// (a call schedule's too) and the earliest call date; Holdings says
// make-whole spreads are read and not modelled.
func TestBondClassWords(t *testing.T) {
	s, _ := scheduledModel(t)
	ps, _, err := modelAssets(s.files(), s.modelPath())
	if err != nil {
		t.Fatal(err)
	}
	val, _ := time.Parse("2006-01-02", "2027-01-31")
	var sum *classSummary
	for _, p := range ps {
		for _, c := range p.Classes {
			if c.Name == "scheduled_bonds" {
				sum = summarizeClass(s.files(), filepath.Dir(s.modelPath()), c, p, val)
			}
		}
	}
	if sum == nil || sum.bonds == nil {
		t.Fatalf("no bond facts: %+v", sum)
	}
	b := sum.bonds
	if b.bonds != 7 || b.sinking != 3 || b.scheduled != 1 || b.callable != 2 || b.fromSchedule != 1 || b.fixed != 7 || b.floating != 0 || b.earliestCall != "2027-07-31" {
		t.Errorf("counts %+v", b)
	}
	// S2's first sink (2027-03-31) repays 0.15 of its original par, 150,000;
	// S1's (2027-06-30) 100,000; C2 starts in 2030.
	if b.sinkYear1 != 250000 {
		t.Errorf("par repaid by sinks in year 1: %v, want 250000", b.sinkYear1)
	}
	cx := &classContext{typ: assets.ClassBonds, name: "scheduled_bonds", bonds: []assets.Bond{{}}, facts: b, val: val}
	for _, c := range []struct {
		fn   func(*classContext, map[string]any) described
		want string
	}{
		{describeBondPrincipal, "3 bonds sink, 1 has a schedule from the file; sinks repay $250,000 of par in year 1."},
		{describeBondCalls, "2 bonds are callable, 1 takes its prices from the call schedule; the earliest call date is 2027-07-31."},
		{describeSinkFormula, "Sink dates run from the start date every 12 ÷ sinks a year months to the last before maturity; each repays the sink amount, capped at the par left; what is left is repaid at maturity."},
	} {
		if got := c.fn(cx, nil).Text; got != c.want {
			t.Errorf("read-back %q, want %q", got, c.want)
		}
	}
	if got := wordsText(sum.Words.Holdings); !strings.Contains(got, "; make-whole spreads are read and not modelled.") {
		t.Errorf("the Holdings read-back %q", got)
	}
	// A CML class has none of these.
	cml := classSummaryOf(t, s, "scheduled_mortgages")
	if cml.bonds != nil || strings.Contains(wordsText(cml.Words.Holdings), "make-whole") {
		t.Errorf("the CML class: %+v", cml.Words)
	}
	// The varies-by conditions the file reads, with their values.
	if d, ok := sum.Dims["rating"].(*fieldSummary); !ok || !slices.Equal(d.Values, []string{"A", "AA", "BBB"}) {
		t.Errorf("rating dim %+v", sum.Dims["rating"])
	}
	if _, ok := sum.Dims["kind"]; ok {
		t.Errorf("dims %v: a condition no holdings field reads", sum.Dims)
	}
}

// The bond classes' rows: Principal's groups and formula, Coupon's, Calls'
// with the call threshold, and Credit's own default rate; the same for
// Schedule BA debt; a CML class draws none of it.
func TestBondClassLayout(t *testing.T) {
	rows := func(typ, sec string) (keys, labels []string, formulas int) {
		for _, s := range classLayout(typ).Sections {
			if s.ID != sec {
				continue
			}
			for _, b := range s.Blocks {
				for _, it := range b.Items {
					switch it.Kind {
					case itemFormula:
						formulas++
					case itemReadBack:
					case itemCrumb:
						keys = append(keys, it.SubPage)
						labels = append(labels, it.Label)
					case itemFeature, itemElsewhere:
					default:
						keys = append(keys, it.Key)
						labels = append(labels, it.Label)
					}
				}
			}
		}
		return
	}
	for _, typ := range []string{assets.ClassBonds, assets.ClassScheduleBA} {
		for sec, want := range map[string][]string{
			asecPrincipal: {"maturity_date", "sink_start_date", "sink_amount", "sink_frequency", "sink_basis", "original_par", "principal_schedule"},
			asecCoupon:    {"coupon_type", "coupon_rate", "frequency", "index", "spread", "cap", "floor"},
			asecCalls:     {"call_date", "call_price", "call_schedule", "calls.threshold"},
		} {
			keys, _, f := rows(typ, sec)
			if !slices.Equal(keys, want) || f != 1 {
				t.Errorf("%s %s: rows %v and %d formula lines, want %v and one", typ, sec, keys, f, want)
			}
		}
		keys, labels, _ := rows(typ, asecCredit)
		if i := slices.Index(keys, "default_rate"); i < 0 || labels[i] != "Own default rate" || i < slices.Index(keys, "defaults.rate") {
			t.Errorf("%s Credit: %v %v", typ, keys, labels)
		}
	}
	if keys, _, f := rows(assets.ClassCML, asecCalls); len(keys) != 0 || f != 0 {
		t.Errorf("a CML class has Calls rows: %v", keys)
	}
}
