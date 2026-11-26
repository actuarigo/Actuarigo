package runner

import (
	"context"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A record's values (Model.RecordValues: what the VM-20 net premium
// reserve per record reads) are those its whole monthly output gives,
// field by field, exact, for records that leave in force well before the
// horizon (10- and 20-year terms past their cover, which stop once none is
// in force) as for one that does not: the VM-20 term fixture, its NPR with
// a YRT credit and a monthly premium's deferred premium asset.
func TestRecordValuesEqualMonthlyOutput(t *testing.T) {
	ctx := context.Background()
	m, err := LoadModel(Options{Projection: "../../testdata/us_stat/fixture_vm20_term.yaml", Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 2, Batch: 2})
	if err != nil {
		t.Fatal(err)
	}
	const line = "us_vm20_term"
	_, pl, _, err := m.prepare(ctx, LineRun{Line: line}, false)
	if err != nil {
		t.Fatal(err)
	}
	var mps []projection.ModelPoint
	if _, err := m.Records(line, func(mp *projection.ModelPoint) error { mps = append(mps, *mp); return nil }); err != nil {
		t.Fatal(err)
	}
	// What the step read of the whole monthly output (the monthly detail
	// mode, every month projected).
	want := map[string]projection.RecordValues{}
	ended := 0
	for _, mp := range mps {
		r, err := pl.engine.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		v := projection.RecordValues{ModelPointID: r.ModelPointID, Summary: r.Summary}
		if f := r.Flows.NPR; f != nil {
			v.NPR = true
			v.OpeningCredit, v.DETDeathsPE, v.DETDeathsCSO = f.OpeningCredit, f.DETDeathsPE, f.DETDeathsCSO
			if len(f.DETNetPremiums) == len(f.MinimumNPR) {
				v.DET = true
				for t := range f.DETNetPremiums {
					v.DETNet += f.DETNetPremiums[t]
					v.DETGross += f.DETGrossPremiums[t]
				}
			}
		}
		if d := r.Flows.DeferredPremium; d != nil {
			v.DeferredPremium, v.DeferredPremiumOpening = true, d.Opening
		}
		want[mp.ID] = v
		if n := len(r.Flows.InForce); n > 0 && r.Flows.InForce[n/2] == 0 {
			ended++
		}
	}
	if ended < 2 {
		t.Fatalf("%d records out of force by mid-horizon, want 2", ended)
	}
	var got []string
	credit, deferred := false, false
	err = m.RecordValues(ctx, LineRun{Line: line}, func(v projection.RecordValues) error {
		got = append(got, v.ModelPointID)
		w, ok := want[v.ModelPointID]
		if !ok {
			t.Errorf("%s: not a record of the line", v.ModelPointID)
			return nil
		}
		if !reflect.DeepEqual(v, w) {
			t.Errorf("%s: values\n%+v\nwant those of its monthly output\n%+v", v.ModelPointID, v, w)
		}
		credit = credit || v.OpeningCredit != 0
		deferred = deferred || v.DeferredPremiumOpening != 0
		if !v.NPR {
			t.Errorf("%s: no NPR values", v.ModelPointID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(mps) {
		t.Errorf("%d records' values, want %d", len(got), len(mps))
	}
	if !credit || !deferred {
		t.Errorf("no record with a reinsurance credit (%t) or a deferred premium (%t): the fixture no longer tests them", credit, deferred)
	}
}
