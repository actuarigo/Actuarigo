package reserves

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The US statutory universal life reserve (AG 38, Model 830 §7) reads the
// guarantee's end per policy as the projection does (walk finding 111): a
// To age read from an in-force column gives the policy the reserve of the
// same age typed in, and a blank cell (no guarantee for the policy) the
// reserve of a guarantee that ended at issue.
func TestUSStatULGuaranteeEndPerPolicy(t *testing.T) {
	fixture := readText(t, "../testdata/us_stat/fixture_ulsg.yaml")
	const typed = "      to_age: 90\n"
	if !strings.Contains(fixture, typed) {
		t.Fatal("the fixture's guarantee is not as the test expects")
	}
	run := func(end, cell string) (opening float64, reserves []float64) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "ulsg.yaml")
		text := strings.Replace(fixture, typed, end, 1)
		text = strings.Replace(text, "extends: ../", "extends: "+mustAbs(t, "../testdata")+"/", 1)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		mp := ulsgPoint(t)
		mp.Attrs = map[string]string{"sg_end": cell}
		r, err := ulRun(t, path, mp, 120)
		if err != nil {
			t.Fatal(err)
		}
		return r.Summary.OpeningReserve, r.Flows.Reserves
	}
	for _, c := range []struct{ age, cell string }{{"85", "85"}, {"95", "95"}, {"1", ""}, {"1", "0"}} {
		wantOpen, want := run("      to_age: "+c.age+"\n", "")
		gotOpen, got := run("      to_age: {from_inforce: sg_end}\n", c.cell)
		if gotOpen != wantOpen || !reflect.DeepEqual(got, want) {
			t.Errorf("sg_end %q: opening reserve %v, typed to age %s gives %v", c.cell, gotOpen, c.age, wantOpen)
		}
	}
	a, _ := run("      to_age: 85\n", "")
	b, _ := run("      to_age: 95\n", "")
	if a == b {
		t.Fatalf("to age 85 and 95 hold the same opening reserve %v: the end does not reach the reserve", a)
	}
}
