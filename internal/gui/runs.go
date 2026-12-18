package gui

import (
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// runSummaries are the files that make a folder a run folder: a run writes
// at least one of them at its top level. The newest one's modification time
// is when the folder was written.
var runSummaries = []string{"aggregate_summary.csv", "scenario_summary.csv", "sensitivity_summary.csv"}

// notLineFolders are the top-level folders a run writes that are not a
// product's: the asset portfolios' files, the rolled snapshot and the store.
var notLineFolders = []string{"assets", "rolled", "lcf"}

// maxOutputs is how many output folders the preferences remember.
const maxOutputs = 50

// runFolder is one run folder as the Outputs pages list it, read from the
// folder's names only (no file contents).
type runFolder struct {
	Dir       string    `json:"dir"`
	Written   time.Time `json:"written"`
	Lines     []string  `json:"lines"`     // top-level folders other than scenario_*, sensitivities and notLineFolders
	Scenarios []int     `json:"scenarios"` // the n of each scenario_<n>, in order
	// ScenarioCount is how many scenarios the run projected: one per
	// scenario_<n>, or 1 for a finished run with no scenario list (its
	// aggregate_summary.csv at the top, no scenario_<n>); 0 when not known.
	ScenarioCount int      `json:"scenario_count"`
	Sensitivities []string `json:"sensitivities"` // the folders under sensitivities/
	// Incomplete is why the run that wrote the folder did not finish
	// (runner.IncompleteFile); "" for a run that finished.
	Incomplete string `json:"incomplete,omitempty"`
	// Projection is the projection that wrote the folder (its run file's
	// name), when known: remembered from the run, else the projection
	// whose output folder it is.
	Projection string `json:"projection,omitempty"`
	// PolicyProjections and Seconds are the size and length of the
	// finished run that wrote the folder, when this app ran it
	// (prefs.OutputSpeeds); 0 when not known.
	PolicyProjections int64   `json:"policy_projections,omitempty"`
	Seconds           float64 `json:"seconds,omitempty"`
	// RanWith is the run line of the folder the page asks about (?dir=):
	// the build that made its run and when (CL2a, runFolderRanWith); ""
	// for a run that did not finish or records no program.
	RanWith string `json:"ran_with,omitempty"`
}

// runSpeed is a finished run's size and length: its policy projections
// (the in-force records projected in each scenario, times the base and
// each sensitivity run) and the seconds it took, and when it ended.
type runSpeed struct {
	PolicyProjections int64      `json:"policy_projections"`
	Seconds           float64    `json:"seconds"`
	Ended             time.Time  `json:"ended"`
	Began             *time.Time `json:"began,omitempty"`
	InputsWritten     *time.Time `json:"inputs_written,omitempty"`
}

// recordSpeed keeps a finished run's speed with its output folder.
func (s *Server) recordSpeed(dir string, records int64, took time.Duration, began time.Time) {
	if records <= 0 || took <= 0 {
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	runs := int64(1)
	if rf, ok := readRunFolder(dir); ok {
		runs += int64(len(rf.Sensitivities))
	}
	sp := runSpeed{PolicyProjections: records * runs, Seconds: took.Seconds(), Ended: time.Now()}
	if fi, err := disk.Stat(filepath.Join(dir, runInputsFile)); err == nil {
		written := fi.ModTime()
		sp.Began, sp.InputsWritten = &began, &written
	}
	// This runs on the run's goroutine: it changes only the speeds, under
	// prefsMu, replacing the map so a save's copy is never changed under it.
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	next := maps.Clone(s.prefs.OutputSpeeds)
	if next == nil {
		next = map[string]runSpeed{}
	}
	next[dir] = sp
	s.prefs.OutputSpeeds = next
	s.saveSpeeds(next)
}

// withSpeed sets a finished run folder's speed, when this app ran the run
// that wrote it (a later run from elsewhere wrote it after: unknown).
func (s *Server) withSpeed(rf *runFolder) {
	sp, ok := s.speedOf(rf.Dir)
	if !ok || rf.Incomplete != "" || rf.Written.After(sp.Ended.Add(time.Minute)) {
		return
	}
	rf.PolicyProjections, rf.Seconds = sp.PolicyProjections, sp.Seconds
}

// readRunFolder reads dir as a run folder; ok is false when it is not one.
func readRunFolder(dir string) (runFolder, bool) {
	rf := runFolder{Dir: dir, Lines: []string{}, Scenarios: []int{}, Sensitivities: []string{}}
	found := false
	for _, n := range runSummaries {
		if fi, err := disk.Stat(filepath.Join(dir, n)); err == nil && !fi.IsDir() {
			found = true
			if fi.ModTime().After(rf.Written) {
				rf.Written = fi.ModTime()
			}
		}
	}
	if fi, err := disk.Stat(filepath.Join(dir, runner.IncompleteFile)); err == nil && !fi.IsDir() {
		found = true // a first run that failed has no summary yet
		rf.Incomplete = "the run did not finish"
		if raw, err := disk.Read(filepath.Join(dir, runner.IncompleteFile)); err == nil {
			rf.Incomplete = runner.IncompleteReason(raw)
		}
		if fi.ModTime().After(rf.Written) {
			rf.Written = fi.ModTime()
		}
	}
	if !found {
		return rf, false
	}
	des, err := disk.ReadDir(dir)
	if err != nil {
		return rf, false
	}
	for _, de := range des {
		name := de.Name()
		if !de.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		switch {
		case name == "sensitivities":
			subs, _ := disk.ReadDir(filepath.Join(dir, name))
			for _, s := range subs {
				if s.IsDir() && !strings.HasPrefix(s.Name(), ".") {
					rf.Sensitivities = append(rf.Sensitivities, s.Name())
				}
			}
		case strings.HasPrefix(name, "scenario_"):
			if n, err := strconv.Atoi(strings.TrimPrefix(name, "scenario_")); err == nil {
				rf.Scenarios = append(rf.Scenarios, n)
			}
		case slices.Contains(notLineFolders, name):
		default:
			rf.Lines = append(rf.Lines, name)
		}
	}
	sort.Strings(rf.Lines)
	sort.Ints(rf.Scenarios)
	rf.ScenarioCount = len(rf.Scenarios)
	if rf.ScenarioCount == 0 && rf.Incomplete == "" {
		if fi, err := disk.Stat(filepath.Join(dir, "aggregate_summary.csv")); err == nil && !fi.IsDir() {
			rf.ScenarioCount = 1 // a run with no scenario list projects one scenario
		}
	}
	sort.Strings(rf.Sensitivities)
	return rf, true
}

// markEarlierOutputs uses the finished run's input record to tell which
// files predate it. For this app's runs the matching preference has a
// subsecond start. A CLI run records its start only to the second, but
// its two mutually exclusive top-level summaries also identify which run
// mode wrote the folder most recently. Do not date an incomplete run
// using the last completed run's input record.
func (s *Server) markEarlierOutputs(dir string, files []outFile) {
	if _, err := disk.Stat(filepath.Join(dir, runner.IncompleteFile)); err == nil {
		return
	}
	var inputs, aggregate, scenario time.Time
	for _, f := range files {
		switch f.Path {
		case runInputsFile:
			inputs = f.Written
		case "aggregate_summary.csv":
			aggregate = f.Written
		case "scenario_summary.csv":
			scenario = f.Written
		}
	}
	var began time.Time
	// An output newer than run_inputs.csv can come from a run that never
	// finished recording its inputs, or a folder assembled by hand.
	if !inputs.IsZero() && !inputs.Before(aggregate) && !inputs.Before(scenario) {
		sp, _ := s.speedOf(absPath(dir))
		if sp.Began != nil && sp.InputsWritten != nil && sp.InputsWritten.Equal(inputs) {
			began = *sp.Began
		} else if head, _, err := readRunInputs(disk, filepath.Join(dir, runInputsFile)); err == nil {
			began, _ = time.Parse(time.RFC3339, head.started)
		}
	}
	for i := range files {
		f := &files[i]
		f.Earlier = !began.IsZero() && f.Written.Before(began) ||
			f.Path == "aggregate_summary.csv" && aggregate.Before(scenario) ||
			f.Path == "scenario_summary.csv" && scenario.Before(aggregate)
	}
}

// runFileOut is the run file's output folder, absolute; "" when it has none.
func (s *Server) runFileOut() string {
	if s.prefs.RunFile == "" {
		return ""
	}
	rf, err := loadRunFileOrDefault(s.prefs.RunFile)
	if err != nil {
		return ""
	}
	out := rf.Options(s.prefs.RunFile).Out
	if out == "" {
		return ""
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return out
	}
	return abs
}

// runs lists the run folders newest first: the run file's output folder,
// the folders next to it, every output folder a run from this app wrote,
// and the folder the page asks about (?dir=, echoed back absolute as dir,
// so the page can find its row). Remembered folders that are
// gone are dropped from the preferences.
func (s *Server) runs(r *http.Request) (any, error) {
	latest := s.runFileOut()
	var candidates []string
	if latest != "" {
		candidates = append(candidates, latest)
		parent := filepath.Dir(latest)
		if des, err := disk.ReadDir(parent); err == nil {
			for _, de := range des {
				if de.IsDir() && !strings.HasPrefix(de.Name(), ".") {
					candidates = append(candidates, filepath.Join(parent, de.Name()))
				}
			}
		}
	}
	kept := s.prefs.Outputs[:0:0]
	for _, d := range s.prefs.Outputs {
		if fi, err := disk.Stat(d); err == nil && fi.IsDir() {
			kept = append(kept, d)
		}
	}
	if len(kept) != len(s.prefs.Outputs) {
		s.prefs.Outputs = kept
		for d := range s.prefs.OutputRuns {
			if !slices.Contains(kept, d) {
				delete(s.prefs.OutputRuns, d)
			}
		}
		s.savePrefs()
	}
	candidates = append(candidates, kept...)
	// Each projection's output folder, and which projection a folder is.
	names := map[string]string{}
	for _, p := range s.projections().Projections {
		if p.Out != "" {
			candidates = append(candidates, p.Out)
			names[p.Out] = p.Name
		}
	}
	for d, run := range s.prefs.OutputRuns {
		names[d] = projectionNameOf(run)
	}
	asked := r.URL.Query().Get("dir")
	if asked != "" {
		if abs, err := filepath.Abs(asked); err == nil {
			asked = abs
		}
		candidates = append(candidates, asked)
	}
	known := slices.Concat(kept, slices.Collect(maps.Keys(names)))
	seen := map[string]bool{}
	out := []runFolder{}
	for _, d := range candidates {
		if abs, err := filepath.Abs(d); err == nil {
			d = abs
		}
		if seen[d] {
			continue
		}
		seen[d] = true
		if rf, ok := readRunFolder(d); ok {
			rf.Projection = names[d]
			// Another run's folder inside this one (a projection's
			// output/p2) is not a line.
			rf.Lines = slices.DeleteFunc(rf.Lines, func(l string) bool { return slices.Contains(known, filepath.Join(d, l)) })
			if d == asked && rf.Incomplete == "" {
				rf.RanWith = runFolderRanWith(disk, d, rf.Written)
			}
			out = append(out, rf)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Written.After(out[j].Written) })
	return map[string]any{"latest": latest, "dir": asked, "runs": out}, nil
}

// rememberOutput puts a run's output folder first in the preferences' list,
// with the run file that wrote it.
func (s *Server) rememberOutput(dir, runFile string) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	outs := append([]string{dir}, slices.DeleteFunc(slices.Clone(s.prefs.Outputs), func(d string) bool { return d == dir })...)
	if len(outs) > maxOutputs {
		s.prefsMu.Lock()
		speeds := maps.Clone(s.prefs.OutputSpeeds)
		for _, d := range outs[maxOutputs:] {
			delete(s.prefs.OutputRuns, d)
			delete(speeds, d)
		}
		s.prefs.OutputSpeeds = speeds
		s.prefsMu.Unlock()
		outs = outs[:maxOutputs]
	}
	s.prefs.Outputs = outs
	if runFile != "" {
		if abs, err := filepath.Abs(runFile); err == nil {
			runFile = abs
		}
		if s.prefs.OutputRuns == nil {
			s.prefs.OutputRuns = map[string]string{}
		}
		s.prefs.OutputRuns[dir] = runFile
	}
	s.savePrefs()
}
