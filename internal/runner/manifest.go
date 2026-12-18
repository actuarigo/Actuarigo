package runner

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// ManifestFile is the run's dependency manifest, at the run root beside
// run_inputs.csv (VB01_2b): every input by hash, and for each result (a
// line on a scenario, the company on a scenario, and the same under each
// sensitivity) the hashes of the inputs it read and the results it
// summed. From it a changed input is traced to the results it
// invalidates (Invalidated).
const ManifestFile = "run_manifest.yaml"

// Manifest is the content of run_manifest.yaml.
type Manifest struct {
	FormatVersion int `yaml:"format_version" blank:"0" blankclass:"feature"`
	// Program is the build that made the run (buildstamp: "actuarigo
	// <version> (rev <commit>)"; a run before CL2a named the version
	// alone). Started and Finished are when the run started and finished
	// (RFC 3339, UTC); "" in a manifest written before CL2a.
	Program  string           `yaml:"program"`
	Started  string           `yaml:"started,omitempty"`
	Finished string           `yaml:"finished,omitempty"`
	Inputs   []ManifestInput  `yaml:"inputs"`
	Results  []ManifestResult `yaml:"results"`
	// AbsentColumns are the columns a file's format names that the file
	// lacks, as the run read them (absentcolumns.go): the run's durable
	// record, beside its log's lines. Absent when every file has its
	// columns, so such a run's manifest is as before.
	AbsentColumns []ManifestAbsent `yaml:"absent_columns,omitempty"`
}

// ManifestAbsent is one input whose column its file lacks: what read the
// file (a line, a portfolio's class, a strategy), the file, the input
// (a field, or "attribute <name>"), the column the format names, and what
// it read instead: "column <heading>" (the column headed with its own
// name), "the format's value for a blank, <value>", or "blank".
type ManifestAbsent struct {
	Of     string `yaml:"of"`
	File   string `yaml:"file"`
	Input  string `yaml:"input"`
	Column string `yaml:"column"`
	Reads  string `yaml:"reads"`
}

// ManifestInput is one file the run read: the rows of run_inputs.csv.
type ManifestInput struct {
	Hash store.Hash `yaml:"hash"`
	File string     `yaml:"file"`
	Role string     `yaml:"role"`
}

// ManifestResult is one result and what it was built from. Kind is lcf (a
// line on a scenario) or company. Key is a line's result's LCF key hash
// (VB01_1c; recorded on every run that writes the line through the LCF
// store, VB01_11a); Reused whether the result was taken from the store, on
// disk or from earlier in the run, rather than projected.
type ManifestResult struct {
	ID     string       `yaml:"id"`
	Kind   string       `yaml:"kind"`
	Key    string       `yaml:"key,omitempty"`
	Reads  []store.Hash `yaml:"reads"`
	Uses   []string     `yaml:"uses,omitempty"`
	Reused bool         `yaml:"reused"`
}

// The scopes a file is attributed to while the run loads (runInputs.scoped):
// the run's own (projection, scenario files: every result reads them), the
// sensitivities file, a sensitivity's overrides, a line, the company
// build. A line or the company under a sensitivity has the sensitivity's
// name in its scope.
const (
	scopeRun           = "run"
	scopeSensitivities = "sensitivities"
)

func sensitivityScope(name string) string { return "sensitivity/" + name }

func lineScope(sens, line string) string {
	if sens == "" {
		return "line/" + line
	}
	return sensitivityScope(sens) + "/line/" + line
}

func companyScope(sens string) string {
	if sens == "" {
		return "company"
	}
	return sensitivityScope(sens) + "/company"
}

// sensName is the sensitivity a line's files are loaded for: the one
// whose overlay the line carries, or the one being projected or prepared.
func (sh shared) sensName(line string) string {
	if ov, ok := sh.overlays[line]; ok && ov.sensitivity != "" {
		return ov.sensitivity
	}
	if sh.sensitivity != "" {
		return sh.sensitivity
	}
	return sh.inputScope
}

// lineIn is the record of a line's inputs: what it records is the line's.
func (sh shared) lineIn(line string) *runInputs {
	return sh.inputs.scoped(lineScope(sh.sensName(line), line))
}

// companyIn is the record of the company build's inputs: the statements,
// the asset pool and its strategy.
func (sh shared) companyIn() *runInputs {
	s := sh.sensitivity
	if s == "" {
		s = sh.inputScope
	}
	return sh.inputs.scoped(companyScope(s))
}

// buildManifest works out the manifest from what the run recorded.
// defaultScenario is the scenario of a run that lists none.
func (r *runInputs) buildManifest(rec runRecord, lines []projection.Line, defaultScenario int) *Manifest {
	r = r.root()
	m := &Manifest{FormatVersion: 1, Program: rec.program, Started: rec.startedText(), Finished: rec.finishedText()}
	for _, a := range r.absentNoted() {
		input := a.Name
		if a.Attribute {
			input = "attribute " + a.Name
		}
		m.AbsentColumns = append(m.AbsentColumns, ManifestAbsent{Of: a.Of, File: a.File, Input: input, Column: a.Heading, Reads: a.reads()})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	hashOf := map[string]store.Hash{}
	for _, f := range r.final {
		hashOf[f.path] = store.Hash(f.sha)
		m.Inputs = append(m.Inputs, ManifestInput{Hash: store.Hash(f.sha), File: f.path, Role: f.role})
	}
	reads := func(scopes ...string) []store.Hash {
		set := map[store.Hash]bool{}
		for _, s := range scopes {
			for p := range r.reads[s] {
				if h := hashOf[p]; h != "" {
					set[h] = true
				}
			}
		}
		out := make([]store.Hash, 0, len(set))
		for h := range set {
			out = append(out, h)
		}
		slices.Sort(out)
		return out
	}
	nums := r.scenarioNums
	if len(nums) == 0 {
		nums = []int{defaultScenario}
	}
	lineID := func(sens, line string, k int) string {
		return fmt.Sprintf("%sline/%s/scenario/%d", sensPrefix(sens), line, k)
	}
	// lcf is a line's result row, with its key where the run recorded one
	// (keyResult): on scenario k, else on none (a line reading no
	// scenario); a run that lists no scenario has one result a line.
	lcf := func(sens, line string, k int, read []store.Hash) ManifestResult {
		res := ManifestResult{ID: lineID(sens, line, k), Kind: "lcf", Reads: read}
		at := []resultAt{{sens, line, k}, {sens, line, 0}}
		if len(r.scenarioNums) == 0 {
			at = []resultAt{{sens, line, -1}}
		}
		for _, a := range at {
			if v, ok := r.keys[a]; ok {
				res.Key, res.Reused = v.key, v.reused
				break
			}
		}
		return res
	}
	for _, k := range nums {
		var uses []string
		for _, l := range lines {
			id := lineID("", l.Name, k)
			uses = append(uses, id)
			m.Results = append(m.Results, lcf("", l.Name, k, reads(scopeRun, lineScope("", l.Name))))
		}
		m.Results = append(m.Results, ManifestResult{ID: fmt.Sprintf("company/scenario/%d", k), Kind: "company", Reads: reads(scopeRun, companyScope("")), Uses: uses})
	}
	names := make([]string, 0, len(r.sensLines))
	for n := range r.sensLines {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		own := r.sensLines[n]
		common := []string{scopeRun, scopeSensitivities, sensitivityScope(n)}
		for _, k := range nums {
			var uses []string
			for _, l := range lines {
				if slices.Contains(own, l.Name) {
					id := lineID(n, l.Name, k)
					uses = append(uses, id)
					m.Results = append(m.Results, lcf(n, l.Name, k, reads(append(slices.Clone(common), lineScope(n, l.Name))...)))
				} else {
					uses = append(uses, lineID("", l.Name, k)) // the base run's result
				}
			}
			m.Results = append(m.Results, ManifestResult{ID: fmt.Sprintf("%scompany/scenario/%d", sensPrefix(n), k), Kind: "company",
				Reads: reads(append(slices.Clone(common), companyScope(n))...), Uses: uses})
		}
	}
	return m
}

func sensPrefix(sens string) string {
	if sens == "" {
		return ""
	}
	return sensitivityScope(sens) + "/"
}

// writeManifest writes run_manifest.yaml into dir, after run_inputs.csv
// (whose hashes it takes).
func writeManifest(dir string, r *runInputs, rec runRecord, lines []projection.Line, defaultScenario int) error {
	if r == nil || dir == "" {
		return nil
	}
	body, err := yaml.Marshal(r.buildManifest(rec, lines, defaultScenario))
	if err != nil {
		return err
	}
	f, err := createOutput(filepath.Join(dir, ManifestFile))
	if err != nil {
		return err
	}
	head := "# What each result of this run read, by input hash (run_inputs.csv lists the files).\n"
	if _, err := f.Write(append([]byte(head), body...)); err != nil {
		f.Abort()
		return err
	}
	return f.Close()
}

// ReadManifest reads the run_manifest.yaml in a run's output folder.
func ReadManifest(dir string) (*Manifest, error) {
	raw, err := yamlx.ReadYAML(filepath.Join(dir, ManifestFile))
	if err != nil {
		return nil, err
	}
	return ParseManifest(raw, filepath.Join(dir, ManifestFile))
}

// ParseManifest reads a manifest's bytes; path names it in errors.
func ParseManifest(raw []byte, path string) (*Manifest, error) {
	var m Manifest
	if _, err := yamlx.Parse(raw, path, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// Invalidated returns the ids of the results a change to the inputs with
// these hashes makes out of date: those that read one, and, transitively,
// those that use one of them, in the manifest's order.
func (m *Manifest) Invalidated(changed map[store.Hash]bool) []string {
	bad := map[string]bool{}
	for _, r := range m.Results {
		for _, h := range r.Reads {
			if changed[h] {
				bad[r.ID] = true
				break
			}
		}
	}
	for grew := true; grew; {
		grew = false
		for _, r := range m.Results {
			if bad[r.ID] {
				continue
			}
			for _, u := range r.Uses {
				if bad[u] {
					bad[r.ID], grew = true, true
					break
				}
			}
		}
	}
	var out []string
	for _, r := range m.Results {
		if bad[r.ID] {
			out = append(out, r.ID)
		}
	}
	return out
}

// Hashes are every hash the manifest names: its inputs' and its results'
// LCF keys (where recorded), sorted and distinct. The run graph's retention
// keeps them (rungraph.RetainPolicy.Protect), so a projection's cache is
// not swept from under it.
func (m *Manifest) Hashes() []store.Hash {
	var out []store.Hash
	for _, in := range m.Inputs {
		out = append(out, in.Hash)
	}
	for _, r := range m.Results {
		if r.Key != "" {
			out = append(out, store.Hash(r.Key))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
