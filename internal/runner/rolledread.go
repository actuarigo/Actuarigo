package runner

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Rolled is a model's rolled snapshot at month T as the bytes RollSnapshot
// wrote: each in-force line's records and layout (rolled/<line>/), the
// interest scenarios seen from T when the model reads an interest file,
// and whether the company's holdings were rolled (rolled/assets/). It is
// what the analysis of change's expected rung (reporting/aoc) and a plan's
// snapshot with source: rolled (reporting/compile) both read: one call.
type Rolled struct {
	T     int
	Lines []RolledLine // the model's lines with an in-force file, in order
	// Scenarios is nil when the model names no interest scenario file.
	Scenarios *RolledScenarios
	Assets    bool
	// HoldingsRefused is why the holdings were not rolled, with
	// RollOptions.HoldingsOptional (RollResult.HoldingsRefused).
	HoldingsRefused error
	Segments        []RolledSegment
}

// RolledLine is one line's rolled in-force file and its layout.
type RolledLine struct {
	Line            string
	Inforce, Layout []byte
}

// RolledScenarios are the interest scenarios seen from T: Base is the
// files' name without extension (interest_t<T>), Layout the .yaml, Data the
// .csv beside it.
type RolledScenarios struct {
	Base         string
	Layout, Data []byte
}

// Roll writes the model's rolled snapshot at month t under dir
// and reads back what it wrote: a plan's source: rolled snapshot. This reporting
// entry point opts in to actual-held company settlement; the CLI's RollSnapshot
// retains its ordinary single-pass behavior.
func (m *Model) Roll(t int, dir string) (*Rolled, error) {
	return m.RollWith(t, dir, RollOptions{HeldAssets: true})
}

// RollWith is Roll with RollSnapshotWith's choices: the analysis of
// change's expected rung rolls with HoldingsOptional (VB01_12b), on the
// same call a plan's source: rolled snapshot makes.
func (m *Model) RollWith(t int, dir string, ro RollOptions) (*Rolled, error) {
	res, err := RollSnapshotWith(m.o, t, dir, ro)
	if err != nil {
		return nil, err
	}
	r := &Rolled{T: t, HoldingsRefused: res.HoldingsRefused, Segments: res.Segments}
	data, lay := rolledInforceFiles(t)
	for _, l := range m.lines {
		if l.Inforce == "" {
			continue // a new business line: nothing in force at the valuation date
		}
		body, err := yamlx.ReadFile(filepath.Join(dir, "rolled", l.Name, data))
		if err != nil {
			return nil, lineErr(l.Name, err)
		}
		layBody, err := yamlx.ReadFile(filepath.Join(dir, "rolled", l.Name, lay))
		if err != nil {
			return nil, lineErr(l.Name, err)
		}
		r.Lines = append(r.Lines, RolledLine{Line: l.Name, Inforce: body, Layout: layBody})
	}
	if ir := m.sh.settings.InterestRates; ir != nil && ir.LayoutFile != "" {
		base := fmt.Sprintf("interest_t%d", t)
		yb, err := yamlx.ReadFile(filepath.Join(dir, "rolled", "scenarios", base+".yaml"))
		if err != nil {
			return nil, err
		}
		cb, err := yamlx.ReadFile(filepath.Join(dir, "rolled", "scenarios", base+".csv"))
		if err != nil {
			return nil, err
		}
		r.Scenarios = &RolledScenarios{Base: base, Layout: yb, Data: cb}
	}
	if _, err := os.Stat(filepath.Join(dir, "rolled", "assets")); err == nil {
		r.Assets = true
	}
	return r, nil
}

// Line is the rolled files of the line, nil when it has none.
func (r *Rolled) Line(name string) *RolledLine {
	for i := range r.Lines {
		if r.Lines[i].Line == name {
			return &r.Lines[i]
		}
	}
	return nil
}
