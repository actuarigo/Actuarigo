package gui

// Freshness (SPEC_H2): whether a projection's last results still match its
// inputs. A finished run lists every file it read in its output folder's
// run_inputs.csv (internal/runner runinputs.go): the program, then role,
// file, size, modification time and SHA-256 (a note row gives no size: a
// role and its text, such as the earned rate's passes, and a hash when it
// names one, such as lcf_reused's key). Home compares each with the
// file on disk: size and time equal is unchanged; either moved, the file is
// hashed and its SHA-256 compared, so a file saved without a change keeps a
// projection up to date. Hashes are kept in memory by (path, size, time):
// a file is hashed once per change, never again on every draw.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The freshness states, in the order they are decided.
const (
	freshNotRun    = "not_run"
	freshFailed    = "failed"
	freshUntracked = "untracked"
	freshOutOfDate = "out_of_date"
	freshUpToDate  = "up_to_date"
)

// maxChanges is how many changes a projection's freshness lists; More
// counts the rest.
const maxChanges = 10

// runInputsFile is the file a finished run lists its inputs in.
const runInputsFile = "run_inputs.csv"

// freshChange is one input a projection's last run read that has changed
// since: File relative to the model's folder when it is under it.
type freshChange struct {
	File string `json:"file"`
	Role string `json:"role"`
	How  string `json:"how"` // changed or removed
}

// freshness is whether a projection's last results match its inputs.
type freshness struct {
	State string `json:"state"`
	// Updated is set when the run was made by another build of Actuarigo
	// (another version, or another commit: the whole stamp differs).
	Updated bool          `json:"updated,omitempty"`
	Changes []freshChange `json:"changes"`
	More    int           `json:"more"` // changes beyond Changes
	// First is the first change in words ("lapse.csv removed",
	// "Actuarigo was updated"); Title lists them all, one a line, or why
	// the run is untracked or failed.
	First string `json:"first,omitempty"`
	// Results names which results the changes make out of date, when the
	// run has a manifest ("1 of 2 lines and the company statements").
	Results string `json:"results,omitempty"`
	Title string `json:"title,omitempty"`
}

// hashCache keeps the files' SHA-256 by path, valid while their size and
// modification time are the ones hashed.
type hashCache struct {
	mu     sync.Mutex
	at     map[string]hashed
	hashes int // how many files were hashed, for the tests
}

type hashed struct {
	size int64
	mod  time.Time
	sha  string
}

// sum is the file's SHA-256, hashed only when the cache has none for its
// size and modification time.
func (c *hashCache) sum(files Files, path string, fi fs.FileInfo) (string, error) {
	c.mu.Lock()
	h, ok := c.at[path]
	c.mu.Unlock()
	if ok && h.size == fi.Size() && h.mod.Equal(fi.ModTime()) {
		return h.sha, nil
	}
	f, err := files.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	w := sha256.New()
	if _, err := io.Copy(w, f); err != nil {
		return "", err
	}
	sha := hex.EncodeToString(w.Sum(nil))
	c.mu.Lock()
	if c.at == nil {
		c.at = map[string]hashed{}
	}
	c.at[path] = hashed{size: fi.Size(), mod: fi.ModTime(), sha: sha}
	c.hashes++
	c.mu.Unlock()
	return sha, nil
}

// runInput is one file row of run_inputs.csv, with the time its run
// started (zero when the file does not say).
type runInput struct {
	role, path, modified, sha string
	size                      int64
	runStart                  time.Time
}

// runHead is what run_inputs.csv records about the run itself: the
// program that ran (the build's stamp, buildstamp; "actuarigo <version>"
// before CL2a) and when it started and finished (RFC 3339, UTC; "" before
// CL2a).
type runHead struct {
	program, started, finished string
}

// readRunInputs reads a run folder's run_inputs.csv: the run's head and
// the files it read, in order.
func readRunInputs(files Files, path string) (head runHead, inputs []runInput, err error) {
	f, err := files.Open(path)
	if err != nil {
		return runHead{}, nil, err
	}
	defer f.Close()
	r := yamlx.NewCSVReader(f)
	rows, err := r.ReadAll()
	if err != nil {
		return runHead{}, nil, err
	}
	if len(rows) < 2 || strings.Join(rows[0], ",") != "role,file,size_bytes,modified,sha256" {
		return runHead{}, nil, errors.New("not a list of a run's inputs")
	}
	if rows[1][0] != "program" {
		return runHead{}, nil, errors.New("no program row")
	}
	head.program = rows[1][1]
	for i, row := range rows[2:] {
		switch {
		case row[0] == "started" && row[2] == "":
			head.started = row[1]
			continue
		case row[0] == "finished" && row[2] == "":
			head.finished = row[1]
			continue
		}
		if row[2] == "" && row[0] != "" {
			// A note on how the run went, not a file: no size, and a hash
			// only when it names one (the asset pool's earned rate's
			// passes; lcf_reused, a line from the result store, with its
			// key's hash).
			continue
		}
		size, err := strconv.ParseInt(row[2], 10, 64)
		if err != nil || size < 0 || row[0] == "" || row[1] == "" || len(row[4]) != sha256.Size*2 {
			return runHead{}, nil, fmt.Errorf("row %d does not read", i+3)
		}
		inputs = append(inputs, runInput{role: row[0], path: row[1], size: size, modified: row[3], sha: row[4]})
	}
	if at, err := time.Parse(time.RFC3339, head.started); err == nil {
		for i := range inputs {
			inputs[i].runStart = at
		}
	}
	return head, inputs, nil
}

// freshnessOf is a projection's freshness from its last run (nil: never
// run): model is the model's folder, version the build's.
func (s *Server) freshnessOf(files Files, last *runFolder, model, version string) freshness {
	fr := freshness{Changes: []freshChange{}}
	switch {
	case last == nil:
		fr.State = freshNotRun
		return fr
	case last.Incomplete != "":
		fr.State, fr.Title = freshFailed, last.Incomplete
		return fr
	}
	head, inputs, err := readRunInputs(files, filepath.Join(last.Dir, runInputsFile))
	if err != nil {
		fr.State = freshUntracked
		if errors.Is(err, fs.ErrNotExist) {
			fr.Title = "This run was made before Actuarigo recorded the files a run reads."
		} else {
			fr.Title = runInputsFile + ": " + uiErr(err)
		}
		return fr
	}
	// The whole stamp (CL2a): a run made by another commit of the same
	// version number is out of date, as a run made by another version.
	var words []string
	if head.program != buildstamp.Stamp(version) {
		fr.Updated = true
		words = append(words, "Actuarigo was updated")
	}
	n := 0
	changedHashes := map[store.Hash]bool{}
	for _, in := range inputs {
		how := s.changed(files, in)
		if how == "" {
			continue
		}
		changedHashes[store.Hash(in.sha)] = true
		n++
		file := in.path
		if rel, err := filepath.Rel(model, in.path); err == nil && model != "" && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			file = filepath.ToSlash(rel)
		}
		if n > maxChanges {
			fr.More++
			continue
		}
		fr.Changes = append(fr.Changes, freshChange{File: file, Role: in.role, How: how})
		words = append(words, file+" "+how)
	}
	if len(words) == 0 {
		fr.State = freshUpToDate
		return fr
	}
	fr.State, fr.First = freshOutOfDate, words[0]
	fr.Results = affectedResults(files, last.Dir, changedHashes)
	if fr.Results != "" {
		words = append(words, "Out of date: "+fr.Results)
	}
	if fr.More > 0 {
		words = append(words, fmt.Sprintf("and %d more", fr.More))
	}
	fr.Title = strings.Join(words, "\n")
	return fr
}

// changed is how a file a run read has changed since: "" unchanged,
// "removed", or "changed" (its size or time moved and its contents differ,
// or it cannot be read).
func (s *Server) changed(files Files, in runInput) string {
	fi, err := files.Stat(in.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "removed"
	}
	if err != nil || fi.IsDir() {
		return "changed"
	}
	// Size and time equal is unchanged, for a file last written before the
	// run started: one written since, within the same second as the time
	// recorded, can have been edited while the run read it, so it is
	// hashed (the run recorded each assumptions file's hash as it read it).
	if fi.Size() == in.size && fi.ModTime().UTC().Format(time.RFC3339) == in.modified &&
		(in.runStart.IsZero() || fi.ModTime().Truncate(time.Second).Before(in.runStart)) {
		return ""
	}
	sha, err := s.hashes.sum(files, in.path, fi)
	if err != nil || sha != in.sha && !s.sameModel(files, in.path, sha, in.sha) {
		return "changed"
	}
	return ""
}

// affectedResults names, from the run's manifest (run_manifest.yaml), the
// results the changed inputs make out of date: "2 of 9 lines and the
// company statements". "" when the run has no manifest or nothing in it
// read a changed file.
func affectedResults(files Files, dir string, changed map[store.Hash]bool) string {
	m := readRunManifest(files, dir)
	if m == nil {
		return ""
	}
	lines, bad := map[string]bool{}, map[string]bool{}
	sens, company := map[string]bool{}, false
	for _, r := range m.Results {
		if name, ok := baseLine(r.ID); ok {
			lines[name] = true
		}
	}
	for _, id := range m.Invalidated(changed) {
		switch {
		case strings.HasPrefix(id, "company/"):
			company = true
		case strings.HasPrefix(id, "sensitivity/"):
			if parts := strings.SplitN(id, "/", 3); len(parts) > 2 {
				sens[parts[1]] = true
			}
		default:
			if name, ok := baseLine(id); ok {
				bad[name] = true
			}
		}
	}
	var parts []string
	if len(bad) > 0 {
		word := "lines"
		if len(lines) == 1 {
			word = "line"
		}
		parts = append(parts, fmt.Sprintf("%d of %d %s", len(bad), len(lines), word))
	}
	if company {
		parts = append(parts, "the company statements")
	}
	if len(sens) > 0 {
		word := "sensitivities"
		if len(sens) == 1 {
			word = "sensitivity"
		}
		parts = append(parts, fmt.Sprintf("%d %s", len(sens), word))
	}
	return strings.Join(parts, " and ")
}

// readRunManifest is a run folder's manifest (run_manifest.yaml), nil
// when it has none or it does not read.
func readRunManifest(files Files, dir string) *runner.Manifest {
	f, err := files.Open(filepath.Join(dir, runner.ManifestFile))
	if err != nil {
		return nil
	}
	raw, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		return nil
	}
	m, err := runner.ParseManifest(raw, runner.ManifestFile)
	if err != nil {
		return nil
	}
	return m
}

// baseLine is the line a base-run line result's id names
// ("line/<name>/scenario/<k>").
func baseLine(id string) (string, bool) {
	rest, ok := strings.CutPrefix(id, "line/")
	if !ok {
		return "", false
	}
	name, _, ok := strings.Cut(rest, "/scenario/")
	return name, ok
}
