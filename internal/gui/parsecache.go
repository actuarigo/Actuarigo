package gui

// The server's parse cache: what the handlers' loaders returned for the
// model's files, kept so that a page opened again over files that have not
// changed is not parsed again. Every page open re-read and re-parsed the
// model's YAML (the in-force summary loaded the line's basis twice, File
// formats every layout and the basis of each line using it, a document's
// page the extends chain of every line's assumptions); reading a file is
// cheap, parsing it is not.
//
// An entry is keyed by what was loaded (a kind and its arguments) and
// holds the SHA-256 of every file the load read. A lookup hashes those
// files again and returns the entry only when every hash is unchanged, so
// a save through the GUI, an edit made outside it, and a file deleted or
// renamed (it no longer reads) are all seen by the next request. A file's
// modification time is never used.
//
// The files a load read are the ones its loader reports: a basis'
// SourceFiles and InputFiles, a projection's SourceFiles and scenario
// files (the lists a run records in run_inputs.csv), or the one file a
// single-file parse read. TestParseCacheFilesAreTheFilesOpened checks the
// lists against the files the loaders open (yamlx.SetOpenHook).
//
// A loader reads a file before the cache hashes it, so a file written in
// between would pair old contents with the new hash. An entry is
// therefore only used once it is confirmed: a load ran between two equal
// hashes of each of its files. A parse of bytes the cache read and hashed
// itself is confirmed at once (the hash is of the bytes parsed); any other
// load is confirmed by the next lookup, which hashes the files before it
// loads again and after. A load that fails is never kept: its error is the
// loader's own, every time.
//
// The values are shared by the requests and are never written to: each
// accessor says how (a copy, or the callers named, which only read).
//
// The cache is the server's own (Server.parsed): two servers in a process
// share nothing. It holds at most parseCacheEntries entries and
// parseCacheBytes bytes of the files they were parsed from, dropping the
// least recently used; a load whose files are larger is not kept.

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"maps"
	"slices"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The cache's bounds: entries, and bytes of the files the entries were
// parsed from. A parsed basis holds 6 to 13 times its files' size (the
// test tree's 123 bases: 4.7 MB of files, 26 MB held), so the cache holds
// a few hundred MB at most; the test tree's model holds about 2 MB.
const (
	parseCacheEntries = 512
	parseCacheBytes   = 32 << 20
)

// cacheKey is what was loaded: the kind of load, the file, and what else
// the load depends on beyond the files it reads.
type cacheKey struct{ kind, path, extra string }

// fileHash is a file's contents, as the cache compares them.
type fileHash struct {
	path string
	size int64
	sum  [sha256.Size]byte
}

// hashBytes is the hash of a file's bytes, read already.
func hashBytes(path string, raw []byte) fileHash {
	return fileHash{path: path, size: int64(len(raw)), sum: sha256.Sum256(raw)}
}

// hashFile hashes a file on the local disk, where the loaders read it.
func hashFile(path string) (fileHash, error) {
	f, err := disk.Open(path)
	if err != nil {
		return fileHash{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return fileHash{}, err
	}
	out := fileHash{path: path, size: n}
	h.Sum(out.sum[:0])
	return out, nil
}

// cacheEntry is one load's value and the files it read.
type cacheEntry struct {
	key       cacheKey
	value     any
	files     []fileHash
	confirmed bool   // the load ran between two equal hashes of each file
	bytes     int64  // the files' sizes
	stamp     string // a hash of files, which a load depending on this one keys on
	elem      *list.Element
}

// loaded is what a cached load returns: its value, the files it read, and
// the hashes of the bytes it parsed that the cache read itself (exact).
type loaded struct {
	value any
	files []string
	exact []fileHash
}

// parseCache is the server's cache of loads (the comment at the top of the
// file). The zero value is ready to use; a nil cache keeps nothing.
type parseCache struct {
	mu    sync.Mutex
	at    map[cacheKey]*cacheEntry
	order list.List // the entries, the most recently used first
	bytes int64
	loads int // the loads run, for the tests
}

// get returns key's value: the cached one when it is confirmed and each of
// its files hashes as it did, else load's (kept when it succeeds). known
// are hashes of files as they are now, which the caller has read. stamp
// names the files' contents the value was loaded from, for a load that
// depends on this one (in its key's extra): "" when the value is not one
// the cache has confirmed.
func (c *parseCache) get(key cacheKey, known []fileHash, load func() (loaded, error)) (value any, stamp string, err error) {
	if c == nil {
		l, err := load()
		return l.value, "", err
	}
	now := func(path string) (fileHash, error) {
		for _, h := range known {
			if h.path == path {
				return h, nil
			}
		}
		return hashFile(path)
	}
	c.mu.Lock()
	e := c.at[key]
	c.mu.Unlock()
	var before map[string]fileHash
	if e != nil {
		before = make(map[string]fileHash, len(e.files))
		same := true
		for _, f := range e.files {
			h, err := now(f.path)
			if err != nil {
				same = false
				continue
			}
			before[f.path] = h
			same = same && h == f
		}
		if same && e.confirmed {
			c.use(e)
			return e.value, e.stamp, nil
		}
	}
	l, err := load()
	c.mu.Lock()
	c.loads++
	c.mu.Unlock()
	if err != nil {
		c.drop(key)
		return l.value, "", err
	}
	ne := &cacheEntry{key: key, value: l.value, confirmed: true}
	seen := map[string]bool{}
	for _, h := range l.exact {
		if !seen[h.path] {
			seen[h.path] = true
			ne.files = append(ne.files, h)
		}
	}
	for _, p := range l.files {
		if seen[p] {
			continue
		}
		seen[p] = true
		h, err := hashFile(p)
		if err != nil { // a file it read no longer reads: keep nothing
			c.drop(key)
			return l.value, "", nil
		}
		if b, ok := before[p]; !ok || b != h {
			ne.confirmed = false
		}
		ne.files = append(ne.files, h)
	}
	if len(ne.files) == 0 {
		return l.value, "", nil
	}
	sum := sha256.New()
	for _, f := range ne.files {
		ne.bytes += f.size
		io.WriteString(sum, f.path)
		sum.Write([]byte{0})
		sum.Write(f.sum[:])
	}
	ne.stamp = hex.EncodeToString(sum.Sum(nil))
	c.put(ne)
	if !ne.confirmed {
		return l.value, "", nil
	}
	return l.value, ne.stamp, nil
}

// use marks e the most recently used.
func (c *parseCache) use(e *cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at[e.key] == e {
		c.order.MoveToFront(e.elem)
	}
}

// drop removes key's entry.
func (c *parseCache) drop(key cacheKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.at[key]; e != nil {
		c.remove(e)
	}
}

// remove removes e; c.mu is held.
func (c *parseCache) remove(e *cacheEntry) {
	c.order.Remove(e.elem)
	delete(c.at, e.key)
	c.bytes -= e.bytes
}

// put keeps e in place of its key's entry, and drops the least recently
// used past the bounds. An entry larger than the bound is not kept.
func (c *parseCache) put(e *cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.at[e.key]; old != nil {
		c.remove(old)
	}
	if e.bytes > parseCacheBytes {
		return
	}
	if c.at == nil {
		c.at = map[cacheKey]*cacheEntry{}
	}
	e.elem = c.order.PushFront(e)
	c.at[e.key] = e
	c.bytes += e.bytes
	for len(c.at) > parseCacheEntries || c.bytes > parseCacheBytes {
		c.remove(c.order.Back().Value.(*cacheEntry))
	}
}

// ---- the loads ---------------------------------------------------------------

// settings is projection.LoadSettings(path), and the stamp of the files it
// read ("" when the cache has not confirmed them). The Settings are a copy;
// what they point to (the scenario files' contents) is shared, and only
// read: by the bases loaded with them (runBasis) and lineSummary.
func (c *parseCache) settings(path string) (projection.Settings, string, error) {
	v, stamp, err := c.get(cacheKey{kind: "settings", path: path}, nil, func() (loaded, error) {
		s, err := projection.LoadSettings(path)
		if err != nil {
			return loaded{value: s}, err
		}
		return loaded{value: s, files: settingsFiles(s)}, nil
	})
	s, _ := v.(projection.Settings)
	return s, stamp, err
}

// settingsWithoutIndex is projection.LoadSettingsWithoutIndex(path): the
// model's settings as a valuation reads them, its own index scenarios
// neither read nor checked (reportingOn: which valuations the model
// lists). The Settings are a copy, shared as settings' are.
func (c *parseCache) settingsWithoutIndex(path string) (projection.Settings, error) {
	v, _, err := c.get(cacheKey{kind: "settings without index", path: path}, nil, func() (loaded, error) {
		s, err := projection.LoadSettingsWithoutIndex(path)
		if err != nil {
			return loaded{}, err
		}
		return loaded{value: *s, files: settingsFiles(*s)}, nil
	})
	s, _ := v.(projection.Settings)
	return s, err
}

// settingsFiles are the files projection.LoadSettings read for s: the
// projection's chain and its scenario files (as a run records them).
func settingsFiles(s projection.Settings) []string {
	files := slices.Clone(s.SourceFiles)
	if r := s.InterestRates; r != nil {
		files = append(files, r.LayoutFile, r.DataFile)
	}
	if l := s.IndexLevels; l != nil {
		files = append(files, l.LayoutFile, l.DataFile)
	}
	return files
}

// basisWith is assumptions.LoadBasisWith(path, opts), kept under extra,
// which names everything in opts the basis depends on ("" for none, the
// basis assumptions.LoadBasis loads). The basis is shared, and only read:
// by checkDoc, lineSummary (and the rows it resolves) and basisUses.
func (c *parseCache) basisWith(path, extra string, opts assumptions.LoadOptions) (*assumptions.Basis, error) {
	v, _, err := c.get(cacheKey{kind: "basis", path: path, extra: extra}, nil, func() (loaded, error) {
		b, err := assumptions.LoadBasisWith(path, opts)
		if err != nil {
			return loaded{value: b}, err
		}
		return loaded{value: b, files: basisFiles(b)}, nil
	})
	b, _ := v.(*assumptions.Basis)
	return b, err
}

// basisFiles are the files assumptions.LoadBasisWith read for b: its chain,
// then its tables and scenario files (as a run records them).
func basisFiles(b *assumptions.Basis) []string {
	files := slices.Clone(b.SourceFiles)
	for _, f := range b.InputFiles {
		files = append(files, f.Path)
	}
	return files
}

// runBasis loads a line's basis as the run does: with the projection's
// scenarios when the projection at proj names them (its settings load and
// have a scenarios: block), else with none.
func (c *parseCache) runBasis(proj, path string) (*assumptions.Basis, error) {
	set, stamp, err := c.settings(proj)
	if err != nil || !set.HasScenarios() {
		return c.basisWith(path, "", assumptions.LoadOptions{})
	}
	opts := assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels}
	if stamp == "" { // the projection's files are not confirmed: nothing to key the basis on
		return assumptions.LoadBasisWith(path, opts)
	}
	return c.basisWith(path, "projection "+proj+" "+stamp, opts)
}

// layout is projection.LoadInforceLayout(path). The layout is shared, and
// only read: by describeLayout, layoutFields, layouts and summaryFor (with
// lineSummary and needsOf). summarize, which adds leave-outs to its
// layout, loads its own.
func (c *parseCache) layout(path string) (*projection.InforceLayout, error) {
	if c == nil || path == projection.BuiltinStandardLayout {
		return projection.LoadInforceLayout(path)
	}
	raw, err := disk.Read(path)
	if err != nil {
		return projection.LoadInforceLayout(path) // its error, as the loader gives it
	}
	h := hashBytes(path, raw)
	v, _, err := c.get(cacheKey{kind: "layout", path: path}, []fileHash{h}, func() (loaded, error) {
		l, err := projection.ParseInforceLayout(raw, path)
		return loaded{value: l, exact: []fileHash{h}}, err
	})
	l, _ := v.(*projection.InforceLayout)
	return l, err
}

// sensitivities is runner.LoadSensitivities(path), which reads that one
// file. The list is shared, and only read: by stressUses.
func (c *parseCache) sensitivities(path string) ([]runner.Sensitivity, error) {
	v, _, err := c.get(cacheKey{kind: "sensitivities", path: path}, nil, func() (loaded, error) {
		list, err := runner.LoadSensitivities(path)
		return loaded{value: list, files: []string{path}}, err
	})
	list, _ := v.([]runner.Sensitivity)
	return list, err
}

// projectionLines is projectionLines(path), a copy.
func (c *parseCache) projectionLines(path string) ([]lineForm, error) {
	if c == nil {
		return projectionLines(path)
	}
	raw, err := disk.Read(path)
	if err != nil {
		return nil, err
	}
	h := hashBytes(path, raw)
	v, _, err := c.get(cacheKey{kind: "lines", path: path}, []fileHash{h}, func() (loaded, error) {
		lines, err := linesOf(raw)
		return loaded{value: lines, exact: []fileHash{h}}, err
	})
	lines, _ := v.([]lineForm)
	return cloneLines(lines), err
}

// cloneLines is a deep copy of lines.
func cloneLines(lines []lineForm) []lineForm {
	if lines == nil {
		return nil
	}
	out := slices.Clone(lines)
	for i := range out {
		out[i].Reinsurance = cloneYAML(lines[i].Reinsurance)
		if lines[i].KeepRecords != nil {
			out[i].KeepRecords = make([]map[string]any, len(lines[i].KeepRecords))
			for j, m := range lines[i].KeepRecords {
				out[i].KeepRecords[j], _ = cloneYAML(m).(map[string]any)
			}
		}
	}
	return out
}

// cloneYAML is a deep copy of a decoded YAML value: maps and lists of
// scalars, maps and lists.
func cloneYAML(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if x == nil {
			return x
		}
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = cloneYAML(e)
		}
		return out
	case map[any]any:
		if x == nil {
			return x
		}
		out := make(map[any]any, len(x))
		for k, e := range x {
			out[k] = cloneYAML(e)
		}
		return out
	case []any:
		if x == nil {
			return x
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneYAML(e)
		}
		return out
	case map[string]string:
		return maps.Clone(x)
	case []string:
		return slices.Clone(x)
	}
	return v
}

// chainStep is one file of an extends chain (extendsChain): the base it
// names, or stop when the chain ends at it.
type chainStep struct {
	base string
	stop bool
}

// extendsOf is extendsChain's step at the file abs: its YAML, then
// yamlx.Extends.
func (c *parseCache) extendsOf(abs string) chainStep {
	v, _, _ := c.get(cacheKey{kind: "extends", path: abs}, nil, func() (loaded, error) {
		// The file's own bytes: a later call checks the file on disk.
		raw, err := yamlx.ReadYAMLBytes(abs)
		if err != nil {
			return loaded{value: chainStep{stop: true}}, nil
		}
		exact := []fileHash{hashBytes(abs, raw)}
		doc, err := yamlx.ParseText(raw, abs)
		if err != nil {
			return loaded{value: chainStep{stop: true}, exact: exact}, nil
		}
		base, err := yamlx.Extends(doc)
		if err != nil || base == "" {
			return loaded{value: chainStep{stop: true}, exact: exact}, nil
		}
		return loaded{value: chainStep{base: base}, exact: exact}, nil
	})
	step, _ := v.(chainStep)
	return step
}

// topFacts are what is read of a YAML file's top level (yamlTop): the
// extends it names, when a string, and whether it has lines_of_business
// (modelOf), and its scenario set kind (setKind).
type topFacts struct {
	extends  string
	hasLines bool
	set      string
}

// top is topFacts of the file at path, read through files.
func (c *parseCache) top(files Files, path string) topFacts {
	read := func(raw []byte) topFacts {
		m := yamlTopOf(raw)
		ext, _ := m[yamlx.ExtendsKey].(string)
		_, has := m["lines_of_business"]
		return topFacts{extends: ext, hasLines: has, set: setKind(m)}
	}
	raw, err := files.Read(path)
	if err != nil {
		return topFacts{}
	}
	if c == nil {
		return read(raw)
	}
	h := hashBytes(path, raw)
	v, _, _ := c.get(cacheKey{kind: "top", path: path}, []fileHash{h}, func() (loaded, error) {
		return loaded{value: read(raw), exact: []fileHash{h}}, nil
	})
	t, _ := v.(topFacts)
	return t
}

// runProjection is the projection a run file names, as written
// (runner.LoadRunFile(path).Projection). The run file reads no other file:
// it cannot extend another (yamlx.Load).
func (c *parseCache) runProjection(path string) (string, error) {
	v, _, err := c.get(cacheKey{kind: "run", path: path}, nil, func() (loaded, error) {
		rf, err := runner.LoadRunFile(path)
		return loaded{value: rf.Projection, files: []string{path}}, err
	})
	p, _ := v.(string)
	return p, err
}
