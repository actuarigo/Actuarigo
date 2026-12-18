package period

// The inputs that differ between two closes (CL1d): read back from each
// close's inputs.csv, compared by hash. Nothing is recomputed, no close's
// folder is written, and the model's folder is never read: the bytes of a
// recorded input are the run store's (Differences.Open), as each close
// snapshotted them. Retention (sign.go, retain) never sweeps an input's
// blob, so a close's inputs stay in the store as long as the store does.

import (
	"io"
	"path/filepath"
	"sort"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/regimes"
)

// How an input differs between the earlier close and the later one.
const (
	DiffChanged = "changed" // in both, with another hash
	DiffAdded   = "added"   // in the later close only
	DiffRemoved = "removed" // in the earlier close only
)

// InputDifference is one input that differs between two closes: its role
// (inputs.csv's), its path as the model names it (relative to the model's
// folder, with "/"; a built-in basis's file as "<basis>/<path in it>", so
// the program's folder moving between closes is no difference), how it
// differs, and its row in each close's inputs.csv (nil where it has none).
type InputDifference struct {
	Role    string
	Path    string
	Change  string
	Earlier *Input
	Later   *Input
}

// Differences are the inputs that differ between two closes of a
// valuation, by path, and the run store their bytes are in.
type Differences struct {
	Earlier, Later string // the closes' dates
	Inputs         []InputDifference
	st             *store.Store
}

// DifferencesFrom are the inputs that differ between the close earlier and
// p (a later close of the same valuation): every input whose hash differs,
// or that only one of them recorded. Read only.
func (p *Period) DifferencesFrom(earlier *Period) (*Differences, error) {
	was, err := earlier.Inputs()
	if err != nil {
		return nil, err
	}
	now, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	keyed := func(q *Period, in []Input) map[string]*Input {
		out := make(map[string]*Input, len(in))
		for i := range in {
			out[q.modelPath(in[i].File)] = &in[i]
		}
		return out
	}
	a, b := keyed(earlier, was), keyed(p, now)
	d := &Differences{Earlier: earlier.Date, Later: p.Date, st: p.f.st}
	for path, x := range a {
		switch y := b[path]; {
		case y == nil:
			d.Inputs = append(d.Inputs, InputDifference{Role: x.Role, Path: path, Change: DiffRemoved, Earlier: x})
		case y.Hash != x.Hash:
			d.Inputs = append(d.Inputs, InputDifference{Role: y.Role, Path: path, Change: DiffChanged, Earlier: x, Later: y})
		}
	}
	for path, y := range b {
		if a[path] == nil {
			d.Inputs = append(d.Inputs, InputDifference{Role: y.Role, Path: path, Change: DiffAdded, Later: y})
		}
	}
	sort.Slice(d.Inputs, func(i, j int) bool { return d.Inputs[i].Path < d.Inputs[j].Path })
	return d, nil
}

// modelPath is a file the close recorded as the model names it: relative
// to the folder of the close's projection file, a built-in basis's file
// by its basis and its path in the basis's folder.
func (p *Period) modelPath(file string) string {
	if name, dir, ok := regimes.In(file); ok {
		if rel, err := filepath.Rel(dir, file); err == nil {
			return name + "/" + filepath.ToSlash(rel)
		}
	}
	if m := p.Meta.Model.Projection; m != "" && !none(m) {
		if rel, err := filepath.Rel(filepath.Dir(m), file); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(file)
}

// Kept reports whether a recorded input's bytes are still in the run
// store.
func (d *Differences) Kept(in *Input) bool { return in != nil && d.st.Has(in.Hash) }

// Open reads a recorded input's bytes from the run store, as the close
// snapshotted them (the reader checks them against the hash); an error
// satisfying errors.Is(err, fs.ErrNotExist) when they are gone.
func (d *Differences) Open(in *Input) (io.ReadCloser, error) { return d.st.Open(in.Hash) }
