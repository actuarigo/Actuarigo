package runner

import (
	"errors"
	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

type StructureInspection struct {
	Structure *projection.Structure
	Findings  []Finding
}

// InspectStructure reads the same assignments and partition findings as a
// run, without projecting. It retains the findings when a partition fails,
// so the Structure page can show the problem and let the user correct it.
func InspectStructure(o Options) (*StructureInspection, error) {
	sh, _, err := load(o, newRunInputs())
	if sh.structure != nil && len(sh.structureFindings) == 0 {
		var pool *assets.Config
		if sh.pool != nil {
			var loadErr error
			pool, loadErr = assets.LoadPool(*sh.pool, sh.assetOptions())
			err = errors.Join(err, loadErr)
		}
		sh.structureFindings = checkPartitions(&sh.settings, sh.structure, pool)
	}
	return &StructureInspection{Structure: sh.structure, Findings: sh.structureFindings}, err
}
