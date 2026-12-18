package modeltables

// Export to Excel (XL2a item 3, D3, P6): every table a model uses
// (UsedTables) written as one workbook, one tab per table in
// internal/tablebook's layout, and nothing else (no contents page, no
// cover). Each tab carries its effective tags in its Kind and For rows (a
// tag its folder fills in is written as a tag; the model's file is not
// changed) and hidden defined names with the file from the model's
// folder and fingerprints of its rows and settings, so an import can tell
// which table it was and whether it changed since. Nothing is written to
// the model.
// The GUI's Export to Excel… and actuarigo workbook export call Export.

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// The hidden defined names each exported tab carries (P6), scoped to it.
const (
	// NameFile is the table's file, its path from the model's folder with
	// /; for a prescribed table, PrescribedFile and its path under the
	// program's tables/.
	NameFile = "actuarigo_file"
	// NameRows is the fingerprint of the table's rows as exported:
	// tablebook.ProtectedRowsSHA256, so a text code such as plan 2.0 is
	// recorded as written (an older export recorded tablebook.RowsSHA256).
	NameRows = "actuarigo_rows"
	// NameSettings is the fingerprint of the exported settings and notes.
	NameSettings = "actuarigo_settings"
	// PrescribedFile starts NameFile's text for a prescribed table: no
	// file of the model holds it.
	PrescribedFile = "prescribed:"
)

// ExportTab is one tab written: its sheet name and where its table is
// (the table's path from the model's folder, or "prescribed").
type ExportTab struct {
	Sheet string `json:"sheet"`
	From  string `json:"from"`
}

// ExportResult is what an export did, in plain words for the GUI and the
// command line to show as given.
type ExportResult struct {
	// File is the workbook written (absolute).
	File string      `json:"file"`
	Tabs []ExportTab `json:"tabs"`
	// Words is the one line: how many tables went where.
	Words string `json:"words"`
	// Notes are the named files left out, one line each.
	Notes []string `json:"notes"`
}

// ErrExists is Export's error for a workbook already at the path when it
// may not overwrite one.
var ErrExists = errors.New("a file is already there")

// Export writes the tables the model whose projection file is model uses
// (read through r) to the workbook at out (absolute), written through
// files (atomically). An existing file at out is overwritten only when
// overwrite is set; else ErrExists, wrapped with its path. A model that uses
// no table writes nothing and is an error.
func Export(r Reader, files Files, model, out string, overwrite bool) (*ExportResult, error) {
	if !strings.EqualFold(filepath.Ext(out), ".xlsx") {
		return nil, fmt.Errorf("%s: an export is an Excel workbook, a file ending .xlsx", filepath.Base(out))
	}
	if !overwrite && files.Exists(out) {
		return nil, fmt.Errorf("%s: %w (give another name, or overwrite it)", out, ErrExists)
	}
	list, err := UsedTables(r, model)
	if err != nil {
		return nil, err
	}
	res := &ExportResult{File: out, Tabs: []ExportTab{}, Notes: list.Notes}
	if res.Notes == nil {
		res.Notes = []string{}
	}
	if len(list.Tables) == 0 {
		return res, errors.New("the model uses no tables, so there is nothing to export")
	}
	entries, notes, err := ExportEntries(list)
	if err != nil {
		return nil, err
	}
	res.Notes = append(res.Notes, notes...)
	taken := map[string]bool{}
	for i, e := range entries {
		res.Tabs = append(res.Tabs, ExportTab{Sheet: tablebook.SheetName(e.Table.Metadata.Name, e.File, taken), From: list.Tables[i].From})
	}
	var b bytes.Buffer
	if err := tablebook.WriteWorkbook(&b, entries); err != nil {
		return nil, err
	}
	if err := files.Write(out, b.Bytes()); err != nil {
		return nil, err
	}
	res.Words = fmt.Sprintf("%s written to %s in %s.", countWords(len(res.Tabs), "table"), filepath.Base(out), filepath.Dir(out))
	return res, nil
}

// exportRowsFingerprint is the NameRows record of a table as exported: its
// rows' fingerprint with text codes as written.
func exportRowsFingerprint(t *tablebook.Table) string {
	return tablebook.ProtectedRowsSHA256(t, tablebook.RowsSHA256(t))
}

// ExportEntries are the workbook's tabs for the tables listed, in order:
// each table with its effective tags and its hidden names. notes say
// each tab whose file record could not be written (a path too long for a
// defined name): an import matches that tab by its name.
func ExportEntries(list *UsedList) (out []tablebook.Entry, notes []string, err error) {
	for _, u := range list.Tables {
		t := *u.Table
		if u.Tags.KindFromFolder {
			t.Metadata.Kind = u.Tags.Kind
		}
		if u.Tags.ForFromFolder {
			t.Metadata.For = u.Tags.For
		}
		file := u.From
		if u.Path == "" {
			file = PrescribedFile + u.Prescribed
		}
		names := []xlsx.DefinedName{
			{Name: NameRows, Formula: xlsx.TextFormula(exportRowsFingerprint(&t)), Hidden: true},
			{Name: NameSettings, Formula: xlsx.TextFormula(exportSettingsFingerprint(&t, u.Tags)), Hidden: true},
		}
		if f := (xlsx.DefinedName{Name: NameFile, Formula: xlsx.TextFormula(file), Hidden: true}); xlsx.CheckDefinedName(f) == nil {
			names = append([]xlsx.DefinedName{f}, names...)
		} else {
			notes = append(notes, u.From+": its path is too long to record on its tab (a workbook keeps at most 255 characters there), so an import matches the tab by the table's name.")
		}
		name := u.Path
		if name == "" {
			name = u.Prescribed
		}
		out = append(out, tablebook.Entry{Table: &t, File: name, Names: names})
	}
	return out, notes, nil
}

// countWords is n and a noun, singular for one: "1 table", "12 tables".
func countWords(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// ExportName is the name the GUI's export offers in folder dir for the
// model whose folder is root: "<model folder's name> tables.xlsx", a name
// taken there getting " (2)", " (3)" (FreeName).
func ExportName(files Files, dir, root string) string {
	return filepath.Base(FreeName(files, filepath.Join(dir, filepath.Base(root)+" tables.xlsx")))
}

// FreeName is p, or p with " (2)", " (3)"… before its extension when a
// file is there already.
func FreeName(files Files, p string) string {
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	for i := 1; ; i++ {
		q := p
		if i > 1 {
			q = stem + " (" + strconv.Itoa(i) + ")" + ext
		}
		if !files.Exists(q) {
			return q
		}
	}
}
