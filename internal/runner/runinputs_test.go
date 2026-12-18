package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// readInputs reads a run's run_inputs.csv: its rows after the header, and
// each file's role by absolute path. It fails on a file listed twice, and
// on a row whose size, modification time or SHA-256 is not the file's.
func readInputs(t *testing.T, out string) ([][]string, map[string]string) {
	t.Helper()
	rows := readCSV(t, filepath.Join(out, "run_inputs.csv"))
	if got := rows[0]; len(got) != 5 || got[0] != "role" || got[1] != "file" || got[2] != "size_bytes" || got[3] != "modified" || got[4] != "sha256" {
		t.Fatalf("header %q", got)
	}
	rows = rows[1:]
	// The program, then when the run started and finished (CL2a).
	if len(rows) < 3 || rows[1][0] != "started" || rows[2][0] != "finished" || rows[1][2] != "" || rows[2][2] != "" {
		t.Fatalf("no started and finished rows after the program: %q", rows[:min(3, len(rows))])
	}
	roles := map[string]string{}
	for _, r := range rows[3:] {
		role, file := r[0], r[1]
		if _, dup := roles[file]; dup {
			t.Errorf("%s is listed twice", file)
		}
		roles[file] = role
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("%s (%s): %v", file, role, err)
			continue
		}
		sum := sha256.Sum256(raw)
		if want := hex.EncodeToString(sum[:]); r[4] != want {
			t.Errorf("%s: sha256 %s, the file's is %s", file, r[4], want)
		}
		st, _ := os.Stat(file)
		if r[2] != strconv.FormatInt(st.Size(), 10) {
			t.Errorf("%s: size %s, the file's is %d", file, r[2], st.Size())
		}
		if m, err := time.Parse(time.RFC3339, r[3]); err != nil || m.Location() != time.UTC || !m.Equal(st.ModTime().UTC().Truncate(time.Second)) {
			t.Errorf("%s: modified %s, the file's is %s", file, r[3], st.ModTime().UTC().Format(time.RFC3339))
		}
	}
	return rows, roles
}

// wantRoles fails unless each file (relative to dir) is listed with its role.
func wantRoles(t *testing.T, roles map[string]string, dir string, want map[string]string) {
	t.Helper()
	for f, role := range want {
		abs, _ := filepath.Abs(filepath.Join(dir, f))
		if got, ok := roles[abs]; !ok {
			t.Errorf("%s is not listed (want role %s)", f, role)
		} else if got != role {
			t.Errorf("%s: role %s, want %s", f, got, role)
		}
	}
}

// A run from a run file records every file it read, once, with its role,
// size, time and full hash, after the program: the run and projection
// files, the scenario set and its data, an assumptions file and the base it
// extends, the tables (mortality, improvement, YRT, the nonforfeiture
// basis'), the in-force files and their layouts, a treaty, the
// nonforfeiture and financials bases, and a sensitivity's files and its
// override. (Every run of the package's tests also checks that the record
// lists exactly the files the run opened: verifyInputs.)
func TestRunInputsRecord(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n"+
		"scenarios:\n  interest: "+td+"/interest_scenarios.yaml\n  run: 1\n"+
		"lines_of_business:\n"+
		"  - name: preneed\n    product: preneed\n    inforce: "+td+"/modelpoints.csv\n    inforce_layout: "+td+"/inforce/actuarigo_standard.yaml\n"+
		"    assumptions: "+td+"/liability_assumptions.yaml\n    reinsurance: "+td+"/reinsurance_preneed.yaml\n    reserve_method: pv_cash_flows\n"+
		"  - name: fda_glwb\n    product: fda\n    inforce: "+td+"/modelpoints_fda_glwb.csv\n    inforce_layout: "+td+"/inforce/actuarigo_fda_glwb.yaml\n"+
		"    assumptions: "+td+"/fda_glwb.yaml\n    nonforfeiture: none\n    reserve_method: pv_cash_flows\n")
	write("sensitivities.yaml", "sensitivities:\n  - name: mort_up_10\n    lines:\n      preneed: "+td+"/sens/preneed_mort_up_10.yaml\n")
	run := write("run.yaml", "projection: projection.yaml\nnonforfeiture: "+td+"/nonforfeiture/preneed_us_snfl.yaml\n"+
		"financials: "+td+"/financials.yaml\nsensitivities: sensitivities.yaml\nout: out\nworkers: 1\n")
	rf, err := LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Version = "9.9.9"
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	rows, roles := readInputs(t, o.Out)
	// The build's stamp (CL2a): under go test no commit is recorded, and
	// the run's clock is the tests' (TestMain).
	const stamp = "actuarigo 9.9.9 (rev unknown)"
	if p := rows[0]; len(p) != 5 || p[0] != "program" || p[1] != stamp || p[2]+p[3]+p[4] != "" {
		t.Errorf("first row %q, want the program", p)
	}
	if s, f := rows[1], rows[2]; s[1] != testRunTime || f[1] != testRunTime || s[3]+s[4]+f[3]+f[4] != "" {
		t.Errorf("started and finished rows %q %q, want %s", s, f, testRunTime)
	}
	if r := rows[3]; r[0] != "run" || r[1] != run {
		t.Errorf("fourth row %q, want the run file", r)
	}
	if first, _, _ := strings.Cut(log.String(), "\n"); first != stamp+", started "+testRunTime {
		t.Errorf("the log's first line %q, want the stamp and the start", first)
	}
	m, err := ReadManifest(o.Out)
	if err != nil {
		t.Fatal(err)
	}
	if m.Program != stamp || m.Started != testRunTime || m.Finished != testRunTime {
		t.Errorf("manifest program %q, started %q, finished %q", m.Program, m.Started, m.Finished)
	}
	wantRoles(t, roles, dir, map[string]string{"run.yaml": "run", "projection.yaml": "projection", "sensitivities.yaml": "sensitivities"})
	wantRoles(t, roles, td, map[string]string{
		"interest_scenarios.yaml":                            "scenarios",
		"interest_scenarios.csv":                             "scenarios",
		"liability_assumptions.yaml":                         "assumptions",
		"fda_glwb.yaml":                                      "assumptions",
		"liability_assumptions_fda.yaml":                     "assumptions", // the base fda_glwb.yaml extends
		"../tables/USA_Mortality/2015_preneed_basic_alb.csv": "table",
		"../tables/USA_Improvements/scale_g2_anb.csv":        "table",
		"../tables/USA_Mortality/1980_cso_ultimate_alb.csv":  "table", // the nonforfeiture basis'
		"yrt_rates_made_up.csv":                              "table",
		"modelpoints.csv":                                    "inforce",
		"modelpoints_fda_glwb.csv":                           "inforce",
		"inforce/actuarigo_standard.yaml":                    "layout",
		"inforce/actuarigo_fda_glwb.yaml":                    "layout",
		"reinsurance_preneed.yaml":                           "reinsurance",
		"nonforfeiture/preneed_us_snfl.yaml":                 "nonforfeiture",
		"financials.yaml":                                    "financials",
		"sens/preneed_mort_up_10.yaml":                       "override",
	})
}

// A pool's files: each portfolio's assumptions and holdings, their
// layouts, the strategy with the base it extends, and its spread table.
func TestRunInputsPool(t *testing.T) {
	dir := poolModel(t)
	o := poolOptions(t, dir)
	o.Strategy = "short" // extends core.yaml
	o.Out = t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows, roles := readInputs(t, o.Out)
	if rows[0][0] != "program" || rows[0][1] != "actuarigo dev (rev unknown)" {
		t.Errorf("first row %q, want the program at version dev", rows[0])
	}
	wantRoles(t, roles, dir, map[string]string{"projection.yaml": "projection", "financials.yaml": "financials", "assumptions.yaml": "portfolio",
		"a.csv": "holdings", "b.csv": "holdings", "short.yaml": "strategy", "core.yaml": "strategy"})
	wantRoles(t, roles, "../../testdata/upgrade_assets/shared", map[string]string{"spreads_by_rating_term.csv": "table"})
}

// A run that fails, or is stopped, writes no run_inputs.csv.
func TestRunInputsNotOnFailure(t *testing.T) {
	td := "../../testdata"
	base := Options{Projection: td + "/projection.yaml", Lines: "preneed", Nonforfeiture: "none", Financials: "none", Workers: 1}
	missing := base
	missing.Out, missing.Financials = t.TempDir(), td+"/no_such_financials.yaml"
	stopped := base
	stopped.Out = t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for name, c := range map[string]struct {
		ctx context.Context
		o   Options
	}{"failed": {context.Background(), missing}, "stopped": {ctx, stopped}} {
		if err := Run(c.ctx, c.o); err == nil {
			t.Fatalf("%s: the run did not fail", name)
		}
		if _, err := os.Stat(filepath.Join(c.o.Out, "run_inputs.csv")); !os.IsNotExist(err) {
			t.Errorf("%s: run_inputs.csv was written (%v)", name, err)
		}
	}
}

// A file read by something else while a run is going (the GUI drawing a
// page, through yamlx.LoadMerged) is not the run's: it is not listed.
func TestRunInputsLeaveOutOtherReads(t *testing.T) {
	verifyInputs = false // the check would count the other reads as the run's
	defer func() { verifyInputs = true }()
	td := "../../testdata"
	other, _ := filepath.Abs(td + "/liability_assumptions_wl.yaml")
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	reads := 0
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if _, _, _, err := yamlx.LoadMerged(other, assumptions.PathKeys); err == nil {
					reads++
				}
			}
		}
	}()
	o := Options{Projection: td + "/projection.yaml", Lines: "preneed", Nonforfeiture: "none", Financials: "none",
		Workers: 1, Out: t.TempDir()}
	err := Run(context.Background(), o)
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if reads == 0 {
		t.Fatal("the other reads did not run")
	}
	_, roles := readInputs(t, o.Out)
	if role, ok := roles[other]; ok {
		t.Errorf("%s, read beside the run, is listed (%s)", other, role)
	}
	if len(roles) < 5 {
		t.Errorf("only %d files listed", len(roles))
	}
}

// A universal life COI table given as a flat rate (DC2f item 1), as a
// number or as quoted text: the run finishes, run_inputs.csv lists no file
// for the rate, and the output folder loses its incomplete marker.
func TestRunInputsFlatCOIRate(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	src, err := os.ReadFile(filepath.Join(td, "liability_assumptions_ul.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rate := range []string{"6.00", `"6.00"`} {
		dir := t.TempDir()
		s := string(src)
		for _, r := range [][2]string{
			{"    table: ul_coi_select_ultimate.csv\n", "    table: " + rate + "\n"},
			{"table: ul_sc_per_1000.csv", "table: " + td + "/ul_sc_per_1000.csv"},
			{"table: ../tables/", "table: " + td + "/../tables/"},
		} {
			if !strings.Contains(s, r[0]) {
				t.Fatalf("the UL fixture no longer has %q", r[0])
			}
			s = strings.Replace(s, r[0], r[1], 1)
		}
		basis := filepath.Join(dir, "ul.yaml")
		proj := filepath.Join(dir, "projection.yaml")
		if err := os.WriteFile(basis, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n"+
			"  - {name: ul, product: ul, inforce: "+td+"/modelpoints_ul.csv, inforce_layout: "+td+"/inforce/actuarigo_ul.yaml, assumptions: "+basis+"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out")}
		var log bytes.Buffer
		o.Log = &log
		if err := Run(context.Background(), o); err != nil {
			t.Fatalf("coi.table: %s: %v\n%s", rate, err, log.String())
		}
		if _, err := os.Stat(filepath.Join(o.Out, IncompleteFile)); !os.IsNotExist(err) {
			t.Errorf("coi.table: %s: the incomplete marker stays (%v)", rate, err)
		}
		_, roles := readInputs(t, o.Out)
		for f := range roles {
			if strings.Contains(filepath.Base(f), "6.00") {
				t.Errorf("coi.table: %s: run_inputs.csv lists %s", rate, f)
			}
		}
		wantRoles(t, roles, td, map[string]string{"ul_sc_per_1000.csv": "table", "modelpoints_ul.csv": "inforce"})
	}
}

// A statements file whose fixed earned rate is a table by projection year
// (PJ1c) records the table it read, as a table, beside the file (and
// verifyInputs checks the record lists exactly the files the run opened).
func TestRunInputsNIERTable(t *testing.T) {
	td := "../../testdata"
	dir := t.TempDir()
	fin := filepath.Join(dir, "financials.yaml")
	if err := os.WriteFile(fin, []byte("nier: {from_table: nier.csv}\ninitial_surplus: 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nier.csv"), []byte("projection_year,value\n1,0.04\n2,0.05\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: td + "/projection.yaml", Lines: "preneed", Nonforfeiture: "none", Financials: fin, Workers: 1, Out: t.TempDir()}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	_, roles := readInputs(t, o.Out)
	wantRoles(t, roles, dir, map[string]string{"financials.yaml": "financials", "nier.csv": "table"})
}
