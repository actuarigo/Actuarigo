package gui

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// cacheModel is a copy of the test tree and its run_scenarios model: a
// projection with a scenarios: block, its FDA, FIA and IUL lines, their
// layouts and bases (which read tables and scenario files).
func cacheModel(t *testing.T) (td, proj string) {
	t.Helper()
	td = copyTree(t)
	return td, filepath.Join(td, "run_scenarios", "projection.yaml")
}

// rewrite replaces old with new (the same length) in the file at path and
// sets its modification time back, so that only its contents tell.
func rewrite(t *testing.T, path, old, new string) {
	t.Helper()
	if len(old) != len(new) {
		t.Fatalf("%q and %q differ in length", old, new)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(old)) {
		t.Fatalf("%s has no %q", path, old)
	}
	if err := os.WriteFile(path, bytes.Replace(raw, []byte(old), []byte(new), 1), fi.Mode()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(path); after.Size() != fi.Size() || !after.ModTime().Equal(fi.ModTime()) {
		t.Fatalf("%s: size or time changed", path)
	}
}

// loads is how many loads the cache has run.
func (c *parseCache) loadCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loads
}

// A hit is what a fresh load returns, and loads nothing: a layout (its
// bytes parsed are the bytes hashed) from the first lookup on, a basis and
// a projection (read by their loaders) once a second load has confirmed
// them.
func TestParseCacheHitIsAFreshLoad(t *testing.T) {
	td, proj := cacheModel(t)
	var c parseCache
	layout := filepath.Join(td, "inforce", "actuarigo_fia.yaml")
	want, err := projection.LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		got, err := c.layout(layout)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("lookup %d: %v, %+v, want %+v", i, err, got, want)
		}
	}
	if n := c.loadCount(); n != 1 {
		t.Errorf("the layout loaded %d times, want 1", n)
	}

	basis := filepath.Join(td, "run_scenarios", "fia.yaml")
	fresh := func() *assumptions.Basis {
		set, err := projection.LoadSettings(proj)
		if err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasisWith(basis, assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels, ScenarioFromProjection: true})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	wantB := fresh()
	before := c.loadCount()
	for i := range 4 {
		got, err := c.runBasis(proj, basis)
		if err != nil || !reflect.DeepEqual(got, wantB) {
			t.Fatalf("lookup %d: %v (the basis is not a fresh load's)", i, err)
		}
	}
	// settings: loaded, confirmed; the basis: (not keyed until the
	// settings are confirmed) loaded, confirmed. Then hits only.
	loadsAfter4 := c.loadCount() - before
	for range 3 {
		c.runBasis(proj, basis)
	}
	if n := c.loadCount() - before; n != loadsAfter4 {
		t.Errorf("%d loads after the cache was warm, want none", n-loadsAfter4)
	}
	if loadsAfter4 > 5 {
		t.Errorf("%d loads to warm the cache, want at most 5", loadsAfter4)
	}
	plain := filepath.Join(td, "bonus_wl.yaml")
	fb, err := assumptions.LoadBasis(plain)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if b, err := c.basisWith(plain, "", assumptions.LoadOptions{}); err != nil || !reflect.DeepEqual(b, fb) {
			t.Fatalf("%v: the basis is not LoadBasis's", err)
		}
	}
}

// A file changed to the same size and modification time is read again: a
// layout, a basis' own file, a table it reads, and the base it extends.
func TestParseCacheSeesChangedContents(t *testing.T) {
	td, proj := cacheModel(t)
	var c parseCache
	layout := filepath.Join(td, "inforce", "actuarigo_fia.yaml")
	for range 2 {
		c.layout(layout)
	}
	raw, _ := os.ReadFile(layout)
	old := string(raw[bytes.Index(raw, []byte("name:")):][:12])
	rewrite(t, layout, old, "name: XXXXXX"[:len(old)])
	got, err := c.layout(layout)
	want, werr := projection.LoadInforceLayout(layout)
	if err != nil || werr != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("after the change: %v %v, the layout is not a fresh load's", err, werr)
	}

	basis := filepath.Join(td, "run_scenarios", "fia.yaml")
	check := func(what string) {
		t.Helper()
		var got *assumptions.Basis
		for range 4 { // past any confirmation
			got, _ = c.runBasis(proj, basis)
		}
		set, _ := projection.LoadSettings(proj)
		want, err := assumptions.LoadBasisWith(basis, assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels, ScenarioFromProjection: true})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("after %s: the basis is not a fresh load's", what)
		}
	}
	check("nothing")
	rewrite(t, basis, "SP500_CAP ", "SP500_CAX ")
	check("the basis' own file")
	set, _ := projection.LoadSettings(proj)
	rewrite(t, set.SourceFiles[0], "horizon_years: 30", "horizon_years: 29")
	check("the projection")
	b, _ := c.runBasis(proj, basis)
	var table string
	for _, f := range b.InputFiles {
		if strings.HasSuffix(f.Path, "2012_iam_period_anb.csv") {
			table = f.Path
		}
	}
	if table == "" {
		t.Fatalf("no mortality table in %v", b.InputFiles)
	}
	tr, _ := os.ReadFile(table)
	line := strings.SplitN(string(tr), "\n", 3)[1]
	rewrite(t, table, line, strings.Replace(line, "0.00", "0.01", 1))
	check("a table")

	// A file extending another: a change to the base is seen.
	child := filepath.Join(td, "bonus_wl.yaml")
	cb, err := assumptions.LoadBasis(child)
	if err != nil || len(cb.SourceFiles) < 2 {
		t.Fatalf("%v: %v", err, cb.SourceFiles)
	}
	for range 3 {
		c.basisWith(child, "", assumptions.LoadOptions{})
	}
	base := cb.SourceFiles[1]
	braw, _ := os.ReadFile(base)
	m := bytes.Index(braw, []byte("discount_rate: 0."))
	if m < 0 {
		t.Fatalf("%s has no discount_rate", base)
	}
	d := string(braw[m : m+len("discount_rate: 0.0")])
	rewrite(t, base, d, d[:len(d)-1]+"9")
	gb, err := c.basisWith(child, "", assumptions.LoadOptions{})
	fb, ferr := assumptions.LoadBasis(child)
	if (err == nil) != (ferr == nil) || err == nil && !reflect.DeepEqual(gb, fb) {
		t.Errorf("after the base changed: %v / %v, not a fresh load's", err, ferr)
	}
}

// A deleted or renamed file gives the loader's own error, and the entry
// goes; the file back gives its value again.
func TestParseCacheDeletedFile(t *testing.T) {
	td, proj := cacheModel(t)
	var c parseCache
	basis := filepath.Join(td, "run_scenarios", "fia.yaml")
	layout := filepath.Join(td, "inforce", "actuarigo_fia.yaml")
	for range 4 {
		c.runBasis(proj, basis)
		c.layout(layout)
		c.projectionLines(proj)
	}
	for _, p := range []string{basis, layout, proj} {
		if err := os.Rename(p, p+".moved"); err != nil {
			t.Fatal(err)
		}
	}
	_, err := c.runBasis(proj, basis)
	_, want := assumptions.LoadBasis(basis)
	if err == nil || err.Error() != want.Error() {
		t.Errorf("basis: %v, want %v", err, want)
	}
	_, err = c.layout(layout)
	_, want = projection.LoadInforceLayout(layout)
	if err == nil || err.Error() != want.Error() {
		t.Errorf("layout: %v, want %v", err, want)
	}
	_, err = c.projectionLines(proj)
	_, want = projectionLines(proj)
	if err == nil || err.Error() != want.Error() {
		t.Errorf("lines: %v, want %v", err, want)
	}
	// A table the basis reads, gone.
	plain := filepath.Join(td, "bonus_wl.yaml")
	b, err := assumptions.LoadBasis(plain)
	if err != nil || len(b.InputFiles) == 0 {
		t.Fatalf("%v %v", err, b)
	}
	table := b.InputFiles[0].Path
	for range 3 {
		c.basisWith(plain, "", assumptions.LoadOptions{})
	}
	os.Remove(table)
	_, err = c.basisWith(plain, "", assumptions.LoadOptions{})
	_, want = assumptions.LoadBasis(plain)
	if err == nil || want == nil || err.Error() != want.Error() {
		t.Errorf("table gone: %v, want %v", err, want)
	}
}

// A load whose file changes between the loader's read and the cache's
// hash is not served: the next lookup loads again.
func TestParseCacheUnconfirmedNotServed(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.yaml")
	os.WriteFile(p, []byte("a: 1\n"), 0o644)
	var c parseCache
	key := cacheKey{kind: "test", path: p}
	read := func() (loaded, error) {
		raw, err := os.ReadFile(p)
		return loaded{value: string(raw), files: []string{p}}, err
	}
	v, _, _ := c.get(key, nil, func() (loaded, error) {
		l, err := read()
		os.WriteFile(p, []byte("a: 2\n"), 0o644) // written after the read
		return l, err
	})
	if v != "a: 1\n" {
		t.Fatalf("first: %q", v)
	}
	v, _, _ = c.get(key, nil, read)
	if v != "a: 2\n" {
		t.Errorf("second: %q, want the file as written", v)
	}
	v, _, _ = c.get(key, nil, func() (loaded, error) { t.Error("loaded again"); return read() })
	if v != "a: 2\n" {
		t.Errorf("third: %q", v)
	}
}

// A failed load is not kept: its error comes from the loader every time.
func TestParseCacheErrorsNotKept(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "layout.yaml")
	os.WriteFile(p, []byte("name: x\nfile_type: nonsense\n"), 0o644)
	var c parseCache
	_, err1 := c.layout(p)
	_, err2 := c.layout(p)
	_, want := projection.LoadInforceLayout(p)
	if err1 == nil || err2 == nil || err1.Error() != want.Error() || err2.Error() != want.Error() {
		t.Errorf("%v / %v, want %v", err1, err2, want)
	}
	if n := c.loadCount(); n != 2 || len(c.at) != 0 {
		t.Errorf("%d loads, %d entries: want 2 and none", n, len(c.at))
	}
}

// What a caller gets cannot change what the cache holds: the lines are a
// copy; the bases and layouts, shared, are only read by the handlers that
// take them (after the handlers ran, each is still a fresh load's).
func TestParseCacheValuesNotChanged(t *testing.T) {
	td, proj := cacheModel(t)
	var c parseCache
	lines, err := c.projectionLines(proj)
	if err != nil || len(lines) == 0 {
		t.Fatal(err)
	}
	want, _ := projectionLines(proj)
	lines[0].Name = "changed"
	lines[0].KeepRecords = append(lines[0].KeepRecords, map[string]any{"x": 1})
	lines[0].Reinsurance = []any{map[string]any{"file": "x"}}
	again, _ := c.projectionLines(proj)
	if !reflect.DeepEqual(again, want) {
		t.Errorf("the cached lines changed: %+v", again)
	}
	// A line with nested values: the copy is deep.
	nested := []lineForm{{Name: "a", Reinsurance: []any{map[string]any{"file": "t.yaml", "allowance_overrides": map[string]any{"x": []any{1.0}}}}, KeepRecords: []map[string]any{{"plan_code": []any{"A"}}}}}
	cp := cloneLines(nested)
	cp[0].Reinsurance.([]any)[0].(map[string]any)["allowance_overrides"].(map[string]any)["x"].([]any)[0] = 2.0
	cp[0].KeepRecords[0]["plan_code"].([]any)[0] = "B"
	if nested[0].Reinsurance.([]any)[0].(map[string]any)["allowance_overrides"].(map[string]any)["x"].([]any)[0] != 1.0 || nested[0].KeepRecords[0]["plan_code"].([]any)[0] != "A" {
		t.Error("cloneLines shares nested values")
	}

	s := &Server{prefs: prefs{RunFile: filepath.Join(td, "run_scenarios", "run.yaml")}}
	for range 3 {
		for _, line := range []string{"fda", "fia", "iul"} {
			s.summaryFor("", "", line)
		}
		s.layouts(httptest.NewRequest("GET", "/api/layouts", nil))
		s.layoutFields()
	}
	if len(s.parsed.at) == 0 {
		t.Fatal("nothing cached")
	}
	for k, e := range s.parsed.at {
		var fresh any
		switch k.kind {
		case "layout":
			fresh, _ = projection.LoadInforceLayout(k.path)
		case "basis":
			if !e.confirmed {
				continue
			}
			set, _ := projection.LoadSettings(proj)
			opts := assumptions.LoadOptions{}
			if k.extra != "" {
				opts = assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels, ScenarioFromProjection: true}
			}
			fresh, _ = assumptions.LoadBasisWith(k.path, opts)
		case "settings":
			fresh, _ = projection.LoadSettings(k.path)
		default:
			continue
		}
		if !reflect.DeepEqual(e.value, fresh) {
			t.Errorf("%s %s: the cached value is no longer a fresh load's", k.kind, k.path)
		}
	}
}

// The handlers' answers from a warm cache are a cold server's, before and
// after a change made outside the GUI and a save through it.
func TestParseCacheAnswersAsCold(t *testing.T) {
	td, _ := cacheModel(t)
	run := filepath.Join(td, "run_scenarios", "run.yaml")
	warm := &Server{prefs: prefs{RunFile: run}}
	answers := func(s *Server) string {
		var b strings.Builder
		for _, line := range []string{"fda", "fia", "iul"} {
			rec := httptest.NewRecorder()
			handle(s.inforceSummary)(rec, httptest.NewRequest("GET", "/api/inforce/summary?"+url.Values{"line": {line}}.Encode(), nil))
			b.WriteString(rec.Body.String())
		}
		rec := httptest.NewRecorder()
		handle(s.layouts)(rec, httptest.NewRequest("GET", "/api/layouts", nil))
		b.WriteString(rec.Body.String())
		basis := filepath.Join(td, "run_scenarios", "fia.yaml")
		rec = httptest.NewRecorder()
		handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+url.Values{"kind": {"liability"}, "path": {basis}, "product": {"fia"}}.Encode(), nil))
		b.WriteString(rec.Body.String())
		return b.String()
	}
	same := func(what string) string {
		t.Helper()
		var w string
		for range 3 {
			w = answers(warm)
		}
		if c := answers(&Server{prefs: prefs{RunFile: run}}); w != c {
			t.Errorf("%s: the warm server's answers are not a cold one's", what)
		}
		return w
	}
	first := same("unchanged")
	layout := filepath.Join(td, "inforce", "actuarigo_fia.yaml")
	raw, _ := os.ReadFile(layout)
	i := bytes.Index(raw, []byte("column: "))
	if i < 0 {
		t.Fatalf("%s: no column", layout)
	}
	col := string(raw[i : i+len("column: ")+3])
	rewrite(t, layout, col, col[:len(col)-3]+"ZZZ")
	second := same("the layout changed outside")
	if second == first {
		t.Error("the change made no difference to the answers: the test checks nothing")
	}
	basis := filepath.Join(td, "run_scenarios", "fia.yaml")
	rewrite(t, basis, "SP500_CAP ", "SP500_CAX ")
	if same("the basis changed outside") == second {
		t.Error("the basis change made no difference to the answers")
	}
	// A save through the GUI.
	braw, _ := os.ReadFile(basis)
	if err := warm.files().Write(basis, bytes.Replace(braw, []byte("SP500_PAR "), []byte("SP500_PAX "), 1)); err != nil {
		t.Fatal(err)
	}
	same("a save")
}

// The bounds: at most parseCacheEntries entries, the least recently used
// dropped first; at most parseCacheBytes bytes; an entry larger than that
// not kept.
func TestParseCacheBounds(t *testing.T) {
	dir := t.TempDir()
	var c parseCache
	n := parseCacheEntries + 10
	paths := make([]string, n)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("p%d.yaml", i))
		os.WriteFile(paths[i], []byte(fmt.Sprintf("n: %d\n", i)), 0o644)
	}
	for i, p := range paths {
		c.top(disk, p)
		if i == n-5 {
			c.top(disk, paths[0]) // used again: kept
		}
	}
	if len(c.at) != parseCacheEntries || c.order.Len() != parseCacheEntries {
		t.Fatalf("%d entries (%d in order), want %d", len(c.at), c.order.Len(), parseCacheEntries)
	}
	has := func(p string) bool { _, ok := c.at[cacheKey{kind: "top", path: p}]; return ok }
	if !has(paths[0]) || has(paths[1]) || !has(paths[n-1]) {
		t.Errorf("kept: first %v, second %v, last %v; want the recently used", has(paths[0]), has(paths[1]), has(paths[n-1]))
	}
	var sum int64
	for _, e := range c.at {
		sum += e.bytes
	}
	if sum != c.bytes {
		t.Errorf("bytes %d, the entries' %d", c.bytes, sum)
	}

	var b parseCache
	third := int64(parseCacheBytes / 3)
	for i := range 4 {
		b.put(&cacheEntry{key: cacheKey{kind: "x", path: fmt.Sprint(i)}, bytes: third, confirmed: true})
	}
	if len(b.at) != 3 || b.bytes != 3*third {
		t.Errorf("%d entries of %d bytes, want 3 of %d", len(b.at), b.bytes, 3*third)
	}
	b.put(&cacheEntry{key: cacheKey{kind: "x", path: "big"}, bytes: parseCacheBytes + 1})
	if _, ok := b.at[cacheKey{kind: "x", path: "big"}]; ok || b.bytes > parseCacheBytes {
		t.Error("an entry over the bound was kept")
	}
}

// Lookups from many requests at once, while a file is rewritten: each
// answer is one of the file's versions, and the last is the file's. Run
// with -race.
func TestParseCacheConcurrent(t *testing.T) {
	td, proj := cacheModel(t)
	s := &Server{}
	c := &s.parsed
	layout := filepath.Join(td, "inforce", "actuarigo_fia.yaml")
	basis := filepath.Join(td, "run_scenarios", "fia.yaml")
	raw, _ := os.ReadFile(layout)
	i := bytes.Index(raw, []byte("name: "))
	name := string(raw[i : i+len("name: ")+4])
	alt := bytes.Replace(raw, []byte(name), []byte(name[:len(name)-4]+"QQQQ"), 1)
	names := map[string]bool{}
	for _, r := range [][]byte{raw, alt} {
		l, err := projection.ParseInforceLayout(r, layout)
		if err != nil {
			t.Fatal(err)
		}
		names[l.Name] = true
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for k := 0; ; k++ {
			select {
			case <-stop:
				yamlx.WriteFileAtomic(layout, raw, 0o644)
				return
			default:
			}
			yamlx.WriteFileAtomic(layout, [][]byte{alt, raw}[k%2], 0o644)
			time.Sleep(time.Millisecond)
		}
	}()
	errs := make(chan error, 64)
	var readers sync.WaitGroup
	for g := range 8 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for range 30 {
				if l, err := c.layout(layout); err == nil && !names[l.Name] {
					errs <- fmt.Errorf("reader %d: layout %q", g, l.Name)
				}
				if b, err := c.runBasis(proj, basis); err != nil || b == nil {
					errs <- fmt.Errorf("reader %d: basis: %v", g, err)
				}
				if lines, err := c.projectionLines(proj); err != nil || len(lines) == 0 {
					errs <- fmt.Errorf("reader %d: lines: %v", g, err)
				} else {
					lines[0].Name = "mine" // each its own copy
				}
				c.extendsOf(basis)
				s.modelPath()
			}
		}()
	}
	readers.Wait()
	close(stop)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	got, err := c.layout(layout)
	want, _ := projection.LoadInforceLayout(layout)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("after the writes: %v, the layout is not the file's", err)
	}
}

// The files each cached load keeps the hashes of are every file its loader
// opened (yamlx.SetOpenHook sees every open of the loaders' packages, as
// the archtest's forbidden calls make them): the test tree's bases, alone
// and on their projection's scenarios, and its projections.
func TestParseCacheFilesAreTheFilesOpened(t *testing.T) {
	td := copyTree(t)
	root := filepath.Dir(td)
	var mu sync.Mutex
	opened := map[string]bool{}
	defer yamlx.SetOpenHook(func(p string) {
		if a, err := filepath.Abs(p); err == nil && strings.HasPrefix(a, root+string(filepath.Separator)) {
			mu.Lock()
			opened[a] = true
			mu.Unlock()
		}
	})()
	watch := func(what string, load func() []string) {
		t.Helper()
		mu.Lock()
		clear(opened)
		mu.Unlock()
		files := load()
		if files == nil {
			return // did not load: nothing is kept
		}
		recorded := map[string]bool{}
		for _, f := range files {
			a, _ := filepath.Abs(f)
			recorded[a] = true
		}
		mu.Lock()
		defer mu.Unlock()
		for p := range opened {
			if !recorded[p] {
				t.Errorf("%s: opened %s, which the cache does not hash", what, p)
			}
		}
	}
	n := 0
	for p, kind := range fixtures(t, td) {
		switch kind {
		case docLiability:
			watch(p, func() []string {
				b, err := assumptions.LoadBasis(p)
				if err != nil {
					return nil
				}
				n++
				return basisFiles(b)
			})
		case docProjection:
			var set projection.Settings
			watch(p, func() []string {
				s, err := projection.LoadSettings(p)
				if err != nil {
					return nil
				}
				set = s
				n++
				return settingsFiles(s)
			})
			if !set.HasScenarios() {
				continue
			}
			for _, l := range set.Lines {
				path := yamlx.Resolve(filepath.Dir(p), l.Assumptions)
				watch(p+" "+l.Name, func() []string {
					b, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{InterestRates: set.InterestRates, IndexLevels: set.IndexLevels, ScenarioFromProjection: true})
					if err != nil {
						return nil
					}
					n++
					return basisFiles(b)
				})
			}
		}
	}
	if n < 20 {
		t.Errorf("only %d loads checked", n)
	}
}
