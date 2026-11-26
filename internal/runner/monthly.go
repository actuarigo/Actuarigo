package runner

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
)

// A run graph node's monthly tier (VB01_4a; internal/rungraph writes the
// file, gzipped, through a MonthlyRef's Write): the node's aggregates as
// aggregate_cashflows.csv's columns, one block per level member.

// MonthlyMember is one level member's monthly aggregates: a line, a block,
// an entity (Name), as a run result over Months months from the settings'
// valuation date.
type MonthlyMember struct {
	Name     string
	Result   projection.RunResult
	Months   int
	Settings projection.Settings
}

// WriteMonthly writes the members' blocks to w in order, each exactly what
// aggregate_cashflows.csv holds for that member's result (its header row
// first), so a reader splits the blocks at the header rows and the node's
// scalars file lists the members in the same order.
func WriteMonthly(w io.Writer, members []MonthlyMember) error {
	for _, m := range members {
		if m.Result.Groups[projection.TotalGroup] == nil {
			return fmt.Errorf("monthly detail of %s: the result has no total group", m.Name)
		}
		o := &outCtx{res: m.Result, months: m.Months, valuation: m.Settings.ValuationDate}
		if err := writeAggregateCashFlows(w, o, m.Settings); err != nil {
			return fmt.Errorf("monthly detail of %s: %w", m.Name, err)
		}
	}
	return nil
}

// SweepLCF removes the LCF store's entries (lcf/<xx>/<hash>.gob.gz, with
// their <hash>.key.txt) whose key keep rejects, under the store folder
// dir, and returns how many entries and bytes it removed. The run graph's
// retention (rungraph.Retain) calls it with the keys only old signed
// periods reference; the store's input hashes (lcf/files/) and temp files
// are left alone. A missing store is nothing to sweep.
func SweepLCF(dir string, keep func(store.Hash) bool) (removed int, bytes int64, err error) {
	root := filepath.Join(dir, "lcf")
	shards, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	for _, sh := range shards {
		if !sh.IsDir() || len(sh.Name()) != 2 {
			continue // files/, tmp/
		}
		entries, err := os.ReadDir(filepath.Join(root, sh.Name()))
		if err != nil {
			return removed, bytes, err
		}
		for _, e := range entries {
			name, ok := strings.CutSuffix(e.Name(), ".gob.gz")
			if !ok || !strings.HasPrefix(name, sh.Name()) || keep(store.Hash(name)) {
				continue
			}
			path := filepath.Join(root, sh.Name(), e.Name())
			info, err := os.Stat(path)
			if err != nil {
				return removed, bytes, err
			}
			if err := os.Remove(path); err != nil {
				return removed, bytes, err
			}
			if err := os.Remove(filepath.Join(root, sh.Name(), name+".key.txt")); err != nil && !os.IsNotExist(err) {
				return removed, bytes, err
			}
			removed++
			bytes += info.Size()
		}
	}
	return removed, bytes, nil
}
