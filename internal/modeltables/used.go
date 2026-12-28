package modeltables

// The tables a model uses (XL2a item 1, D7): every table file its
// documents name (the Used-by walk, uses.go: its lines' and their
// treaties', its asset classes' and strategies', its run files'
// sensitivities' own copies, its reserve and nonforfeiture bases', its
// valuations' and every file they link), each once, and every prescribed
// table a run of the model reads with no file named (tables.Prescribed),
// but one a named file already is (the same bytes, or the same name and
// rows): that table is listed once, as the named file,
// as the functions beside each read declare it (assumptions.
// PrescribedTablesRead, assets.ReadsShippedTableK, compile.
// ReadsCSO2017LoadedANB). Ordered as the Tables view groups them: by kind
// (yamlx.TableKinds' order), then what it is for (none last), then name.

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/tables"
)

// UsedTable is one table a model uses.
type UsedTable struct {
	// Path is the table's file (absolute, clean); "" for a prescribed
	// table the program carries, whose path under tables/ is Prescribed.
	Path       string
	Prescribed string
	// From is where it is in words: its path from the model's folder, or
	// "prescribed" (the command line's second column).
	From string
	// Table is the table read, its Kind and For the effective tags (a
	// blank one filled from its folder, D15; the file is not changed).
	Table *tablebook.Table
	Tags  Tags
}

// UsedList is the tables a model uses, and the named files left out.
type UsedList struct {
	// Root is the model's folder.
	Root   string
	Tables []UsedTable
	// Notes say each named file left out and why: not on the disk, or not
	// a table this program reads.
	Notes []string
}

// UsedTables lists the tables the model whose projection file is model (the
// file holding its lines, absolute) uses, read through r.
func UsedTables(r Reader, model string) (*UsedList, error) {
	model = filepath.Clean(model)
	if !r.Exists(model) {
		return nil, fmt.Errorf("the model's projection file %s cannot be found", model)
	}
	out := &UsedList{Root: ModelFolder(model)}
	sk := NewSkip(r, model, model)
	links := LineLinks(r, model)
	links = append(links, ClassLinks(r, model)...)
	links = append(links, StrategyLinks(r, model)...)
	var sensFiles []string
	for _, rf := range sk.Runs {
		if p := strings.TrimSpace(rf.RF.Sensitivities); p != "" {
			if f := filepath.Clean(yamlx.Resolve(filepath.Dir(rf.Path), p)); !slices.Contains(sensFiles, f) {
				sensFiles = append(sensFiles, f)
			}
		}
	}
	for _, f := range sensFiles {
		links = append(links, SensitivityLinks(r, f)...)
	}
	links = append(links, ReserveLinks(r, model, sk)...)
	vw := valuationWalk(r, model, sk)
	links = append(links, vw.out...)

	seen := map[string]bool{}
	// The named tables' bytes, and their names with their rows'
	// fingerprints: a prescribed table a named file already is (the
	// program's own file, named by its path) is listed once, as the named
	// file, which carries the model's file record.
	namedBytes := map[string]bool{}
	namedRows := map[string]bool{}
	for _, ln := range links {
		if seen[ln.Path] {
			continue
		}
		seen[ln.Path] = true
		rel := relFrom(out.Root, ln.Path)
		raw, err := r.Read(ln.Path)
		if err != nil {
			out.Notes = append(out.Notes, rel+" is named by the model but is not on the disk: left out.")
			continue
		}
		t, err := tablebook.ParseTable(raw)
		if err != nil {
			out.Notes = append(out.Notes, rel+" is not a table this program reads ("+err.Error()+"): left out.")
			continue
		}
		out.Tables = append(out.Tables, UsedTable{Path: ln.Path, From: rel, Table: t, Tags: EffectiveTags(out.Root, ln.Path, t.Metadata)})
		namedBytes[string(raw)] = true
		namedRows[t.Metadata.Name+"\x00"+tablebook.RowsSHA256(t)] = true
	}

	for _, p := range prescribedRead(r, model, sk, sensFiles, vw.files) {
		raw, ok := prescribedBytes(p)
		if !ok {
			continue
		}
		t, err := tablebook.ParseTable(raw)
		if err != nil {
			return nil, fmt.Errorf("the prescribed table %s: %w", p, err)
		}
		if namedBytes[string(raw)] || namedRows[t.Metadata.Name+"\x00"+tablebook.RowsSHA256(t)] {
			continue // a named file is this table: listed once, as that file
		}
		out.Tables = append(out.Tables, UsedTable{Prescribed: p, From: "prescribed", Table: t, Tags: EffectiveTags("", "", t.Metadata)})
	}
	SortByTag(out.Tables)
	return out, nil
}

// relFrom is a file's path from the model's folder root, with /; a file
// outside it, its path from there all the same (../tables/x.csv).
func relFrom(root, p string) string {
	if rel, err := filepath.Rel(root, p); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(p)
}

// prescribedBytes are a prescribed table's bytes: the shipped library's
// copy, the same bytes (tables.Library holds every file of
// tables.Prescribed), so that only the engine's read sites read
// tables.Prescribed.
func prescribedBytes(p string) ([]byte, bool) {
	t, ok := LibraryAt(p)
	if !ok {
		return nil, false
	}
	return t.Raw, true
}

// prescribedRead are the prescribed tables (paths under tables/) a run of
// the model reads, each once, in tables.Prescribed's order: VM-20's
// prudent-estimate mortality tables for its lines' and sensitivities'
// liability files, Table K for its classes', strategies' and valuations'
// asset files, the 2017 CSO loaded ANB for its valuations.
func prescribedRead(r Reader, model string, sk *Skip, sensFiles, valuationFiles []string) []string {
	read := map[string]bool{}
	// The liability files: the lines' assumptions, and every sensitivity's
	// file (the run files' sensitivities, and any a valuation names: a
	// prudent estimate).
	var liability []string
	if lines, err := r.Lines(model); err == nil {
		for _, l := range lines {
			if l.Assumptions != "" {
				liability = append(liability, yamlx.Resolve(filepath.Dir(model), l.Assumptions))
			}
		}
	}
	for _, f := range valuationFiles {
		if doc, ok := r.Doc(f); ok && DocHas(doc, "sensitivities") && !slices.Contains(sensFiles, f) {
			sensFiles = append(sensFiles, f)
		}
	}
	for _, f := range sensFiles {
		list, err := runner.LoadSensitivities(f)
		if err != nil {
			continue
		}
		for _, x := range list {
			if x.AllLines != "" {
				liability = append(liability, x.AllLines)
			}
			for _, line := range x.LineOrder {
				if f := x.Lines[line]; f != "" {
					liability = append(liability, f)
				}
			}
		}
	}
	for _, f := range unique(liability) {
		for _, p := range assumptions.PrescribedTablesRead(f) {
			read[p] = true
		}
	}
	// The asset files: the classes' assumptions, the strategies' files and
	// every file the valuations link (asset rules, overlays).
	var assetFiles []string
	if classes, strategies, err := Assets(r, model); err == nil {
		for _, c := range append(classes, strategies...) {
			if c.File != "" {
				assetFiles = append(assetFiles, yamlx.Resolve(filepath.Dir(model), c.File))
			}
		}
	}
	assetFiles = append(assetFiles, valuationFiles...)
	for _, f := range unique(assetFiles) {
		if assets.ReadsShippedTableK(f) {
			read[tables.TableK] = true
			break
		}
	}
	for _, v := range Valuations(r, model) {
		if s, _, err := reporting.ReadSetup(v.File, v.Name); err == nil && compile.ReadsCSO2017LoadedANB(s) {
			read[tables.CSO2017LoadedANB] = true
			break
		}
	}
	var out []string
	for _, l := range Library() {
		if read[l.Path] {
			out = append(out, l.Path)
		}
	}
	return out
}

func unique(xs []string) []string {
	var out []string
	for _, x := range xs {
		x = filepath.Clean(x)
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// SortByTag orders tables as the Tables view groups them (D14): by kind in
// yamlx.TableKinds' order, then what they are for (case-blind, a table for
// nothing after the rest of its kind, as the view's Other), then name
// (the header's, else the file's; case-blind), then the model's own files
// before the prescribed tables, then where it is.
func SortByTag(ts []UsedTable) {
	rank := func(kind string) int {
		if i := slices.Index(yamlx.TableKinds, kind); i >= 0 {
			return i
		}
		return len(yamlx.TableKinds)
	}
	sort.SliceStable(ts, func(i, j int) bool {
		a, b := ts[i], ts[j]
		if ra, rb := rank(a.Tags.Kind), rank(b.Tags.Kind); ra != rb {
			return ra < rb
		}
		fa, fb := strings.ToLower(a.Tags.For), strings.ToLower(b.Tags.For)
		if (fa == "") != (fb == "") {
			return fb == ""
		}
		if fa != fb {
			return fa < fb
		}
		if na, nb := strings.ToLower(a.Name()), strings.ToLower(b.Name()); na != nb {
			return na < nb
		}
		if (a.Path == "") != (b.Path == "") {
			return a.Path != "" // a model's own file before a prescribed table of its name
		}
		return a.From < b.From
	})
}

// Name is the table's name: its header's, else its file's name.
func (t UsedTable) Name() string {
	if t.Table != nil && t.Table.Metadata.Name != "" {
		return t.Table.Metadata.Name
	}
	if t.Path != "" {
		return filepath.Base(t.Path)
	}
	return filepath.Base(t.Prescribed)
}
