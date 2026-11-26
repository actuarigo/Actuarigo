package period

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// StoredFile lists the LCF store's entries a close's solves read or wrote
// that no node's key names: a coupled line's passes inside a block solve,
// filed under their earned paths (runner.SolveOutcome.Stored). Retention
// keeps them while the close is kept and sweeps them after, as it does the
// entries the close's results name (EB3 §2.4). A cache's bookkeeping, like
// the monthly tier: unsigned, excluded from Hash and Verify. An open
// close's runs add to it, so a pass an earlier run stored is still swept
// once the close is no longer kept.
const StoredFile = "_stored.txt"

// writeStored adds the entries rep's solves stored to dir's StoredFile.
func writeStored(dir string, rep *rungraph.Report) error {
	have, err := readStored(dir)
	if err != nil {
		return err
	}
	seen := map[store.Hash]bool{}
	for _, h := range have {
		seen[h] = true
	}
	for _, n := range rep.Nodes {
		out, _ := rep.Output(n.ID)
		r, ok := out.(*compile.Result)
		if !ok || r == nil || r.Solve == nil {
			continue
		}
		for _, h := range r.Solve.Stored {
			if !seen[h] {
				seen[h] = true
				have = append(have, h)
			}
		}
	}
	if len(have) == 0 {
		return nil
	}
	slices.Sort(have)
	var b strings.Builder
	for _, h := range have {
		b.WriteString(string(h) + "\n")
	}
	return yamlx.WriteFileAtomic(filepath.Join(dir, StoredFile), []byte(b.String()), 0o644)
}

// readStored is dir's StoredFile; none is no entry.
func readStored(dir string) ([]store.Hash, error) {
	raw, err := os.ReadFile(filepath.Join(dir, StoredFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []store.Hash
	for _, ln := range strings.Split(string(raw), "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			out = append(out, store.Hash(ln))
		}
	}
	return out, nil
}
