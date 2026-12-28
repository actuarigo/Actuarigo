package adequacy

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestAdequacyRows(t *testing.T) {
	cases := map[string]string{
		"ledger":      "p,,0,-4,5,authority,2024-02-29",
		"assignments": "p,s,h,0.5",
		"events":      "p,h,sale,rate,3",
		"releases":    "p,1,-2",
		"runoff":      "p,l,c,vm20,0,",
		"terminal":    "p,s,1,base,455,2,1,evidence",
	}
	read := func(ctx context.Context, k, s string) error {
		return Read(ctx, k, strings.NewReader("\ufeff"+Headers[k]+"\n"+s+"\n"), func(r Row) error {
			if k == "ledger" && (r.Total.Supplied || !r.Nonadmitted.Supplied || r.Total.Value != 0) {
				t.Fatal(r)
			}
			if k == "terminal" && !r.AllTrials && r.TrialAmount != 4.55 {
				t.Fatal(r)
			}
			return nil
		})
	}
	for k, s := range cases {
		if err := read(t.Context(), k, s); err != nil {
			t.Fatal(err)
		}
		if err := read(t.Context(), k, s+"\n"+s); err == nil {
			t.Errorf("%s accepted duplicate", k)
		}
		if err := read(t.Context(), k, s+","); err == nil {
			t.Errorf("%s accepted extra column", k)
		}
	}
	for k, s := range map[string]string{"ledger": "p,,,,,,2026-02-29", "events": "p,h,call,rate,1.5", "assignments": "p,s,h,1.1", "releases": "p,1,NaN", "runoff": "p,l,c,other,1801,1", "terminal": "p,s,1,base,all,0,0,e\n" + cases["terminal"]} {
		if err := read(t.Context(), k, s); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := read(ctx, "ledger", cases["ledger"]); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAdequacyScope(t *testing.T) {
	st := &projection.Structure{Entities: []projection.Entity{{Name: "a"}, {Name: "b"}}, Blocks: []projection.Block{
		{Name: "x", Entity: "a", Segment: "shared"}, {Name: "y", Entity: "a", Segment: "shared"}, {Name: "z", Entity: "a", Segment: "other"}, {Name: "w", Entity: "b", Segment: "shared"},
	}}
	e, err := (Election{}).Resolve("a", st)
	if err != nil || len(e.Pools) != 2 || !slices.Equal(e.Pools["shared"].Blocks, []string{"x", "y"}) {
		t.Fatalf("%v %v", e, err)
	}
	for _, blocks := range [][]string{{"x", "z"}, {"w"}, {"x", "x"}} {
		if _, err := (Election{Pools: map[string]Pool{"p": {Blocks: blocks}}}).Resolve("a", st); err == nil {
			t.Fatal(blocks)
		}
	}
	for id, b := range map[string]string{"a": "x", "b": "w"} {
		if _, err := (Election{Pools: map[string]Pool{"p": {Blocks: []string{b}}}}).Resolve(id, st); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAdequacySchema(t *testing.T) {
	p, err := Load("aat/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if p.Tax != "pre_tax" || p.Discount != "treasury_1y" || p.Release != "linear_monthly" || len(p.Files) != 7 {
		t.Fatal(p)
	}
	for name, n := range map[string]int{"coverage.csv": 12, "opening.csv": 10, "ledger.csv": 11, "path.csv": 30, "summary.csv": 20, "trials.csv": 11, "detail.csv": 10} {
		fields := p.Fields(name)
		if len(fields) != 12+n || fields[0].Name != "schema_version" || fields[11].Name != "reason" {
			t.Errorf("%s: %d fields", name, len(fields))
		}
		seen := map[string]bool{}
		for _, f := range fields {
			if seen[f.Name] || f.Label == "" || f.Unit == "" || f.Nullable != (f.Blank != "") {
				t.Fatal(f)
			}
			seen[f.Name] = true
		}
	}
}
