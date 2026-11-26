package period

import (
	"errors"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"os"
	"path/filepath"
)

// RuntimeFile is unsigned diagnostic evidence, excluded from Hash and Verify.
const RuntimeFile = "_runtime.yaml"

type RuntimeReadback struct {
	Snapshot string                   `yaml:"snapshot,omitempty" json:"snapshot,omitempty"`
	Nodes    []rungraph.ProgressEvent `yaml:"nodes" json:"nodes"`
}

func writeRuntime(dir string, rep *rungraph.Report, snapshot ...string) error {
	identity := ""
	if len(snapshot) > 0 {
		identity = snapshot[0]
	}
	raw, err := yamlMarshal(RuntimeReadback{Snapshot: identity, Nodes: rep.Progress()})
	if err != nil {
		return err
	}
	return yamlx.WriteFileAtomic(filepath.Join(dir, RuntimeFile), raw, 0o644)
}
func (p *Period) ReadProgress(options ReadbackOptions) (*RuntimeReadback, error) {
	o := options.defaults()
	raw, err := o.ReadFile(filepath.Join(p.Dir, RuntimeFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out RuntimeReadback
	if _, err := yamlx.Parse(raw, RuntimeFile, &out); err != nil {
		return nil, err
	}
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	if out.Snapshot == "" || out.Snapshot != DisplaySnapshotKey(inputs) {
		return nil, nil
	}
	graph, err := p.ReadDisplayGraph(options)
	if err != nil {
		return nil, err
	}
	if graph == nil {
		return nil, nil
	}
	return &out, nil
}
