package assumptions

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// UWC_1: one standard class. The SOA's residual standard (the standard
// class of a preferred structure) is read as standard.

// Every spelling of residual standard reads as standard; standard plus is
// unchanged.
func TestParseResidualStandard(t *testing.T) {
	for s, want := range map[string]UWClass{
		"residual": Standard, "Residual Standard": Standard, "residual-standard": Standard,
		"residual_standard": Standard, "RS": Standard, "rs": Standard, "standard": Standard,
		"standard plus": StandardPlus, "standard+": StandardPlus, "Standard_Plus": StandardPlus,
	} {
		if got, err := ParseUWClass(s); err != nil || got != want {
			t.Errorf("ParseUWClass(%q) = %q, %v; want %q", s, got, err, want)
		}
	}
	_, err := ParseUWClass("superb")
	if err == nil || strings.Contains(err.Error(), "residual,") || !strings.Contains(err.Error(), "residual standard is read as standard") {
		t.Errorf("an unknown class: %v, want the class list without residual and the residual standard note", err)
	}
	if slices.Contains(UWClasses, UWClass("residual")) {
		t.Error("residual is in the class list")
	}
}

// The shipped tables write each class and smoker status exactly as the
// class list does: no alias, no other case. Every CSV under tables/ with a
// uw_class column is read, found by walking the folder.
func TestShippedTablesUseTheClassList(t *testing.T) {
	smokers := []string{"NS", "SM"} // the one spelling the shipped tables use
	checked := 0
	err := filepath.WalkDir("../tables", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".csv") {
			return err
		}
		f, err := openTable(path)
		if err != nil {
			return err
		}
		r := yamlx.NewCSVReader(f)
		r.Comment = '#' // a prescribed table's source lines (tables/USA_Lapse/vm20_npr_shock_lapse.csv, tables/USA_Mortality/vm20_*)
		recs, err := r.ReadAll()
		f.Close()
		if err != nil {
			return err
		}
		if len(recs) == 0 {
			return nil
		}
		class := slices.Index(recs[0], "uw_class")
		if class < 0 {
			return nil
		}
		smoker := slices.Index(recs[0], "smoker")
		checked++
		for i, rec := range recs[1:] {
			if c := rec[class]; c != "" && !slices.Contains(UWClasses, UWClass(c)) {
				t.Errorf("%s line %d: uw_class %q is not a name in the class list", path, i+2, c)
			}
			if smoker >= 0 {
				if s := rec[smoker]; s != "" && !slices.Contains(smokers, s) {
					t.Errorf("%s line %d: smoker %q, want NS or SM", path, i+2, s)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 4 {
		t.Fatalf("%d tables with a uw_class column, want at least the four preferred structure tables", checked)
	}
}

// A standard policy, male and female, nonsmoker and smoker, reads each
// shipped preferred structure table's residual standard block. The rates
// are the SOA's (mort.soa.org XTbML; table numbers as docs/actuarial/
// tables.md lists them), not read from the built files.
func TestStandardReadsResidualStandard(t *testing.T) {
	type rate struct {
		sex            Sex
		smoker         SmokerStatus
		issueAge, year int
		q              float64
	}
	cases := []struct {
		file  string
		rates []rate
	}{
		{"2001_cso_anb.csv", []rate{
			{Male, Nonsmoker, 16, 1, 0.00074}, {Male, Nonsmoker, 45, 1, 0.00112}, {Male, Nonsmoker, 45, 10, 0.00463}, {Male, Nonsmoker, 45, 26, 0.02667}, // table 1078
			{Male, Smoker, 16, 1, 0.00077}, {Male, Smoker, 45, 10, 0.00946}, {Male, Smoker, 45, 26, 0.041}, // table 1080
			{Female, Nonsmoker, 16, 1, 0.00037}, {Female, Nonsmoker, 45, 10, 0.00395}, {Female, Nonsmoker, 45, 26, 0.01859}, // table 1083
			{Female, Smoker, 16, 1, 0.00038}, {Female, Smoker, 45, 10, 0.00756}, {Female, Smoker, 45, 26, 0.03224}, // table 1085
		}},
		{"2001_cso_alb.csv", []rate{
			{Male, Nonsmoker, 16, 1, 0.0008}, {Male, Nonsmoker, 45, 10, 0.00488}, {Male, Nonsmoker, 45, 26, 0.02796}, // table 1098
			{Male, Smoker, 16, 1, 0.00086}, {Male, Smoker, 45, 10, 0.00993}, {Male, Smoker, 45, 26, 0.04253}, // table 1100
			{Female, Nonsmoker, 16, 1, 0.00037}, {Female, Nonsmoker, 45, 10, 0.00413}, {Female, Nonsmoker, 45, 26, 0.01946}, // table 1103
			{Female, Smoker, 16, 1, 0.0004}, {Female, Smoker, 45, 10, 0.00792}, {Female, Smoker, 45, 26, 0.03363}, // table 1105
		}},
		{"2017_cso_loaded_anb.csv", []rate{
			{Male, Nonsmoker, 18, 1, 0.00094}, {Male, Nonsmoker, 45, 1, 0.0005}, {Male, Nonsmoker, 45, 10, 0.00229}, {Male, Nonsmoker, 45, 26, 0.01498}, // table 3301
			{Male, Smoker, 45, 1, 0.00091}, {Male, Smoker, 45, 10, 0.0058}, {Male, Smoker, 45, 26, 0.03331}, // table 3306
			{Female, Nonsmoker, 45, 1, 0.0003}, {Female, Nonsmoker, 45, 10, 0.00191}, {Female, Nonsmoker, 45, 26, 0.01037}, // table 3304
			{Female, Smoker, 45, 1, 0.00068}, {Female, Smoker, 45, 10, 0.00551}, {Female, Smoker, 45, 26, 0.02703}, // table 3308
		}},
		{"2017_cso_loaded_alb.csv", []rate{
			{Male, Nonsmoker, 18, 1, 0.00091}, {Male, Nonsmoker, 45, 10, 0.0024}, {Male, Nonsmoker, 45, 26, 0.01585}, // table 3311
			{Male, Smoker, 18, 1, 0.0009}, {Male, Smoker, 45, 10, 0.00614}, {Male, Smoker, 45, 26, 0.03495}, // table 3316
			{Female, Nonsmoker, 18, 1, 0.00042}, {Female, Nonsmoker, 45, 10, 0.00198}, {Female, Nonsmoker, 45, 26, 0.01093}, // table 3314
			{Female, Smoker, 18, 1, 0.00042}, {Female, Smoker, 45, 10, 0.00579}, {Female, Smoker, 45, 26, 0.0282}, // table 3318
		}},
	}
	for _, c := range cases {
		tbl, err := LoadSelectUltimateCSV(filepath.Join("../tables/USA_Mortality", c.file))
		if err != nil {
			t.Fatal(err)
		}
		// The class as an in-force file writes it: standard, or the SOA's name.
		for _, written := range []string{"standard", "Residual Standard"} {
			class, err := ParseUWClass(written)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range c.rates {
				p := Policy{Sex: r.sex, Smoker: r.smoker, UWClass: class}
				b, err := tbl.For("", p.TableKey())
				if err != nil {
					t.Fatalf("%s, class %q: %v", c.file, written, err)
				}
				if q := b.Qx(r.issueAge, r.year); q != r.q {
					t.Errorf("%s %s %s class %q issue age %d year %d: q = %g, want the SOA's %g", c.file, r.sex, r.smoker, written, r.issueAge, r.year, q, r.q)
				}
			}
		}
	}
}

// A keyed table holding standard and residual standard for one sex and
// smoker status holds one combination twice: refused, naming both lines,
// whether the two blocks are apart or next to each other.
func TestKeyedTableStandardTwice(t *testing.T) {
	for name, body := range map[string]string{
		"apart":    "sex,smoker,uw_class,attained_age,rate\nM,NS,standard,40,0.001\nM,NS,preferred,40,0.002\nM,NS,residual,40,0.003\n",
		"adjacent": "sex,smoker,uw_class,attained_age,rate\nM,NS,standard,40,0.001\nM,NS,Residual Standard,41,0.003\n",
	} {
		_, err := ReadSelectUltimateCSV("k.csv", strings.NewReader(body))
		if err == nil {
			t.Errorf("%s: loaded", name)
			continue
		}
		msg := err.Error()
		line := map[string]string{"apart": "lines 2 and 4", "adjacent": "lines 2 and 3"}[name]
		if !strings.Contains(msg, line) || !strings.Contains(msg, "residual standard is read as standard") || !strings.Contains(msg, "same class twice") {
			t.Errorf("%s: %v, want both lines and the residual standard note", name, err)
		}
	}
	// A residual cell alone is the standard block.
	tbl, err := ReadSelectUltimateCSV("k.csv", strings.NewReader("sex,smoker,uw_class,attained_age,rate\nM,NS,residual,40,0.003\nM,NS,residual,41,0.004\n"))
	if err != nil {
		t.Fatal(err)
	}
	if q := tableBlock(t, tbl, TableKey{Male, Nonsmoker, Standard}).Qx(41, 1); q != 0.004 {
		t.Errorf("a residual block read by a standard policy: q %v, want 0.004", q)
	}
}

// A rate table (from_table) with a standard row and a residual row for
// the same other keys is refused, naming both lines.
func TestRateTableStandardTwice(t *testing.T) {
	v, base := pendingOf[float64](t, "uw_class,sex,value\nstandard,male,1.2\npreferred,male,0.9\nresidual,male,1.5\n")
	err := v.loadTable(base)
	if err == nil || !strings.Contains(err.Error(), "lines 2 and 4") || !strings.Contains(err.Error(), "residual standard is read as standard") {
		t.Fatalf("%v, want both lines and the residual standard note", err)
	}
	ok, base := pendingOf[float64](t, "uw_class,sex,value\nresidual,male,1.5\nresidual,female,1.4\n")
	if err := ok.loadTable(base); err != nil {
		t.Fatal(err)
	}
	if got, err := ok.For(Policy{Sex: Male, UWClass: Standard}); err != nil || got != 1.5 {
		t.Errorf("a residual row read by a standard policy: %v %v, want 1.5", got, err)
	}
}

// A varies-by rule list with a standard rule and a residual rule of the
// same other conditions is refused: the second can never match. Rules
// apart by another condition load.
func TestRulesStandardTwice(t *testing.T) {
	scalar := func(rules string) error {
		_, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n", "  scalar:\n"+rules, 1)))
		return err
	}
	err := scalar("    - {uw_class: standard, value: 1.2}\n    - {uw_class: preferred, value: 0.9}\n    - {uw_class: Residual Standard, value: 1.5}\n    - {value: 1}\n")
	if err == nil || !strings.Contains(err.Error(), "rule 3 can never match") || !strings.Contains(err.Error(), "rule 1") ||
		!strings.Contains(err.Error(), "residual standard is read as standard") {
		t.Fatalf("%v, want rule 3 unreachable behind rule 1", err)
	}
	if err := scalar("    - {uw_class: residual, value: 1.5}\n    - {uw_class: [standard, preferred], value: 1.2}\n    - {value: 1}\n"); err != nil {
		t.Errorf("a later rule naming more classes than the first is reachable: %v", err)
	}
	if err := scalar("    - {uw_class: standard, sex: M, value: 1.2}\n    - {uw_class: residual, sex: F, value: 1.5}\n    - {value: 1}\n"); err != nil {
		t.Errorf("rules apart by sex: %v", err)
	}
}
