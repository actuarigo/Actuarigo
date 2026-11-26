package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Extended term needs a nonforfeiture basis, whose term NSPs price it: a
// line with eti_election 1 and none is refused when it is checked, before a
// run (the engine refuses each policy); eti_election 0, or 1 with a
// nonforfeiture basis, loads. Reduced paid-up's keys are refused, naming
// the key (SPEC_V2).
func TestETINeedsABasis(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	basis := func(name, keys string) string {
		return write(name, "extends: "+filepath.ToSlash(filepath.Join(td, "liability_assumptions_wl.yaml"))+"\n"+keys)
	}
	snfl := filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml")
	const noRPU = "reduced paid-up is not supported; a lapse takes the cash value or extended term (eti_election 0 or 1)"
	for _, c := range []struct {
		name, keys, nf, want string
	}{
		{"election, no basis", "eti_election: 1\n", "none", errNoETIBasis.Error()},
		{"by plan, no basis", "eti_election:\n  - {plan: WL20, value: 1}\n  - {value: 0}\n", "none", errNoETIBasis.Error()},
		{"no election", "eti_election: 0\n", "none", ""},
		{"nonforfeiture basis", "eti_election: 1\n", snfl, ""},
		{"a share", "eti_election: 0.5\n", snfl, "eti_election = 0.5 must be 0 or 1"},
		{"rpu election 0", "rpu_election: 0\n", snfl, ""},
		{"rpu election", "rpu_election: 0.25\n", snfl, "rpu_election: " + noRPU},
		{"rpu basis", "rpu_basis: premiums_paid\n", snfl, "rpu_basis: " + noRPU},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := basis(strings.ReplaceAll(c.name, " ", "_")+".yaml", c.keys)
			proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
				"  - name: whole_life\n    product: whole_life\n    inforce: "+filepath.Join(td, "modelpoints_wl.csv")+
				"\n    inforce_layout: "+filepath.Join(td, "inforce/actuarigo_standard.yaml")+"\n    assumptions: "+a+"\n")
			err := Check(Options{Projection: proj, Reserves: filepath.Join(td, "reserves", "reserves.yaml"), Nonforfeiture: c.nf, Financials: "none"})
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}
