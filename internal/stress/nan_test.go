package stress

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// badNumbers are the texts every reader must refuse where a number goes:
// NaN and ±Inf (is not a finite number), and a number too large for a
// float64.
var badNumbers = []string{"NaN", "nan", "+Inf", "-inf", "Infinity", "1e400"}

// W2: NaN and ±Inf in CSV and in-force text are errors at the parse, each
// naming the field, in its reader's own words.
func TestW2NaNInCSV(t *testing.T) {
	td := testdata(t)
	layout, err := projection.LoadInforceLayout(filepath.Join(td, "inforce", "actuarigo_standard.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	mp, err := os.ReadFile(filepath.Join(td, "modelpoints.csv"))
	if err != nil {
		t.Fatal(err)
	}
	head, row, _ := strings.Cut(string(mp), "\n")
	row, _, _ = strings.Cut(row, "\n")
	cells := strings.Split(row, ",")
	cells[5] = "%s" // face
	inforce := head + "\n" + strings.Join(cells, ",") + "\n"
	dir := t.TempDir()
	file := func(name, text string) string {
		p := filepath.Join(dir, name)
		write(t, p, text)
		return p
	}
	readers := []struct {
		name, text, field string
		read              func(string) error
	}{
		{"in-force", inforce, "face", func(s string) error {
			_, err := projection.ReadInforce(strings.NewReader(s), layout, projection.ProductPreneed)
			return err
		}},
		{"bonds", "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\nB1,fixed,%s,980000,990000,0.05,2,2031-08-31,,\n", "par",
			func(s string) error { _, err := assets.ReadBonds(strings.NewReader(s)); return err }},
		{"external cash flows", "cashflow_id,month,principal,interest,default_loss,scenario\nR1,1,%s,3375.00,45.00,1\n", "principal",
			func(s string) error {
				_, err := assets.ReadExternalCashFlows(strings.NewReader(s), time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
				return err
			}},
		{"spreads", "rating,years_to_maturity,value\nAAA,1,%s\nAAA,5,0.0040\n", "value",
			func(s string) error { _, err := assets.LoadSpreadTable(file("spreads.csv", s), "table"); return err }},
		{"mortality", "attained_age,rate\n60,%s\n61,0.02\n", "rate",
			func(s string) error {
				_, err := assumptions.ReadSelectUltimateCSV("m", strings.NewReader(s))
				return err
			}},
		{"improvement", "attained_age,calendar_year,rate\n60,2020,%s\n60,2021,0.02\n", "rate",
			func(s string) error {
				_, err := assumptions.ReadImprovementScaleCSV("s", strings.NewReader(s))
				return err
			}},
		{"corridor", "attained_age,rate\n40,%s\n41,2.4\n", "rate",
			func(s string) error { _, err := assumptions.LoadCorridorCSV(file("corridor.csv", s)); return err }},
		{"ledger", "group,reserve,cash_value\nA,%s,1\n", "reserve",
			func(s string) error { _, err := runner.LoadLedger(file("ledger.csv", s)); return err }},
		{"interest scenarios", "scenario,time,3m,5y\n1,0,%s,0.045\n", "3m",
			func(s string) error {
				file("rates.csv", s)
				_, err := scenarios.LoadInterestRates(file("rates.yaml", "name: t\nfile:\n  path: rates.csv\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 3m, column: 3m}\n  - {tenor: 5y, column: 5y}\n"))
				return err
			}},
	}
	within(t, 5*time.Second, func() {
		for _, r := range readers {
			good := "0.01"
			if r.name == "corridor" {
				good = "2.5"
			}
			if err := r.read(strings.ReplaceAll(r.text, "%s", good)); err != nil {
				t.Errorf("%s: the good input fails: %v", r.name, err)
			}
			for _, bad := range badNumbers {
				err := r.read(strings.ReplaceAll(r.text, "%s", bad))
				switch {
				case err == nil:
					t.Errorf("%s: %s is read as a number", r.name, bad)
				case !strings.Contains(err.Error(), r.field) || !strings.Contains(err.Error(), bad):
					t.Errorf("%s: %s: error %q does not name the field %s and the value", r.name, bad, err, r.field)
				case bad != "1e400" && !strings.Contains(err.Error(), "finite"):
					t.Errorf("%s: %s: error %q does not say it is not a finite number", r.name, bad, err)
				}
			}
		}
	})
}

// W2, YAML: .nan and .inf are errors before decoding, naming the file, the
// line and the key, in a nested varies-by rule of a file that extends
// another, and in a file read on its own.
func TestW2NaNInYAML(t *testing.T) {
	td := testdata(t)
	dir := t.TempDir()
	child := filepath.Join(dir, "child.yaml")
	write(t, child, "format_version: 2\nextends: "+filepath.Join(td, "liability_assumptions_term.yaml")+"\nbasis_name: x\nlapse:\n  scalar:\n    - {channel: bank, value: .nan}\n    - {value: 1.0}\n")
	_, err := assumptions.LoadBasis(child)
	if err == nil || !strings.Contains(err.Error(), child+":6: lapse.scalar[0].value = .nan is not a finite number") {
		t.Errorf("extends child: error %v, want the child's line 6 and the key", err)
	}
	raw, err := os.ReadFile(filepath.Join(td, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "cash_flow_timing: 0.5", "cash_flow_timing: -.inf", 1)
	text = strings.ReplaceAll(text, ": modelpoints", ": "+td+"/modelpoints")
	proj := filepath.Join(dir, "projection.yaml")
	write(t, proj, text)
	_, err = projection.LoadSettings(proj)
	if err == nil || !strings.Contains(err.Error(), "cash_flow_timing = -.inf is not a finite number") {
		t.Errorf("projection: error %v, want cash_flow_timing named", err)
	}
}

// WL B1: a participating line buying PUAs projected past maturity (the
// worked example to 70 years; a 2006 issue to 65) writes only finite
// values: after maturity the dividends do nothing.
func TestWLB1ParPastMaturityIsFinite(t *testing.T) {
	td := filepath.Join(testdata(t), "wl_par_example")
	for _, c := range []struct {
		inforce, valuation string
		years              int
	}{
		{"inforce_par_pua.csv", "2026-12-31", 70},
		{"inforce_par_pua_2006.csv", "2026-12-31", 65},
	} {
		dir := t.TempDir()
		proj := filepath.Join(dir, "projection.yaml")
		write(t, proj, "valuation_date: "+c.valuation+"\nhorizon_years: "+strconv.Itoa(c.years)+"\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
			"  - {name: par_pua, product: whole_life, inforce: "+filepath.Join(td, c.inforce)+", inforce_layout: "+filepath.Join(td, "layout.yaml")+
			", assumptions: "+filepath.Join(td, "par.yaml")+", reserves: "+filepath.Join(td, "reserves_pv.yaml")+"}\n")
		out := filepath.Join(dir, "out")
		within(t, 10*time.Second, func() {
			if err := runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Seriatim: true, Out: out, Workers: 1}); err != nil {
				t.Fatalf("%s: %v", c.inforce, err)
			}
		})
		err := filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, cell := range strings.FieldsFunc(string(b), func(r rune) bool { return r == ',' || r == '\n' }) {
				if l := strings.ToLower(cell); l == "nan" || strings.HasSuffix(l, "inf") {
					t.Errorf("%s: %s holds %s", c.inforce, filepath.Base(p), cell)
					return nil
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
