package projection

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A record projected on one buffer right after a record with an in-month
// feature on (a policy loan, a GLWB rider, a secondary guarantee and its
// deficit, an account value bonus, a grace period, riders; post-level term,
// participating, reduced paid-up) matches its projection into a new buffer
// bit for bit: the account value buffer's columns (the working space
// TestBufferReuse skips) as well as the cash flows. A feature's columns are
// cleared when the buffer passes to a policy without it (the written-set
// flags).
func TestBufferReuseFeatureOff(t *testing.T) {
	ul := reuseLine{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""}
	grace := func(b *assumptions.Basis) { b.UniversalLife.GracePeriodMonths = assumptions.Flat(2.0) }
	wl := reuseLine{ProductWholeLife, "liability_assumptions_wl.yaml", "actuarigo_standard.yaml", "modelpoints_wl.csv", ""}
	periodic := func(mp ModelPoint) bool { return mp.PeriodicPremiums() }
	single := func(mp ModelPoint) bool { return !mp.PeriodicPremiums() }
	for _, c := range []struct {
		name          string
		on, off       reuseLine
		edit          func(*assumptions.Basis) // of the line with the feature on
		onRec, offRec func(ModelPoint) bool    // the records taken (nil: all)
	}{
		{"loans", reuseLine{ProductUL, "ul_loans_participating.yaml", "actuarigo_ul_loans.yaml", "modelpoints_ul_loans.csv", ""}, ul, nil, nil, nil},
		{"grace", ul, ul, grace, nil, nil},
		{"bonus", reuseLine{ProductUL, "ul_bonus.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""}, ul, nil, nil, nil},
		{"riders", reuseLine{ProductUL, "riders_ul.yaml", "actuarigo_ul_riders.yaml", "modelpoints_riders_ul.csv", ""}, ul, nil, nil, nil},
		{"guarantee", reuseLine{ProductUL, "liability_assumptions_ulsg.yaml", "actuarigo_ulsg.yaml", "modelpoints_ulsg.csv", ""}, ul, nil, nil, nil},
		{"deficit", reuseLine{ProductUL, "ulsg_deficit.yaml", "actuarigo_ulsg_ext.yaml", "modelpoints_ulsg_deficit.csv", ""}, ul, nil, nil, nil},
		{"glwb", reuseLine{ProductFDA, "fda_glwb.yaml", "actuarigo_fda_glwb.yaml", "modelpoints_fda_glwb.csv", ""},
			reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""}, nil, nil, nil},
		{"plt", reuseLine{ProductTerm, "liability_assumptions_term_plt.yaml", "actuarigo_term_plt.yaml", "modelpoints_term_plt.csv", ""},
			reuseLine{ProductTerm, "liability_assumptions_term.yaml", "actuarigo_standard.yaml", "modelpoints_term.csv", ""}, nil, nil, nil},
		{"par", reuseLine{ProductWholeLife, "liability_assumptions_wl_par.yaml", "actuarigo_par.yaml", "modelpoints_wl_par.csv", ""}, wl, nil, nil, nil},
		{"rpu", wl, wl, nil, periodic, single}, // multi-pay on a nonforfeiture basis, then single pay
	} {
		t.Run(c.name, func(t *testing.T) {
			on, onRecords := reuseEngineEdited(t, c.on, c.edit)
			off, offRecords := reuseEngine(t, c.off)
			onRecords, offRecords = keep(onRecords, c.onRec), keep(offRecords, c.offRec)
			if len(onRecords) == 0 || len(offRecords) == 0 {
				t.Fatal("no records")
			}
			for _, a := range onRecords {
				for _, b := range offRecords[:min(3, len(offRecords))] {
					shared := on.NewCashFlows()
					if _, err := on.ProjectInto(a, shared); err != nil {
						t.Logf("%s: %v", a.ID, err)
						continue
					}
					fresh := off.NewCashFlows()
					if _, err := off.ProjectInto(b, fresh); err != nil {
						t.Fatalf("%s: %v", b.ID, err)
					}
					if _, err := off.ProjectInto(b, shared); err != nil {
						t.Fatalf("%s after %s: %v", b.ID, a.ID, err)
					}
					if d := bitDiff(reflect.ValueOf(*shared), reflect.ValueOf(*fresh), "CashFlows"); d != "" {
						t.Fatalf("%s after %s: %s", b.ID, a.ID, d)
					}
					if fresh.cvs == nil { // not an account value product
						continue
					}
					if d := bitDiff(reflect.ValueOf(shared.cvs.flows), reflect.ValueOf(fresh.cvs.flows), "AccountValueFlows"); d != "" {
						t.Fatalf("%s after %s: %s", b.ID, a.ID, d)
					}
				}
			}
		})
	}
}

// reuseEngineEdited is reuseEngine on the line's basis changed by edit.
func reuseEngineEdited(t *testing.T, l reuseLine, edit func(*assumptions.Basis)) (*Engine, []ModelPoint) {
	t.Helper()
	e, mps := reuseEngine(t, l)
	if edit != nil {
		edit(e.basis)
	}
	return e, mps
}

// keep is the records f keeps (all with a nil f).
func keep(mps []ModelPoint, f func(ModelPoint) bool) []ModelPoint {
	if f == nil {
		return mps
	}
	var out []ModelPoint
	for _, mp := range mps {
		if f(mp) {
			out = append(out, mp)
		}
	}
	return out
}
