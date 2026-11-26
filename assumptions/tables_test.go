package assumptions

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every kind of table, named at a shipped table's old place (tables/
// before the country and kind folders), fails with where it moved.
func TestMovedTableHintEveryKind(t *testing.T) {
	old := filepath.Join(t.TempDir(), "tables", "2015_vbt_anb.csv")
	for name, load := range map[string]func(string) error{
		"mortality":        func(p string) error { _, err := LoadSelectUltimateCSV(p); return err },
		"COI":              func(p string) error { _, err := LoadCOITableCSV(p); return err },
		"improvement":      func(p string) error { _, err := LoadImprovementScaleCSV(p); return err },
		"surrender charge": func(p string) error { _, err := LoadSurrenderChargeCSV(p); return err },
		"corridor":         func(p string) error { _, err := LoadCorridorCSV(p); return err },
		"minimum premium":  func(p string) error { _, err := LoadMinimumPremiumCSV(p); return err },
		"dividend scale":   func(p string) error { _, err := LoadDividendScaleCSV(p); return err },
		"attained age":     func(p string) error { _, err := LoadAgeRatesCSV(p, "PUA purchase rate table", true, 1); return err },
		"bonus cash value": func(p string) error { _, err := LoadBonusCashValuesCSV(p); return err },
		"premium rate":     func(p string) error { _, err := LoadPremiumRateCSV(p); return err },
	} {
		if err := load(old); err == nil || !strings.Contains(err.Error(), "moved to tables/USA_Mortality/ in") {
			t.Errorf("%s: error %v, want the moved hint", name, err)
		}
	}
}

// Every standard table may have key columns (TB5): a policy reads its own
// combination, a policy matching none reads the input's blank meaning
// (TB D10), and a table without key columns serves every policy.
func TestKeyedStandardTables(t *testing.T) {
	m, f := Policy{Sex: Male, IssueAge: 40}, Policy{Sex: Female, IssueAge: 40}
	cases := []struct {
		name, keyed, unkeyed string
		blank                float64 // what a policy with no row reads
		// rate reads a table of the kind for policy p: its first row's rate.
		rate func(t *testing.T, path string, p Policy) float64
	}{
		{"surrender charge", "sex,issue_age,policy_year,rate\nM,40,1,10\nF,40,1,20\n", "issue_age,policy_year,rate\n40,1,10\n", 0,
			func(t *testing.T, path string, p Policy) float64 {
				tbl, err := LoadSurrenderChargeCSV(path)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := tbl.For(p)
				r, _ := b.Per1000(40, 1)
				return r
			}},
		{"corridor", "sex,attained_age,rate\nM,40,2.5\nF,40,3\n", "attained_age,rate\n40,2.5\n", 0,
			func(t *testing.T, path string, p Policy) float64 {
				c, err := LoadCorridorCSV(path)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := c.For(p)
				if b.Kind != CorridorTable {
					return 0 // no corridor
				}
				return b.Factors[0]
			}},
		{"minimum premium", "sex,issue_age,rate\nM,40,10\nF,40,20\n", "issue_age,rate\n40,10\n", 0,
			func(t *testing.T, path string, p Policy) float64 {
				tbl, err := LoadMinimumPremiumCSV(path)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := tbl.For(p)
				r, _ := b.Per1000(40, 1)
				return r
			}},
		{"dividend scale", "sex,issue_age,policy_year,rate\nM,40,1,10\nF,40,1,20\n", "issue_age,policy_year,rate\n40,1,10\n", 0,
			func(t *testing.T, path string, p Policy) float64 {
				tbl, err := LoadDividendScaleCSV(path)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := tbl.For(p)
				r, _ := b.Per1000(40, 1)
				return r
			}},
		{"attained age", "sex,attained_age,rate\nM,40,0.2\nF,40,0.3\n", "attained_age,rate\n40,0.2\n", -1,
			func(t *testing.T, path string, p Policy) float64 {
				tbl, err := LoadAgeRatesCSV(path, "PUA purchase rate table", true, 1)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := tbl.For(p)
				if b == nil {
					return -1 // the purchase table's rates
				}
				r, _ := b.Rate(40)
				return r
			}},
		{"bonus cash value", "sex,years_to_maturity,rate\nM,0,1\nF,0,0.9\n", "years_to_maturity,rate\n0,1\n", 0,
			func(t *testing.T, path string, p Policy) float64 {
				tbl, err := LoadBonusCashValuesCSV(path)
				if err != nil {
					t.Fatal(err)
				}
				b, _ := tbl.For(p)
				if b == nil {
					return -1
				}
				if b.By != "years_to_maturity" && !strings.Contains(b.Name, "no row") {
					t.Errorf("bonus cash values by %q", b.By)
				}
				return b.Rate(0)
			}},
	}
	dir := t.TempDir()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(dir, fmt.Sprintf("%d.csv", i))
			write := func(body string) {
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(c.keyed)
			rm := c.rate(t, p, m)
			rf := c.rate(t, p, Policy{Sex: Female, Smoker: Smoker, IssueAge: 40}) // a table without a smoker column serves every status
			if rm == rf {
				t.Errorf("keyed: male %v, female %v; want each combination's rate", rm, rf)
			}
			write(strings.SplitAfterN(c.keyed, "\n", 3)[0] + strings.SplitAfterN(c.keyed, "\n", 3)[1]) // the male rows only
			if got := c.rate(t, p, f); got != c.blank {
				t.Errorf("no row: %v, want the blank meaning %v", got, c.blank)
			}
			write(c.unkeyed)
			if um, uf := c.rate(t, p, m), c.rate(t, p, f); um != rm || uf != rm {
				t.Errorf("unkeyed: %v, %v; want %v for every policy", um, uf, rm)
			}
		})
	}
}

// A scale basis reads the policy's combination of every standard table
// with key columns: the scale, the PUA scale (by issue age or attained
// age) and the interest adjustment's reserve and net premium tables.
func TestPolicyDividendsKeyed(t *testing.T) {
	dir := t.TempDir()
	load := func(name, body string, f func(string) error) {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(body), 0o644)
		if err := f(p); err != nil {
			t.Fatal(err)
		}
	}
	d := &Dividends{InterestAdjustment: &InterestAdjustment{BaseKind: "reserve_table"}}
	var scale *DividendScale
	load("scale.csv", "sex,issue_age,policy_year,rate\nM,40,1,10\nF,40,1,20\n", func(p string) (err error) { scale, err = LoadDividendScaleCSV(p); return })
	d.PUAScale = scale
	d.InterestAdjustment.Reserve = scale
	load("byage.csv", "sex,attained_age,rate\nM,40,1\nF,40,2\n", func(p string) (err error) {
		d.PUAScaleByAge, err = LoadAgeRatesCSV(p, "PUA dividend scale by attained age", false, 1000)
		return
	})
	d.InterestAdjustment.NetPremium = d.PUAScaleByAge
	for k, want := range map[Sex]float64{Male: 10, Female: 20} {
		out := &PolicyDividends{Dividends: d, Scale: scale}
		if err := out.forPolicy(Policy{Sex: k, IssueAge: 40}); err != nil {
			t.Fatal(err)
		}
		s, _ := out.Scale.Per1000(40, 1)
		pua, _ := out.PUAScale.Per1000(40, 1)
		byAge, _ := out.PUAScaleByAge.Rate(40)
		base, _ := out.InterestAdjustment.Base(40, 2, true)
		if s != want || pua != want || byAge != want/10 || base != want+want/10 {
			t.Errorf("sex %v: scale %v, PUA scale %v, by age %v, base %v; want %v", k, s, pua, byAge, base, want)
		}
	}
}

// Each basis resolved for a policy carries the policy's combination of its
// standard tables: UL's surrender charge and corridor, the ULSG minimum
// premium, ISWL's surrender charge and PUA rates, and the bonus cash
// values.
func TestPolicyBasesKeyed(t *testing.T) {
	dir := t.TempDir()
	file := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	per1000 := file("per1000.csv", "sex,issue_age,policy_year,rate\nM,40,1,10\nF,40,1,20\n")
	sc, err1 := LoadSurrenderChargeCSV(per1000)
	mp, err2 := LoadMinimumPremiumCSV(per1000)
	corr, err3 := LoadCorridorCSV(file("corridor.csv", "sex,attained_age,rate\nM,40,1\nF,40,2\n"))
	ar, err4 := LoadAgeRatesCSV(file("rates.csv", "sex,attained_age,rate\nM,40,0.1\nF,40,0.2\n"), "PUA purchase rate table", true, 1)
	bcv, err5 := LoadBonusCashValuesCSV(file("bcv.csv", "sex,attained_age,rate\nM,40,0.1\nF,40,0.2\n"))
	if err := errors.Join(err1, err2, err3, err4, err5); err != nil {
		t.Fatal(err)
	}
	ul := &UniversalLife{SurrenderCharge: Flat(sc), Corridor: corr}
	sg := &SecondaryGuarantee{MinimumPremium: Flat(MinimumPremium{Table: mp})}
	iswl := &InterestSensitiveWholeLife{SurrenderChargePer1000: Flat(sc), PUAPurchaseRate: Flat(ar)}
	div := &Dividends{Bonus: &Bonus{CashValueRate: Flat(bcv)}}
	for sex, n := range map[Sex]float64{Male: 1, Female: 2} {
		p := Policy{Sex: sex, IssueAge: 40}
		u, err := ul.For(p)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := u.SurrenderCharge.Per1000(40, 1)
		if s != 10*n || u.Corridor.Factors[0] != n {
			t.Errorf("UL sex %v: surrender charge %v, corridor %v", sex, s, u.Corridor.Factors)
		}
		g, err := sg.For(p)
		if err != nil {
			t.Fatal(err)
		}
		if m, err := g.MinimumPremium.For(40, 1, 1000); err != nil || m != 10*n {
			t.Errorf("ULSG sex %v: minimum premium %v (%v)", sex, m, err)
		}
		w, err := iswl.For(p)
		if err != nil {
			t.Fatal(err)
		}
		s, _ = w.SurrenderChargePer1000.Per1000(40, 1)
		buy, _ := w.PUAPurchaseRate.Rate(40)
		cv, _ := w.PUACashValueRate.Rate(40)
		if s != 10*n || buy != 0.1*n || cv != buy {
			t.Errorf("ISWL sex %v: surrender charge %v, PUA purchase %v, cash value %v", sex, s, buy, cv)
		}
		d, err := div.For(p)
		if err != nil {
			t.Fatal(err)
		}
		if r := d.BonusCashValues.Rate(40); r != 0.1*n {
			t.Errorf("bonus cash values sex %v: %v", sex, r)
		}
	}
}

// A keyed table's error for a policy it has no block for names the input
// and the file and lists the blocks the policy could have meant: those with
// its sex and smoker status, else those with its sex, else every block, in
// words. The composite is explained only to a policy with a blank value
// (EM_2a).
func TestNoBlockErrorLists(t *testing.T) {
	body := "sex,smoker,uw_class,attained_age,rate\n" +
		"M,NS,super_preferred,40,0.001\nM,NS,preferred,40,0.001\nM,NS,standard,40,0.001\n" +
		"M,SM,standard,40,0.002\nM,,,40,0.003\n"
	tbl, err := ReadSelectUltimateCSV("t.csv", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		k    TableKey
		want string
	}{
		{TableKey{Male, Nonsmoker, Substandard}, "coi.table (t.csv) has no rates for male nonsmoker, substandard. " +
			"Its male nonsmoker rates are: super preferred, preferred, standard."},
		{TableKey{Male, Smoker, Preferred}, "coi.table (t.csv) has no rates for male smoker, preferred. Its male smoker rates are: standard."},
		{TableKey{Male, Nonsmoker, ""}, "coi.table (t.csv) has no rates for male nonsmoker, no class. " +
			"Its male nonsmoker rates are: super preferred, preferred, standard. " +
			"The policy has no class, so it reads only a block whose class cell is blank (the composite)."},
		{TableKey{Female, Nonsmoker, Standard}, "coi.table (t.csv) has no rates for female nonsmoker, standard. Its rates are: " +
			"male nonsmoker, super preferred; male nonsmoker, preferred; male nonsmoker, standard; male smoker, standard; male, no smoker status, no class."},
	} {
		_, err := tbl.For("coi.table", c.k)
		if err == nil || err.Error() != c.want {
			t.Errorf("%v:\n got %v\nwant %s", c.k, err, c.want)
		}
	}
	// Its sex but not its smoker status: the blocks with its sex.
	bySex, err := ReadSelectUltimateCSV("s.csv", strings.NewReader("sex,smoker,uw_class,attained_age,rate\nM,SM,standard,40,0.002\nM,SM,preferred,40,0.002\nF,NS,standard,40,0.001\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "coi.table (s.csv) has no rates for male nonsmoker, standard. Its male rates are: smoker, standard; smoker, preferred."
	if _, err := bySex.For("coi.table", TableKey{Male, Nonsmoker, Standard}); err == nil || err.Error() != want {
		t.Errorf("got %v\nwant %s", err, want)
	}
}
