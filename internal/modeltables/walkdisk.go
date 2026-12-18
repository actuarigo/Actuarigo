package modeltables

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// DiskReader is Reader on the local disk, nothing cached: the command
// line's. A chain is the files the engine's own load reads
// (yamlx.LoadMerged), and a linked line takes its parent's files as a run
// does (projection.InheritFromParents).
var DiskReader Reader = diskReader{}

type diskReader struct{}

func (diskReader) Read(path string) ([]byte, error)          { return yamlx.ReadFile(path) }
func (diskReader) ReadDir(dir string) ([]fs.DirEntry, error) { return os.ReadDir(dir) }

func (diskReader) Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (diskReader) Doc(path string) (any, bool) {
	raw, err := yamlx.ReadYAML(path)
	if err != nil {
		return nil, false
	}
	var doc any
	if yaml.Unmarshal(raw, &doc) != nil {
		return nil, false
	}
	return doc, true
}

func (d diskReader) Lines(path string) ([]Line, error) {
	raw, err := d.Read(path)
	if err != nil {
		return nil, err
	}
	var p struct {
		Lines []struct {
			Name           string `yaml:"name"`
			Product        string `yaml:"product"`
			Inforce        string `yaml:"inforce"`
			InforceLayout  string `yaml:"inforce_layout"`
			Assumptions    string `yaml:"assumptions"`
			StatutoryBasis string `yaml:"statutory_basis"`
			Nonforfeiture  string `yaml:"nonforfeiture"`
			NewSalesOf     string `yaml:"new_sales_of"`
			Reinsurance    any    `yaml:"reinsurance"`
		} `yaml:"lines_of_business"`
	}
	err = yaml.Unmarshal(raw, &p)
	in := make([]projection.Line, len(p.Lines))
	for i, l := range p.Lines {
		in[i] = projection.Line{Name: l.Name, Product: l.Product, Inforce: l.Inforce, InforceLayout: l.InforceLayout,
			Assumptions: l.Assumptions, Reserve: projection.ReserveSetting{StatutoryBasis: l.StatutoryBasis}, Nonforfeiture: l.Nonforfeiture, NewSalesOf: l.NewSalesOf}
		for _, t := range TreatyPaths(l.Reinsurance) {
			in[i].Reinsurance = append(in[i].Reinsurance, projection.TreatyFile{Path: t})
		}
	}
	inherited, _ := projection.InheritFromParents(in) // the run reports a refused parent
	out := make([]Line, len(p.Lines))
	for i, l := range p.Lines {
		out[i] = Line{Name: l.Name, Product: l.Product, Assumptions: l.Assumptions, StatutoryBasis: l.StatutoryBasis, Nonforfeiture: l.Nonforfeiture, Reinsurance: l.Reinsurance}
		if l.NewSalesOf == "" {
			continue
		}
		e := inherited[i]
		out[i].Product, out[i].Assumptions, out[i].StatutoryBasis, out[i].Nonforfeiture, out[i].Reinsurance = e.Product, e.Assumptions, e.Reserve.StatutoryBasis, e.Nonforfeiture, nil
		if len(e.Reinsurance) > 0 {
			files := make([]any, len(e.Reinsurance))
			for j, t := range e.Reinsurance {
				files[j] = t.Path
			}
			out[i].Reinsurance = files
		}
	}
	return out, err
}

func (diskReader) ExtendsChain(path string) []string { return mergedChain(path) }

func (diskReader) ProjectionChain(path string) []string { return mergedChain(path) }

// mergedChain is the files the load of path reads through extends, the
// file first; the file alone when the chain does not load.
func mergedChain(path string) []string {
	if _, sources, _, err := yamlx.LoadMerged(path, nil); err == nil && len(sources) > 0 {
		return sources
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return []string{filepath.Clean(path)}
	}
	return []string{abs}
}
