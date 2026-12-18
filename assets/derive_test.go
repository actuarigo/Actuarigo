package assets

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// hmCopy is a copy of the holdings mappings fixture (testdata/holdings_mappings,
// walk finding 97) in a temporary folder, and its projection file.
func hmCopy(t *testing.T) (dir, proj string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "holdings_mappings")
	if err := os.CopyFS(dir, os.DirFS("../testdata/holdings_mappings")); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(dir, "projection.yaml")
}

// setField rewrites field's line in the format at path to spec.
func setField(t *testing.T, path, field, spec string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	found := false
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(l, "  "+field+": ") {
			l, found = "  "+field+": "+spec, true
		}
		out = append(out, l)
	}
	if !found {
		t.Fatalf("%s maps no %s", path, field)
	}
	os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o644)
}

// addColumn adds a column EXPECTED to the holdings file at path, each row's
// value its group's (by the grp column, G1 to G5).
func addColumn(t *testing.T, path string, byGroup [5]string) {
	t.Helper()
	raw, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	at := -1
	for i, h := range strings.Split(lines[0], ",") {
		if h == "grp" {
			at = i
		}
	}
	var b strings.Builder
	b.WriteString(lines[0] + ",EXPECTED\n")
	for _, l := range lines[1:] {
		g := strings.Split(l, ",")[at]
		b.WriteString(l + "," + byGroup[g[1]-'1'] + "\n")
	}
	os.WriteFile(path, []byte(b.String()), 0o644)
}

// hmProject loads the fixture's portfolio as a run does (dated, on its
// scenario curve) and projects it on its own, every month's holdings in a
// snapshot.
func hmProject(t *testing.T, proj string) (*Config, *Result) {
	t.Helper()
	c, err := modelPool(proj, []string{"mapped"}, "", LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	months := 120
	snaps := make([]int, months+1)
	for i := range snaps {
		snaps[i] = i
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: months, NoCashFloor: true, Unscaled: true, SnapshotMonths: snaps})
	if err != nil {
		t.Fatal(err)
	}
	return c, r
}

// A holdings field given by rules projects the same cash flows, holding by
// holding and month by month, as the same values given by a column: one
// field per class, and the credit fields (an ABS's own default rate, an
// external asset's Apply defaults), whose expected loss is not zero.
func TestHoldingsRulesProjectAsColumns(t *testing.T) {
	for _, c := range []struct {
		name, format, file, field, rules string
		byGroup                          [5]string
		credit                           bool
	}{
		{"Bonds par", "formats/bonds.yaml", "bonds.csv", "par",
			"[{grp: G1, value: 1050000}, {grp: G2, value: 1080000}, {grp: G3, value: 1110000}, {grp: G4, value: 1140000}, {grp: G5, value: 1170000}, {value: 1000000}]",
			[5]string{"1050000", "1080000", "1110000", "1140000", "1170000"}, false},
		{"ABS own default rate, by rating", "formats/abs.yaml", "abs.csv", "default_rate",
			"[{rating: AAA, value: 0.01}, {rating: AA, value: 0.02}, {rating: A, value: 0.03}, {rating: BBB, value: 0.04}, {value: 0.05}]",
			[5]string{"0.01", "0.02", "0.03", "0.04", "0.05"}, true},
		{"Commercial mortgage loans interest-only months", "formats/mortgages.yaml", "mortgages.csv", "io_months",
			"[{grp: G1, value: 6}, {grp: G2, value: 12}, {grp: G3, value: 24}, {grp: G4, value: 36}, {value: 0}]",
			[5]string{"6", "12", "24", "36", "0"}, false},
		{"External apply defaults", "formats/external.yaml", "external.csv", "apply_defaults",
			"[{grp: G1, value: \"Y\"}, {grp: G2, value: \"N\"}, {grp: G3, value: \"Y\"}, {grp: G4, value: \"N\"}, {value: \"Y\"}]",
			[5]string{"Y", "N", "Y", "N", "Y"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			rulesDir, rulesProj := hmCopy(t)
			setField(t, filepath.Join(rulesDir, c.format), c.field, c.rules)
			colDir, colProj := hmCopy(t)
			addColumn(t, filepath.Join(colDir, c.file), c.byGroup)
			setField(t, filepath.Join(colDir, c.format), c.field, "{column: EXPECTED}")
			rc, rr := hmProject(t, rulesProj)
			cc, cr := hmProject(t, colProj)
			if len(rc.Bonds) != 60 || len(cc.Bonds) != 60 {
				t.Fatalf("holdings: %d by rules, %d by a column, want 60", len(rc.Bonds), len(cc.Bonds))
			}
			// A row's roll state holds its class's assumptions, read from
			// each copy's own folder: the rows are compared without it.
			for _, r := range []*Result{rr, cr} {
				for i := range r.Snapshots {
					for j := range r.Snapshots[i].Holdings {
						if tr := r.Snapshots[i].Holdings[j].Trace; tr != nil {
							cp := *tr
							cp.roll = nil
							r.Snapshots[i].Holdings[j].Trace = &cp
						}
					}
				}
			}
			for i := range rr.Snapshots {
				if !reflect.DeepEqual(rr.Snapshots[i].Holdings, cr.Snapshots[i].Holdings) {
					for j := range rr.Snapshots[i].Holdings {
						if !reflect.DeepEqual(rr.Snapshots[i].Holdings[j], cr.Snapshots[i].Holdings[j]) {
							t.Fatalf("month %d, holding %s: by rules %+v, by a column %+v", i, rr.Snapshots[i].Holdings[j].ID, rr.Snapshots[i].Holdings[j], cr.Snapshots[i].Holdings[j])
						}
					}
					t.Fatalf("month %d: the holdings differ", i)
				}
			}
			for name, pair := range map[string][2][]float64{
				"coupons": {rr.Coupons, cr.Coupons}, "principal": {rr.Principal, cr.Principal}, "default losses": {rr.DefaultLosses, cr.DefaultLosses},
				"net investment income": {rr.NetInvestmentIncome, cr.NetInvestmentIncome}, "book value": {rr.BookValue, cr.BookValue},
			} {
				if !reflect.DeepEqual(pair[0], pair[1]) {
					t.Errorf("%s: by rules %v, by a column %v", name, sum(pair[0]), sum(pair[1]))
				}
			}
			if c.credit {
				// The field is read: without it, the expected loss moves.
				_, base := hmProject(t, filepath.Join(func() string { d, _ := hmCopy(t); return d }(), "projection.yaml"))
				loss, baseLoss := sum(rr.DefaultLosses), sum(base.DefaultLosses)
				if loss == 0 || loss == baseLoss {
					t.Errorf("expected loss %v by rules, %v with the file's own values: want it nonzero and moved", loss, baseLoss)
				}
				t.Logf("expected loss: %v by rules, %v by a column, %v with the file's own values", loss, sum(cr.DefaultLosses), baseLoss)
			}
		})
	}
}

// A run reading a holdings field from a table of text along two indexes
// stops with the reason, not a panic (walk finding 97).
func TestHoldingsTextTableIndexRun(t *testing.T) {
	dir, proj := hmCopy(t)
	os.MkdirAll(filepath.Join(dir, "formats", "tables"), 0o755)
	os.WriteFile(filepath.Join(dir, "formats", "tables", "r.csv"), []byte("years_to_maturity,loan_age,value\n1,0,AA\n20,0,A\n"), 0o644)
	setField(t, filepath.Join(dir, "formats", "bonds.yaml"), "rating", "{from_table: tables/r.csv}")
	_, err := modelPool(proj, []string{"mapped"}, "", LoadOptions{})
	if err == nil || !strings.Contains(err.Error(), "a table of text steps along one index: remove its loan age column") {
		t.Fatalf("got %v", err)
	}
}

// Every holdings catalog (a record of one row per holding) has its holding
// kind, and the kinds are the ones a holding rule matches: the one list a
// new holdings record is added to.
func TestHoldingKindsCoverCatalogs(t *testing.T) {
	var kinds []string
	for _, c := range Catalogs() {
		k, ok := holdingKinds[c]
		if strings.HasSuffix(c.RecordName(), "_holdings") != ok {
			t.Errorf("%s: a holdings record %v, in holdingKinds %v", c.RecordName(), strings.HasSuffix(c.RecordName(), "_holdings"), ok)
		}
		if ok {
			kinds = append(kinds, k)
		}
	}
	slices.Sort(kinds)
	if want := slices.Sorted(slices.Values(assumptions.HoldingKinds)); !slices.Equal(kinds, want) {
		t.Errorf("holding kinds %v, a holding rule matches %v", kinds, want)
	}
}

// setKey gives each holding key its field's value (HoldingKeyFields): a
// rule on the key matches the value set from the field.
func TestSetKeyFollowsHoldingKeyFields(t *testing.T) {
	for _, kf := range HoldingKeyFields {
		var h assumptions.Holding
		setKey(&h, kf[1], "X")
		r, err := assumptions.NewHoldingFieldRules([]any{map[string]any{kf[0]: "X", "value": "hit"}}, "f", "", true)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := r.HoldingText(h); got != "hit" {
			t.Errorf("%s from %s: a rule on it reads %q", kf[0], kf[1], got)
		}
	}
	var h assumptions.Holding
	setKey(&h, "asset_class", "")
	if r, _ := assumptions.NewHoldingFieldRules([]any{map[string]any{"sector": "other", "value": "hit"}}, "f", "", true); r != nil {
		if got, _ := r.HoldingText(h); got != "hit" {
			t.Errorf("a blank sector reads %q, want other's", got)
		}
	}
}

// A holdings field's rules on portfolio are refused in words: the file is
// read before a portfolio holds it, so the rule could match nothing.
func TestHoldingsRulesOnPortfolio(t *testing.T) {
	dir, proj := hmCopy(t)
	setField(t, filepath.Join(dir, "formats", "bonds.yaml"), "rating", "[{portfolio: mapped, value: AA}, {value: A}]")
	_, err := modelPool(proj, []string{"mapped"}, "", LoadOptions{})
	if err == nil || !strings.Contains(err.Error(), "fields.rating: its rules read portfolio, which is not a holding's rating, sector, statement schedule or an attribute the format declares") {
		t.Fatalf("got %v", err)
	}
}

// A number field's table along years to maturity gives each holding the
// row at its own years to maturity on the valuation date, as a class key's
// indexed table is read: Call price from such a table projects as the same
// prices from a column, bond by bond (walk finding 97).
func TestHoldingsTableAlongYearsToMaturity(t *testing.T) {
	table := "years_to_maturity,value\n0,1.00\n6,1.01\n8,1.02\n10,1.03\n15,1.04\n"
	// Bond i matures in 2031 + i (5.4 to 19.4 years from 2026-01-31).
	maturities := func(dir string) {
		path := filepath.Join(dir, "bonds.csv")
		raw, _ := os.ReadFile(path)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		for i := range lines[1:] {
			lines[i+1] = strings.Replace(lines[i+1], "2036-06-30", fmt.Sprintf("%d-06-30", 2031+i), 1)
		}
		os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	var prices [15]string
	for i := range prices {
		years := holdingClock{val: val, maturity: time.Date(2031+i, 6, 30, 0, 0, 0, 0, time.UTC)}.at(assumptions.IndexYearsToMaturity, val)
		p := "1.00"
		for _, row := range [][2]string{{"6", "1.01"}, {"8", "1.02"}, {"10", "1.03"}, {"15", "1.04"}} {
			if y, _ := strconv.ParseFloat(row[0], 64); years >= y {
				p = row[1]
			}
		}
		prices[i] = p
	}
	tabDir, tabProj := hmCopy(t)
	maturities(tabDir)
	os.MkdirAll(filepath.Join(tabDir, "formats", "tables"), 0o755)
	os.WriteFile(filepath.Join(tabDir, "formats", "tables", "cp.csv"), []byte(table), 0o644)
	setField(t, filepath.Join(tabDir, "formats", "bonds.yaml"), "call_price", "{from_table: tables/cp.csv}")
	colDir, colProj := hmCopy(t)
	maturities(colDir)
	path := filepath.Join(colDir, "bonds.csv")
	raw, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	lines[0] += ",EXPECTED"
	for i := range lines[1:] {
		lines[i+1] += "," + prices[i]
	}
	os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	setField(t, filepath.Join(colDir, "formats", "bonds.yaml"), "call_price", "{column: EXPECTED}")
	if len(slices.Compact(slices.Clone(prices[:]))) < 4 {
		t.Fatalf("the bonds' prices hardly vary: %v", prices)
	}
	tc, tr := hmProject(t, tabProj)
	cc, cr := hmProject(t, colProj)
	if len(tc.Bonds) != 60 || len(cc.Bonds) != 60 {
		t.Fatalf("holdings: %d by the table, %d by a column", len(tc.Bonds), len(cc.Bonds))
	}
	for i := range tc.Bonds {
		a, b := tc.Bonds[i], cc.Bonds[i]
		if !reflect.DeepEqual(a.call, b.call) {
			t.Errorf("%s: call terms by the table %+v, by a column %+v", a.ID, a.call, b.call)
		}
	}
	for name, pair := range map[string][2][]float64{"called principal": {tr.CalledPrincipal, cr.CalledPrincipal}, "coupons": {tr.Coupons, cr.Coupons}, "book value": {tr.BookValue, cr.BookValue}} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s: by the table %v, by a column %v", name, sum(pair[0]), sum(pair[1]))
		}
	}
	t.Logf("call prices by bond: %v", prices)
}

// tableAsColumn checks a holdings field read from a table along a holding
// index projects as the same values from a column, holding by holding:
// mutate shapes both copies of the fixture (the holdings' own dates), want
// is each row's value of file (in file order).
func tableAsColumn(t *testing.T, format, file, field, table string, mutate func(dir string), want []string) {
	t.Helper()
	tabDir, tabProj := hmCopy(t)
	mutate(tabDir)
	os.MkdirAll(filepath.Join(tabDir, "formats", "tables"), 0o755)
	os.WriteFile(filepath.Join(tabDir, "formats", "tables", "t.csv"), []byte(table), 0o644)
	setField(t, filepath.Join(tabDir, format), field, "{from_table: tables/t.csv}")
	colDir, colProj := hmCopy(t)
	mutate(colDir)
	path := filepath.Join(colDir, file)
	raw, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	lines[0] += ",EXPECTED"
	for i := range lines[1:] {
		lines[i+1] += "," + want[i]
	}
	os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	setField(t, filepath.Join(colDir, format), field, "{column: EXPECTED}")
	tc, tr := hmProject(t, tabProj)
	cc, cr := hmProject(t, colProj)
	if len(tc.Bonds) != 60 || len(cc.Bonds) != 60 {
		t.Fatalf("holdings: %d by the table, %d by a column", len(tc.Bonds), len(cc.Bonds))
	}
	for _, r := range []*Result{tr, cr} {
		for i := range r.Snapshots {
			for j := range r.Snapshots[i].Holdings {
				if tr := r.Snapshots[i].Holdings[j].Trace; tr != nil {
					c := *tr
					c.roll = nil
					r.Snapshots[i].Holdings[j].Trace = &c
				}
			}
		}
	}
	for i := range tc.Bonds {
		a, b := tc.Bonds[i], cc.Bonds[i]
		if a.Rating != b.Rating || !reflect.DeepEqual(a.Mortgage, b.Mortgage) || !reflect.DeepEqual(a.call, b.call) {
			t.Errorf("%s: by the table rating %q %+v, by a column %q %+v", a.ID, a.Rating, a.Mortgage, b.Rating, b.Mortgage)
		}
	}
	if !reflect.DeepEqual(tr.Snapshots, cr.Snapshots) || !reflect.DeepEqual(tr.Coupons, cr.Coupons) || !reflect.DeepEqual(tr.Principal, cr.Principal) {
		t.Errorf("the projections differ")
	}
}

// Every holding index a class key's table reads is read for a holdings
// field, on the holding's clock at the valuation date, through that same
// lookup (walk finding 97): loan age (mortgage loans of three origination
// years), time held, projection year and calendar year; and a text table
// along years to maturity (bonds' ratings by their own maturities).
func TestHoldingsTableAlongEveryIndex(t *testing.T) {
	none := func(string) {}
	rows := func(n int, f func(i int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = f(i)
		}
		return out
	}
	t.Run("loan age", func(t *testing.T) {
		// Group g originated in 2025 - g: loan age g (whole years less 1).
		mutate := func(dir string) {
			path := filepath.Join(dir, "mortgages.csv")
			raw, _ := os.ReadFile(path)
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			for i := range lines[1:] {
				lines[i+1] = strings.Replace(lines[i+1], "2025-01-31", fmt.Sprintf("%d-01-31", 2025-(i/3)), 1)
			}
			os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
		}
		val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
		want := rows(15, func(i int) string {
			age := holdingClock{val: val, origin: time.Date(2025-(i/3), 1, 31, 0, 0, 0, 0, time.UTC)}.at(assumptions.IndexLoanAge, val)
			return map[float64]string{0: "6", 1: "12", 2: "24", 3: "36", 4: "36"}[age]
		})
		tableAsColumn(t, "formats/mortgages.yaml", "mortgages.csv", "io_months", "loan_age,value\n0,6\n1,12\n2,24\n3,36\n", mutate, want)
	})
	t.Run("time held", func(t *testing.T) {
		tableAsColumn(t, "formats/bonds.yaml", "bonds.csv", "call_price", "time_held,value\n0,1.02\n5,1.04\n", none, rows(15, func(int) string { return "1.02" }))
	})
	t.Run("projection year", func(t *testing.T) {
		tableAsColumn(t, "formats/bonds.yaml", "bonds.csv", "call_price", "projection_year,value\n1,1.03\n2,1.05\n", none, rows(15, func(int) string { return "1.03" }))
	})
	t.Run("calendar year", func(t *testing.T) {
		tableAsColumn(t, "formats/bonds.yaml", "bonds.csv", "call_price", "calendar_year,value\n2025,1.01\n2026,1.04\n2027,1.05\n", none, rows(15, func(int) string { return "1.04" }))
	})
	t.Run("a text table along years to maturity", func(t *testing.T) {
		mutate := func(dir string) {
			path := filepath.Join(dir, "bonds.csv")
			raw, _ := os.ReadFile(path)
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			for i := range lines[1:] {
				lines[i+1] = strings.Replace(lines[i+1], "2036-06-30", fmt.Sprintf("%d-06-30", 2031+i), 1)
			}
			os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
		}
		val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
		want := rows(15, func(i int) string {
			y := holdingClock{val: val, maturity: time.Date(2031+i, 6, 30, 0, 0, 0, 0, time.UTC)}.at(assumptions.IndexYearsToMaturity, val)
			switch {
			case y >= 12:
				return "BBB"
			case y >= 8:
				return "A"
			}
			return "AA"
		})
		if len(slices.Compact(slices.Clone(want))) < 3 {
			t.Fatalf("the ratings hardly vary: %v", want)
		}
		tableAsColumn(t, "formats/bonds.yaml", "bonds.csv", "rating", "years_to_maturity,value\n12,BBB\n0,AA\n8,A\n", mutate, want)
	})
}
