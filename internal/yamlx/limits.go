package yamlx

import "fmt"

// Sizes that allocate from input are checked against these limits
// (the project rules, Conventions), so a typo or a hostile file is a clear error,
// not an out-of-memory crash or a hang. Each says what it bounds and why
// it is safe; they may be changed.
const (
	// MaxHorizonYears bounds horizon_years: the largest fixture projects 50
	// years and the oldest table age is 120, so 150 years covers any life.
	MaxHorizonYears = 150
	// MaxMonths bounds any month index read from a file (a scenario's time,
	// an external asset's month): the longest horizon.
	MaxMonths = MaxHorizonYears * 12
	// MaxScenarios bounds an expanded scenario list ("1-10000").
	MaxScenarios = 10_000
	// MaxTenors bounds the tenors a scenario file's curve is read at (a
	// GOES file's Treasury columns, each set's, US1a, OT1e), checked before the tenors
	// grow: the published Treasury curves have ten, and every value of a
	// scenario's month is held for each.
	MaxTenors = 100
	// MaxWorkers bounds the parallel workers: far beyond any machine's
	// cores, each worker holding its own buffer.
	MaxWorkers = 256
	// MaxBatch bounds the policies per batch; each batch in flight holds
	// its policies' summaries and detail.
	MaxBatch = 100_000
	// MaxInFlightBytes bounds the memory a run holds in flight: the batches'
	// monthly detail and group aggregates, and the groups merged so far.
	MaxInFlightBytes int64 = 4 << 30
	// MaxBondTermYears bounds a bond's maturity from the valuation date.
	MaxBondTermYears = 100
	// MaxYAMLBytes bounds a YAML input's size; the largest shipped one is a
	// few tens of kilobytes.
	MaxYAMLBytes = 16 << 20
	// MaxYAMLDepth bounds YAML nesting; the deepest shipped file nests a
	// handful of levels.
	MaxYAMLDepth = 64
	// MaxDecodeErrors bounds the key errors one decode of a file reports
	// (Node.Decode): each is a decode of the whole file again.
	MaxDecodeErrors = 50
	// MaxPlanCells bounds the kinds of policy a sales plan's mix crosses
	// its splits into (checked before crossing); a hand-made cells file
	// lists far fewer.
	MaxPlanCells = 10_000
	// MaxRateTableRows bounds a rate table's rows (assumptions/ratetable.go):
	// each combination of key values is a rule, its rows its rates by
	// policy year; a million rows is far beyond any table by plan, band and
	// year.
	MaxRateTableRows = 1_000_000
	// MaxUnits bounds a reporting rule set's units one graph step fans out
	// over (VB01_5a's expander): each unit is a node per step.
	MaxUnits = 10_000
	// MaxPeriodInputs bounds the files a reporting period snapshots
	// (VB01_6a): each is a row of its inputs.csv and a blob.
	MaxPeriodInputs = 100_000
	// MaxCSVPreviewBytes bounds what the GUI reads of a CSV to preview it.
	MaxCSVPreviewBytes = 1 << 20
	// MaxHoldingsTableRows bounds the rows the GUI's holdings table is sent
	// (AM5a): a larger portfolio shows its first rows and says how many
	// more it holds.
	MaxHoldingsTableRows = 5_000
	// MaxRecordNotes bounds the notes on single model points a line's run
	// log lists (us_stat's AG IX classification, reserves/us_stat_ag9.go);
	// the rest are only counted, so a block of any size logs a few hundred
	// lines at most.
	MaxRecordNotes = 100
	// MaxLCFEntryBytes bounds a stored line result read back from the LCF
	// store (internal/runner/lcfstore.go), compressed: a result is the
	// line's group aggregates and its kept output files, which a run holds
	// in flight anyway (MaxInFlightBytes); one over it is a miss.
	MaxLCFEntryBytes int64 = MaxInFlightBytes
	// MaxLCFBytes bounds a stored line result decoded: its size, which the
	// entry's header records, is checked before decoding
	// (internal/runner/lineresult_codec.go); one over it is a miss, logged,
	// and the line is projected again. The decoded result is held in
	// flight, so the in-flight limit bounds it too.
	MaxLCFBytes int64 = MaxInFlightBytes
)

// OverLimit is the error for an input over a limit: it names the input,
// its value and the limit, and says what to do.
//
//	horizon_years = 2000 is over the limit of 150 (a projection runs at most 150 years)
func OverLimit(input string, value, limit any, todo string) error {
	return fmt.Errorf("%s = %v is over the limit of %v (%s)", input, value, limit, todo)
}
