package runner

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The LCF store (VB01_2a): a line's projected result (lineResult), filed
// under its key (lcfKey), so a line whose key repeats, in the run or in a
// later one, is written from the stored result instead of projected.
//
// On disk, under the store folder (Options.Store), each result is
// lcf/<hash[0:2]>/<hash>.gob.gz (encodeLineResult), with the key's listing
// beside it in <hash>.key.txt, so a miss can be explained by diffing two
// listings. lcf/files/ keeps each input file's hash by its size and
// modification time, so a run hashes a file again only when it changed.
// In memory, the run keeps the encoded results it read or stored while
// they fit in the in-flight limit (projection.InFlightLimit) with the
// results a sensitivity run keeps (reserve).
type lcfStore struct {
	disk *store.Store // nil: the disk store is off (no store asked, or this build's results are not reproducible)
	root string       // <store>/lcf
	log  io.Writer

	mu       sync.Mutex
	mem      map[store.Hash]lcfEntry
	memBytes int64
	reserved int64 // the bytes the run's kept results take (checkKept)

	// off is the sentence openLCFStore said when a store was named but
	// this build's results could not be reproduced ("" otherwise): the
	// disk store is off (Model.StoreOff).
	off string

	versionChecked bool
	// opened is when the run opened the store: a result stored since was
	// stored earlier in this run (writeStoredTo says so).
	opened time.Time
}

// lcfEntry is an encoded result held in memory and when it was stored.
type lcfEntry struct {
	data   []byte
	stored time.Time
}

// lcfStoreAnyBuild, set by tests, lets a build whose results could not be
// reproduced (no VCS revision, or local changes) read and write the disk
// store.
var lcfStoreAnyBuild bool

// StoreAnyBuild lets a test of another package (reporting/period) use the
// disk LCF store on a test binary, which has no VCS revision; it returns
// the setting before. Never called outside tests.
func StoreAnyBuild(on bool) (was bool) {
	was, lcfStoreAnyBuild = lcfStoreAnyBuild, on
	return was
}

// lcfWriteFails, when set (by a test), makes the disk store's write of a
// line's result fail when it returns true (put).
var lcfWriteFails func(line string) bool

// lcfMessages are the run log's sentences on the store, each said once a
// run.
const (
	lcfDirtyBuild   = "The result store is off for this build: it has local changes, so its results could not be reproduced."
	lcfNoStampBuild = "The result store is off for this build: it records no version, so its results could not be reproduced."
	lcfEarlierBuild = "The result store was built by an earlier version of Actuarigo; results are being rebuilt for this version."
)

// reproducible reports whether this build's results can be filed in the
// disk store: it records a VCS revision, without local changes. A build
// with no revision (go run, a test binary) cannot be told from another
// such build of different code (lcfHeader), so it counts as changed.
func reproducible() bool { return storeOff() == "" }

// storeOff is the run log's sentence saying why this build files nothing
// in the disk store, "" when it can (reproducible).
func storeOff() string {
	if lcfStoreAnyBuild {
		return ""
	}
	_, revision := buildIdentity()
	return storeOffFor(revision)
}

// storeOffFor is storeOff for a build recording revision (buildIdentity's:
// "" for none, "+modified" after it for local changes).
func storeOffFor(revision string) string {
	switch {
	case strings.TrimSuffix(revision, "+modified") == "":
		return lcfNoStampBuild
	case strings.HasSuffix(revision, "+modified"):
		return lcfDirtyBuild
	}
	return ""
}

// openLCFStore is the run's LCF store in the folder dir. A run that names
// none ("" or none) has the in-memory store only when it can repeat a key
// (repeats: it runs sensitivities or several scenarios, runRepeatsKeys;
// VB01_11a), so a key that repeats within it (two sensitivities laying the
// same overlay over a line) is projected once; otherwise it has none (nil)
// and projects every line, as before. On a build whose results are not
// reproducible, the disk store is off (said once in log) and only the
// in-memory store works.
func openLCFStore(dir string, log io.Writer, repeats bool) (*lcfStore, error) {
	s := &lcfStore{log: log, mem: map[store.Hash]lcfEntry{}, opened: time.Now()}
	if dir == "" || dir == "none" {
		if !repeats {
			return nil, nil
		}
		return s, nil
	}
	if s.off = storeOff(); s.off != "" {
		fmt.Fprintln(log, s.off)
		return s, nil
	}
	d, err := store.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("result store %s: %w", dir, err)
	}
	s.disk, s.root = d, filepath.Join(dir, "lcf")
	return s, nil
}

// runRepeatsKeys reports whether a run of o on settings set can project
// the same key twice: it runs sensitivities, or more than one scenario.
// Only then does a run with no store keep the in-memory store
// (openLCFStore): on a plain run, encoding every result would cost time
// and memory for no reuse.
func runRepeatsKeys(o Options, set projection.Settings) bool {
	if s := strings.TrimSpace(o.Sensitivities); s != "" && s != "none" {
		return true
	}
	spec := effectiveScenarios(o, set)
	if spec == "" {
		return false
	}
	all, nums, err := parseScenarios(spec)
	return err != nil || all || len(nums) > 1
}

// reserve sets aside n bytes of the in-flight limit for the results the
// run keeps (a sensitivity run's, checkKept): the in-memory store holds
// what is left.
func (s *lcfStore) reserve(n int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.reserved += n
	s.mu.Unlock()
}

// tryReserve sets aside n bytes of the in-flight limit, as reserve does,
// when they fit beside what is reserved and remembered already; false
// otherwise (a line's held records, heldrecords.go).
func (s *lcfStore) tryReserve(n int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reserved+s.memBytes+n > projection.InFlightLimit() {
		return false
	}
	s.reserved += n
	return true
}

func (s *lcfStore) entryPath(h store.Hash) string {
	return filepath.Join(s.root, string(h[:2]), string(h)+".gob.gz")
}

// get is the result stored under k, and when it was stored; ok is false
// on a miss. An entry that cannot be read (corrupted) is a miss, logged,
// never an error: the line is projected and stored again.
func (s *lcfStore) get(k lcfKey, line string) (lr *lineResult, stored time.Time, ok bool) {
	return s.getHash(k.Hash(), line)
}

// getHash is get by the key's hash.
func (s *lcfStore) getHash(h store.Hash, line string) (lr *lineResult, stored time.Time, ok bool) {
	s.mu.Lock()
	e, inMem := s.mem[h]
	s.mu.Unlock()
	if inMem {
		lr, err := decodeLineResult(bytes.NewReader(e.data))
		if err == nil && lr != nil {
			return lr, e.stored, true
		}
	}
	if s.disk == nil {
		return nil, time.Time{}, false
	}
	path := s.entryPath(h)
	data, err := readEntry(path)
	if errors.Is(err, os.ErrNotExist) {
		s.checkVersion()
		return nil, time.Time{}, false
	}
	if err == nil {
		if lr, err = decodeLineResult(bytes.NewReader(data)); err == nil && lr == nil {
			err = errors.New("its header is not this build's")
		}
	}
	if err != nil {
		fmt.Fprintf(s.log, "warning     %s: the stored result %s could not be read (%v); the line is projected and stored again\n", line, path, err)
		return nil, time.Time{}, false
	}
	st, err := os.Stat(path)
	if err == nil {
		stored = st.ModTime()
	}
	s.remember(h, data, stored)
	return lr, stored, true
}

// put stores lr under k: on disk (the entry and its key's listing, each
// written atomically) and in memory while it fits, in place of what was
// held under k (a pass's result stored without its streamed files, then
// the line's projection into its folder). A failed write is logged, never
// an error: the run's outputs are already written. It reports whether the
// result is on disk.
func (s *lcfStore) put(k lcfKey, lr *lineResult, line string) (onDisk bool) {
	var b bytes.Buffer
	if err := encodeLineResult(&b, lr); err != nil {
		fmt.Fprintf(s.log, "warning     %s: the result could not be stored (%v)\n", line, err)
		return false
	}
	h, now := k.Hash(), time.Now()
	if s.disk != nil {
		path := s.entryPath(h)
		err := os.MkdirAll(filepath.Dir(path), 0o755)
		if err == nil {
			err = yamlx.WriteFileAtomic(strings.TrimSuffix(path, ".gob.gz")+".key.txt", []byte(k.String()), 0o644)
		}
		if err == nil {
			err = writeEntry(filepath.Join(s.root, "tmp"), path, b.Bytes())
		}
		if err == nil && lcfWriteFails != nil && lcfWriteFails(line) {
			err = errors.New("a write made to fail by a test")
		}
		if err != nil {
			fmt.Fprintf(s.log, "warning     %s: the result could not be stored in %s (%v)\n", line, s.root, err)
		}
		onDisk = err == nil
	}
	s.forget(h)
	s.remember(h, b.Bytes(), now)
	return onDisk
}

// forget drops the result held in memory under h, if any.
func (s *lcfStore) forget(h store.Hash) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.mem[h]; ok {
		s.memBytes -= int64(len(e.data))
		delete(s.mem, h)
	}
}

// remember keeps an encoded result in memory when it fits in the in-flight
// limit beside the run's kept results and what is held already; otherwise
// it is on disk only (or dropped, with no disk store).
func (s *lcfStore) remember(h store.Hash, data []byte, stored time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.mem[h]; ok {
		return
	}
	n := int64(len(data))
	if s.reserved+s.memBytes+n > projection.InFlightLimit() {
		return
	}
	s.mem[h] = lcfEntry{data: data, stored: stored}
	s.memBytes += n
}

// writeEntry writes data at path through a temp file in tmp, renamed into
// place (yamlx.CreateAtomic): a reader never sees half an entry.
func writeEntry(tmp, path string, data []byte) error {
	w, commit, abort, err := yamlx.CreateAtomic(tmp)
	if err != nil {
		return err
	}
	defer abort()
	if _, err := w.Write(data); err != nil {
		return err
	}
	return commit(path)
}

// readEntry reads one of the store's own entries (never a run input), at
// most yamlx.MaxLCFEntryBytes.
func readEntry(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, yamlx.MaxLCFEntryBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > yamlx.MaxLCFEntryBytes {
		return nil, yamlx.OverLimit("the stored result's size", len(data), yamlx.MaxLCFEntryBytes, "it is projected again")
	}
	return data, nil
}

// checkVersion, on the run's first miss, looks at the entries already in
// the store: when there are some and none is this build's (their headers,
// lcfHeader), the run log says once that the store was built by an
// earlier version. Old entries are left for retention to sweep.
func (s *lcfStore) checkVersion() {
	s.mu.Lock()
	if s.versionChecked {
		s.mu.Unlock()
		return
	}
	s.versionChecked = true
	s.mu.Unlock()
	const most = 1000 // entries looked at
	header := lcfHeader()
	seen, current := 0, false
	dirs, _ := os.ReadDir(s.root)
	for _, d := range dirs {
		if !d.IsDir() || len(d.Name()) != 2 || current || seen >= most {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(s.root, d.Name()))
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".gob.gz") || seen >= most {
				continue
			}
			seen++
			if build, _, ok := splitHeader(entryHeader(filepath.Join(s.root, d.Name(), f.Name()))); ok && build == header {
				current = true
				break
			}
		}
	}
	if seen > 0 && !current {
		fmt.Fprintln(s.log, lcfEarlierBuild)
	}
}

// entryHeader is an entry's first line (its format header), or "".
func entryHeader(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, maxLCFHeader)).ReadString('\n')
	if err != nil {
		return ""
	}
	return line
}

// racyFile is how long after a file's modification time a second change may
// still get the same time (the coarsest file system's step, 2 seconds).
const racyFile = 2 * time.Second

// racy reports whether a file modified at mod may change again now without
// its modification time showing it.
func racy(mod time.Time) bool { return time.Since(mod) < racyFile }

// sum is the file's SHA-256 (hex), as run_inputs.csv records it: the hash
// the store recorded for the file while its size and modification time
// are the same (the GUI's freshness rule), else the file hashed now and
// recorded. A file changed within the last racyFile is hashed and not
// recorded: a change right after it could leave both the same. With no disk
// store, the file is hashed.
func (s *lcfStore) sum(path string) (string, error) {
	if s == nil || s.disk == nil {
		return fileSHA256(path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fileSHA256(path)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	id := sha256.Sum256([]byte(abs))
	name := hex.EncodeToString(id[:])
	rec := filepath.Join(s.root, "files", name[:2], name+".txt")
	want := fmt.Sprintf("%d %d ", st.Size(), st.ModTime().UnixNano())
	if b, err := readEntry(rec); err == nil {
		if text := string(b); strings.HasPrefix(text, want) {
			if sha := strings.TrimSpace(strings.TrimPrefix(text, want)); len(sha) == 64 {
				return sha, nil
			}
		}
	}
	sha, err := fileSHA256(abs)
	if err != nil {
		return "", err
	}
	if !racy(st.ModTime()) && os.MkdirAll(filepath.Dir(rec), 0o755) == nil {
		yamlx.WriteFileAtomic(rec, []byte(want+sha+"\n"), 0o644) // a cache: a failed write hashes again next time
	}
	return sha, nil
}

// projectStored projects the line into dir as projectLogged does, through
// the run's LCF store (throughStore); a line reading the asset pool's
// earned rate (readsPool) on ep's path. note is projectLogged's.
func (pl *preparedLine) projectStored(ctx context.Context, o Options, sh shared, dir, note string, ep *earnedPass, readsPool bool) (*lineResult, error) {
	return pl.throughStore(o, sh, dir, ep, readsPool, func() (*lineResult, error) {
		return pl.projectLogged(ctx, o, sh, dir, note)
	}, func(k lcfKey, lr *lineResult, stored time.Time) error {
		return pl.writeStored(o, sh, dir, note, k, lr, stored)
	})
}

// throughStore gives the line's result for dir through the run's LCF
// store: when the line's key is stored (and the stored result holds every
// part this run writes, lineResult.serves), hit writes the line from it and
// it is not projected; otherwise project projects (and writes) it, and the
// result is stored. A line reading the asset pool's earned rate
// (readsPool) is keyed by its segment's path in ep's pass (earnedPass.keyPath): each
// pass of the solve is its own key, so a run of the same inputs replays
// the solve from the store, pass by pass; the passes write no folder (dir
// ""), so their results are stored without the streamed files, and the
// line's folder is written once the solve ends (earnedPass.outputs). A run
// that names no store has the in-memory store only (openLCFStore). A run
// that asks for monthly detail (the detail records are kept out of the
// grouping, which the key does not hold) bypasses the store: it projects,
// and records the line's key, computed as for a run without detail, as
// not reused (VB01_13a), so its manifest row names the inputs that made
// it. Any other line in a run writing no output folder projects as
// before.
func (pl *preparedLine) throughStore(o Options, sh shared, dir string, ep *earnedPass, readsPool bool, project func() (*lineResult, error), hit func(k lcfKey, lr *lineResult, stored time.Time) error) (*lineResult, error) {
	s := sh.lcf
	if s == nil || dir == "" && !readsPool {
		return project()
	}
	var earned []float64
	if readsPool {
		if earned = ep.keyPath(pl.line.Name); earned == nil {
			return project()
		}
	}
	overlay, err := lineOverlayHash(sh, pl.line.Name)
	if err != nil {
		return project()
	}
	detail := strings.TrimSpace(o.Detail) != ""
	sum := s.sum
	if detail {
		sum = fileSHA256 // the store's hash cache is the store's: a detail run leaves it untouched
	}
	k, err := pl.lcfKey(o, sh, overlay, earned, sum)
	if err != nil {
		return project() // the projection reports the unreadable file
	}
	if pl.plan == nil {
		// The hash run_inputs.csv records: the key took it, and the
		// projection's reader no longer does (openInforce).
		sh.lineIn(pl.line.Name).addHashed("inforce", pl.line.Inforce, k.Inforce)
	}
	if detail {
		lr, err := project()
		if err == nil {
			sh.inputs.keyResult(sh.sensitivity, pl.line.Name, k.Scenario, string(k.Hash()), false)
		}
		return lr, err
	}
	if lr, stored, ok := s.get(k, pl.line.Name); ok && pl.servedBy(lr, o, dir) {
		if s.disk != nil {
			lr.key = k.Hash()
		}
		sh.inputs.keyResult(sh.sensitivity, pl.line.Name, k.Scenario, string(k.Hash()), true)
		return lr, hit(k, lr, stored)
	}
	lr, err := project()
	if err != nil {
		return lr, err
	}
	// The streamed files go into the stored result, read back from the
	// line's folder, when they fit in the in-flight limit (otherwise the
	// result is stored without them: it serves a pass of the earned rate
	// solve and a sensitivity's reuse, not a run writing the line's
	// folder); then dropped from the result held for the rest of the run
	// (the projected result writes from its own parts). A pass of the
	// earned rate solve writes no folder: a line that streams no file has
	// none to keep; one that does is stored without them, and projects
	// into its folder once the solve ends.
	switch names := pl.streamedFiles(o); {
	case dir == "" && !pl.streams(o):
		lr.streamed = []streamedFile{}
	case dir == "":
	default:
		var size int64
		for _, n := range names {
			if st, err := os.Stat(filepath.Join(dir, n)); err == nil {
				size += st.Size()
			}
		}
		if size <= projection.InFlightLimit()/2 {
			if err := lr.keepStreamed(dir, names); err != nil {
				return nil, err
			}
		}
	}
	if s.put(k, lr, pl.line.Name) {
		lr.key = k.Hash()
	}
	sh.inputs.keyResult(sh.sensitivity, pl.line.Name, k.Scenario, string(k.Hash()), false)
	lr.streamed = nil
	return lr, nil
}

// servedBy reports whether a stored result lr serves the line under o
// writing into dir (lineResult.serves); a pass of the earned rate solve
// (dir "", writing no folder) is served by a result stored without its
// streamed files when the line streams some: it projects into its folder
// once the solve ends.
func (pl *preparedLine) servedBy(lr *lineResult, o Options, dir string) bool {
	if lr.serves(o) {
		return true
	}
	if dir != "" || !lr.replay || lr.streamed != nil || !pl.streams(o) {
		return false
	}
	c := *lr
	c.replay = false
	return c.serves(o)
}

// writeStored writes the line's stored result lr into dir as a projection
// would have, logs the reuse (with the line's header) and notes it in
// run_inputs.csv (writeStoredTo).
func (pl *preparedLine) writeStored(o Options, sh shared, dir, note string, k lcfKey, lr *lineResult, stored time.Time) error {
	return pl.writeStoredTo(o, o.Log, true, sh, dir, note, k, lr, stored)
}

// writeStoredTo writes the line's stored result lr into dir ("" for none:
// a pass of the earned rate solve) as a projection would have, logs the
// reuse to log and notes it in run_inputs.csv (role lcf_reused, the line
// in the file column and the key's hash in the sha256 column). With
// header, the log says what projectLogged says around a projection (the
// line's header, the note, its groups); without, what a projection logs
// to log (a scenario's projection of a line, scenarioSet.run).
func (pl *preparedLine) writeStoredTo(o Options, log io.Writer, header bool, sh shared, dir, note string, k lcfKey, lr *lineResult, stored time.Time) error {
	pl.adopt(lr)
	sh.inputs.noteAbsent(absentOf(pl.line.Name, "in-force file", pl.line.Inforce, lr.absent)...)
	if lr.info.anchored && pl.factors == nil {
		pl.factors = lr.info.factors // the factors a later projection of the line (another scenario) takes
	}
	if header {
		fmt.Fprintf(log, "\n== line %s\n", pl.line.Name)
	}
	when := "an earlier run"
	switch {
	case sh.lcf != nil && !stored.IsZero() && !stored.Before(sh.lcf.opened):
		when = "earlier in this run" // stored since the store opened
	case !stored.IsZero():
		when += " (stored " + stored.Format(yamlx.DateLayout) + ")"
	}
	fmt.Fprintf(log, "%s: liability cash flows reused from %s\n", pl.line.Name, when)
	if header {
		if note != "" {
			fmt.Fprintln(log, note)
		}
		// The warnings a projection of the line prints: its header's (the
		// basis' deprecated keys among them), those on the records as read,
		// kept with the result, and those worked out from the result.
		if pl.plan != nil {
			for _, warn := range pl.planWarns {
				fmt.Fprintf(log, "warning     %s\n", warn)
			}
			for _, a := range pl.planAbsent {
				fmt.Fprintln(log, a.line())
			}
		}
		pl.printHeaderWarnings(log)
	}
	for _, w := range lr.readWarnings {
		fmt.Fprintln(log, w)
	}
	if lr.info != nil && lr.info.rejected > 0 {
		fmt.Fprintln(log, rejectedNote(lr.info.rejected, dir))
	}
	if lr.midTermWarning != "" && !pl.midTermWarned {
		fmt.Fprintln(log, lr.midTermWarning)
		pl.midTermWarned = true
	}
	if lr.faceChangeNote != "" && !pl.faceChangeNoted {
		fmt.Fprintln(log, lr.faceChangeNote)
		pl.faceChangeNoted = true
	}
	pl.printResultWarnings(log, lr.res)
	if pl.plan == nil {
		sh.inputs.notOpened(pl.line.Inforce)
	}
	sh.inputs.noteHash("lcf_reused", pl.line.Name, string(k.Hash()))
	if p := o.Progress; p != nil && pl.plan == nil {
		if t := lr.res.Groups[projection.TotalGroup]; t != nil {
			p.Done.Add(int64(t.Records))
		}
	}
	if dir != "" {
		if err := pl.writeLine(o, sh, dir, lr); err != nil {
			return err
		}
	}
	if header {
		printGroups(log, lr.res, sh)
		warnHighMinimum(log, lr.res)
	}
	return nil
}
