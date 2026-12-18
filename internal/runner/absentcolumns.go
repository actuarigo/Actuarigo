package runner

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// absentRecord is a column a format names that its file lacks, as a run
// read it (layout.Reader.Absent): Of is what read the file (a line, or a
// portfolio and class), What the kind of file and its name ("in-force
// file", "holdings file mortgages.csv"), File its path.
type absentRecord struct {
	Of, What, File string
	layout.AbsentColumn
}

// line is the record's run log line: what the input read in its place,
// the column headed with its own name (a note), the format's value for a
// blank (a warning, with the value) or blank (a warning).
func (a absentRecord) line() string {
	input := a.label()
	if a.Attribute {
		input = "attribute " + a.Name
	}
	head := fmt.Sprintf("%s: the %s has no column %q (%s)", a.Of, a.What, a.Heading, input)
	switch {
	case a.ReadFrom != "":
		return fmt.Sprintf("note        %s: read from its column %q", head, a.ReadFrom)
	case a.Blank != "":
		return fmt.Sprintf("warning     %s: every record reads the format's value for a blank, %s", head, a.Blank)
	}
	return fmt.Sprintf("warning     %s: read blank", head)
}

// label is the input's label (Premium for modal_premium), as the run
// log's other warnings name inputs (BlankField.Label): from the in-force
// field catalog for an in-force file, else the asset records' catalogs; an
// attribute keeps its own name (the user's).
func (a absentRecord) label() string {
	cats := assets.Catalogs()
	if strings.Contains(a.What, "in-force file") {
		cats = []*layout.Catalog{projection.InforceCatalog()}
	}
	for _, c := range cats {
		if i := c.Field(a.Name); i >= 0 && c.Fields[i].Label != "" {
			return c.Fields[i].Label
		}
	}
	return a.Name
}

// reads is what the input read in its place, in the manifest's words.
func (a absentRecord) reads() string {
	switch {
	case a.ReadFrom != "":
		return "column " + a.ReadFrom
	case a.Blank != "":
		return "the format's value for a blank, " + a.Blank
	}
	return "blank"
}

// absentOf are the records of absent, for of, what and the file's path.
func absentOf(of, what, file string, absent []layout.AbsentColumn) []absentRecord {
	out := make([]absentRecord, len(absent))
	for i, a := range absent {
		out[i] = absentRecord{Of: of, What: what, File: file, AbsentColumn: a}
	}
	return out
}

// absentLines are the run log's lines on the columns a format names that
// its file lacks, one per input, for subject (a line or a portfolio's
// class) and what (the kind of file). None when the file has every column,
// so a run whose files do is logged as before. A record of the run, never
// a stop.
func absentLines(subject, what string, absent []layout.AbsentColumn) []string {
	var out []string
	for _, r := range absentOf(subject, what, "", absent) {
		out = append(out, r.line())
	}
	return out
}

// poolAbsent are the absent columns of an asset pool's files as loaded:
// each class's holdings, companion and cash flow files, and the strategy's
// universe.
func poolAbsent(a *assets.Config) []absentRecord {
	if a == nil {
		return nil
	}
	var out []absentRecord
	for _, p := range a.Pool.Portfolios {
		for _, f := range p.Files {
			out = append(out, absentOf(p.Name+" "+f.Class, f.Role+" file "+filepath.Base(f.File), f.File, f.Absent)...)
		}
	}
	if s := a.Pool.Strategy; s != nil && s.Universe != nil {
		out = append(out, absentOf("strategy "+s.Name, "universe file "+filepath.Base(s.Universe.File), s.Universe.File, s.Universe.Absent)...)
	}
	return out
}

// noteAbsent records absent columns the run read, for its manifest
// (Manifest.AbsentColumns) and a close's run log (Model.AbsentLines);
// a record already noted (the same file read again: another scenario, a
// sensitivity, a stored result) is noted once.
func (r *runInputs) noteAbsent(recs ...absentRecord) {
	if r = r.root(); r == nil || len(recs) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range recs {
		if !slices.Contains(r.absent, a) {
			r.absent = append(r.absent, a)
		}
	}
}

// absentNoted are the absent columns the run noted, in a fixed order: by
// what read the file, the file, then the input.
func (r *runInputs) absentNoted() []absentRecord {
	if r = r.root(); r == nil {
		return nil
	}
	r.mu.Lock()
	out := slices.Clone(r.absent)
	r.mu.Unlock()
	slices.SortStableFunc(out, func(a, b absentRecord) int {
		return cmp.Or(cmp.Compare(a.Of, b.Of), cmp.Compare(a.File, b.File), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// AbsentLines are a close's run log lines on the columns a format names
// that the model's files lack: each in-force line's file through its
// format, each asset class's files and the strategy's universe file (read
// again here, so a close run from its caches says them too), with those
// the run noted besides (a parent's in-force file a linked line reads). One
// line per input, in a fixed order; none when every file has its columns.
func (m *Model) AbsentLines() []string {
	recs := m.sh.inputs.absentNoted()
	for _, l := range m.lines {
		if l.Inforce == "" || l.InforceLayout == "" {
			continue
		}
		lay, err := projection.LoadInforceLayout(l.InforceLayout)
		if err != nil {
			continue
		}
		f, err := yamlx.Open(l.Inforce)
		if err != nil {
			continue
		}
		ir, err := projection.NewInforceReader(f, lay)
		f.Close()
		if err != nil {
			continue
		}
		recs = append(recs, absentOf(l.Name, "in-force file", l.Inforce, ir.Absent())...)
	}
	if m.sh.pool != nil {
		for _, fi := range m.sh.pool.AbsentColumns() {
			recs = append(recs, absentOf(fi.Portfolio+" "+fi.Class, fi.Role+" file "+filepath.Base(fi.File), fi.File, fi.Absent)...)
		}
	}
	// The strategies the close's asset solves run: the pool's, and each
	// block's own (segmentHoldingsEntry), once each.
	var names []string
	if m.sh.pool != nil && m.sh.pool.Strategy != nil {
		names = append(names, m.sh.pool.Strategy.Name)
	}
	if st := m.sh.structure; st != nil {
		for _, b := range st.Blocks {
			if b.Strategy != "" && !slices.Contains(names, b.Strategy) {
				names = append(names, b.Strategy)
			}
		}
	}
	for _, st := range m.sh.settings.Strategies {
		if !slices.Contains(names, st.Name) {
			continue
		}
		spec := assets.PoolSpec{Strategy: &assets.StrategyRef{Name: st.Name, File: st.File}}
		if u := spec.UniverseAbsent(); u != nil {
			recs = append(recs, absentOf("strategy "+st.Name, "universe file "+filepath.Base(u.File), u.File, u.Absent)...)
		}
	}
	var out []string
	var seen []absentRecord
	slices.SortStableFunc(recs, func(a, b absentRecord) int {
		return cmp.Or(cmp.Compare(a.Of, b.Of), cmp.Compare(a.File, b.File), cmp.Compare(a.Name, b.Name))
	})
	for _, r := range recs {
		if !slices.Contains(seen, r) {
			seen = append(seen, r)
			out = append(out, r.line())
		}
	}
	return out
}
