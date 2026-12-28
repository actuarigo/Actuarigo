package runner

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/projection"
)

// preparedHoldings keeps, for one run (a Run or a graph Model), each
// segment's holdings as loaded
// (segmentHoldings) and as calibrated on each scenario (segmentConfig), so
// the solves of a close read and calibrate a segment's holdings once
// (LIM-ASSET-004). An entry's key is everything the load reads: the pool
// spec as selected (portfolios with their layers, strategy, files), the
// load options and the segment; the overlay, a holdings filter and a split
// share are applied to a copy after (solveBlocks). Every caller gets its
// own copy of the config (clone): the copy's top-level fields and bond
// list are its own to change. An entry whose files (poolFiles) changed on
// disk since it was loaded, by size or modification time, is loaded again,
// as the LCF store's file hashes are (stale).
type preparedHoldings struct {
	mu    sync.Mutex
	byKey map[string]*preparedEntry
}

type preparedEntry struct {
	once  sync.Once
	cfg   *assets.Config
	err   error
	files map[string]fileStamp // what the load read, as it was (stale)
	// scenarios are the config calibrated on each scenario (ForScenario).
	mu        sync.Mutex
	scenarios map[int]*preparedScenario
}

type preparedScenario struct {
	once sync.Once
	cfg  *assets.Config
	err  error
}

// fileStamp is a file's size and modification time.
type fileStamp struct {
	size int64
	mod  time.Time
}

// stampOf is path's stamp; ok false when it cannot be read.
func stampOf(path string) (fileStamp, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}, false
	}
	return fileStamp{fi.Size(), fi.ModTime()}, true
}

// stamps are the stamps of the files cfg's load read (poolFiles).
func stamps(cfg *assets.Config) map[string]fileStamp {
	out := map[string]fileStamp{}
	poolFiles(cfg, func(_, path, _ string) {
		path = strings.TrimSpace(path)
		if path == "" || path == "none" || layout.Builtin(path) {
			return
		}
		st, _ := stampOf(path) // unreadable now: the zero stamp, unequal to a readable one later
		if racy(st.mod) {
			st = fileStamp{} // it may change with no new stamp: loaded again next time
		}
		out[path] = st
	})
	return out
}

// stale reports whether a file the entry's load read has changed since: a
// file there now, of another size or modification time. One gone since is
// not a change: the load as read stands (LIM-ASSET-004).
func (e *preparedEntry) stale() bool {
	e.mu.Lock()
	files := e.files
	e.mu.Unlock()
	for path, was := range files {
		if now, ok := stampOf(path); ok && now != was {
			return true
		}
	}
	return false
}

func newPreparedHoldings() *preparedHoldings {
	return &preparedHoldings{byKey: map[string]*preparedEntry{}}
}

// holdingsKey is the text of what selecting and loading a segment's
// holdings reads (segmentHoldingsEntry): the run's portfolios (as its
// legal entities scope them) and strategies, the selection (portfolios,
// strategy), whether the block names its own strategy, the stress's pool,
// the entity scope, the load options and the segment. ok false when it
// cannot be written (the load is then not kept).
func holdingsKey(sh shared, set projection.Settings, o Options, block *projection.Block, seg *projection.Segment) (string, bool) {
	opts := sh.assetOptions()
	k := struct {
		Source        string
		ValuationDate string
		Portfolios    []projection.AssetPortfolio
		Strategies    []projection.AssetStrategy
		Select        [3]string
		BlockStrategy bool
		Stress        *assets.PoolSpec
		StressStrat   bool
		Scope, Rates  string
		RunPool       *assets.PoolSpec
		Empty         map[string]bool
		Track         bool
		Seg           *projection.Segment
		SegDefault    bool
	}{set.SourceFile, set.ValuationDate.String(), set.Portfolios, set.Strategies, [3]string{o.Portfolios, o.Strategy, fmt.Sprint(o.RejectRows)}, block.Strategy != "",
		nil, false, fmt.Sprintf("%p", sh.ownAssets), fmt.Sprintf("%p", opts.InterestRates), sh.pool, opts.EmptyRolledHoldings, opts.TrackHoldingInputs, seg, seg.Default}
	if sh.stressPool != nil {
		k.Stress, k.StressStrat = sh.stressPool.spec, sh.stressPool.strategy
	}
	b, err := json.Marshal(k)
	return string(b), err == nil
}

// entry is key's entry, made on first use; nil without a cache.
func (p *preparedHoldings) entry(key string) *preparedEntry {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.byKey[key]
	if e != nil && e.stale() {
		e = nil // its files changed: loaded again
	}
	if e == nil {
		e = &preparedEntry{scenarios: map[int]*preparedScenario{}}
		p.byKey[key] = e
	}
	return e
}

// load is the entry's config, loaded by load the first time.
func (e *preparedEntry) load(load func() (*assets.Config, error)) (*assets.Config, error) {
	e.once.Do(func() {
		files := map[string]fileStamp{}
		e.cfg, e.err = load()
		if e.err == nil {
			files = stamps(e.cfg)
		}
		e.mu.Lock()
		e.files = files
		e.mu.Unlock()
	})
	if e.err != nil {
		return nil, e.err
	}
	return clone(e.cfg), nil
}

// forScenario is the entry's config on scenario sc (ForScenario),
// calibrated the first time.
func (e *preparedEntry) forScenario(sc int) (*assets.Config, error) {
	e.mu.Lock()
	s := e.scenarios[sc]
	if s == nil {
		s = &preparedScenario{}
		e.scenarios[sc] = s
	}
	e.mu.Unlock()
	s.once.Do(func() { s.cfg, s.err = e.cfg.ForScenario(sc) })
	if s.err != nil {
		return nil, s.err
	}
	return clone(s.cfg), nil
}

// clone is a copy of c a caller may change: its own top-level fields and
// bond list (the bonds' schedules, read only, are shared).
func clone(c *assets.Config) *assets.Config {
	cp := *c
	cp.Bonds = slices.Clone(c.Bonds)
	cp.Warnings = slices.Clone(c.Warnings)
	return &cp
}
