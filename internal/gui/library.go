package gui

// The table library (CL4a, P23 to P25): the tables shipped with Actuarigo,
// carried inside the program (tables.Library), listed from their own header
// lines (name, kind, what each is for, source, date: yamlx.TableMetadata),
// never from a list kept by hand. GET /api/library lists them and, for the
// open model, whether each is in it; POST /api/library/use copies one into
// the model's own tables/ folder, at its path in the library (P24: a copy,
// never a link into the program), and gives the link to the copy. A file
// already there is never overwritten. The engine never reads the library: a
// run reads only the files its model names.

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/tables"
)

// libraryKind is a kind a table may be tagged with and its words.
type libraryKind = modeltables.Kind

// tableKindLabels are the kinds' words, as a page shows them.
var tableKindLabels = modeltables.KindLabels

// tableKindChoices are the kinds a table may be tagged with, in the list's
// order (Other last), each with its words.
func tableKindChoices() []libraryKind { return modeltables.KindChoices() }

// libraryTable is one table of the library: its path under tables/ (the
// path a model's copy has under its own tables/), its header's name, kind
// (other for none), what it is for, source and date, its SHA-256 and its
// shape in words, as the table page works it out (shapeWords).
type libraryTable struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	KindLabel string `json:"kind_label"`
	For       string `json:"for,omitempty"`
	Source    string `json:"source"`
	Date      string `json:"date,omitempty"`
	SHA256    string `json:"sha256"`
	Shape     string `json:"shape"`
	Error     string `json:"error,omitempty"`
	raw       []byte
	shipped   modeltables.LibraryTable
}

// library is the library's tables, by path, read once from the embedded
// files' headers.
var library = sync.OnceValue(func() []libraryTable { return readLibrary(tables.Library) })

// readLibrary lists the tables of lib, by path (modeltables.ReadLibrary),
// each with its shape in words, or why it cannot be read.
func readLibrary(lib fs.FS) []libraryTable {
	var out []libraryTable
	for _, m := range modeltables.ReadLibrary(lib) {
		t := libraryTable{Path: m.Path, raw: m.Raw, shipped: m}
		if m.Err != nil {
			t.Error = uiErr(m.Err)
			out = append(out, t)
			continue
		}
		t.SHA256 = m.SHA256
		t.Name, t.Kind, t.For, t.Source, t.Date, t.KindLabel = m.Name, m.Kind, m.For, m.Source, m.Date, m.KindLabel
		g := tableGridOf(m.Path, m.Raw)
		if g.Error != "" {
			t.Error = g.Error
		} else {
			readTenors(&g, false) // as the table page reads one with no input (tableGridAt)
			t.Shape = shapeWords(g, "")
		}
		out = append(out, t)
	}
	return out
}

// libraryAt is the library's table at path (under tables/).
func libraryAt(p string) (libraryTable, bool) {
	for _, t := range library() {
		if t.Path == p {
			return t, true
		}
	}
	return libraryTable{}, false
}

// libraryNameOf is the name of the library table a file is a copy of by
// its place: a path ending tables/<its library path> (a model's copy, or
// the program's own folder); "" for any other file.
func libraryNameOf(file string) string { return modeltables.LibraryNameOf(file) }

// libraryRoot is the open model's folder, where its tables/ folder is
// ("" with no model open).
func (s *Server) libraryRoot() string {
	m := s.openModelPath()
	if m == "" {
		return ""
	}
	return modelFolder(m)
}

// libraryCopyPath is where a library table's copy sits in the model whose
// folder is root.
func libraryCopyPath(root, p string) string { return modeltables.CopyPath(root, p) }

// libraryEntry is a library table as GET /api/library lists it for the
// open model: InModel the model has a file at the table's path under its
// tables/ (File), Same that file is the shipped table byte for byte.
type libraryEntry struct {
	libraryTable
	InModel bool   `json:"in_model"`
	Same    bool   `json:"same"`
	File    string `json:"file,omitempty"`
}

// libraryResp is GET /api/library's answer.
type libraryResp struct {
	Kinds  []libraryKind  `json:"kinds"`
	Tables []libraryEntry `json:"tables"`
	// Model: a model is open, so a table can be used (copied into it).
	Model bool `json:"model"`
}

// libraryList answers GET /api/library.
func (s *Server) libraryList(*http.Request) (any, error) {
	root := s.libraryRoot()
	resp := libraryResp{Kinds: tableKindChoices(), Tables: []libraryEntry{}, Model: root != ""}
	for _, t := range library() {
		e := libraryEntry{libraryTable: t}
		if root != "" {
			e.InModel, e.Same, e.File = modeltables.InModel(s.files(), root, t.shipped)
		}
		resp.Tables = append(resp.Tables, e)
	}
	return resp, nil
}

// libraryUseWords says what using the library table t will do when the
// model at root already has a file at its copy's place: the model's copy,
// the shipped table, is used; or the model's own version, with other rates
// than the shipped table's, is used as it is (modeltables.UseWords). ""
// when Use would copy it.
func libraryUseWords(files Files, root string, t libraryTable) string {
	in, same, _ := modeltables.InModel(files, root, t.shipped)
	switch {
	case !in:
		return ""
	case same:
		return modeltables.UseWords(modeltables.UseInModel, t.Name)
	default:
		return modeltables.UseWords(modeltables.UseOwn, t.Name)
	}
}

// libraryUseReq is POST /api/library/use's request: the library table's
// path, and the file that will name it (absolute; blank: the model's
// folder), which the link is relative to.
type libraryUseReq struct {
	Path string `json:"path" path:"file"`
	From string `json:"from" path:"file"`
}

// libraryUseResp is the answer: the model's file (absolute), the link to it
// from the file that will name it, what was done (copied; in_model: the
// model's copy is the shipped table, used as it is; own: the model has its
// own version at that path, used and left as it is) and that in words.
type libraryUseResp = modeltables.Used

// The states of a use.
const (
	libraryCopied  = modeltables.UseCopied
	libraryInModel = modeltables.UseInModel
	libraryOwn     = modeltables.UseOwn
)

// libraryUse answers POST /api/library/use: the table copied into the
// model's tables/ folder through the atomic write, unless a file is there
// already: the same bytes are used as they are (every input that uses the
// table shares the one copy), a different file is the model's own version,
// never overwritten (modeltables.Use).
func (s *Server) libraryUse(r *http.Request) (any, error) {
	req, err := decode[libraryUseReq](r)
	if err != nil {
		return nil, err
	}
	t, ok := libraryAt(strings.TrimSpace(req.Path))
	if !ok {
		return nil, fmt.Errorf("the library has no table %s", strings.TrimSpace(req.Path))
	}
	root := s.libraryRoot()
	if root == "" {
		return nil, errors.New("open a model first: a library table is copied into the model's tables folder")
	}
	from := strings.TrimSpace(req.From)
	if from != "" && !filepath.IsAbs(from) {
		return nil, errors.New("internal error: from must be absolute")
	}
	return modeltables.Use(s.files(), root, t.shipped, from)
}

// tablesAddReq is POST /api/tables/add's request: the CSV files to add
// (absolute paths), and the subfolder of tables/ to add them to ("" for
// tables/ itself).
type tablesAddReq struct {
	Files  []string `json:"files" path:"file"`
	Folder string   `json:"folder"`
}

// tablesAdd answers POST /api/tables/add (D16): the files copied into the
// open model's tables/ folder by modeltables.AddCSVs, its report as given:
// per file where it went (or why it was refused) and the one line the
// Tables view shows.
func (s *Server) tablesAdd(r *http.Request) (any, error) {
	req, err := decode[tablesAddReq](r)
	if err != nil {
		return nil, err
	}
	srcs := make([]string, 0, len(req.Files))
	for _, f := range req.Files {
		f = strings.TrimSpace(s.expandHome(strings.TrimSpace(f)))
		if f == "" {
			continue
		}
		if !filepath.IsAbs(f) {
			return nil, errors.New("internal error: the files must be absolute")
		}
		srcs = append(srcs, filepath.Clean(f))
	}
	if len(srcs) == 0 {
		return nil, errors.New("choose a CSV file to add")
	}
	return modeltables.AddCSVs(s.files(), s.libraryRoot(), req.Folder, srcs)
}

// tablePickReq is POST /api/tables/pick's request: the table file picked for
// an input (absolute).
type tablePickReq struct {
	File string `json:"file" path:"file"`
}

// tablePickResp is the answer: the file the input names (absolute), the
// model's folder ("" with no model open) and, for a file copied in, what was
// done in words.
type tablePickResp struct {
	File  string `json:"file"`
	Root  string `json:"root"`
	Words string `json:"words,omitempty"`
	// Refused is why the file was not copied for what it is (not a CSV, too
	// large): the page says it in amber (owner, 2026-12-23). One that cannot
	// be found or read is the request's error, in red.
	Refused string `json:"refused,omitempty"`
}

// tablePick answers POST /api/tables/pick (ACT-378): a table picked from
// outside the open model's folder is added to the model's tables folder, the
// model's library, as Add CSV files… adds one (modeltables.AddCSVs: the same
// bytes there are used, a taken name gets _2), and the input names the copy;
// one inside the model's folder is named where it is. One that cannot be
// added is refused with the reason.
func (s *Server) tablePick(r *http.Request) (any, error) {
	req, err := decode[tablePickReq](r)
	if err != nil {
		return nil, err
	}
	file, root := strings.TrimSpace(req.File), s.libraryRoot()
	if !filepath.IsAbs(file) {
		return nil, errors.New("internal error: the file must be absolute")
	}
	file = filepath.Clean(file)
	if root == "" {
		return tablePickResp{File: file}, nil
	}
	if in := modeltables.Inside(root, file); in != "" {
		return tablePickResp{File: in, Root: root}, nil
	}
	rep, err := modeltables.AddCSVs(s.files(), root, "", []string{file})
	if err != nil {
		return nil, err
	}
	a := rep.Files[0]
	if a.State == modeltables.AddRefused {
		if a.Failed {
			return nil, errors.New(a.Words)
		}
		return tablePickResp{Root: root, Refused: a.Words}, nil
	}
	return tablePickResp{File: a.File, Root: root, Words: modeltables.PickWords(a)}, nil
}
