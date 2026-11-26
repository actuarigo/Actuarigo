package scenarios

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const marketExample = `valuation_date: 2026-09-30
curves:
  - name: bma_risk_free
    source: BMA
    published: 2026-10-05
    values: {1y: 0.0412, 2y: 0.0398, 5y: 0.0381, 10y: 0.0390, 30y: 0.0402}
    rates: {type: spot, compounding: annual}
  - name: treasury
    source: US Treasury
    file: treasury.csv
    rates: {type: par, compounding: semiannual}
parameters:
  - {name: volatility_adjustment, value: 0.0021, unit: rate, source: EIOPA}
  - {name: symmetric_adjustment, value: 0.017, unit: ratio, source: EIOPA}
shocks:
  - {name: up_150, base: bma_risk_free, kind: parallel, shift: 0.015}
`

func writeMarket(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "treasury.csv"), []byte("tenor,rate\n1y,0.0412\n2y,0.0398\n5y,0.0381\n10y,0.0390\n30y,0.0402\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "snap.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSnapshotLoadsExample(t *testing.T) {
	s, err := LoadSnapshot(writeMarket(t, marketExample))
	if err != nil {
		t.Fatal(err)
	}
	if s.ValuationDate.Format("2006-01-02") != "2026-09-30" || len(s.Curves) != 2 || len(s.Parameters) != 2 || len(s.Shocks) != 1 {
		t.Fatalf("%+v", s)
	}
	if s.SHA256 == "" || len(s.Files) != 2 {
		t.Errorf("hash %q files %v", s.SHA256, s.Files)
	}
	c, err := s.Curve("bma_risk_free")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Spots()
	if err != nil {
		t.Fatal(err)
	}
	tenors := []Tenor{{Months: 12, Label: "1y"}, {Months: 24, Label: "2y"}, {Months: 60, Label: "5y"}, {Months: 120, Label: "10y"}, {Months: 360, Label: "30y"}}
	want, err := AnnualSpots(tenors, []float64{0.0412, 0.0398, 0.0381, 0.0390, 0.0402}, RateDefinition{Type: RateSpot, Compounding: CompoundAnnual})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Error("Spots differ from AnnualSpots")
	}
	if s.Shocks[0].Kind != "parallel" || s.Shocks[0].Params["shift"] == nil {
		t.Errorf("shock %+v", s.Shocks[0])
	}
	if _, err := s.Curve("nope"); err == nil {
		t.Error("unknown curve accepted")
	}
}

func TestSnapshotFileFormEqualsValuesForm(t *testing.T) {
	body := strings.Replace(marketExample, "rates: {type: par, compounding: semiannual}", "rates: {type: spot, compounding: annual}", 1)
	s, err := LoadSnapshot(writeMarket(t, body))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Curve("bma_risk_free")
	b, _ := s.Curve("treasury")
	sa, _ := a.Spots()
	sb, _ := b.Spots()
	if !reflect.DeepEqual(sa, sb) {
		t.Error("file and values forms differ")
	}
}

func TestSnapshotRefusals(t *testing.T) {
	for _, c := range []struct{ name, from, to, want string }{
		{"mid-month", "valuation_date: 2026-09-30", "valuation_date: 2026-09-15", "is not the last day of its month"},
		{"duplicate curve", "name: treasury", "name: bma_risk_free", "used twice"},
		{"unknown kind", "kind: parallel", "kind: wobble", "wobble"},
		{"nan", "1y: 0.0412,", "1y: .nan,", "finite"},
		{"shock base", "base: bma_risk_free", "base: missing", "missing"},
		{"unit", "unit: ratio", "unit: parsec", "parsec"},
	} {
		_, err := LoadSnapshot(writeMarket(t, strings.Replace(marketExample, c.from, c.to, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
