// Command actuarigo projects traditional life cash flows (preneed, whole life
// and term) for each line of business listed in the projection YAML, then
// adds the lines up into company totals.
//
// Policies are streamed: each is read, projected, added into monthly
// aggregates by plan code, written to the policy summary, and discarded.
// Memory use does not grow with the number of policies.
//
//	actuarigo -out output                      # aggregates + policy summary
//	actuarigo -out output -detail ID1,ID2      # plus monthly detail for those policies
//	actuarigo -out output -detail all          # monthly detail for every policy (small files only)
//	actuarigo -run config/run.yaml             # a run saved from the GUI (flags given override it)
//	actuarigo -out output -scenarios 1-3       # interest rate scenarios 1 to 3, with results by scenario
//	actuarigo -out output -sensitivities config/sensitivities.yaml   # the base run, then each sensitivity
//	actuarigo -version                         # print the build's stamp: actuarigo <version> (rev <commit>)
//	actuarigo upgrade config/run.yaml          # rewrite the run's input files to the current format version
//	actuarigo generate -config generator.yaml  # generate a scenario set (AIRG, NY7, BMA SBA, forward curve)
//	actuarigo period new|run|refresh|sign|verify|list -model projection.yaml [-valuation NAME]   # a valuation's close (behind valuations:)
//	actuarigo period run -refresh -model projection.yaml -date YYYY-MM-DD   # take the model's current files into the open close, then run (the GUI's Run)
//	actuarigo table add -model projection.yaml [-folder SUBFOLDER] FILE.csv ...   # copy CSV files into the model's tables folder
//	actuarigo library list [-model projection.yaml]           # the shipped tables (and whether the model has each)
//	actuarigo library use -model projection.yaml PATH         # copy a shipped table into the model's tables folder
//	actuarigo workbook export -model projection.yaml -out FILE.xlsx [-force]   # every table the model uses, one tab each
//	actuarigo workbook import -model projection.yaml [-v] [--apply [--overwrite-edits]] NEW.xlsx         # a workbook's tables into the model: the report, then --apply
//	actuarigo workbook reimport -model projection.yaml [-v] [--apply [--overwrite-edits]] OLD.xlsx [NEW.xlsx]   # the next version of a workbook imported before
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// version is the build's version, set with -ldflags "-X main.version=…":
// the build's stamp (buildstamp, -version) names it.
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "upgrade" {
		if err := upgradeFiles(os.Args[2:]); err != nil {
			fail(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "period" {
		if err := periodCommand(os.Args[2:], os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "table" {
		if err := tableCommand(os.Args[2:], os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "workbook" {
		if err := workbookCommand(os.Args[2:], os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "library" {
		if err := libraryCommand(os.Args[2:], os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "generate" {
		if err := generateScenarios(os.Args[2:]); err != nil {
			fail(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "upgrade-scenarios" {
		fmt.Fprintln(os.Stderr, "note: upgrade-scenarios is now part of upgrade (actuarigo upgrade PROJECTION.yaml); it runs as before")
		if err := upgradeScenarios(os.Args[2:]); err != nil {
			fail(err)
		}
		return
	}
	var o runner.Options
	var runPath string
	flag.StringVar(&runPath, "run", "", "run file YAML (as saved by the GUI); flags given on the command line override it")
	flag.StringVar(&o.Projection, "projection", "config/projection.yaml", "projection settings YAML, including the lines of business to run")
	flag.StringVar(&o.Lines, "lines", "", "comma-separated lines of business to run (default: every line in the projection YAML)")
	var entities, blocks string
	flag.StringVar(&entities, "entities", "", "comma-separated entities of the model's structure: run every line and portfolio in them (with -lines and -portfolios, the union)")
	flag.StringVar(&blocks, "blocks", "", "comma-separated blocks of the model's structure: run every line and portfolio in them (with -lines and -portfolios, the union)")
	flag.StringVar(&o.Portfolios, "portfolios", "", "comma-separated asset portfolios of the model to pool (default: every complete one in asset_portfolios)")
	flag.StringVar(&o.Strategy, "strategy", "", `the pool's reinvestment strategy, a name in the model's asset_strategies, or "none" (default: none)`)
	flag.StringVar(&o.Scenarios, "scenarios", "", `interest rate scenarios to run, such as 1-3,7 or "all", with results by scenario (default: the projection's scenarios.run)`)
	flag.StringVar(&o.Sensitivities, "sensitivities", "", "sensitivities YAML: after the base run, run each sensitivity, with a summary in sensitivity_summary.csv")
	flag.StringVar(&o.Nonforfeiture, "nonforfeiture", "config/nonforfeiture/preneed_us_snfl.yaml", `nonforfeiture basis YAML (cash values, RPU), or "none"`)
	flag.StringVar(&o.Financials, "financials", "config/financials.yaml", `financial statement assumptions YAML, or "none"`)
	flag.StringVar(&o.Out, "out", "", "output directory (default: print totals only)")
	flag.StringVar(&o.Detail, "detail", "", `monthly detail for these policy IDs (comma-separated), or "all"`)
	flag.BoolVar(&o.PolicySummary, "policy-summary", true, "write one summary row per policy (streamed to disk)")
	flag.BoolVar(&o.Seriatim, "seriatim", false, "project every in-force record on its own (default: group records whose projections are the same)")
	flag.BoolVar(&o.LoadReport, "load-report", true, "write each line's load_report.csv: what was read from its in-force file")
	flag.BoolVar(&o.RejectRows, "reject-rows", false, "skip in-force rows that fail to load, writing them to the line's rejected_records.csv (default: stop at the first)")
	flag.StringVar(&o.Store, "store", "", "result store folder: a line whose results are stored there is written from them, not projected (default: none)")
	flag.IntVar(&o.Workers, "workers", 0, "parallel workers (0 = all CPUs)")
	flag.IntVar(&o.Batch, "batch", projection.DefaultBatchSize, "policies per batch; keep fixed between runs for identical totals")
	// Hidden (for tests and maintainers): write the run's rolled snapshot at
	// month N under -out's rolled/ and nothing else (VB01_3e).
	rollMonths := 0
	flag.IntVar(&rollMonths, "roll-months", 0, "hidden: write the expected position at month N as input files under OUT/rolled/, and nothing else")
	showVersion := flag.Bool("version", false, "print the build's stamp (version and commit) and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(buildstamp.Stamp(version))
		return
	}

	if runPath != "" {
		rf, err := runner.LoadRunFile(runPath)
		if err != nil {
			fail(err)
		}
		fromFile := rf.Options(runPath)
		o.RunFile = runPath
		set := map[string]bool{}
		flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
		pick := func(name string, dst *string, v string) {
			if !set[name] {
				*dst = v
			}
		}
		pick("projection", &o.Projection, fromFile.Projection)
		pick("lines", &o.Lines, fromFile.Lines)
		pick("portfolios", &o.Portfolios, fromFile.Portfolios)
		if sel := fromFile.Select; sel != nil {
			pick("entities", &entities, sel.Entities)
			pick("blocks", &blocks, sel.Blocks)
		}
		pick("strategy", &o.Strategy, fromFile.Strategy)
		pick("scenarios", &o.Scenarios, fromFile.Scenarios)
		pick("sensitivities", &o.Sensitivities, fromFile.Sensitivities)
		if !set["sensitivities"] {
			o.SensitivitiesRun = fromFile.SensitivitiesRun
		}
		pick("nonforfeiture", &o.Nonforfeiture, fromFile.Nonforfeiture)
		pick("financials", &o.Financials, fromFile.Financials)
		pick("out", &o.Out, fromFile.Out)
		pick("detail", &o.Detail, fromFile.Detail)
		if !set["policy-summary"] {
			o.PolicySummary = fromFile.PolicySummary
		}
		if !set["seriatim"] {
			o.Seriatim = fromFile.Seriatim
		}
		if !set["workers"] {
			o.Workers = fromFile.Workers
		}
		if !set["load-report"] {
			o.LoadReport = fromFile.LoadReport
		}
		if !set["reject-rows"] {
			o.RejectRows = fromFile.RejectRows
		}
		pick("store", &o.Store, fromFile.Store)
	}

	if entities != "" || blocks != "" {
		o.Select = &runner.StructureSelection{Entities: entities, Blocks: blocks}
	}
	o.Log, o.Version = os.Stdout, version
	// A model with valuations: runs as without it; say the key was read.
	// A projection that does not load is the run's to report.
	note := ""
	if st, err := projection.LoadSettings(o.Projection); err == nil && st.ReportingOn() {
		names := make([]string, len(st.Reporting))
		for i, v := range st.Reporting {
			names[i] = v.Name
		}
		note = fmt.Sprintf("Reporting is on for this model (valuations %s); projections ignore it.\n", strings.Join(names, ", "))
	}
	if rollMonths != 0 {
		fmt.Fprint(o.Log, note)
		if o.Out == "" {
			fail(fmt.Errorf("-roll-months needs -out"))
		}
		if err := runner.RollSnapshot(o, rollMonths, o.Out); err != nil {
			fail(err)
		}
		return
	}
	// The run's first line is the build's stamp (CL2a): the note follows it.
	o.Log = &afterFirst{w: o.Log, line: note}
	if err := runner.Run(context.Background(), o); err != nil {
		fail(err)
	}
}

// afterFirst writes to w, and line after the first write: the runner's
// first write is its stamp line, so a note the command has for the run
// prints second (CL2a).
type afterFirst struct {
	w    io.Writer
	line string
}

func (a *afterFirst) Write(p []byte) (int, error) {
	n, err := a.w.Write(p)
	if a.line != "" {
		io.WriteString(a.w, a.line)
		a.line = ""
	}
	return n, err
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "actuarigo:", err)
	os.Exit(1)
}
