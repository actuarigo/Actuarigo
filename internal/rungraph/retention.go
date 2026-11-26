package rungraph

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Retention (VB01_4a; handoff 01 §4, §10): monthly detail is a cache. By
// default it is kept for the open periods and the last signed one; older
// signed periods' monthly files and the LCF entries only they reference
// are removed, each leaving a <node>.monthly.removed marker naming the
// key, and re-run to the same numbers (invariant 2). Scalars and
// per-scenario scalars are never removed. Retain runs only when called
// (sign-off, VB01_6a; a Settings action, VB02), never on startup.

// MonthlyRetention says which periods keep their monthly detail.
type MonthlyRetention int

const (
	// OpenAndLastSigned keeps the open periods' and the last signed one's
	// (the default).
	OpenAndLastSigned MonthlyRetention = iota
	// MonthlyAll keeps every period's: Retain removes nothing.
	MonthlyAll
	// MonthlyNone keeps none, open periods' included.
	MonthlyNone
)

// RetainPolicy is what Retain keeps.
type RetainPolicy struct {
	MonthlyFor MonthlyRetention
	// Protect are hashes still referenced outside the periods: every
	// projection output folder's run_manifest.yaml (VB01_2b; the caller
	// reads them, runner.ReadManifest and Manifest.Hashes, since this
	// package does not import the runner), so a projection's cache is not
	// swept from under it.
	Protect []store.Hash
	// SweepLCF removes the LCF store's entries keep rejects
	// (runner.SweepLCF on the store folder); nil leaves LCF entries alone.
	SweepLCF func(keep func(store.Hash) bool) (removed int, bytes int64, err error)
	// SweepNodes removes the node cache's entries keep rejects (a period's
	// <store>/nodes, VB01_7a); nil leaves them alone (VB01_13b).
	SweepNodes func(keep func(store.Hash) bool) (removed int, bytes int64, err error)
}

// PeriodRef is a period folder as retention sees it: its node outputs are
// in Dir/results/.
type PeriodRef struct {
	Dir    string
	Date   time.Time // the valuation date: the last signed period is the latest
	Signed bool
	// Chain is the chain of periods the period is in (a valuation's closes
	// folder, EB2a): "the last signed" is each chain's. "" for one chain.
	Chain string
	// Stored are LCF entries the period's run stored that no node's key
	// names (a block solve's coupled passes, EB3 §2.4): kept while the
	// period is kept, swept with its other references once it is not.
	Stored []store.Hash
}

// Removed is what Retain removed.
type Removed struct {
	Monthly []string // the monthly files removed, sorted
	Markers []string // the markers written (one per removed file or LCF reference), sorted
	LCF     int      // LCF entries removed
	Nodes   int      // node cache entries removed
	Blobs   int      // store blobs removed
	Bytes   int64    // the bytes freed
}

// ResultsFolder is the folder of a period's node outputs.
func ResultsFolder(periodDir string) string { return filepath.Join(periodDir, "results") }

// Retain applies the policy to the periods: for each period whose monthly
// detail is not kept, every node's monthly file is replaced by a marker,
// and every LCF key its nodes reference as their monthly output, unless a
// kept period or Protect references it too, is removed from the LCF store
// (keep.SweepLCF) and from st (store.Sweep; nil skips it). The keys of its
// nodes (an LCF node's is its LCF key) that no kept period or Protect
// references are swept the same way from the LCF store and from the node
// cache (keep.SweepNodes; VB01_13b): their scalars stay, and a re-run
// computes them again. Nothing a kept period, a projection's manifest or a
// scalars file needs is removed.
func Retain(keep RetainPolicy, periods []PeriodRef, st *store.Store) (Removed, error) {
	var rm Removed
	if keep.MonthlyFor == MonthlyAll {
		return rm, nil
	}
	if keep.MonthlyFor != OpenAndLastSigned && keep.MonthlyFor != MonthlyNone {
		return rm, fmt.Errorf("retention: unknown policy %d", keep.MonthlyFor)
	}
	kept := make([]bool, len(periods))
	if keep.MonthlyFor == OpenAndLastSigned {
		last := map[string]time.Time{}
		for _, p := range periods {
			if p.Signed && p.Date.After(last[p.Chain]) {
				last[p.Chain] = p.Date
			}
		}
		for i, p := range periods {
			kept[i] = !p.Signed || p.Date.Equal(last[p.Chain])
		}
	}

	protected := map[store.Hash]bool{}
	for _, h := range keep.Protect {
		protected[h] = true
	}
	outputs := make([][]*scalarsFile, len(periods))
	for i, p := range periods {
		files, err := periodOutputs(ResultsFolder(p.Dir))
		if err != nil {
			return rm, err
		}
		outputs[i] = files
		if !kept[i] {
			continue
		}
		for _, sf := range files {
			protected[sf.Key] = true
			if sf.Monthly != nil {
				protected[sf.Monthly.LCF] = true
			}
		}
		for _, h := range p.Stored {
			protected[h] = true
		}
	}

	drop := map[store.Hash]bool{}
	dropKeys := map[store.Hash]bool{} // node keys: the LCF store's and the node cache's
	for i, p := range periods {
		if kept[i] {
			continue
		}
		for _, h := range p.Stored {
			if !protected[h] {
				dropKeys[h] = true
			}
		}
		dir := ResultsFolder(p.Dir)
		byBase := map[string]*scalarsFile{}
		for _, sf := range outputs[i] {
			byBase[FileName(sf.Node)] = sf
			if sf.Key != "" && !protected[sf.Key] {
				dropKeys[sf.Key] = true
			}
			if sf.Monthly == nil || sf.Monthly.LCF == "" || protected[sf.Monthly.LCF] {
				continue // no LCF reference, or one still needed: the entry stays
			}
			drop[sf.Monthly.LCF] = true
			marker, err := writeMarker(dir, FileName(sf.Node), sf.Monthly.LCF)
			if err != nil {
				return rm, err
			}
			if marker != "" {
				rm.Markers = append(rm.Markers, marker)
			}
		}
		monthly, err := filepath.Glob(filepath.Join(dir, "*"+monthlySuffix))
		if err != nil {
			return rm, err
		}
		for _, path := range monthly {
			base := strings.TrimSuffix(filepath.Base(path), monthlySuffix)
			var key store.Hash
			if sf := byBase[base]; sf != nil {
				key = sf.Key
			}
			info, err := os.Stat(path)
			if err != nil {
				return rm, err
			}
			// The marker first: a file is never gone without one.
			marker, err := writeMarker(dir, base, key)
			if err != nil {
				return rm, err
			}
			if err := os.Remove(path); err != nil {
				return rm, err
			}
			if marker != "" {
				rm.Markers = append(rm.Markers, marker)
			}
			rm.Monthly = append(rm.Monthly, path)
			rm.Bytes += info.Size()
		}
	}
	slices.Sort(rm.Monthly)
	slices.Sort(rm.Markers)
	if len(drop) == 0 && len(dropKeys) == 0 {
		return rm, nil
	}
	sweep := func(h store.Hash) bool { return !drop[h] }
	sweepKeys := func(h store.Hash) bool { return !drop[h] && !dropKeys[h] }
	if keep.SweepNodes != nil {
		n, b, err := keep.SweepNodes(sweepKeys)
		rm.Nodes, rm.Bytes = n, rm.Bytes+b
		if err != nil {
			return rm, fmt.Errorf("retention: node cache: %w", err)
		}
	}
	if keep.SweepLCF != nil {
		n, b, err := keep.SweepLCF(sweepKeys)
		rm.LCF, rm.Bytes = n, rm.Bytes+b
		if err != nil {
			return rm, fmt.Errorf("retention: LCF store: %w", err)
		}
	}
	if st != nil {
		n, b, err := st.Sweep(sweep)
		rm.Blobs, rm.Bytes = n, rm.Bytes+b
		if err != nil {
			return rm, fmt.Errorf("retention: store: %w", err)
		}
	}
	return rm, nil
}

// periodOutputs reads every scalars file in a results folder; a folder
// that does not exist has none.
func periodOutputs(dir string) ([]*scalarsFile, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*"+scalarsSuffix))
	if err != nil {
		return nil, err
	}
	var out []*scalarsFile
	for _, p := range paths {
		sf, err := readScalarsFile(p)
		if err != nil {
			return nil, fmt.Errorf("retention: %w", err)
		}
		if FileName(sf.Node)+scalarsSuffix != filepath.Base(p) {
			return nil, fmt.Errorf("retention: %s names node %s, whose file is %s", p, sf.Node, FileName(sf.Node)+scalarsSuffix)
		}
		out = append(out, sf)
	}
	return out, nil
}

// writeMarker writes <base>.monthly.removed in dir naming key, and returns
// its path; an existing marker is left as it is ("", nil).
func writeMarker(dir, base string, key store.Hash) (string, error) {
	path := filepath.Join(dir, base+removedSuffix)
	if _, err := os.Stat(path); err == nil {
		return "", nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	text := ErrMonthlyRemoved.Error() + ".\nkey: " + string(key) + "\n"
	if err := yamlx.WriteFileAtomic(path, []byte(text), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
