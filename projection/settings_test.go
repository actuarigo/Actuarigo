package projection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

func TestLoadShippedSettings(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if s.HorizonYears != 50 || s.TimeStep != "monthly" || s.RunConfig().HorizonMonths != 600 ||
		s.ValuationDate.Format(yamlx.DateLayout) != "2026-01-31" || s.CashFlowTiming != 0.5 || s.RunConfig().Timing() != 0.5 {
		t.Fatalf("unexpected settings: %+v", s)
	}
}

func TestLoadSettingsRejectsBadFiles(t *testing.T) {
	cases := map[string]struct{ body, wantErr string }{
		"annual step":   {"valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: annual\n", `time_step "annual" must be monthly`},
		"zero horizon":  {"valuation_date: 2026-01-31\nhorizon_years: 0\ntime_step: monthly\n", "positive"},
		"typo":          {"valuation_date: 2026-01-31\nhorizon_year: 50\ntime_step: monthly\n", "horizon_year"},
		"not month end": {"valuation_date: 2026-01-30\nhorizon_years: 50\ntime_step: monthly\n", "valuation_date"},
		"over limit":    {"valuation_date: 2026-01-31\nhorizon_years: 100000\ntime_step: monthly\n", "horizon_years"},
		"bad date":      {"valuation_date: 2026-02-31\nhorizon_years: 50\ntime_step: monthly\n", "valuation_date"},
		"US date":       {"valuation_date: 1/31/2026\nhorizon_years: 50\ntime_step: monthly\n", "YYYY-MM-DD"},
		"timing > 1":    {"valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 1.5\n", "cash_flow_timing = 1.5 is outside [0, 1]"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "p.yaml")
			os.WriteFile(p, []byte(c.body), 0o644)
			_, err := LoadSettings(p)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}
}

const linesHeader = "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n"

func TestSettlementDuplicateIDSetting(t *testing.T) {
	for _, c := range []struct {
		product, setting string
		allowed, valid   bool
	}{
		{ProductSPIA, "", false, true},
		{ProductSPIA, "allow_duplicate_ids: false", false, true},
		{ProductSPIA, "allow_duplicate_ids: true", true, true},
		{ProductPreneed, "allow_duplicate_ids: true", false, false},
	} {
		p := filepath.Join(t.TempDir(), "projection.yaml")
		body := linesHeader + "lines_of_business:\n  - name: test\n    product: " + c.product + "\n    inforce: data.csv\n    inforce_layout: ../testdata/structured_settlement/layout.yaml\n    assumptions: basis.yaml\n"
		// LoadSettings reads the format, so use its real absolute path.
		format, err := filepath.Abs("../testdata/structured_settlement/layout.yaml")
		if err != nil {
			t.Fatal(err)
		}
		body = strings.ReplaceAll(body, "../testdata/structured_settlement/layout.yaml", format)
		if c.setting != "" {
			body += "    " + c.setting + "\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(p)
		if (err == nil) != c.valid {
			t.Fatalf("%s %s: %v", c.product, c.setting, err)
		}
		if err == nil && s.Lines[0].AllowDuplicateIDs != c.allowed {
			t.Fatalf("%s: allow_duplicate_ids=%v, want %v", c.setting, s.Lines[0].AllowDuplicateIDs, c.allowed)
		}
	}
}

func TestLinesOfBusiness(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, l := range s.Lines {
		names = append(names, l.Name)
	}
	if strings.Join(names, ",") != "preneed,whole_life,term,preneed_re,fda_re" {
		t.Fatalf("lines %v", names)
	}
	if s.Lines[0].Product != ProductPreneed || s.Lines[1].Product != ProductWholeLife || s.Lines[2].Product != ProductTerm {
		t.Fatalf("products %q, %q, %q; want preneed, whole_life, term", s.Lines[0].Product, s.Lines[1].Product, s.Lines[2].Product)
	}
	// Paths are relative to the projection YAML.
	if want := filepath.Join("..", "testdata", "modelpoints_term.csv"); s.Lines[2].Inforce != want {
		t.Fatalf("inforce path %q, want %q", s.Lines[2].Inforce, want)
	}

	// Every fixture line loads and projects on its own assumptions.
	for _, l := range s.Lines {
		b, err := loadFixture(t, l.Assumptions)
		if err != nil {
			t.Fatalf("%s: %v", l.Name, err)
		}
		e, err := NewEngine(b, s.Config(&l))
		if err != nil {
			t.Fatal(err)
		}
		if l.ReinsuranceFile() != "" {
			e.SetReserveBasis(testReserves{}) // coinsurance and modco cede a share of the reserve
			ts, err := reinsurance.Load(l.ReinsuranceFile())
			if err != nil {
				t.Fatalf("%s: %v", l.Name, err)
			}
			if err := e.SetTreaties(ts); err != nil {
				t.Fatalf("%s: %v", l.Name, err)
			}
		}
		layout, err := LoadInforceLayout(l.InforceLayout)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(l.Inforce)
		if err != nil {
			t.Fatal(err)
		}
		mps, err := ReadInforce(f, layout, l.Product)
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", l.Name, err)
		}
		for _, mp := range mps {
			if _, err := e.Project(mp); err != nil {
				t.Fatalf("%s: %v", l.Name, err)
			}
		}
	}
}

func TestLinesOfBusinessRejected(t *testing.T) {
	line := func(name string) string {
		return "  - {name: " + name + ", product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml}\n"
	}
	cases := map[string]struct{ body, wantErr string }{
		"missing key":         {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: l.yaml}\n", `missing required key "lines_of_business[0].assumptions"`},
		"no product":          {linesHeader + "lines_of_business:\n  - {name: x, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml}\n", `missing required key "lines_of_business[0].product" (one of preneed, whole_life, term, spia, fda, ul, fia, endowment, iswl, iul)`},
		"duplicate":           {linesHeader + "lines_of_business:\n" + line("x") + line("x"), "used twice"},
		"reserved ALL":        {linesHeader + "lines_of_business:\n" + line("ALL"), "reserved"},
		"bad name":            {linesHeader + "lines_of_business:\n" + line(`"a/b"`), "letters, digits"},
		"unknown key":         {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml, discount_rate: 0.04}\n", "discount_rate"},
		"blank reserves":      {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml, reserves: \"\"}\n", "lines_of_business[0]: reserves is no longer a setting here: the reserve method is set on each product (reserve_method)"},
		"blank ledger":        {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml, ledger: \"\"}\n", "lines_of_business[0].ledger: give a file"},
		"blank nonforfeiture": {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml, nonforfeiture: \" \"}\n", "lines_of_business[0].nonforfeiture: give a file"},
		"blank inforce":       {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: \" \", inforce_layout: l.yaml, assumptions: b.yaml}\n", "lines_of_business[0].inforce: give a file"},
		"blank layout":        {linesHeader + "lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: \"\", assumptions: b.yaml}\n", "lines_of_business[0].inforce_layout: give a file"},
		"trimmed duplicate":   {linesHeader + "lines_of_business:\n" + line(`"wl "`) + line("wl"), `line name "wl" is used twice`},
		"reserved all":        {linesHeader + "lines_of_business:\n" + line("all"), "reserved"},
		"reserved none":       {linesHeader + "lines_of_business:\n" + line("None"), "reserved: it means no products"},
		"bad product":         {linesHeader + "lines_of_business:\n  - {name: x, product: universal_life, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml}\n", `product "universal_life" must be preneed`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "p.yaml")
			os.WriteFile(p, []byte(c.body), 0o644)
			_, err := LoadSettings(p)
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want mention of %q", err, c.wantErr)
			}
		})
	}
}

func loadLineNames(t *testing.T, names ...string) (Settings, error) {
	t.Helper()
	body := linesHeader + "lines_of_business:\n"
	for _, name := range names {
		body += "  - {name: " + name + ", product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml}\n"
	}
	p := filepath.Join(t.TempDir(), "p.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadSettings(p)
}

func TestLoadSettingsRejectsLineNamesDifferingOnlyByCase(t *testing.T) {
	const first, second = "WestLife", "WESTlife"
	_, err := loadLineNames(t, first, second)
	if err == nil {
		t.Fatalf("accepted lines %q and %q, which share an output folder ignoring case", first, second)
	}
	for _, want := range []string{first, second, "letter case"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not explain the line name conflict (missing %q)", err, want)
		}
	}
}

func TestLoadSettingsReservesNumberedScenarioFolders(t *testing.T) {
	for _, name := range []string{"scenario_1", "ScEnArIo_27"} {
		t.Run(name, func(t *testing.T) {
			_, err := loadLineNames(t, name)
			if err == nil {
				t.Fatalf("accepted line %q, which shares an output folder with a numbered scenario", name)
			}
			if !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "scenario results") {
				t.Errorf("error %q does not explain why the line name %q is reserved", err, name)
			}
		})
	}
	names := []string{"WestLife", "scenario_0", "scenario_01", "scenario_1_alt", "scenario-1", "scenario_9223372036854775808"}
	s, err := loadLineNames(t, names...)
	if err != nil {
		t.Fatalf("noncolliding names rejected: %v", err)
	}
	if len(s.Lines) != len(names) {
		t.Fatalf("loaded %d lines, want %d", len(s.Lines), len(names))
	}
	for i, want := range names {
		if got := s.Lines[i].Name; got != want {
			t.Errorf("loaded name %q, want original name %q", got, want)
		}
	}
}

// A blank valuation date, horizon and time step, and no lines, load (MF1a:
// no input is required): no date, no horizon, monthly, no products; the
// model's created_with is read and kept, never checked.
func TestSettingsBlanksLoad(t *testing.T) {
	for name, body := range map[string]string{
		"empty model":    "format_version: 1\ncreated_with: \"0.1.0\"\nlines_of_business: []\n",
		"no lines key":   "created_with: \"not a version\"\n",
		"nothing at all": "",
		"null values":    "valuation_date:\nhorizon_years:\ntime_step:\nlines_of_business:\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "p.yaml")
			os.WriteFile(p, []byte(body), 0o644)
			s, err := LoadSettings(p)
			if err != nil {
				t.Fatal(err)
			}
			if !s.ValuationDate.IsZero() || s.HorizonYears != 0 || s.TimeStep != "monthly" || len(s.Lines) != 0 || s.RunConfig().HorizonMonths != 0 {
				t.Errorf("blanks: %+v", s)
			}
			want := map[string]string{"empty model": "0.1.0", "no lines key": "not a version"}[name]
			if s.CreatedWith != want {
				t.Errorf("created_with %q, want %q", s.CreatedWith, want)
			}
		})
	}
	// Each set alone is still read as given.
	p := filepath.Join(t.TempDir(), "p.yaml")
	os.WriteFile(p, []byte("valuation_date: 2026-03-31\n"), 0o644)
	if s, err := LoadSettings(p); err != nil || s.ValuationDate.Format(yamlx.DateLayout) != "2026-03-31" || s.HorizonYears != 0 {
		t.Errorf("a date alone: %+v %v", s, err)
	}
	os.WriteFile(p, []byte("horizon_years: 7\n"), 0o644)
	if s, err := LoadSettings(p); err != nil || !s.ValuationDate.IsZero() || s.HorizonYears != 7 {
		t.Errorf("a horizon alone: %+v %v", s, err)
	}
}

// Names and file paths are trimmed: "x.csv " reads x.csv and "wl " is wl.
func TestLinesTrimmed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "p.yaml")
	body := linesHeader + "lines_of_business:\n  - {name: \"wl \", product: term, inforce: \"x.csv \", inforce_layout: \" l.yaml\", assumptions: b.yaml}\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(p)
	if err != nil {
		t.Fatal(err)
	}
	l := s.Lines[0]
	if l.Name != "wl" || l.Inforce != filepath.Join(dir, "x.csv") || l.InforceLayout != filepath.Join(dir, "l.yaml") {
		t.Fatalf("line %q, inforce %q, layout %q", l.Name, l.Inforce, l.InforceLayout)
	}
}

// A line's reinsurance file is optional, relative to the projection YAML;
// left out, blank or none is no reinsurance.
func TestLineReinsurance(t *testing.T) {
	dir := t.TempDir()
	body := `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
lines_of_business:
  - {name: a, product: preneed, inforce: mp.csv, inforce_layout: l.yaml, assumptions: b.yaml, reinsurance: re/a.yaml}
  - {name: b, product: preneed, inforce: mp.csv, inforce_layout: l.yaml, assumptions: b.yaml, reinsurance: none}
  - {name: c, product: preneed, inforce: mp.csv, inforce_layout: l.yaml, assumptions: b.yaml, reinsurance: ""}
  - {name: d, product: preneed, inforce: mp.csv, inforce_layout: l.yaml, assumptions: b.yaml}
`
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "re", "a.yaml"); s.Lines[0].ReinsuranceFile() != want {
		t.Errorf("line a: %q, want %q", s.Lines[0].ReinsuranceFile(), want)
	}
	for _, l := range s.Lines[1:] {
		if l.Reinsurance != nil {
			t.Errorf("line %s: %v, want none", l.Name, l.Reinsurance)
		}
	}
}

// TestValuationDateMonthEnd (SPEC_G2a): a projection is valued at the last
// calendar day of a month; any other valuation_date is refused at load with a
// message naming the month-end to use.
func TestValuationDateMonthEnd(t *testing.T) {
	load := func(date string) error {
		p := filepath.Join(t.TempDir(), "p.yaml")
		if err := os.WriteFile(p, []byte("valuation_date: "+date+"\nhorizon_years: 50\ntime_step: monthly\n"+
			"lines_of_business:\n  - {name: x, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: b.yaml}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadSettings(p)
		return err
	}
	const want = "valuation_date 2026-01-15 is not the last day of its month: a projection is valued at a month-end (2026-01-31)"
	if err := load("2026-01-15"); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("2026-01-15: err = %v, want %q", err, want)
	}
	for _, d := range []string{"2026-02-28", "2028-02-29", "2026-04-30", "2026-12-31"} {
		if err := load(d); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
	for d, end := range map[string]string{"2028-02-28": "2028-02-29", "2026-01-30": "2026-01-31"} {
		if err := load(d); err == nil || !strings.Contains(err.Error(), "a projection is valued at a month-end ("+end+")") {
			t.Errorf("%s: err = %v, want a refusal naming %s", d, err, end)
		}
	}
}

// valuations: lists the model's valuations, each file resolved relative to
// the projection file (also through extends); absent it is nil. Names are
// unique and safe as folder names. The engine never reads them (EB2a).
func TestSettingsValuationsKey(t *testing.T) {
	base, err := filepath.Abs("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	load := func(extra string) (Settings, error) {
		p := filepath.Join(dir, "p.yaml")
		os.WriteFile(p, []byte("extends: "+base+"\n"+extra), 0o644)
		return LoadSettings(p)
	}
	s, err := load("")
	if err != nil || s.Reporting != nil || s.ReportingOn() {
		t.Fatalf("absent: %v, %v", s.Reporting, err)
	}
	s, err = load("valuations:\n  - {name: re_ebs, file: valuations/re.yaml}\n  - {name: life-ebs, file: life.yaml}\n")
	want := []Valuation{{Name: "re_ebs", File: filepath.Join(dir, "valuations", "re.yaml")}, {Name: "life-ebs", File: filepath.Join(dir, "life.yaml")}}
	if err != nil || len(s.Reporting) != 2 || s.Reporting[0] != want[0] || s.Reporting[1] != want[1] {
		t.Fatalf("resolved: %v, %v", s.Reporting, err)
	}
	for _, bad := range []string{"valuations: a\n", "valuations: [{name: a}]\n", "valuations: [{file: a.yaml}]\n",
		"valuations: [{name: a b, file: a.yaml}]\n", "valuations: [{name: a, file: a.yaml}, {name: a, file: b.yaml}]\n", "valuations: [{name: a, file: a.yaml, bases: x}]\n"} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), "valuations") {
			t.Errorf("%q: err = %v, want an error naming valuations", bad, err)
		}
	}
	if _, err := load("reporting: reporting/setup.yaml\n"); err == nil {
		t.Error("the old reporting: key is not a key any more")
	}
}
