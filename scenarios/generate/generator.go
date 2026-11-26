// Package generate generates economic scenarios: interest rate paths (and,
// for the AIRG, fund levels) written in the scenario file formats the
// engine already reads (scenarios.LoadInterestRates, LoadIndexLevels), so a
// generated set is named in a projection's scenarios: block like any other.
//
// The generators, behind one registry:
//
//	airg           the American Academy of Actuaries' Interest Rate Generator (stochastic; airg.go, airg_equity.go)
//	ny7, bma_sba   prescribed deterministic sets: aliases of deterministic with an embedded definition
//	deterministic  a deterministic set read from a definition file (deterministic.go)
//	forward        the starting curve rolled forward on its forwards, with parallel shifts (forward.go)
//	goes_import    the NAIC's GOES scenarios imported from a published file, not generated (goes.go)
//
// Run is the one call the CLI and the GUI make. It generates scenarios in
// parallel and streams them, in scenario order, to the output CSVs; nothing
// holds the whole set.
package generate

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Generator is one scenario generator, built from a checked config.
type Generator interface {
	Name() string
	// Plan reports what will be written: scenario count, months, tenors,
	// index names, and the rate definition; checked before any file opens.
	Plan() Plan
	// Generate produces scenario k (1-based) into the buffer. It is called
	// once per scenario, possibly concurrently for different k.
	Generate(k int, out *ScenarioBuf) error
}

// sequential is a generator whose scenarios must be generated one at a
// time, in scenario order (one that streams them from a file): Run gives
// it one worker, and closes it when done if it is an io.Closer.
type sequential interface {
	Generator
	sequential()
}

// Plan is what a generator writes.
type Plan struct {
	Generator string
	Scenarios int
	Months    int
	Tenors    []scenarios.Tenor
	Rates     scenarios.RateDefinition
	Indices   []string // index columns; none for interest only
	// MRP is the AIRG's mean reversion point used (0 for the others).
	MRP float64
	// MRPNote says where the AIRG's mean reversion point came from when it
	// is read from a history: the rate, the history file, the December read
	// and the valuation date. MRPWarn marks the fallback, a history ending
	// before the standard December, where MRPNote is a warning.
	MRPNote string
	MRPWarn bool
	// Note is a line for the output's header (the definition's source).
	Note string
	// ScenarioNames are optional display names, in scenario-number order.
	ScenarioNames []string
	// StartDate and StartRates are an imported set's own start (goes_import:
	// the typed start date, else the date in the file's name, and the
	// file's first scenario's month 0 curve, on Tenors); zero for the
	// generators, which start on the config's. StartNote says the date and
	// where it came from, in a line; Assumed is the limitation an imported
	// set carries where one applies (GOESUnchecked, a sentence).
	StartDate  time.Time
	StartRates []float64
	StartNote  string
	Assumed    string
	// Published are an imported set's scenario numbers as published, in
	// written order: written scenario k is published scenario
	// Published[k−1] (the engine's files number their scenarios 1 to N);
	// the layouts' header says so (PublishedLine).
	Published []int
}

// PublishedLine is the header line mapping written scenario numbers to
// the published ones, runs of consecutive numbers as ranges: "written
// scenarios 1-2 are GOES exclusion_test scenarios 9, 12". "" for a
// generated set (no Published).
func (p Plan) PublishedLine(set string) string {
	if len(p.Published) == 0 {
		return ""
	}
	var parts []string
	for i := 0; i < len(p.Published); {
		j := i
		for j+1 < len(p.Published) && p.Published[j+1] == p.Published[j]+1 {
			j++
		}
		if j == i {
			parts = append(parts, strconv.Itoa(p.Published[i]))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", p.Published[i], p.Published[j]))
		}
		i = j + 1
	}
	return fmt.Sprintf("written scenarios 1-%d are GOES %s scenarios %s, in that order", len(p.Published), set, strings.Join(parts, ", "))
}

// EstimatedBytes is the CSVs' size, roughly: each value is written with 10
// decimals.
func (p Plan) EstimatedBytes() int64 {
	rows := int64(p.Scenarios) * int64(p.Months+1)
	return rows*(12+14*int64(len(p.Tenors))) + rows*(12+16*int64(len(p.Indices)))*int64(min(len(p.Indices), 1))
}

// ScenarioBuf is one scenario's values: Rates[t][k] at month t (0 to
// Months) for tenor k, and Levels[t][j] for index j.
type ScenarioBuf struct {
	Rates  [][]float64
	Levels [][]float64
}

func newBuf(p Plan) *ScenarioBuf {
	b := &ScenarioBuf{Rates: grid(p.Months+1, len(p.Tenors))}
	if len(p.Indices) > 0 {
		b.Levels = grid(p.Months+1, len(p.Indices))
	}
	return b
}

func grid(rows, cols int) [][]float64 {
	flat := make([]float64, rows*cols)
	out := make([][]float64, rows)
	for i := range out {
		out[i] = flat[i*cols : (i+1)*cols : (i+1)*cols]
	}
	return out
}

// registry builds each generator from a checked config.
var registry = map[string]func(c *Config) (Generator, error){
	"airg":          newAIRG,
	"deterministic": newDeterministic,
	"ny7":           newDeterministic,
	"bma_sba":       newDeterministic,
	"forward":       newForward,
	"goes_import":   newGOES,
}

// hooks are generator names that parse and are rejected as not yet
// supported.
var hooks = map[string]string{
	"one_factor": "a one-factor short rate model (Vasicek / Hull-White) for quick stochastic sensitivities is planned",
	"rsln2":      "a regime-switching lognormal equity model is planned",
}

// about says what each generator is, in a line.
var about = map[string]string{
	"airg":          "the American Academy of Actuaries' Interest Rate Generator: stochastic Treasury curves and nine funds (not the current NAIC prescribed generator; GOES is)",
	"bma_sba":       "the Bermuda Monetary Authority's scenario-based approach set: base plus eight prescribed risk-free curve scenarios",
	"deterministic": "a deterministic set read from your own definition file (shifts of the starting curve)",
	"forward":       "the starting curve rolled forward on its implied forwards, with optional parallel shifts",
	"goes_import":   "the NAIC's prescribed GOES scenarios imported from the provider's published file (stochastic set, the 16 exclusion-test scenarios or scenario 12): Treasury curves and fund returns, starting on the date in the file's name and the file's own curve; nothing is generated (" + GOESUnchecked + ")",
	"ny7":           "the New York 7: Regulation 126 cash flow testing scenarios",
}

// About is a generator's one-line description.
func About(name string) string {
	s := about[name]
	if src, ok := untranscribed[name]; ok {
		s += " (no shipped definition yet: to be transcribed from " + src + "; give your own)"
	}
	return s
}

// Names are the generators a config may name, sorted.
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Describe builds a config's generator and returns its plan, checked
// against the limits; nothing is written. A goes_import config naming no
// file, or a file with no date in its name and no start date typed, returns
// no generator and a plan of no scenarios whose Note says so in one line.
func Describe(c *Config, opt Options) (Generator, Plan, error) {
	if opt.Seed != nil {
		if c.Generator != "airg" {
			return nil, Plan{}, fmt.Errorf("a seed is for generator airg only, not %s", c.Generator)
		}
		c2 := *c
		c2.Seed = *opt.Seed
		c = &c2
	}
	if c.Generator == "goes_import" {
		if note := goesNothing(c); note != "" { // a blank file, or no start date: nothing to import
			return nil, Plan{Generator: c.Generator, Note: note}, nil
		}
	}
	g, err := registry[c.Generator](c)
	if err != nil {
		return nil, Plan{}, err
	}
	p := g.Plan()
	if opt.Scenarios != 0 {
		if opt.Scenarios < 0 || opt.Scenarios > p.Scenarios {
			return nil, Plan{}, fmt.Errorf("scenarios %d: the config generates %d; give 1 to %d", opt.Scenarios, p.Scenarios, p.Scenarios)
		}
		p.Scenarios = opt.Scenarios
		// The first N only: their names and published numbers too.
		p.ScenarioNames = p.ScenarioNames[:min(len(p.ScenarioNames), opt.Scenarios)]
		p.Published = p.Published[:min(len(p.Published), opt.Scenarios)]
	}
	switch {
	case p.Scenarios > yamlx.MaxScenarios:
		return nil, Plan{}, yamlx.OverLimit("scenarios", p.Scenarios, yamlx.MaxScenarios, "generate fewer scenarios")
	case p.Months > yamlx.MaxMonths:
		return nil, Plan{}, yamlx.OverLimit("months", p.Months, yamlx.MaxMonths, "a projection runs at most that many months")
	}
	return g, p, nil
}

// Options are a run's overrides and hooks.
type Options struct {
	Scenarios int     // generate the first N only (≤ the config's); 0: all
	Seed      *uint64 // the AIRG's seed, instead of the config's
	Workers   int     // parallel generators; 0: GOMAXPROCS
	Progress  func(done, total int)
	Version   string // Actuarigo's version, for the output headers
	// Header replaces the layouts' header comment (which names the config
	// and the generation date) when given: a caller that keys on the
	// files' bytes (the reporting tree's shock sets, VB01_12f) writes one
	// that depends on its inputs only. The CSVs are the same either way.
	Header string
}

// Summary is what a run wrote.
type Summary struct {
	Plan     Plan
	Interest string // the interest rate layout YAML
	Index    string // the index levels layout YAML, or ""
	Stats    string // the statistics CSV, or ""
	Elapsed  time.Duration
}

// Run generates the config's scenarios and writes them. Scenarios are
// generated in parallel, Workers at a time, and written in scenario order;
// the CSVs are written as <name>.tmp and renamed when complete, and on an
// error or a cancelled ctx nothing is left behind. The written files are
// read back through the engine's loaders before Run returns.
func Run(ctx context.Context, c *Config, opt Options) (Summary, error) {
	start := time.Now()
	g, p, err := Describe(c, opt)
	if err != nil {
		return Summary{}, err
	}
	if g == nil { // nothing to generate (GOESNoFile): nothing is written
		return Summary{Plan: p, Elapsed: time.Since(start)}, nil
	}
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers > yamlx.MaxWorkers {
		return Summary{}, yamlx.OverLimit("workers", workers, yamlx.MaxWorkers, "use fewer workers")
	}
	workers = min(workers, p.Scenarios)
	if _, ok := g.(sequential); ok {
		workers = 1
	}
	if c, ok := g.(io.Closer); ok {
		defer c.Close()
	}

	w, err := newWriters(c, p, opt.Version)
	if err == nil {
		w.fixed = opt.Header
	}
	if err != nil {
		return Summary{}, err
	}
	ok := false
	defer func() {
		if !ok {
			w.abort()
		}
	}()
	var st *stats
	if c.Output.Stats != "" {
		st = newStats(p)
	}

	bufs := make([]*ScenarioBuf, workers)
	for i := range bufs {
		bufs[i] = newBuf(p)
	}
	errs := make([]error, workers)
	for first := 1; first <= p.Scenarios; first += workers {
		if err := ctx.Err(); err != nil {
			return Summary{}, err
		}
		n := min(workers, p.Scenarios-first+1)
		done := make(chan int, n)
		for i := 0; i < n; i++ {
			go func(i int) {
				defer func() {
					if r := recover(); r != nil {
						errs[i] = fmt.Errorf("scenario %d: internal error: %v", first+i, r)
					}
					done <- i
				}()
				errs[i] = g.Generate(first+i, bufs[i])
			}(i)
		}
		for i := 0; i < n; i++ {
			<-done
		}
		for i := 0; i < n; i++ {
			if errs[i] != nil {
				return Summary{}, fmt.Errorf("scenario %d: %w", first+i, errs[i])
			}
			if err := w.write(first+i, bufs[i]); err != nil {
				return Summary{}, err
			}
			st.add(bufs[i])
		}
		if opt.Progress != nil {
			opt.Progress(first+n-1, p.Scenarios)
		}
	}
	if err := w.finish(); err != nil {
		return Summary{}, err
	}
	if st != nil {
		if err := st.write(c.Output.Stats); err != nil {
			return Summary{}, err
		}
		w.written = append(w.written, c.Output.Stats)
	}
	if err := w.readBack(p); err != nil {
		return Summary{}, err
	}
	ok = true
	s := Summary{Plan: p, Interest: c.Output.Interest, Elapsed: time.Since(start)}
	if len(p.Indices) > 0 {
		s.Index = c.Output.Index
	}
	s.Stats = c.Output.Stats
	return s, nil
}

// removeAll removes files; one already gone is not an error.
func removeAll(paths ...string) {
	for _, p := range paths {
		if p != "" {
			_ = os.Remove(p)
		}
	}
}
