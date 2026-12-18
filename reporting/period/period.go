// Package period is the reporting period (VB01_6a; handoff 01 §4,
// invariants 2 and 4): the unit of reporting and the unit of commit. No
// database: a folder per close date (its valuation date, EB2a) under the
// valuation's closes folder, its inputs by hash in the blob store, its results
// written by the run graph, and a SIGNED file written last whose presence
// is the commit. A signed period is a folder you can zip, hash and hand to
// an auditor; it re-runs to the same numbers on the same engine (Verify).
//
//	<periods>/2026-09-30.tmp/   a draft or open period
//	<periods>/2026-09-30/       a signed period
//	  period.yaml               the sentence (File)
//	  inputs.csv                role, file at snapshot time, sha256, size_bytes
//	  results/<node>.scalars.yaml …   rungraph.WriteOutput (VB01_4a)
//	  requirements.yaml         what sign-off waits for
//	  run_log.txt               the run-log tree (VB01_4b)
//	  groups.csv                the reporting units, carried from the prior (VB01_7a)
//	  movements.csv             the analysis of change (Options.Ladder, VB01_11b)
//	  balances.csv              written at sign-off (balances.go, VB01_7b)
//	  SIGNED                    written last: the hash of the rest
//
// The chain of periods is read by Scan (index.go); a signed period is
// re-opened by Reopen (reopen.go). actuals.csv is the close's actuals file
// as New and Refresh keep it (compile.ActualsBytes); movements.csv is
// written by the ladder hook (ladder.go).
// Nothing here is reached with the model's valuations: list absent.
package period

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/goccy/go-yaml"
)

// FormatVersion is requirements.yaml's format version, and period.yaml's
// first.
const FormatVersion = 1

// PeriodFormatVersion is the newest period.yaml this build reads (OT2d,
// VB01_11e QA): 2 added the history keys a re-opening writes (history[]'s
// balances and groups, the replaced close's blobs). A period.yaml is
// written at 1 unless it carries them (File.version), so a close never
// re-opened stays readable by an older build, and a file of a newer
// version is refused with "upgrade actuarigo" before its keys are read.
const PeriodFormatVersion = 2

// The files and folders of a period.
const (
	PeriodFile       = "period.yaml"
	InputsFile       = "inputs.csv"
	RequirementsFile = "requirements.yaml"
	RunLogFile       = "run_log.txt"
	GroupsFile       = "groups.csv" // the reporting units, carried (VB01_7a)
	SignedFile       = "SIGNED"
	ResultsFolder    = "results"
	WorkFolder       = "work" // the inputs materialized for a run; deleted after
	// ScenarioSetsFolder is where, inside a run's work folder, the compile
	// writes the named scenario sets (compile.Inputs.ScenarioSets, VB01_11c);
	// their files are kept as blobs.
	ScenarioSetsFolder = "scenario_sets"
	// SignedResultsFolder is, in a re-opened period, the scalars of its
	// results as last signed (Reopen): what a successor reads of them
	// while the period is open (priorResults); removed at its sign-off.
	SignedResultsFolder = "results_signed"
	openSuffix          = ".tmp"
)

// The roles inputs.csv gives the files a period adds to the model's own
// (the runner's roles: projection, inforce, layout, table, …).
const (
	RoleModel = "model" // the projection file the period runs
	RoleSetup = "setup" // the valuation file, what it extends and the earlier valuations' files
	RolePlan  = "plan"  // a file of a regime package
	// RoleInput prefixes a snapshot source the model does not name
	// (compile.Inputs.Files: input:market, input:holdings, …).
	RoleInput = "input:"
	// RoleNamed is a file a snapshot source names (VB01_12a): a market
	// snapshot's extends chain and curve files, every path its
	// scenarios.Snapshot.Files lists. Materialized beside the source,
	// never handed to the compiler as a source of its own.
	RoleNamed = "named"
)

// Options are how a period's functions run.
type Options struct {
	// Version is the build's version (the CLI's main.version), the engine
	// a period records and Verify compares.
	Version string
	// Workers bound the run graph's engine workers (0: all CPUs).
	Workers int
	// Log receives graph progress events and warnings; nil discards them.
	// Runtime events do not become part of the stored final report tree.
	Log io.Writer
	// Progress observes actual executor states and timings; never signed.
	Progress func(rungraph.ProgressEvent)
	// Ladder builds the analysis of change in a period's run (VB01_11b):
	// aoc.Runner{}, passed in by the command that opens the periods. Nil:
	// no period writes movements.csv.
	Ladder LadderRunner
	// Exhibits builds a close's results workbook (VX, exhibits.go): filled
	// by the front end that opens the periods (internal/gui's builder, on
	// the command line and in the GUI). Nil: no workbook is written.
	Exhibits ExhibitWriter
	// Projections are projection output folders sharing the run store:
	// sign-off's retention keeps every hash their run_manifest.yaml names
	// (rungraph.RetainPolicy.Protect, VB01_13b); a folder without one is
	// an error.
	Projections []string
	// now is a test's clock.
	now func() time.Time
}

func (o Options) time() time.Time {
	if o.now != nil {
		return o.now().UTC()
	}
	return time.Now().UTC()
}

func (o Options) log() io.Writer {
	if o.Log == nil {
		return io.Discard
	}
	return o.Log
}

// Engine is the engine a period records: "actuarigo <version> (rev <vcs
// revision>)", the revision from the running binary, whole ("+modified"
// for a build with local changes, "unknown" when the build records none):
// buildstamp.Engine, the stamp with the whole commit, as every close has
// recorded it.
func Engine(version string) string {
	return buildstamp.Engine(version, buildstamp.Read())
}

// File is period.yaml: the period in one sentence.
type File struct {
	FormatVersion int `yaml:"format_version" blank:"0" blankclass:"feature"`
	// Valuation is the name of the model's valuation the close is of
	// (EB2a): its run reads that valuation's file.
	Valuation     string `yaml:"valuation,omitempty"`
	ValuationDate string `yaml:"valuation_date"`
	// Label is the quarter label on the entities' fiscal calendar
	// ("2026 Q3", "FY2027 Q2"); Labels each entity's when they differ.
	Label  string            `yaml:"label"`
	Labels map[string]string `yaml:"labels,omitempty"`
	// Prior is the prior period's date, "none" for a first period or a
	// one-off valuation; PriorSigned the hash in its SIGNED when it was
	// signed at creation (VB01_7a reads it).
	Prior       string   `yaml:"prior"`
	PriorSigned string   `yaml:"prior_signed,omitempty"`
	Bases       []string `yaml:"bases"`
	Entities    []string `yaml:"entities"`
	// Inputs are the snapshot's hashes by role (inputs.csv has the files).
	Inputs map[string][]store.Hash `yaml:"inputs"`
	// Model are the files the run is given, by their inputs.csv file name:
	// the projection, and the runner's reserve, nonforfeiture and
	// financials defaults ("none" for none).
	Model   ModelFiles `yaml:"model"`
	Engine  string     `yaml:"engine"`
	Created string     `yaml:"created"`
	// Signed is set at sign-off: when, and by the name typed.
	Signed *Signature `yaml:"signed"`
	// History are the period's re-openings (restatements, VB01_7a), oldest
	// first: the only edit to a signed period's period.yaml, made on the
	// re-opened (unsigned) folder.
	History []Reopening `yaml:"history,omitempty"`
}

// Reopening is one re-opening of a signed period: why, when, the SIGNED
// hash (and sign-off) it replaced, and the close it replaced.
type Reopening struct {
	Reason   string     `yaml:"reason"`
	At       string     `yaml:"at"`
	Signed   string     `yaml:"signed"`
	SignedBy *Signature `yaml:"signed_by,omitempty"`
	// Balances and Groups are the blobs of the balances.csv and groups.csv
	// as signed (VB01_11e; Groups "" when the period carried none): the
	// last signed close a successor runs on while this period is open.
	Balances store.Hash `yaml:"balances,omitempty"`
	Groups   store.Hash `yaml:"groups,omitempty"`
}

// ModelFiles are the files a period's run is given.
type ModelFiles struct {
	Projection    string `yaml:"projection"`
	Nonforfeiture string `yaml:"nonforfeiture"`
	Financials    string `yaml:"financials"`
}

// Signature is a sign-off.
type Signature struct {
	At string `yaml:"at"`
	By string `yaml:"by"`
}

// Input is one row of inputs.csv.
type Input struct {
	Role string
	File string // the absolute path at snapshot time
	Hash store.Hash
	Size int64
}

// Folder is a valuation's closes: its closes folder and the blob store its
// inputs are in, the model's (EB2a §4).
type Folder struct {
	Dir      string // the closes folder
	StoreDir string // the run store folder (blobs, LCF entries)
	setup    reporting.Setup
	st       *store.Store
	o        Options
	// model is the model's projection file: retention reads every
	// valuation it lists.
	model string
}

// Open opens the closes of the valuation setup of the model whose
// projection file is projectionFile (the model's store, DefaultStore).
func Open(setup reporting.Setup, projectionFile string, o Options) (*Folder, error) {
	if setup.Periods == "" {
		return nil, errors.New("the reporting setup names no periods folder")
	}
	sd := setup.StoreFolder(projectionFile)
	st, err := store.Open(sd)
	if err != nil {
		return nil, err
	}
	return &Folder{Dir: setup.Periods, StoreDir: sd, setup: setup, st: st, o: o, model: projectionFile}, nil
}

// Period is one period folder.
type Period struct {
	Dir  string // <date>.tmp/ while open, <date>/ once signed
	Date string
	Meta *File
	f    *Folder
}

// parseDate checks a period date: YYYY-MM-DD, a real day.
func parseDate(what, s string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s %q: a date as YYYY-MM-DD", what, s)
	}
	return d, nil
}

func (f *Folder) openDir(date string) string   { return filepath.Join(f.Dir, date+openSuffix) }
func (f *Folder) signedDir(date string) string { return filepath.Join(f.Dir, date) }

// Get opens the period of a date: its open folder, else its signed (or
// sign-interrupted) one.
func (f *Folder) Get(date string) (*Period, error) {
	if _, err := parseDate("period", date); err != nil {
		return nil, err
	}
	for _, dir := range []string{f.openDir(date), f.signedDir(date)} {
		if _, err := os.Stat(filepath.Join(dir, PeriodFile)); err == nil {
			meta, err := readMeta(dir)
			if err != nil {
				return nil, err
			}
			return &Period{Dir: dir, Date: date, Meta: meta, f: f}, nil
		}
	}
	return nil, fmt.Errorf("there is no period %s in %s", date, f.Dir)
}

// Open reports whether the period is open (not signed or being signed).
func (p *Period) Open() bool { return strings.HasSuffix(p.Dir, openSuffix) }

// Signed is the hash in the period's SIGNED, "" when it has none.
func (p *Period) Signed() (string, error) { return readSigned(p.Dir) }

func readSigned(dir string) (string, error) {
	raw, err := yamlx.ReadFile(filepath.Join(dir, SignedFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	h := strings.TrimSpace(string(raw))
	if len(h) != sha256.Size*2 {
		return "", fmt.Errorf("%s: not a period hash", filepath.Join(dir, SignedFile))
	}
	return h, nil
}

func readMeta(dir string) (*File, error) {
	path := filepath.Join(dir, PeriodFile)
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return nil, err
	}
	// The version first: a newer file's keys are not this build's to read.
	v, err := yamlx.Version(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if v > PeriodFormatVersion {
		return nil, fmt.Errorf("%s: format_version %d is newer than this version of actuarigo reads (%d): upgrade actuarigo", path, v, PeriodFormatVersion)
	}
	var m File
	if _, err := yamlx.Parse(raw, path, &m); err != nil {
		return nil, err
	}
	m.FormatVersion = max(v, FormatVersion)
	return &m, nil
}

// version is the format version period.yaml is written at: 2 when a
// re-opening's history entry carries the replaced close's blobs (the keys
// version 2 added), else 1 (PeriodFormatVersion). A file read at 2 stays
// at 2.
func (m *File) version() int {
	v := max(m.FormatVersion, FormatVersion)
	for _, h := range m.History {
		if h.Balances != "" || h.Groups != "" {
			v = max(v, 2)
		}
	}
	return v
}

func writeYAML(path, head string, v any) error {
	body, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	if len(body) > yamlx.MaxYAMLBytes {
		return yamlx.OverLimit(path, len(body), yamlx.MaxYAMLBytes, "a period file must be readable back")
	}
	return yamlx.WriteFileAtomic(path, append([]byte(head), body...), 0o644)
}

func (p *Period) writeMeta() error {
	p.Meta.FormatVersion = p.Meta.version()
	return writeYAML(filepath.Join(p.Dir, PeriodFile), "# The reporting period (actuarigo period): written by actuarigo, read by the period index.\n", p.Meta)
}

// writeInputs writes inputs.csv.
func writeInputs(dir string, in []Input) error {
	var b strings.Builder
	b.WriteString("role,file,sha256,size_bytes\n")
	for _, r := range in {
		b.WriteString(csvField(r.Role) + "," + csvField(r.File) + "," + string(r.Hash) + "," + strconv.FormatInt(r.Size, 10) + "\n")
	}
	return yamlx.WriteFileAtomic(filepath.Join(dir, InputsFile), []byte(b.String()), 0o644)
}

func csvField(s string) string {
	if !strings.ContainsAny(s, ",\"\r\n") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// Inputs reads the period's inputs.csv.
func (p *Period) Inputs() ([]Input, error) {
	path := filepath.Join(p.Dir, InputsFile)
	fh, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	rows, err := yamlx.NewCSVReader(fh).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(rows) == 0 || !slices.Equal(rows[0], []string{"role", "file", "sha256", "size_bytes"}) {
		return nil, fmt.Errorf("%s: the header is not role,file,sha256,size_bytes", path)
	}
	var out []Input
	for i, r := range rows[1:] {
		if len(r) != 4 {
			return nil, fmt.Errorf("%s row %d: 4 columns", path, i+2)
		}
		n, err := strconv.ParseInt(r[3], 10, 64)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%s row %d: size_bytes %q is not a size", path, i+2, r[3])
		}
		out = append(out, Input{Role: r[0], File: r[1], Hash: store.Hash(r[2]), Size: n})
	}
	return out, nil
}

// Hash is the period hash of a folder: SHA-256 over the sorted list of
// "<path>\t<sha256>\n", one per regular file, path relative with "/",
// every file but SIGNED, unsigned runtime observations, and the monthly tier.
// Folders count only through
// their files, so an empty folder changes nothing.
//
// The monthly tier (results/*.monthly.csv.gz and the *.monthly.removed
// markers retention leaves in their place) is a cache: the period hash
// excludes it, so retention (rungraph.Retain) may prune an older signed
// period's monthly detail and the period still verifies. Verify compares
// the scalars, which carry each line's result digest.
func Hash(dir string) (string, error) {
	type entry struct{ path, sum string }
	var files []entry
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == SignedFile || rel == RuntimeFile || rel == StoredFile || monthlyTier(rel) {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: a period holds regular files only", path)
		}
		sum, err := fileSum(path)
		if err != nil {
			return err
		}
		files = append(files, entry{rel, sum})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	h := sha256.New()
	for _, f := range files {
		io.WriteString(h, f.path+"\t"+f.sum+"\n")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// The monthly tier's suffixes (rungraph's monthly file and marker).
const (
	monthlySuffix = ".monthly.csv.gz"
	removedSuffix = ".monthly.removed"
)

// monthlyTier reports whether a results file is the monthly tier: a
// cache, outside the period hash and Verify's comparison.
func monthlyTier(name string) bool {
	return strings.HasSuffix(name, monthlySuffix) || strings.HasSuffix(name, removedSuffix)
}

func fileSum(path string) (string, error) {
	fh, err := yamlx.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
