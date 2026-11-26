package compile

import (
	"fmt"
	"path/filepath"

	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Builtins resolves a built-in basis's name (regimes.Names) to the folder
// its files are read from.
type Builtins func(name string) (string, error)

// StoreBuiltins reads the built-ins from the run store at store, writing
// the program's files there first when they are missing or altered
// (regimes.Folder, P1): the model's live side.
func StoreBuiltins(store string) Builtins {
	return func(name string) (string, error) { return regimes.Folder(store, name) }
}

// SnapshotBuiltins reads the built-ins from a close's materialised
// snapshot: the folder among files (their paths in the work folder) that
// holds the built-in's files (regimes.In). A close reads the steps it took
// into its snapshot, never the program's own.
func SnapshotBuiltins(files []string) Builtins {
	dirs := map[string]string{}
	for _, f := range files {
		if name, dir, ok := regimes.In(f); ok {
			if _, seen := dirs[name]; !seen {
				dirs[name] = dir
			}
		}
	}
	return func(name string) (string, error) {
		if !regimes.Is(name) {
			return "", regimes.Unknown(name)
		}
		if dir, ok := dirs[name]; ok {
			return dir, nil
		}
		return "", fmt.Errorf("the close's snapshot holds no files of the built-in basis %s", name)
	}
}

// BasisFolder is the folder of one of the setup's bases: a bare name
// (regimes.Bare) is a built-in, resolved by builtins (an unknown one an
// error naming the built-ins); anything else is a folder holding a
// plan.yaml, as LoadSetup resolved it (P10: the engine's own fixtures).
func BasisFolder(basis string, builtins Builtins) (string, error) {
	if !regimes.Bare(basis) {
		return basis, nil
	}
	if !regimes.Is(basis) {
		return "", regimes.Unknown(basis)
	}
	if builtins == nil {
		return "", fmt.Errorf("built-in basis %s: no run store to read it from", basis)
	}
	return builtins(basis)
}

// LoadPlans loads the setup's bases' plans (<base>/plan.yaml) on a registry
// with the compiler's built-ins: the one loop every caller that loads a
// setup's plans uses (a period's snapshot and run, the analysis of change,
// the setup's validation, the GUI). A built-in's plan records its name
// (plan.Plan.Builtin). No bases is an empty list.
func LoadPlans(setup reporting.Setup, builtins Builtins) ([]*plan.Plan, error) {
	reg := plan.NewRegistry()
	if err := Register(reg); err != nil {
		return nil, err
	}
	out := []*plan.Plan{}
	for _, b := range setup.Bases {
		dir, err := BasisFolder(b, builtins)
		if err != nil {
			return nil, err
		}
		p, err := plan.LoadWith(filepath.Join(dir, "plan.yaml"), reg)
		if err != nil {
			return nil, err
		}
		if regimes.Bare(b) {
			p.Builtin = b
		}
		out = append(out, p)
	}
	return out, nil
}

// Basis is the setup's bases: entry a plan was loaded from: a built-in's
// name, else its folder.
func Basis(p *plan.Plan) string {
	if p.Builtin != "" {
		return p.Builtin
	}
	return p.Dir
}
