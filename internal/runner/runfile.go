package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RunFile is a saved run: which config files to use and where to write the
// results. Paths in the file are relative to the file itself; "none" turns off
// the nonforfeiture or financials basis.
type RunFile struct {
	Projection string `yaml:"projection" json:"projection"`
	// Reserves is the removed run-wide reserve fallback, read only to say
	// where the setting is now (each product's reserve_method).
	Reserves      any    `yaml:"reserves,omitempty" json:"-" deprecated:"refused"`
	Nonforfeiture string `yaml:"nonforfeiture" json:"nonforfeiture"`
	Financials    string `yaml:"financials" json:"financials"`
	Out           string `yaml:"out" json:"out"`
	// Entities and Blocks select every line and portfolio in those
	// entities and blocks of the model's structure, resolved at each run,
	// in union with Lines and Portfolios (runscope.go); both empty, with
	// Lines and Portfolios empty, runs everything.
	Entities []string `yaml:"entities,omitempty" json:"entities,omitempty"`
	Blocks   []string `yaml:"blocks,omitempty" json:"blocks,omitempty"`
	Lines    []string `yaml:"lines" json:"lines"` // empty runs every line; [none] (NoLines) none
	// Portfolios are the model's asset portfolios the projection selects
	// (asset_portfolios); empty selects every complete one. Strategy is
	// its reinvestment strategy, a name in the model's asset_strategies,
	// or none; blank is none.
	Portfolios []string `yaml:"portfolios,omitempty" json:"portfolios,omitempty"`
	Strategy   string   `yaml:"strategy,omitempty" json:"strategy,omitempty"`
	// Scenarios are the interest rate scenarios to run, such as "1-3,7" or
	// "all"; blank runs the projection's scenarios.run.
	Scenarios string `yaml:"scenarios,omitempty" json:"scenarios,omitempty"`
	// Sensitivities is a sensitivities YAML to run after the base run;
	// blank runs none.
	Sensitivities string `yaml:"sensitivities,omitempty" json:"sensitivities,omitempty"`
	// SensitivitiesRun names the sensitivities of that file to run; empty
	// runs all of them.
	SensitivitiesRun []string `yaml:"sensitivities_run,omitempty" json:"sensitivities_run,omitempty"`
	Detail           string   `yaml:"detail" json:"detail"` // policy IDs, comma-separated, or "all"
	PolicySummary    bool     `yaml:"policy_summary" json:"policy_summary"`
	Seriatim         bool     `yaml:"seriatim" json:"seriatim"`                              // project every record on its own, with no grouping
	Workers          int      `yaml:"workers" json:"workers" blank:"0" blankclass:"feature"` // 0 = all CPUs
	// LoadReport writes each line's load_report.csv; left out, it is on.
	LoadReport *bool `yaml:"load_report,omitempty" json:"load_report,omitempty"`
	// RejectRows skips in-force rows that fail to load, writing them to
	// rejected_records.csv, instead of stopping at the first.
	RejectRows bool `yaml:"reject_rows,omitempty" json:"reject_rows,omitempty"`
	// Store is the LCF store's folder (Options.Store): a line whose
	// result is stored there is written from it, not projected; blank
	// stores nothing.
	Store string `yaml:"store,omitempty" json:"store,omitempty"`
}

// NoLines in a run file's lines: (or -lines) names no line: lines: [none]
// selects no products, where lines: [] selects every one. A line may not
// take the name (projection's reserved line names).
const NoLines = "none"

// DefaultRunFile is a run on the shipped configs, for a run file saved in the
// config folder.
func DefaultRunFile() RunFile {
	return RunFile{
		Projection:    "projection.yaml",
		Nonforfeiture: "nonforfeiture/preneed_us_snfl.yaml",
		Financials:    "financials.yaml",
		Out:           "../output",
		PolicySummary: true,
	}
}

// LoadRunFile reads a run file. Unknown keys are errors.
func LoadRunFile(path string) (RunFile, error) {
	var r RunFile
	if _, err := yamlx.Load(path, &r); err != nil {
		return RunFile{}, err
	}
	if r.Reserves != nil {
		return RunFile{}, fmt.Errorf("%s: %w", path, yamlx.ErrReservesMoved)
	}
	return r, nil
}

// SaveRunFile writes a run file with a short explanatory header.
func SaveRunFile(path string, r RunFile) error {
	text, err := RunFileText(path, r)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm() // as os.WriteFile kept it
	}
	return yamlx.WriteFileAtomic(path, text, mode)
}

// RunFileText is the text SaveRunFile writes for a run file saved at path.
func RunFileText(path string, r RunFile) ([]byte, error) {
	if r.Lines == nil {
		r.Lines = []string{}
	}
	body, err := yamlx.MarshalText(r)
	if err != nil {
		return nil, err
	}
	head := "# Actuarigo run. Paths are relative to this file; \"none\" turns off the\n" +
		"# nonforfeiture or financials basis. lines: [] runs every line.\n" +
		"# Run it with:  actuarigo -run " + filepath.Base(path) + "\n\n"
	return append([]byte(head), body...), nil
}

// Options turns a run file saved at path into run options, resolving its
// paths against the file's folder.
func (r RunFile) Options(path string) Options {
	rel := func(p string) string { return yamlx.Resolve(filepath.Dir(path), p) }
	var sel *StructureSelection
	if len(r.Entities) > 0 || len(r.Blocks) > 0 {
		sel = &StructureSelection{Entities: strings.Join(r.Entities, ","), Blocks: strings.Join(r.Blocks, ",")}
	}
	return Options{
		Select:           sel,
		RunFile:          path,
		Projection:       rel(r.Projection),
		Nonforfeiture:    rel(r.Nonforfeiture),
		Financials:       rel(r.Financials),
		Out:              rel(r.Out),
		Lines:            strings.Join(r.Lines, ","),
		Portfolios:       strings.Join(r.Portfolios, ","),
		Strategy:         r.Strategy,
		Scenarios:        r.Scenarios,
		Sensitivities:    rel(r.Sensitivities),
		SensitivitiesRun: r.SensitivitiesRun,
		Detail:           r.Detail,
		PolicySummary:    r.PolicySummary,
		Seriatim:         r.Seriatim,
		Workers:          r.Workers,
		LoadReport:       r.LoadReport == nil || *r.LoadReport,
		RejectRows:       r.RejectRows,
		Store:            rel(r.Store),
	}
}
