package assets

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// mapField is setField for a field the format may not map yet.
func mapField(t *testing.T, path, field, spec string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\n  "+field+": ") {
		os.WriteFile(path, []byte(strings.TrimRight(string(raw), "\n")+"\n  "+field+": {column: "+field+"}\n"), 0o644)
	}
	setField(t, path, field, spec)
}

// sameRun fails unless the two projections of the fixture are the same,
// holding by holding and month by month.
func sameRun(t *testing.T, name string, got, want *Result) {
	t.Helper()
	for _, r := range []*Result{got, want} { // the roll state names each copy's own folder
		for i := range r.Snapshots {
			for j, x := range r.Snapshots[i].Holdings {
				if x.Trace != nil {
					c := *x.Trace
					c.roll = nil
					r.Snapshots[i].Holdings[j].Trace = &c
				}
			}
		}
	}
	if !reflect.DeepEqual(got.Snapshots, want.Snapshots) || !reflect.DeepEqual(got.Coupons, want.Coupons) || !reflect.DeepEqual(got.Principal, want.Principal) || !reflect.DeepEqual(got.CalledPrincipal, want.CalledPrincipal) {
		t.Errorf("%s: the projection differs from the one with the dates in a column", name)
	}
}

// A holdings date given by one value, rules or a table (ACT-170, ACT-182)
// projects as the same dates in a column of the holdings file do, for each
// date field the class pages offer.
func TestHoldingsDatesProjectAsColumns(t *testing.T) {
	clo := func(dir string) { // the ABS tranches as a CLO's: no collateral, no window start
		f := filepath.Join(dir, "formats/abs.yaml")
		setField(t, f, "structure", "{value: clo}")
		raw, _ := os.ReadFile(f)
		var out []string
		for _, l := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(l, "  collateral:") && !strings.HasPrefix(l, "  window_start_date:") && !strings.HasPrefix(l, "  asset_class:") {
				out = append(out, l)
			}
		}
		os.WriteFile(f, []byte(strings.Join(out, "\n")), 0o644)
		p := filepath.Join(dir, "projection.yaml")
		raw, _ = os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(raw), "type: abs", "type: clo", 1)), 0o644)
	}
	cheap := func(dir string) { // a call price below the bonds' value: called once they can be
		setField(t, filepath.Join(dir, "formats/bonds.yaml"), "call_price", "{value: 0.9}")
	}
	prepaid := func(dir string) { // loans that prepay, so a lockout holds something back
		p := filepath.Join(dir, "class_assumptions.yaml")
		raw, _ := os.ReadFile(p)
		os.WriteFile(filepath.Join(dir, "loans.yaml"), append(raw, "prepayment: {cpr: 0.10}\n"...), 0o644)
		q := filepath.Join(dir, "projection.yaml")
		raw, _ = os.ReadFile(q)
		os.WriteFile(q, []byte(strings.Replace(string(raw), "layout: formats/mortgages.yaml\n        assumptions: class_assumptions.yaml", "layout: formats/mortgages.yaml\n        assumptions: loans.yaml", 1)), 0o644)
	}
	bonds, abs, loans := [2]string{"formats/bonds.yaml", "bonds.csv"}, [2]string{"formats/abs.yaml", "abs.csv"}, [2]string{"formats/mortgages.yaml", "mortgages.csv"}
	for _, c := range []struct {
		name    string
		at      [2]string
		field   string
		byGroup [5]string
		setUp   func(dir string)
		moves   bool // the dates move the cash flows (legal final: information only)
	}{
		{"Bonds call date", bonds, "call_date", [5]string{"2028-06-30", "2029-06-30", "2031-06-30", "2032-06-30", "2033-06-30"}, cheap, true},
		{"Bonds maturity date", bonds, "maturity_date", [5]string{"2033-06-30", "2034-06-30", "2035-06-30", "2037-06-30", "2038-06-30"}, nil, true},
		{"Bonds sinking fund start date", bonds, "sink_start_date", [5]string{"2027-06-30", "2029-06-30", "2030-06-30", "2031-06-30", "2032-06-30"}, nil, true},
		{"ABS window start date", abs, "window_start_date", [5]string{"2026-07-31", "2027-04-30", "2027-07-31", "2027-10-31", "2028-01-31"}, nil, true},
		{"ABS window end date", abs, "window_end_date", [5]string{"2028-01-31", "2028-07-31", "2029-07-31", "2030-01-31", "2030-07-31"}, nil, true},
		{"ABS legal final date", abs, "legal_final_date", [5]string{"2033-01-31", "2034-01-31", "2035-01-31", "2036-01-31", "2037-01-31"}, nil, false},
		{"ABS expected call date", abs, "expected_call_date", [5]string{"2027-07-31", "2027-10-31", "2028-01-31", "2028-04-30", "2028-07-31"}, nil, true},
		{"CLO reinvestment end date", abs, "reinvestment_end_date", [5]string{"2026-07-31", "2027-01-31", "2027-07-31", "2028-01-31", "2028-07-31"}, clo, true},
		{"Commercial mortgage loans lockout end date", loans, "lockout_end_date", [5]string{"2027-01-31", "2028-01-31", "2029-01-31", "2030-01-31", "2031-01-31"}, prepaid, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			run := func(spec string, byGroup *[5]string) *Result {
				dir, proj := hmCopy(t)
				if c.setUp != nil {
					c.setUp(dir)
				}
				if byGroup != nil {
					addColumn(t, filepath.Join(dir, c.at[1]), *byGroup)
				}
				os.WriteFile(filepath.Join(dir, "formats", "dates.csv"), []byte("grp,value\nG1,"+c.byGroup[0]+"\nG2,"+c.byGroup[1]+"\nG3,"+c.byGroup[2]+"\nG4,"+c.byGroup[3]+"\nG5,"+c.byGroup[4]+"\n"), 0o644)
				mapField(t, filepath.Join(dir, c.at[0]), c.field, spec)
				cfg, r := hmProject(t, proj)
				if len(cfg.Bonds) != 60 {
					t.Fatalf("%s: %d holdings, want 60", spec, len(cfg.Bonds))
				}
				return r
			}
			d := c.byGroup
			want := run("{column: EXPECTED}", &d)
			rules := "[{grp: G1, value: " + d[0] + "}, {grp: G2, value: " + d[1] + "}, {grp: G3, value: " + strings.ReplaceAll(d[2], "-", "/") + "}, {grp: G4, value: \"" + d[3] + "\"}, {value: " + d[4] + "}]"
			sameRun(t, "by rules", run(rules, nil), want)
			sameRun(t, "by a table", run("{from_table: dates.csv}", nil), want)
			one := [5]string{d[1], d[1], d[1], d[1], d[1]}
			flat := run("{column: EXPECTED}", &one)
			sameRun(t, "one value", run("{value: "+d[1]+"}", nil), flat)
			if (reflect.DeepEqual(want.Principal, flat.Principal) && reflect.DeepEqual(want.CalledPrincipal, flat.CalledPrincipal)) == c.moves {
				t.Errorf("the dates move the principal: %v, want %v", !c.moves, c.moves)
			}
		})
	}
}

// A date field's rules or table that hold something else are refused where
// the format is read, each value once, naming the field and the table.
func TestHoldingsDatesRefuseOthers(t *testing.T) {
	for _, c := range []struct{ spec, want string }{
		{"[{grp: G1, value: 12/31/2030}, {value: 2030-06-30}]", `fields.call_date: date "12/31/2030" must be YYYY-MM-DD`},
		{"[{value: 2030-02-30}]", `fields.call_date: date "2030-02-30" must be YYYY-MM-DD`},
		{"[{grp: G1, value: 5}, {value: 2030-06-30}]", `fields.call_date: date "5" must be YYYY-MM-DD`},
		{"{from_table: bad.csv}", `fields.call_date: bad.csv: date "soon" must be YYYY-MM-DD`},
		{"{from_table: along.csv}", `fields.call_date: along.csv: date "later" must be YYYY-MM-DD`},
	} {
		dir, _ := hmCopy(t)
		os.WriteFile(filepath.Join(dir, "formats", "bad.csv"), []byte("grp,value\nG1,2030-06-30\nG2,soon\nG3,soon\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "formats", "along.csv"), []byte("projection_year,value\n1,2030-06-30\n2,later\n"), 0o644)
		f := filepath.Join(dir, "formats", "bonds.yaml")
		setField(t, f, "call_date", c.spec)
		l, err := LoadLayout(f)
		if err == nil {
			_, err = NewRecordReader(strings.NewReader(""), l)
		}
		if err == nil || strings.Count(err.Error(), c.want) != 1 {
			t.Errorf("%s: %v, want one %q", c.spec, err, c.want)
		}
	}
}

// A field read from a table along years to maturity takes its row on the
// maturity date the format gives by rules, not the first row: the date is
// filled first. A maturity read along itself is refused.
func TestHoldingsDateFilledBeforeItsIndex(t *testing.T) {
	const table = "years_to_maturity,value\n0,1.00\n6,1.01\n8,1.02\n10,1.03\n15,1.04\n"
	const byGroup = "[{grp: G1, value: 2031-06-30}, {grp: G2, value: 2033-06-30}, {grp: G3, value: 2035-06-30}, {grp: G4, value: 2038-06-30}, {value: 2043-06-30}]"
	dir, proj := hmCopy(t)
	os.WriteFile(filepath.Join(dir, "formats", "cp.csv"), []byte(table), 0o644)
	f := filepath.Join(dir, "formats", "bonds.yaml")
	setField(t, f, "call_price", "{from_table: cp.csv}")
	setField(t, f, "maturity_date", byGroup)
	colDir, colProj := hmCopy(t)
	addColumn(t, filepath.Join(colDir, "bonds.csv"), [5]string{"1.00", "1.01", "1.02", "1.03", "1.04"})
	g := filepath.Join(colDir, "formats", "bonds.yaml")
	setField(t, g, "call_price", "{column: EXPECTED}")
	setField(t, g, "maturity_date", byGroup)
	_, got := hmProject(t, proj)
	_, want := hmProject(t, colProj)
	sameRun(t, "call price along years to maturity", got, want)

	os.WriteFile(filepath.Join(dir, "formats", "self.csv"), []byte("years_to_maturity,value\n0,2031-06-30\n5,2036-06-30\n"), 0o644)
	setField(t, f, "maturity_date", "{from_table: self.csv}")
	l, err := LoadLayout(f)
	if err == nil {
		_, err = NewRecordReader(strings.NewReader(""), l)
	}
	if err == nil || !strings.Contains(err.Error(), "its rules read maturity_date itself") {
		t.Errorf("a maturity date along years to maturity: %v", err)
	}
}
