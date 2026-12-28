package period

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/scenarios"
)

// BoundInputs are only the period's explicitly snapshotted source bindings.
// Nearby files and projection economics never stand in for a market snapshot.
func (p *Period) BoundInputs() (map[string][]string, error) {
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, in := range inputs {
		if role, ok := strings.CutPrefix(in.Role, RoleInput); ok {
			out[role] = append(out[role], in.File)
		}
	}
	return out, nil
}

// MarketCurves reads curve names from the period's stored market snapshot,
// including its named/extended files, without projecting or reading a mutable
// model-folder candidate as the snapshot.
func (p *Period) MarketCurves() ([]string, error) {
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	selected := []Input{}
	markets := []Input{}
	for _, in := range inputs {
		if in.Role == RoleInput+"market" {
			markets = append(markets, in)
			selected = append(selected, in)
		} else if in.Role == RoleNamed {
			selected = append(selected, in)
		}
	}
	if len(markets) == 0 {
		return []string{}, nil
	}
	scratch, err := os.MkdirTemp("", "actuarigo-market-view-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	w, err := p.f.materialize(filepath.Join(scratch, "inputs"), selected)
	if err != nil {
		return nil, err
	}
	snapshot, err := scenarios.LoadSnapshotAsRun(w.at(markets[0].File))
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, curve := range snapshot.Curves {
		names = append(names, curve.Name)
	}
	return names, nil
}
