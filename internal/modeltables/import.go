package modeltables

// Importing tables from a workbook (XL2b; XL_overview D8 to D12, P2, P3,
// P6): a workbook's table tabs matched to the model's tables, each put in
// exactly one category, the whole said in one report of words (the GUI and
// the command line show it as given), and then, when the user applies it,
// the tables written, each file through the atomic write.
//
// Matching (P6, D9). An import matches a tab first by its origin record
// (the hidden names an export writes, NameFile and NameRows) when its
// path is a file of this model, else by name among the model's tables. A
// re-import from OLD matches first among the model's tables whose
// "# workbook:" is OLD's file name, by name; a tab it does not find there
// is matched as an import matches it: a table already in the model is
// never New. A match without changes is Unchanged; nothing is written for it (its record does not
// move); one with other rows is an update of that table, under D10's rule.
// So nothing rests on the hidden names surviving a save in another
// program. Two or more of the model's tables of a tab's name: the tab is
// not imported. No match: a new table, tables/<name as a file name>.csv,
// _2 on a taken name (P3).
//
// Only a file inside the model's folder is ever matched, written or
// counted as the model's table: a file the model names outside its folder
// (a shipped table in the program's folder) is never written.
//
// Nothing is deleted, moved or renamed; nothing is written before Apply,
// and Apply writes nothing when a table edited in Actuarigo would be
// overwritten without the explicit choice (D10).

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Today is the date an import records ("# imported:"), YYYY-MM-DD.
var Today = func() string { return time.Now().Format(yamlx.DateLayout) }

// The categories a table tab falls into, in their order of precedence.
const (
	CatUnreadable = "unreadable" // Can't be read
	CatSeveral    = "several"    // Several matches
	CatEdited     = "edited"     // Overwriting needs approval
	CatNew        = "new"        // New
	CatReshaped   = "reshaped"   // Reshaped
	CatChanged    = "changed"    // Values changed
	CatUnchanged  = "unchanged"  // Unchanged
	// CatPrescribed: a prescribed tab the same as the program's own copy,
	// left out (said once).
	CatPrescribed = "prescribed"
)

// ModelTable is one of the model's tables (This model's list: the files its
// documents name and every CSV under its tables/ folder): its file
// (absolute) and the places that use it, in words.
type ModelTable struct {
	File   string   `json:"file"`
	UsedBy []string `json:"used_by,omitempty"`
}

// ImportRequest is an import or a re-import: the model's folder, its
// tables, the workbook's path and, for a re-import, the old workbook's file
// name (any folder is dropped; the file need not exist any more). Uses says
// the tables' UsedBy are known (the report then says Used by for each).
type ImportRequest struct {
	Root     string
	Tables   []ModelTable
	Workbook string
	Old      string
	Uses     bool
	// Confirm: applying, the tables edited in Actuarigo that the report
	// shown said would be overwritten are ConfirmedEdits (their files); an
	// apply that works out another set writes nothing (D10: an edit made
	// after the report was shown is never overwritten unseen).
	Confirm        bool
	ConfirmedEdits []string
}

// ImportTab is what one table tab would do.
type ImportTab struct {
	Sheet    string `json:"sheet"`
	Name     string `json:"name"`
	Category string `json:"category"`
	// File is the model's file it writes or matched (absolute; "" when it
	// writes none), Link that file from the model's folder.
	File   string   `json:"file,omitempty"`
	Link   string   `json:"link,omitempty"`
	UsedBy []string `json:"used_by,omitempty"`
	// Why is what changed since the table was recorded (Your edits will be
	// lost), Change what the workbook's copy changes, Note a line of its
	// own (a prescribed table's).
	Why    string `json:"why,omitempty"`
	Change string `json:"change,omitempty"`
	Note   string `json:"note,omitempty"`
	// Moved: an unchanged table of a re-import whose record (its
	// provenance lines only) moves to the new workbook.
	Moved bool `json:"moved,omitempty"`

	table *tablebook.Table
	cur   yamlx.TableMetadata // the matched file's header lines
	// An earlier workbook record cannot verify local changes.
	unverifiedSettings, unverifiedText bool
	// fromOld: a re-import's tab matched among the tables recorded from
	// OLD (only such a table's record moves when it is unchanged).
	fromOld bool
	// An unchanged file's fingerprints for moving its import record.
	currentValues, currentRows string
}

// ReportLine is one line of a report's section, with the lines under it.
type ReportLine struct {
	Text string   `json:"text"`
	Sub  []string `json:"sub,omitempty"`
	// File is the model's file the line is about, absolute ("" for none).
	File string `json:"file,omitempty"`
}

// ReportSection is one section of the report, in order. Loud is the
// section for tables that need overwrite approval: the GUI draws it
// first, in amber; the command line prints its heading in capitals. More are names said only on request (the
// unchanged tables: the GUI's disclosure, the command line's -v).
type ReportSection struct {
	ID      string       `json:"id"`
	Heading string       `json:"heading"`
	Loud    bool         `json:"loud,omitempty"`
	Lines   []ReportLine `json:"lines"`
	More    []string     `json:"more,omitempty"`
}

// ImportReport is what an import or a re-import would do, in words.
type ImportReport struct {
	// Workbook is the workbook's file name, Path its path; Old the old
	// workbook's file name for a re-import.
	Workbook string `json:"workbook"`
	Path     string `json:"path"`
	Old      string `json:"old,omitempty"`
	Reimport bool   `json:"reimport,omitempty"`
	// Title is the report's head ("Import from Q3 assumptions.xlsx").
	Title    string          `json:"title"`
	Sections []ReportSection `json:"sections"`
	Tabs     []ImportTab     `json:"tabs"`
	// ToApply is how many tables applying writes, Edited how many of them
	// need overwrite approval, Unreadable how many tabs cannot be read.
	ToApply int `json:"to_apply"`
	Edited  int `json:"edited"`
	// Moved is how many unchanged tables of a re-import have their record
	// moved to the new workbook (their provenance lines only).
	Moved      int `json:"moved,omitempty"`
	Unreadable int `json:"unreadable"`
	// Button is the apply button's words ("Import 5 tables", "Re-import
	// and overwrite 3 edited tables"); Nothing what is said in its place
	// when there is nothing to apply.
	Button  string `json:"button,omitempty"`
	Nothing string `json:"nothing,omitempty"`

	// writes are the files Apply writes, built with the report; uses
	// whether Used by is known.
	writes                             []importWrite
	uses                               bool
	unverifiedSettings, unverifiedText bool
}

// HasUnverifiedChanges says whether an earlier workbook record leaves
// uncertainty about local changes a replacement might overwrite.
func (r *ImportReport) HasUnverifiedChanges() bool {
	return r.unverifiedSettings || r.unverifiedText
}

type importWrite struct {
	file string
	data []byte
	tab  int
}

// ImportResult is what applying did.
type ImportResult struct {
	Report *ImportReport `json:"report"`
	// Written are the files written (absolute), in the report's order.
	Written []string `json:"written"`
	// Stopped: edits would have been overwritten without the choice, or
	// the tables edited are not those the report shown named (Reopen: show
	// the report again); nothing was written.
	Stopped bool `json:"stopped,omitempty"`
	Reopen  bool `json:"reopen,omitempty"`
	// Words is the one line of what was done.
	Words string `json:"words"`
}

// ImportTables are the model's tables an import matches among, the same
// for the GUI and the command line: every table file the documents of the
// model whose projection file is model name (UsedTables' named files, the
// Used-by walk's places) and every CSV under its tables/ folder
// (TableFiles), each once. Used by is left to the caller: its words are the
// GUI's pages' labels.
func ImportTables(r Reader, model string) ([]ModelTable, error) {
	list, err := UsedTables(r, model)
	if err != nil {
		return nil, err
	}
	var out []ModelTable
	seen := map[string]bool{}
	add := func(f string) {
		if f = filepath.Clean(f); !seen[f] {
			seen[f] = true
			out = append(out, ModelTable{File: f})
		}
	}
	for _, t := range list.Tables {
		if t.Path != "" {
			add(t.Path)
		}
	}
	for _, f := range TableFiles(r.ReadDir, list.Root) {
		add(f)
	}
	return out, nil
}

// PlanImport reads the workbook and works out, without writing anything,
// what importing it into the model would do.
func PlanImport(files Files, req ImportRequest) (*ImportReport, error) {
	if req.Root == "" {
		return nil, errors.New("open a model first: tables are imported into the model's tables folder")
	}
	if strings.TrimSpace(req.Workbook) == "" {
		return nil, errors.New("choose a workbook to import")
	}
	if err := recordedOld(files, req); err != nil {
		return nil, err
	}
	wb, err := tablebook.ReadWorkbook(req.Workbook)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be imported: %w", filepath.Base(req.Workbook), err)
	}
	return plan(files, req, wb), nil
}

// recordedOld refuses a re-import whose old workbook no table of the model
// records (D9 matches only among its tables, so every tab would be New, a
// copy beside the tables it was meant to update), naming the workbooks the
// model's tables do record (the GUI's first pick offers only those).
func recordedOld(files Files, req ImportRequest) error {
	if req.Old == "" {
		return nil
	}
	old := filepath.Base(strings.ReplaceAll(req.Old, `\`, "/"))
	var names []string
	for _, w := range Workbooks(files, req.Root, req.Tables) {
		if strings.EqualFold(w.Name, old) {
			return nil
		}
		names = append(names, w.Name+" ("+w.Words+")")
	}
	if len(names) == 0 {
		return errors.New("no table in this model records " + old + " as the workbook it was imported from, and none records a workbook yet: bring tables in with an import first")
	}
	return errors.New("no table in this model records " + old + " as the workbook it was imported from; the workbooks its tables record: " + strings.Join(names, "; "))
}

// ApplyImport works out the import again (the workbook and the model as they
// are now) and writes it: every table but those that cannot be read, those
// with several matches and those unchanged, each file through the atomic
// write. With tables edited in Actuarigo among them and no overwriteEdits,
// it writes nothing and says which (D10).
func ApplyImport(files Files, req ImportRequest, overwriteEdits bool) (*ImportResult, error) {
	rep, err := PlanImport(files, req)
	if err != nil {
		return nil, err
	}
	res := &ImportResult{Report: rep, Written: []string{}}
	if req.Confirm {
		var now []string
		for _, t := range rep.Tabs {
			if t.Category == CatEdited {
				now = append(now, filepath.Clean(t.File))
			}
		}
		saw := make([]string, 0, len(req.ConfirmedEdits))
		for _, f := range req.ConfirmedEdits {
			saw = append(saw, filepath.Clean(f))
		}
		slices.Sort(now)
		slices.Sort(saw)
		if !slices.Equal(slices.Compact(now), slices.Compact(saw)) {
			res.Stopped, res.Reopen = true, true
			res.Words = "Nothing was imported: the model's tables changed since the report was shown. Look at the report again."
			return res, nil
		}
	}
	if rep.Edited > 0 && !overwriteEdits {
		res.Stopped = true
		var names []string
		for _, t := range rep.Tabs {
			if t.Category == CatEdited {
				names = append(names, t.Name)
			}
		}
		list := "(" + strings.Join(names, ", ") + ")."
		if rep.HasUnverifiedChanges() {
			res.Words = "Nothing was imported: overwriting requires approval " + list
			if rep.unverifiedSettings {
				res.Words += " Earlier workbook records did not include settings, so local changes cannot be verified."
			}
			if rep.unverifiedText {
				res.Words += " Earlier workbook records treated some text codes as numbers, so local changes to those codes cannot be verified."
			}
		} else {
			res.Words = "Nothing was imported: " + countOf(rep.Edited, "table was", "tables were") + " edited in Actuarigo and would be overwritten " +
				list + " Choose to overwrite them to import."
		}
		return res, nil
	}
	var news, updates, moved int
	for _, w := range rep.writes {
		if err := files.Write(w.file, w.data); err != nil {
			res.Words = doneWords(rep, news, updates, moved)
			return res, fmt.Errorf("%s could not be written (%v); %s", yamlx.RelTo(req.Root, w.file), err, strings.ToLower(res.Words[:1])+res.Words[1:])
		}
		res.Written = append(res.Written, w.file)
		switch {
		case rep.Tabs[w.tab].Moved:
			moved++
		case rep.Tabs[w.tab].Category == CatNew:
			news++
		default:
			updates++
		}
	}
	res.Words = doneWords(rep, news, updates, moved)
	return res, nil
}

// doneWords is the one line of what an apply did.
func doneWords(rep *ImportReport, news, updates, moved int) string {
	var parts []string
	if news > 0 {
		parts = append(parts, countOf(news, "new table", "new tables")+" added")
	}
	if updates > 0 {
		parts = append(parts, countOf(updates, "table", "tables")+" updated")
	}
	if moved > 0 {
		parts = append(parts, "the record of "+countOf(moved, "unchanged table", "unchanged tables")+" moved to "+rep.Workbook)
	}
	out := "Nothing was imported from " + rep.Workbook + "."
	if len(parts) > 0 {
		out = "Imported from " + rep.Workbook + ": " + strings.Join(parts, ", ") + "."
	}
	if rep.Unreadable > 0 {
		out += " " + countOf(rep.Unreadable, "tab", "tabs") + " could not be read and " + plural(rep.Unreadable, "was", "were") + " left out."
	}
	return out
}

// modelTable is a model's table as the matching reads it.
type modelTable struct {
	ModelTable
	name string
	meta yamlx.TableMetadata
}

// plan builds the report.
func plan(files Files, req ImportRequest, wb *tablebook.Workbook) *ImportReport {
	root := filepath.Clean(req.Root)
	rep := &ImportReport{Workbook: filepath.Base(req.Workbook), Path: req.Workbook, Sections: []ReportSection{}, Tabs: []ImportTab{}, uses: req.Uses}
	if req.Old != "" {
		rep.Old, rep.Reimport = filepath.Base(strings.ReplaceAll(req.Old, `\`, "/")), true
		rep.Title = "Re-import " + rep.Old + " from " + rep.Workbook
	} else {
		rep.Title = "Import from " + rep.Workbook
	}

	// The model's tables: each file inside the model's folder, once.
	var model []modelTable
	seen := map[string]bool{}
	for _, t := range req.Tables {
		f := filepath.Clean(t.File)
		if seen[f] || !inside(root, f) {
			continue
		}
		seen[f] = true
		m, ok := readMeta(files, f)
		if !ok {
			continue // not on the disk: not a file of this model
		}
		model = append(model, modelTable{ModelTable: ModelTable{File: f, UsedBy: t.UsedBy}, name: tableName(m.Name, f), meta: m})
	}
	usedBy := func(f string) []string {
		for _, t := range model {
			if t.File == f {
				return t.UsedBy
			}
		}
		return nil
	}
	candidates := model
	if rep.Reimport {
		candidates = nil
		for _, t := range model {
			if strings.EqualFold(t.meta.Workbook, rep.Old) {
				candidates = append(candidates, t)
			}
		}
	}

	var skipped, external, prescribed []string
	found := map[string]bool{} // the model's files a tab matched
	taken := map[string]bool{} // new files' names, lower case
	byFile := map[string][]int{}
	inBook := map[string]bool{} // the tab names, lower case, for "no longer in the workbook"
	for _, tab := range wb.Tabs {
		if tab.ExternalRefs {
			external = append(external, tab.Sheet)
		}
		if errors.Is(tab.Err, tablebook.ErrNotTableTab) {
			skipped = append(skipped, tab.Sheet)
			continue
		}
		it := ImportTab{Sheet: tab.Sheet, Name: tab.Sheet, table: tab.Table}
		if tab.Err != nil {
			it.Category = CatUnreadable
			it.Why = unreadableWords(tab.Sheet, tab.Err)
			inBook[strings.ToLower(tab.Sheet)] = true
			rep.Tabs = append(rep.Tabs, it)
			continue
		}
		it.Name = tableName(tab.Table.Metadata.Name, "")
		bySheet := it.Name == "" // named by its sheet: a blank Name row
		if bySheet {
			it.Name = tab.Sheet
		}
		inBook[strings.ToLower(it.Name)] = true
		source := origin(tab)
		originFile := source.file
		named := func(among []modelTable) (match []modelTable) {
			for _, t := range among {
				if sameName(t, it.Name, bySheet) {
					match = append(match, t)
				}
			}
			return match
		}

		// Match: a re-import among OLD's tables by name; then, for an
		// import and for a tab a re-import does not find there, the origin
		// record, else by name among the model's tables (a prescribed tab
		// with no record: not by name, D10's item 10).
		var match []modelTable
		if rep.Reimport {
			match = named(candidates)
			it.fromOld = match != nil
		}
		if match == nil && originFile != "" {
			if f := filepath.Join(root, filepath.FromSlash(originFile)); inside(root, f) && files.Exists(f) {
				f = filepath.Clean(f)
				m, _ := readMeta(files, f)
				match = []modelTable{{ModelTable: ModelTable{File: f, UsedBy: usedBy(f)}, name: tableName(m.Name, f), meta: m}}
			}
		}
		prescribedTab := tab.Table.Metadata.Prescribed && originFile == ""
		if match == nil && !prescribedTab {
			match = named(model)
		}
		for _, t := range match {
			found[t.File] = true
		}
		switch {
		case len(match) > 1:
			it.Category = CatSeveral
			var links []string
			for _, t := range match {
				links = append(links, link(root, t.File))
			}
			it.Why = "This model has " + countWord(len(match)) + " tables of this name (" + strings.Join(links, ", ") + "), so it is not imported."
		case len(match) == 1:
			classify(files, root, &it, match[0], source, rep.Reimport)
			byFile[it.File] = append(byFile[it.File], len(rep.Tabs))
		case prescribedTab && prescribedSame(tab.Table):
			it.Category = CatPrescribed
			prescribed = append(prescribed, it.Name)
		default:
			it.Category = CatNew
			it.File = newFile(files, root, it.Name, taken)
			it.Link = link(root, it.File)
			if prescribedTab {
				it.Note = "The program reads its own copy of this table; this copy is used only where an input names it."
			}
		}
		rep.Tabs = append(rep.Tabs, it)
	}
	// Two tabs that would write one file: neither is imported.
	for f, at := range byFile {
		if len(at) < 2 {
			continue
		}
		var sheets []string
		for _, i := range at {
			sheets = append(sheets, rep.Tabs[i].Sheet)
		}
		for _, i := range at {
			t := &rep.Tabs[i]
			t.Category, t.Change = CatSeveral, ""
			t.Why = countWord(len(at)) + " tabs of the workbook match " + link(root, f) + " (" + strings.Join(sheets, ", ") + "), so none of them is imported."
			upperFirstIn(&t.Why)
		}
	}

	// What applying writes, each built now.
	for i := range rep.Tabs {
		t := &rep.Tabs[i]
		if t.Category == CatUnchanged && rep.Reimport && t.fromOld {
			// A re-import moves an unchanged table's record to the new
			// workbook (only its provenance lines), so that the next
			// re-import finds it among the new workbook's tables.
			want := t.cur
			want.Workbook, want.Imported, want.ImportedValues = rep.Workbook, Today(), t.currentValues
			if t.cur.Workbook == want.Workbook && (t.cur.ImportedValues == want.ImportedValues || t.cur.ImportedValues == t.currentRows) {
				continue
			}
			raw, err := files.Read(t.File)
			if err != nil {
				continue
			}
			data, err := moveRecord(raw, want)
			if err != nil {
				continue // left as it is: said nowhere it moves
			}
			t.Moved = true
			rep.writes = append(rep.writes, importWrite{file: t.File, data: data, tab: i})
			rep.Moved++
			continue
		}
		switch t.Category {
		case CatNew, CatEdited, CatReshaped, CatChanged:
		default:
			if t.Category == CatUnreadable {
				rep.Unreadable++
			}
			continue
		}
		data, err := written(t, root, rep.Workbook)
		if err != nil {
			t.Category, t.Why, t.Change = CatUnreadable, t.Sheet+": it cannot be written as a table file ("+err.Error()+").", ""
			rep.Unreadable++
			continue
		}
		rep.writes = append(rep.writes, importWrite{file: t.File, data: data, tab: i})
		rep.ToApply++
		if t.Category == CatEdited {
			rep.Edited++
			rep.unverifiedSettings = rep.unverifiedSettings || t.unverifiedSettings
			rep.unverifiedText = rep.unverifiedText || t.unverifiedText
		}
	}

	var gone []string
	if rep.Reimport {
		for _, t := range candidates {
			if !inBook[strings.ToLower(t.name)] && !found[t.File] {
				gone = append(gone, t.name)
			}
		}
	}
	rep.Sections = sections(rep, wb, skipped, external, prescribed, gone)
	switch {
	case rep.ToApply == 0 && rep.Moved > 0:
		rep.Button = "Move the record of " + countOf(rep.Moved, "table", "tables") + " to " + rep.Workbook
	case rep.ToApply == 0:
		rep.Nothing = "Nothing to import: no table in the workbook would change the model."
	case rep.Edited > 0:
		verb := "Import"
		if rep.Reimport {
			verb = "Re-import"
		}
		words := countOf(rep.Edited, "edited table", "edited tables")
		if rep.HasUnverifiedChanges() {
			words = countOf(rep.Edited, "table", "tables")
		}
		rep.Button = verb + " and overwrite " + words
	default:
		rep.Button = "Import " + countOf(rep.ToApply, "table", "tables")
	}
	return rep
}

// classify puts a matched tab in its category: Unchanged (the same rows and
// settings), else Your edits will be lost when a replacement could overwrite
// a local edit, else Reshaped or Values changed.
func classify(files Files, root string, it *ImportTab, m modelTable, source workbookOrigin, reimport bool) {
	it.File, it.Link, it.UsedBy, it.cur = m.File, link(root, m.File), m.UsedBy, m.meta
	raw, err := files.Read(m.File)
	var cur *tablebook.Table
	if err == nil {
		cur, err = tablebook.ParseTable(raw)
	}
	if err != nil {
		it.Category = CatEdited
		it.Why = "Its file cannot be read as a table now, so what it holds is not known."
		return
	}
	tags := EffectiveTags(root, m.File, cur.Metadata)
	shape, change := differences(cur, it.table)
	have := tablebook.RowsSHA256(cur)
	protected := tablebook.ProtectedRowsSHA256(cur, have)
	want := tablebook.RowsSHA256(it.table)
	sameRows := have == want && protected == tablebook.ProtectedRowsSHA256(it.table, want)
	settings := settingsChanged(it.table, cur, tags)
	sameSettings := len(settings) == 0
	if sameRows && sameSettings {
		it.Category = CatUnchanged
		if it.fromOld {
			it.currentValues, it.currentRows = importedFingerprint(cur, tags, protected), have
		}
		return
	}
	if change == "" {
		if len(settings) > 0 {
			change = "Its settings change: " + strings.Join(settings, ", ") + "."
		} else {
			change = "Its table rows change."
		}
	}
	it.Change = change

	// A re-import must not switch to a later export's baseline and thereby
	// miss edits made since the import it is replacing. An older record
	// that only covers workbook rows is enough if it preserves the
	// table's settings and did not collapse any text codes.
	recorded := cur.Metadata.ImportedValues
	earlierImport := recorded == have
	unverifiedText := protected != have
	safeImport := earlierImport && sameSettings && !unverifiedText ||
		recorded != "" && recorded == importedFingerprint(cur, tags, protected)
	fromOrigin := source.file != "" && filepath.Clean(filepath.Join(root, filepath.FromSlash(source.file))) == m.File
	// An export records the text-preserving fingerprint (ExportEntries);
	// an older export's record is the workbook-rows one, which cannot
	// verify text codes that read as numbers.
	originRowsMatch := fromOrigin && (have == source.rows || protected == source.rows)
	originUnverifiedText := protected != source.rows
	safeOrigin := originRowsMatch && !originUnverifiedText &&
		(source.settings == "" && sameSettings || source.settings == exportSettingsFingerprint(cur, tags))
	if !safeImport && (reimport && recorded != "" || !safeOrigin) {
		it.Category = CatEdited
		switch {
		case earlierImport && (!sameSettings || unverifiedText):
			it.markUnverified("import", !sameSettings, unverifiedText)
		case recorded != "":
			it.Why = "Changed in Actuarigo since it was imported"
			if cur.Metadata.Workbook != "" {
				it.Why += " from " + cur.Metadata.Workbook
			}
			if cur.Metadata.Imported != "" {
				it.Why += " on " + cur.Metadata.Imported
			}
			it.Why += "."
		case originRowsMatch && (originUnverifiedText || source.settings == "" && !sameSettings):
			it.markUnverified("export", source.settings == "" && !sameSettings, originUnverifiedText)
		case fromOrigin && source.rows != "":
			it.Why = "Its file changed since the workbook was exported from this model."
		default:
			it.Why = "This model's own table, not imported from a workbook: matched by its name."
		}
		return
	}
	if shape {
		it.Category = CatReshaped
	} else {
		it.Category = CatChanged
	}
}

// markUnverified explains why a prior workbook record cannot certify that
// overwriting these settings or text codes would preserve local changes.
func (it *ImportTab) markUnverified(action string, settings, text bool) {
	it.unverifiedSettings, it.unverifiedText = settings, text
	if settings {
		it.Why = "The earlier " + action + " did not record this table's settings, so local changes cannot be verified."
	}
	if text {
		if it.Why != "" {
			it.Why += " "
		}
		it.Why += "The workbook record treated some of this table's text codes as numbers, so local changes to those codes cannot be verified."
	}
}

// sameName says whether tab name names model table t, case-blind: its
// "# name:", else its file's stem. A tab named by its sheet (bySheet, a
// blank Name row) also names t when its sheet is the one an export gives
// t (tablebook.SheetName: cut to a sheet name's 31 characters), so a long
// file stem still matches when the origin record is lost.
func sameName(t modelTable, name string, bySheet bool) bool {
	if strings.EqualFold(t.name, name) {
		return true
	}
	return bySheet && strings.EqualFold(tablebook.SheetName(t.name, t.File, map[string]bool{}), name)
}

// written is the file an applied tab writes: its notes, its header lines
// (a tag its file inherits from its folder left to the folder) with the
// provenance set to this workbook, today and the table fingerprint, then
// its rows.
func written(t *ImportTab, root, workbook string) ([]byte, error) {
	out := *t.table
	m := out.Metadata.WithoutProvenance()
	if t.Category != CatNew {
		tags := EffectiveTags(root, t.File, t.cur)
		if t.cur.Kind == "" && m.KindOrOther() == tags.Kind {
			m.Kind = ""
		}
		if t.cur.For == "" && m.For == tags.For {
			m.For = ""
		}
		m.AcrossColumns = t.cur.AcrossColumns // a tab does not say
	}
	m.Workbook, m.Imported = workbook, Today()
	out.Metadata = m
	data, err := out.Bytes()
	if err != nil {
		return nil, err
	}
	saved, err := tablebook.ParseTable(data)
	if err != nil {
		return nil, err
	}
	m = saved.Metadata
	rows := tablebook.ProtectedRowsSHA256(saved, tablebook.RowsSHA256(saved))
	m.ImportedValues = importedFingerprint(saved, EffectiveTags(root, t.File, m), rows)
	return moveRecord(data, m)
}

// importedFingerprint adds settings and notes to the existing canonical
// fingerprint of the rows. The version prefix distinguishes the record
// from the original rows-only fingerprint without adding a CSV key.
func importedFingerprint(t *tablebook.Table, tags Tags, rows string) string {
	h := sha256.New()
	writeFingerprint(json.NewEncoder(h), t.Metadata.WithoutProvenance(), t.Notes, [2]string{tags.Kind, tags.For}, rows)
	return fmt.Sprintf("v2:%x", h.Sum(nil))
}

// exportSettingsFingerprint uses effective tags because the workbook
// records the settings as shown in the tab, not their source in the model.
func exportSettingsFingerprint(t *tablebook.Table, tags Tags) string {
	m := t.Metadata.WithoutProvenance()
	m.Kind, m.For = tags.Kind, tags.For
	h := sha256.New()
	writeFingerprint(json.NewEncoder(h), m, t.Notes)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func writeFingerprint(enc *json.Encoder, values ...any) {
	for _, value := range values {
		// The inputs are strings, booleans and slices of strings.
		_ = enc.Encode(value)
	}
}

// sameHeaderLines: the tab's header lines and notes are the file's (its
// tags as in force, a blank one filled from its folder; provenance left
// out: a tab carries none).
func sameHeaderLines(tab, cur *tablebook.Table, tags Tags) bool {
	return len(settingsChanged(tab, cur, tags)) == 0
}

// settingsChanged are the settings' labels whose values differ between the
// tab and the file (Notes among them).
func settingsChanged(tab, cur *tablebook.Table, tags Tags) []string {
	a := tab.Metadata.WithoutProvenance()
	b := cur.Metadata.WithoutProvenance()
	b.Kind, b.For = tags.Kind, tags.For
	a.Kind = a.KindOrOther()
	var out []string
	for _, f := range []struct {
		label string
		x, y  string
	}{
		{"Name", a.Name, b.Name}, {"Kind", a.Kind, b.Kind}, {"For", a.For, b.For}, {"Source", a.Source, b.Source},
		{"Table date", a.TableDate, b.TableDate}, {"Prescribed", strconv.FormatBool(a.Prescribed), strconv.FormatBool(b.Prescribed)},
		{"Units", a.Units, b.Units}, {"Between rows", a.Between, b.Between}, {"Past last row", a.PastLastRow, b.PastLastRow},
		{"Past last column", a.PastLastColumn, b.PastLastColumn},
	} {
		if f.x != f.y {
			out = append(out, f.label)
		}
	}
	if !slices.Equal(tab.Notes, cur.Notes) {
		out = append(out, "Notes")
	}
	return out
}

// differences says how the tab's table differs from the file's: shape when
// its columns or its index values differ (with no index column, its number
// of rows), and the change in words ("" when the rows are the same).
func differences(cur, tab *tablebook.Table) (shape bool, words string) {
	ch, th := normHeader(cur.Header), normHeader(tab.Header)
	if !slices.Equal(ch, th) {
		return true, "Its columns change: " + strings.Join(columnWords(ch), ", ") + " in the model; " + strings.Join(columnWords(th), ", ") + " in the workbook."
	}
	indexed := false
	for c, name := range ch {
		if !assumptions.IsTableIndex(name) {
			continue
		}
		indexed = true
		a, b := indexValues(cur.Rows, c), indexValues(tab.Rows, c)
		if !slices.Equal(a, b) {
			return true, tablebook.ColumnWord(name) + ": " + rangeWords(a) + " in the model; " + rangeWords(b) + " in the workbook."
		}
	}
	if !indexed && len(cur.Rows) != len(tab.Rows) {
		return true, "Its rows change: " + countOf(len(cur.Rows), "row", "rows") + " in the model; " + strconv.Itoa(len(tab.Rows)) + " in the workbook."
	}
	have := map[string]int{}
	for _, r := range cur.Rows {
		have[rowKey(r, len(ch))]++
	}
	n := 0
	for _, r := range tab.Rows {
		k := rowKey(r, len(ch))
		if have[k] > 0 {
			have[k]--
			continue
		}
		n++
	}
	if n == 0 {
		return false, ""
	}
	return false, countOf(n, "row", "rows") + " of values change."
}

func normHeader(h []string) []string {
	out := make([]string, len(h))
	for i, c := range h {
		out[i] = tablebook.ColumnName(tablebook.ColumnWord(strings.TrimSpace(c)))
	}
	return out
}

func columnWords(h []string) []string {
	out := make([]string, len(h))
	for i, c := range h {
		out[i] = tablebook.ColumnWord(c)
	}
	return out
}

// normCell is a cell as compared: a number in its shortest form, else its
// text trimmed.
func normCell(s string) string {
	s = strings.TrimSpace(s)
	if x, err := yamlx.ParseFinite(s); err == nil {
		if x == 0 {
			x = 0
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return s
}

func rowKey(r []string, n int) string {
	parts := make([]string, n)
	for i := range n {
		if i < len(r) {
			parts[i] = normCell(r[i])
		}
	}
	return strings.Join(parts, "\x00")
}

// indexValues are column c's distinct values, in order (numbers by value).
func indexValues(rows [][]string, c int) []string {
	set := map[string]bool{}
	for _, r := range rows {
		if c < len(r) && strings.TrimSpace(r[c]) != "" {
			set[normCell(r[c])] = true
		}
	}
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		x, ex := yamlx.ParseFinite(out[i])
		y, ey := yamlx.ParseFinite(out[j])
		if ex == nil && ey == nil {
			return x < y
		}
		return out[i] < out[j]
	})
	return out
}

// rangeWords are an index's values in words: "1 to 20", or "20 values from
// 1 to 25" when they are not every whole number between.
func rangeWords(vs []string) string {
	switch len(vs) {
	case 0:
		return "none"
	case 1:
		return vs[0]
	}
	first, last := vs[0], vs[len(vs)-1]
	a, ea := strconv.Atoi(first)
	b, eb := strconv.Atoi(last)
	if ea == nil && eb == nil && b-a+1 == len(vs) {
		return first + " to " + last
	}
	return strconv.Itoa(len(vs)) + " values from " + first + " to " + last
}

// prescribedSame: a prescribed tab is the program's own copy of the table of
// its name: the same rows, header lines and notes.
func prescribedSame(tab *tablebook.Table) bool {
	for _, l := range Library() {
		if !strings.EqualFold(l.Name, tab.Metadata.Name) || l.Err != nil {
			continue
		}
		own, err := tablebook.ParseTable(l.Raw)
		if err != nil || !own.Metadata.Prescribed {
			continue
		}
		if tablebook.RowsSHA256(own) == tablebook.RowsSHA256(tab) && sameHeaderLines(tab, own, Tags{Kind: own.Metadata.KindOrOther(), For: own.Metadata.For}) {
			return true
		}
	}
	return false
}

// workbookOrigin is the export record carried by a tab (blank file for a
// prescribed table or a tab without a model path).
type workbookOrigin struct{ file, rows, settings string }

func origin(tab tablebook.Tab) (out workbookOrigin) {
	for _, n := range tab.Names {
		text, ok := n.Text()
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(n.Name, NameFile):
			out.file = strings.TrimSpace(text)
			if strings.HasPrefix(strings.ToLower(out.file), PrescribedFile) {
				out.file = "" // a prescribed table: no file of the model
			}
		case strings.EqualFold(n.Name, NameRows):
			out.rows = strings.ToLower(strings.TrimSpace(text))
		case strings.EqualFold(n.Name, NameSettings):
			out.settings = strings.ToLower(strings.TrimSpace(text))
		}
	}
	return out
}

// unreadableWords say why a tab cannot be read: its cell and the reason.
func unreadableWords(sheet string, err error) string {
	var ce *tablebook.CellError
	if errors.As(err, &ce) {
		return sheet + ", cell " + ce.Cell + ": " + strings.TrimSuffix(ce.Why, ".") + "."
	}
	return sheet + ": " + strings.TrimSuffix(err.Error(), ".") + "."
}

// newFile is where a new table is written (P3): tables/<name as a file
// name>.csv, _2, _3 on a name taken on the disk or by another new table of
// this import.
func newFile(files Files, root, name string, taken map[string]bool) string {
	stem := FileStem(name)
	dir := TablesFolder(root)
	for n := 1; ; n++ {
		at := stem + ".csv"
		if n > 1 {
			at = stem + "_" + strconv.Itoa(n) + ".csv"
		}
		p := filepath.Join(dir, at)
		if !taken[strings.ToLower(at)] && !files.Exists(p) {
			taken[strings.ToLower(at)] = true
			return p
		}
	}
}

// maxStem is a new table's file name's most characters before .csv.
const maxStem = 80

// FileStem is a table's name as a file name (P3): lower case letters and
// digits, words joined by _, at most 80 characters; "table" when nothing is
// left, and a name Windows keeps for itself (con, nul, com1, ...) gets
// "_table".
func FileStem(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
			continue
		}
		gap = true
	}
	out := b.String()
	if len(out) > maxStem {
		out = strings.TrimRight(out[:maxStem], "_")
	}
	switch {
	case out == "":
		return "table"
	case slices.Contains([]string{"con", "prn", "aux", "nul"}, out),
		len(out) == 4 && (strings.HasPrefix(out, "com") || strings.HasPrefix(out, "lpt")) && out[3] >= '1' && out[3] <= '9':
		return out + "_table"
	}
	return out
}

// tableName is a table's name: its header's, else its file's stem.
func tableName(name, file string) string {
	if n := strings.TrimSpace(name); n != "" || file == "" {
		return n
	}
	base := filepath.Base(file)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// readMeta is a file's header lines, and whether the file is on the disk.
func readMeta(files Files, p string) (yamlx.TableMetadata, bool) {
	raw, err := files.Read(p)
	if err != nil {
		return yamlx.TableMetadata{}, false
	}
	m, _ := yamlx.ReadTableMetadata(bytes.NewReader(raw))
	return m, true
}

// inside: f is in the model's folder root.
func inside(root, f string) bool {
	rel, err := filepath.Rel(root, f)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// link is a file from the model's folder, with forward slashes.
func link(root, f string) string { return filepath.ToSlash(yamlx.RelTo(root, f)) }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// countWords is "1 table", "3 tables".
func countOf(n int, one, many string) string {
	return strconv.Itoa(n) + " " + plural(n, one, many)
}

// countWord is a small count as a word ("two"), else its digits.
func countWord(n int) string {
	if n >= 0 && n < len(smallCounts) {
		return smallCounts[n]
	}
	return strconv.Itoa(n)
}

var smallCounts = []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}

func upperFirstIn(s *string) {
	if *s != "" {
		*s = strings.ToUpper((*s)[:1]) + (*s)[1:]
	}
}

// WorkbookSource is a workbook the model's tables record as their source
// ("# workbook:"): its file name, how many of the model's tables came from
// it, the last date one was imported, and that in words.
type WorkbookSource struct {
	Name   string `json:"name"`
	Tables int    `json:"tables"`
	Last   string `json:"last,omitempty"`
	Words  string `json:"words"`
}

// Workbooks are the workbooks the model's tables (those inside its folder
// root) record, by name: a re-import's first pick (D9).
func Workbooks(files Files, root string, tables []ModelTable) []WorkbookSource {
	out := []WorkbookSource{}
	at := map[string]int{}
	seen := map[string]bool{}
	for _, t := range tables {
		f := filepath.Clean(t.File)
		if seen[f] || !inside(filepath.Clean(root), f) {
			continue
		}
		seen[f] = true
		m, ok := readMeta(files, f)
		if !ok || strings.TrimSpace(m.Workbook) == "" {
			continue
		}
		k := strings.ToLower(m.Workbook)
		i, ok := at[k]
		if !ok {
			i = len(out)
			at[k] = i
			out = append(out, WorkbookSource{Name: m.Workbook})
		}
		out[i].Tables++
		if m.Imported > out[i].Last {
			out[i].Last = m.Imported
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	for i := range out {
		w := &out[i]
		w.Words = countOf(w.Tables, "table", "tables")
		if w.Last != "" {
			w.Words += ", last imported " + w.Last
		}
	}
	return out
}

// Provenance is a table's provenance in one quiet line ("Imported from Q3
// assumptions.xlsx on 2026-11-30."); "" for a table not imported.
func Provenance(m yamlx.TableMetadata) string {
	if strings.TrimSpace(m.Workbook) == "" {
		return ""
	}
	out := "Imported from " + m.Workbook
	if m.Imported != "" {
		out += " on " + m.Imported
	}
	return out + "."
}

// moveRecord is a table file's bytes with only its provenance lines set to
// m's (# workbook:, # imported:, # imported values:): each line there is
// replaced where it is, a missing one added after the file's last header
// line; every other byte is kept (its line endings among them).
func moveRecord(raw []byte, m yamlx.TableMetadata) ([]byte, error) {
	want := map[string]string{"workbook": m.Workbook, "imported": m.Imported, "imported values": m.ImportedValues}
	order := []string{"workbook", "imported", "imported values"}
	var out bytes.Buffer
	rest := raw
	eol := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		eol = "\r\n"
	}
	declared, inserted := false, false
	lastHeader := -1 // out's length after the declared block's last line
	done := map[string]bool{}
	for len(rest) > 0 {
		end := bytes.IndexByte(rest, '\n') + 1
		if end == 0 {
			end = len(rest)
		}
		line := rest[:end]
		text := strings.TrimSpace(strings.TrimPrefix(string(line), "\ufeff"))
		if text != "" && !strings.HasPrefix(text, "#") {
			break // the CSV header: the header block is over
		}
		rest = rest[end:]
		key, _, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(text, "#")), ":")
		key = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", " "))
		if ok && key == "actuarigo table" {
			declared = true
		}
		if v, mine := want[key]; ok && declared && mine && !done[key] {
			done[key] = true
			out.WriteString("# " + key + ": " + v + eol)
			lastHeader = out.Len()
			continue
		}
		out.Write(line)
		if ok && declared {
			lastHeader = out.Len()
		}
	}
	if !declared || lastHeader < 0 {
		return nil, errors.New("the file has no header lines")
	}
	var add strings.Builder
	for _, k := range order {
		if !done[k] {
			add.WriteString("# " + k + ": " + want[k] + eol)
			inserted = true
		}
	}
	b := out.Bytes()
	if inserted {
		b = append(b[:lastHeader:lastHeader], append([]byte(add.String()), b[lastHeader:]...)...)
	}
	b = append(b, rest...)
	got, err := yamlx.ReadTableMetadata(bytes.NewReader(b))
	if err != nil || got.Workbook != m.Workbook || got.Imported != m.Imported || got.ImportedValues != m.ImportedValues || got.WithoutProvenance() != m.WithoutProvenance() {
		return nil, errors.New("the provenance lines could not be set")
	}
	return b, nil
}
