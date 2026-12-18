package rungraph

import (
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Node outputs (VB01_4a; handoff 01 §3, §4, §10): every node writes its
// output in three tiers, smallest first, each file complete before the
// next starts, so a number can be shown the moment it exists:
//
//  1. <node>.scalars.yaml: the scalars, notes, key and engine (KB); a
//     period's results page reads only these.
//  2. <node>.scenarios.csv: one row per scenario (MB).
//  3. <node>.monthly.csv.gz: the monthly aggregates (up to tens of GB),
//     subject to retention (Retain). A node whose monthly output is exactly
//     an LCF store entry names its key instead (MonthlyRef.LCF).
//
// Output storage is a cache: a signed period re-runs to the same numbers
// on the same binary (invariant 2).

// ScalarsFormatVersion is the format_version a scalars file is written
// with, and the only one read.
const ScalarsFormatVersion = 1

// NodeOutput is what a node writes (WriteOutput) and a period reads back
// (ReadScalars, ReadScenarios, OpenMonthly). A node's Run may return one as
// its Output for its dependants; the graph does not require it.
type NodeOutput struct {
	// SuccessfulNoScalar records an actual successful output with no scalar.
	SuccessfulNoScalar    bool
	NotComputed           string
	SolverReadback        *SolverReadback
	CostOfCapitalReadback *CostOfCapitalReadback
	Key                   store.Hash // the node's content key ("" for a node never deduplicated)
	Engine                string     // the engine version that produced it
	Scalars               []Scalar   // VB01_3c's scalars
	Notes                 []string   // read-back sentences ("Solve: on · 7 iterations · binding scenario 4")
	Path                  []float64  // portable series; index 0 the valuation date
	PathMonths            []int
	MonthlyPath           []float64
	PathNotComputed       string
	RunOffTerminals       []RunOffTerminal
	Scenarios             *ScenarioTable // per-scenario scalars; nil = none
	Monthly               MonthlyRef     // a reference to the heavy tier, never the data
}

// Scalar is VB01_3c's runner.Scalar as a node writes it: one number at a
// level, with Level as its word (line, block, entity, consolidation). This
// package cannot import the runner; TestScalarMatchesRunner keeps the two
// in step.
type Scalar struct {
	Name       string   `yaml:"name" json:"name"`
	Level      string   `yaml:"level" json:"level"`
	Owner      string   `yaml:"owner" json:"owner"`
	Value      float64  `yaml:"value" json:"value" blank:"0" blankclass:"feature"`
	Scenario   int      `yaml:"scenario,omitempty" json:"scenario,omitempty" blank:"1" blankclass:"feature"`
	Provenance []string `yaml:"provenance,omitempty" json:"provenance,omitempty"`
}

// ScenarioTable is the per-scenario tier: one row per scenario, columns
// named by the node.
type ScenarioTable struct {
	Named bool   `json:"named"` // an optional display-name column; absent retains the old format
	Note  string `json:"note"`  // optional information carried in a CSV comment

	Columns []string      `json:"columns"`
	Rows    []ScenarioRow `json:"rows"`
}

// ScenarioRow is one scenario's values, in the table's column order.
type ScenarioRow struct {
	Name     string    `json:"name"`
	Scenario int       `json:"scenario"`
	Values   []float64 `json:"values"`
}

// MonthlyRef names a node's monthly tier. Exactly one of LCF and Write is
// set, or neither (no monthly tier).
type MonthlyRef struct {
	// LCF is the LCF store key whose entry is exactly the node's monthly
	// output (VB01_2a's gob in gzip, the machine tier): no copy is written.
	LCF store.Hash
	// Members are the level members, in the order of the monthly file's
	// blocks (or of the LCF entry's lines).
	Members []string
	// Write writes the monthly file's content, uncompressed: the members'
	// aggregates as aggregate_cashflows.csv's columns (runner.WriteMonthly).
	// Never read back: ReadScalars leaves it nil.
	Write func(w io.Writer) error
}

// The files of a node, by suffix.
const (
	scalarsSuffix   = ".scalars.yaml"
	scenariosSuffix = ".scenarios.csv"
	monthlySuffix   = ".monthly.csv.gz"
	removedSuffix   = ".monthly.removed"
	tmpFolder       = ".tmp" // the streamed monthly file's temp folder, inside the results folder
)

// FileName is a node ID made filename-safe: "/" → "__", "=" → "-"
// ("ebs/base/block=deal7" → "ebs__base__block-deal7").
func FileName(id string) string {
	return strings.NewReplacer("/", "__", "=", "-").Replace(id)
}

// fileBase is the node's file name, or an error for an ID that would not
// make one inside the results folder.
func fileBase(id string) (string, error) {
	name := FileName(id)
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "\\:*?\"<>|\x00") {
		return "", fmt.Errorf("node %q: its ID does not make a file name (no leading dot, no \\ : * ? \" < > |)", id)
	}
	return name, nil
}

// afterFile, set by a test, is called when each of a node's files is
// complete; an error stops WriteOutput there, as a crash would.
var afterFile func(path string) error

// scalarsFile is the scalars file's content.
type scalarsFile struct {
	RunOffTerminals []RunOffTerminal `yaml:"run_off_terminals,omitempty" json:"run_off_terminals,omitempty"`
	PathMonths      []int            `yaml:"path_months,omitempty" json:"path_months,omitempty" blank:"0" blankclass:"feature"`
	MonthlyPath     []float64        `yaml:"monthly_path,omitempty" json:"monthly_path,omitempty" blank:"0" blankclass:"feature"`
	PathNotComputed string           `yaml:"path_not_computed,omitempty" json:"path_not_computed,omitempty"`

	SuccessfulNoScalar    bool                   `yaml:"successful_no_scalar,omitempty" json:"successful_no_scalar,omitempty"`
	NotComputed           string                 `yaml:"not_computed,omitempty" json:"not_computed,omitempty"`
	SolverReadback        *SolverReadback        `yaml:"solver,omitempty" json:"solver,omitempty"`
	CostOfCapitalReadback *CostOfCapitalReadback `yaml:"cost_of_capital,omitempty" json:"cost_of_capital,omitempty"`
	FormatVersion         int                    `yaml:"format_version" json:"format_version" blank:"0" blankclass:"feature"`
	Node                  string                 `yaml:"node" json:"node"`
	Key                   store.Hash             `yaml:"key,omitempty" json:"key,omitempty"`
	Engine                string                 `yaml:"engine,omitempty" json:"engine,omitempty"`
	Scalars               []Scalar               `yaml:"scalars" json:"scalars"`
	Notes                 []string               `yaml:"notes,omitempty" json:"notes,omitempty"`
	Monthly               *monthlyWire           `yaml:"monthly,omitempty" json:"monthly,omitempty"`
}

type monthlyWire struct {
	LCF     store.Hash `yaml:"lcf,omitempty" json:"lcf,omitempty"`
	File    bool       `yaml:"file,omitempty" json:"file,omitempty"` // the node wrote <node>.monthly.csv.gz
	Members []string   `yaml:"members,omitempty" json:"members,omitempty"`
}

// validHash reports whether h is a lowercase hex SHA-256.
func validHash(h store.Hash) bool {
	if len(h) != 64 {
		return false
	}
	for _, c := range h {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// check is the output's own consistency, before anything is written.
func (o *NodeOutput) check(id string) error {
	if err := checkScalarStatus(o.SuccessfulNoScalar, o.Scalars, o.NotComputed); err != nil {
		return fmt.Errorf("node %s: %w", id, err)
	}
	if o.Key != "" && !validHash(o.Key) {
		return fmt.Errorf("node %s: key %q is not a lowercase hex SHA-256", id, o.Key)
	}
	for _, s := range o.Scalars {
		if math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
			what := fmt.Sprintf("scalar %s of %s", s.Name, s.Owner)
			if s.Scenario > 0 {
				what += fmt.Sprintf(", scenario %d", s.Scenario)
			}
			return o.notFinite(id, what, s.Value)
		}
	}
	if err := checkSolverReadback(o.SolverReadback); err != nil {
		return fmt.Errorf("node %s: %w", id, err)
	}
	if err := ValidatePathEvidence(o.Path, o.PathMonths, o.MonthlyPath, o.PathNotComputed); err != nil {
		return fmt.Errorf("node %s: %w", id, err)
	}
	if err := ValidateRunOffTerminals(o.MonthlyPath, o.RunOffTerminals); err != nil {
		return fmt.Errorf("node %s: %w", id, err)
	}
	m := o.Monthly
	if m.LCF != "" && m.Write != nil {
		return fmt.Errorf("node %s: its monthly output is an LCF entry or a file, not both", id)
	}
	if m.LCF != "" && !validHash(m.LCF) {
		return fmt.Errorf("node %s: monthly LCF key %q is not a lowercase hex SHA-256", id, m.LCF)
	}
	if t := o.Scenarios; t != nil {
		if len(t.Rows) > yamlx.MaxScenarios {
			return yamlx.OverLimit("node "+id+": scenario rows", len(t.Rows), yamlx.MaxScenarios, "a node has at most as many scenarios as a run")
		}
		seen := map[string]bool{"scenario": true}
		for _, c := range t.Columns {
			if c == "" || seen[c] {
				return fmt.Errorf("node %s: scenario column %q is empty, repeated or \"scenario\"", id, c)
			}
			seen[c] = true
		}
		for _, r := range t.Rows {
			if len(r.Values) != len(t.Columns) {
				return fmt.Errorf("node %s: scenario %d has %d values for %d columns", id, r.Scenario, len(r.Values), len(t.Columns))
			}
			for i, v := range r.Values {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					what := fmt.Sprintf("scenario %d", r.Scenario)
					if r.Name != "" {
						what += " (" + r.Name + ")"
					}
					return o.notFinite(id, what+", column "+t.Columns[i], v)
				}
			}
		}
	}
	return nil
}

// notFinite is the refusal of a node's value that is not a finite number
// (what it is: the scalar or the scenario's column): the node in words, as
// the run log's tree reads it (NodeWords), and its ID; then the notes the
// node holds that name a curve or a rate, the inputs it read.
func (o *NodeOutput) notFinite(id, what string, v float64) error {
	msg := fmt.Sprintf("%s (node %s): %s = %s %s", NodeWords(id), id, what, strconv.FormatFloat(v, 'g', -1, 64), yamlx.ErrNotFinite)
	var inputs []string
	for _, n := range o.Notes {
		if l := strings.ToLower(n); strings.Contains(l, "curve") || strings.Contains(l, "rate") {
			inputs = append(inputs, n)
		}
	}
	if len(inputs) > 0 {
		msg += "; it read " + strings.Join(inputs, "; ")
	}
	return errors.New(msg)
}

// NodeWords is a node ID in words, its segments as the run log's tree
// names them: "ebs/bel_sa/block=bm_fia/scenario=3" is
// "ebs › bel_sa › bm_fia › scenario 3".
func NodeWords(id string) string {
	segs := strings.Split(id, "/")
	for i, s := range segs {
		segs[i] = segmentName(s)
	}
	return strings.Join(segs, " › ")
}

// WriteOutput writes a node's output into the results folder dir, in
// order: <node>.scalars.yaml, then <node>.scenarios.csv (when it has
// scenarios), then <node>.monthly.csv.gz (when Monthly.Write is set),
// each complete (temp file, renamed) before the next starts. The node's
// earlier later-tier files and removal marker are dropped first, so a
// write that stops leaves the new scalars and no stale or partial file
// after them.
func WriteOutput(dir, nodeID string, o *NodeOutput) error {
	base, err := fileBase(nodeID)
	if err != nil {
		return err
	}
	if err := o.check(nodeID); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := func(suffix string) string { return filepath.Join(dir, base+suffix) }
	if err := os.Remove(filepath.Join(dir, base, "path.csv")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(filepath.Join(dir, base, "scenarios.csv")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, s := range []string{scenariosSuffix, monthlySuffix, removedSuffix} {
		if err := os.Remove(path(s)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	done := func(p string) error {
		if afterFile != nil {
			return afterFile(p)
		}
		return nil
	}

	sf := scalarsFile{RunOffTerminals: o.RunOffTerminals, PathMonths: o.PathMonths, MonthlyPath: o.MonthlyPath, PathNotComputed: o.PathNotComputed, SuccessfulNoScalar: o.SuccessfulNoScalar, FormatVersion: ScalarsFormatVersion, Node: nodeID, Key: o.Key, Engine: o.Engine, Scalars: o.Scalars, Notes: o.Notes, NotComputed: o.NotComputed, SolverReadback: o.SolverReadback, CostOfCapitalReadback: o.CostOfCapitalReadback}
	if sf.Scalars == nil {
		sf.Scalars = []Scalar{}
	}
	if m := o.Monthly; m.LCF != "" || m.Write != nil || len(m.Members) > 0 {
		sf.Monthly = &monthlyWire{LCF: m.LCF, File: m.Write != nil, Members: m.Members}
	}
	body, err := yaml.Marshal(sf)
	if err != nil {
		return fmt.Errorf("node %s: %w", nodeID, err)
	}
	if len(body) > yamlx.MaxYAMLBytes {
		return yamlx.OverLimit("node "+nodeID+": the scalars file's size", len(body), yamlx.MaxYAMLBytes, "a scalars file must be readable back; put per-scenario values in the scenarios tier")
	}
	if err := yamlx.WriteFileAtomic(path(scalarsSuffix), body, 0o644); err != nil {
		return err
	}
	if err := done(path(scalarsSuffix)); err != nil {
		return err
	}

	if t := o.Scenarios; t != nil {
		var b strings.Builder
		if t.Note != "" {
			b.WriteString("# " + strings.ReplaceAll(t.Note, "\n", " ") + "\n")
		}
		b.WriteString("scenario")
		if t.Named {
			b.WriteString(",name")
		}
		for _, c := range t.Columns {
			b.WriteString("," + csvField(c))
		}
		b.WriteString("\n")
		for _, r := range t.Rows {
			b.WriteString(strconv.Itoa(r.Scenario))
			if t.Named {
				b.WriteString("," + csvField(r.Name))
			}
			for _, v := range r.Values {
				b.WriteString("," + strconv.FormatFloat(v, 'g', -1, 64))
			}
			b.WriteString("\n")
		}
		scenarioPath := path(scenariosSuffix)
		if t.Named {
			if err := os.MkdirAll(filepath.Join(dir, base), 0o755); err != nil {
				return err
			}
			scenarioPath = filepath.Join(dir, base, "scenarios.csv")
		}
		if err := yamlx.WriteFileAtomic(scenarioPath, []byte(b.String()), 0o644); err != nil {
			return err
		}
		if err := done(scenarioPath); err != nil {
			return err
		}
	}

	if o.Path != nil {
		if err := writePath(dir, base, o.Path, o.PathMonths, o.Notes); err != nil {
			return err
		}
		if err := done(filepath.Join(dir, base, "path.csv")); err != nil {
			return err
		}
	}
	if o.Monthly.Write != nil {
		if err := writeMonthly(dir, path(monthlySuffix), o.Monthly.Write); err != nil {
			return fmt.Errorf("node %s: monthly detail: %w", nodeID, err)
		}
		if err := done(path(monthlySuffix)); err != nil {
			return err
		}
	}
	return nil
}

// csvField quotes a column name the way encoding/csv would.
func csvField(s string) string {
	if !strings.ContainsAny(s, ",\"\r\n") && strings.TrimSpace(s) == s {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// writeMonthly streams write's bytes through gzip into a temp file in the
// results folder's .tmp/, renamed to path when complete
// (yamlx.CreateAtomic): the results folder never holds half a file.
func writeMonthly(dir, path string, write func(io.Writer) error) error {
	w, commit, abort, err := yamlx.CreateAtomic(filepath.Join(dir, tmpFolder))
	if err != nil {
		return err
	}
	defer abort()
	bw := bufio.NewWriterSize(w, 1<<16)
	zw := gzip.NewWriter(bw)
	if err := write(zw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	return commit(path)
}

// ReadScalars reads a node's scalars file: its key, engine, scalars, notes
// and monthly reference (Monthly.Write nil). Scenarios are ReadScenarios'.
func ReadScalars(dir, nodeID string) (*NodeOutput, error) {
	return ReadScalarsWith(dir, nodeID, yamlx.ReadYAML)
}

// ReadScalarsWith uses the same scalar codec with the caller's file reader.
func ReadScalarsWith(dir, nodeID string, read func(string) ([]byte, error)) (*NodeOutput, error) {
	base, err := fileBase(nodeID)
	if err != nil {
		return nil, err
	}
	raw, err := read(filepath.Join(dir, base+scalarsSuffix))
	if err != nil {
		return nil, err
	}
	sf, err := decodeScalarsFile(raw, filepath.Join(dir, base+scalarsSuffix))
	if err != nil {
		return nil, err
	}
	if sf.Node != nodeID {
		return nil, fmt.Errorf("%s is node %s's, not %s's", filepath.Join(dir, base+scalarsSuffix), sf.Node, nodeID)
	}
	o := &NodeOutput{RunOffTerminals: sf.RunOffTerminals, PathMonths: sf.PathMonths, MonthlyPath: sf.MonthlyPath, PathNotComputed: sf.PathNotComputed, SuccessfulNoScalar: sf.SuccessfulNoScalar, Key: sf.Key, Engine: sf.Engine, Scalars: sf.Scalars, Notes: sf.Notes, NotComputed: sf.NotComputed, SolverReadback: sf.SolverReadback, CostOfCapitalReadback: sf.CostOfCapitalReadback}
	if sf.Monthly != nil {
		o.Monthly = MonthlyRef{LCF: sf.Monthly.LCF, Members: sf.Monthly.Members}
	}
	return o, nil
}

func readScalarsFile(path string) (*scalarsFile, error) {
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return nil, err
	}
	return decodeScalarsFile(raw, path)
}

func decodeScalarsFile(raw []byte, path string) (*scalarsFile, error) {
	if err := yamlx.CheckYAML(raw, path); err != nil {
		return nil, err
	}
	// yamlx.Parse takes format_version out of the document; Version reads it.
	v, err := yamlx.Version(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var sf scalarsFile
	if _, err := yamlx.Parse(raw, path, &sf); err != nil {
		return nil, err
	}
	sf.FormatVersion = v
	if sf.FormatVersion != ScalarsFormatVersion {
		return nil, fmt.Errorf("%s: format_version %d; this version reads %d", path, sf.FormatVersion, ScalarsFormatVersion)
	}
	if sf.Key != "" && !validHash(sf.Key) {
		return nil, fmt.Errorf("%s: key %q is not a lowercase hex SHA-256", path, sf.Key)
	}
	if sf.Monthly != nil && sf.Monthly.LCF != "" && !validHash(sf.Monthly.LCF) {
		return nil, fmt.Errorf("%s: monthly lcf %q is not a lowercase hex SHA-256", path, sf.Monthly.LCF)
	}
	if err := checkScalarStatus(sf.SuccessfulNoScalar, sf.Scalars, sf.NotComputed); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// The old compiler's notComputed(id, reason) emitted either no scalar or
	// exactly {Name: full node ID, Level: line, Owner: "", Value: 0}. Only
	// that placeholder plus the exact documented sentinel proves unavailable.
	// Any other retained number, including an owner-qualified zero, is real.
	legacyPlaceholder := false
	if len(sf.Scalars) == 1 {
		value := sf.Scalars[0]
		legacyPlaceholder = value.Name == sf.Node && value.Level == "line" && value.Owner == "" && value.Value == 0 && !math.Signbit(value.Value) && value.Scenario == 0 && len(value.Provenance) == 0
	}
	if !sf.SuccessfulNoScalar && (len(sf.Scalars) == 0 || legacyPlaceholder) {
		for _, note := range sf.Notes {
			if strings.HasPrefix(note, "not computed:") {
				if sf.NotComputed == "" {
					sf.NotComputed = note
				}
				if legacyPlaceholder {
					sf.Scalars = nil
				} // This is not a stored numerical value.
				break
			}
		}
	}
	if err := checkTemporalMetadata(sf.PathMonths, sf.MonthlyPath, sf.PathNotComputed); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := ValidateRunOffTerminals(sf.MonthlyPath, sf.RunOffTerminals); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := checkSolverReadback(sf.SolverReadback); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &sf, nil
}

// ReadScenarios reads a node's per-scenario scalars; nil, nil when the
// node wrote none.
func ReadScenarios(dir, nodeID string) (*ScenarioTable, error) {
	return ReadScenariosWith(dir, nodeID, func(path string) (io.ReadCloser, error) { return yamlx.Open(path) })
}

// ReadScenariosWith uses the same nested/legacy codec with the caller's opener.
func ReadScenariosWith(dir, nodeID string, open func(string) (io.ReadCloser, error)) (*ScenarioTable, error) {
	base, err := fileBase(nodeID)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, base, "scenarios.csv")
	nested := true
	f, err := open(path)
	if errors.Is(err, os.ErrNotExist) {
		path = filepath.Join(dir, base+scenariosSuffix)
		nested = false
		f, err = open(path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buffer := bufio.NewReader(f)
	var notes []string
	for {
		first, err := buffer.Peek(1)
		if err != nil || first[0] != '#' {
			break
		}
		line, err := buffer.ReadString('\n')
		notes = append(notes, strings.TrimSpace(strings.TrimPrefix(line, "#")))
		if err != nil {
			break
		}
	}
	r := yamlx.NewCSVReader(buffer)
	r.Comment = '#'
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(head) == 0 || head[0] != "scenario" {
		return nil, fmt.Errorf("%s: the first column is not scenario", path)
	}
	offset := 1
	named := nested && len(head) > 1 && head[1] == "name"
	if named {
		offset++
	}
	t := &ScenarioTable{Named: named, Note: strings.Join(notes, "; "), Columns: slices.Clone(head[offset:])}
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(t.Rows) == yamlx.MaxScenarios {
			return nil, yamlx.OverLimit(path+": scenario rows", len(t.Rows)+1, yamlx.MaxScenarios, "a node has at most as many scenarios as a run")
		}
		n, err := strconv.Atoi(rec[0])
		if err != nil {
			return nil, fmt.Errorf("%s line %d: scenario %q is not a whole number", path, line, rec[0])
		}
		row := ScenarioRow{Scenario: n, Values: make([]float64, len(rec)-offset)}
		if named {
			row.Name = rec[1]
		}
		for i, s := range rec[offset:] {
			if row.Values[i], err = yamlx.ParseFinite(s); err != nil {
				return nil, fmt.Errorf("%s line %d, %s: %q is not a finite number", path, line, t.Columns[i], s)
			}
		}
		t.Rows = append(t.Rows, row)
	}
	return t, nil
}

// ErrMonthlyRemoved is OpenMonthly's error for a monthly file the
// retention policy removed (errors.Is).
var ErrMonthlyRemoved = errors.New("monthly detail removed by the retention policy; re-run the period to rebuild it")

// OpenMonthly opens a node's monthly file, decompressing as it reads.
// A file the retention policy removed is ErrMonthlyRemoved; a node whose
// monthly output is an LCF entry has no file (ReadScalars names the key).
func OpenMonthly(dir, nodeID string) (io.ReadCloser, error) {
	base, err := fileBase(nodeID)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, base+monthlySuffix))
	if errors.Is(err, os.ErrNotExist) {
		if _, removed, _ := MonthlyRemoved(dir, nodeID); removed {
			return nil, fmt.Errorf("node %s: %w", nodeID, ErrMonthlyRemoved)
		}
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bufio.NewReaderSize(f, 1<<16))
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", f.Name(), err)
	}
	return &monthlyReader{zr: zr, f: f}, nil
}

type monthlyReader struct {
	zr *gzip.Reader
	f  *os.File
}

func (m *monthlyReader) Read(p []byte) (int, error) { return m.zr.Read(p) }
func (m *monthlyReader) Close() error {
	err := m.zr.Close()
	if ferr := m.f.Close(); err == nil {
		err = ferr
	}
	return err
}

// MonthlyRemoved reports whether the retention policy removed a node's
// monthly detail, and the key its marker names (the node's monthly LCF key,
// else the node's key).
func MonthlyRemoved(dir, nodeID string) (key store.Hash, removed bool, err error) {
	base, err := fileBase(nodeID)
	if err != nil {
		return "", false, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, base+removedSuffix))
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, ok := strings.CutPrefix(line, "key: "); ok {
			return store.Hash(strings.TrimSpace(k)), true, nil
		}
	}
	return "", true, nil
}

func checkScalarStatus(successfulNoScalar bool, scalars []Scalar, notComputed string) error {
	if successfulNoScalar && (len(scalars) != 0 || notComputed != "") {
		return fmt.Errorf("successful_no_scalar requires no retained scalars and no unavailable status")
	}
	return nil
}

func checkSolverReadback(solver *SolverReadback) error {
	if solver == nil || solver.Recovery == nil || solver.Recovery.RawResidual == nil {
		return nil
	}
	raw := solver.Recovery.RawResidual
	if math.IsNaN(raw.MaximumAnnualRateDifference) || math.IsInf(raw.MaximumAnnualRateDifference, 0) || raw.MaximumAnnualRateDifference < 0 || raw.Month < 0 || raw.Month > yamlx.MaxMonths {
		return fmt.Errorf("retained raw annual-rate comparison is not finite or its month is outside the projection horizon")
	}
	return nil
}
