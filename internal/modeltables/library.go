package modeltables

// The table library (CL4a, P23 to P25): the tables shipped with Actuarigo,
// carried inside the program (tables.Library), listed from their own header
// lines (name, kind, what each is for, source, date: yamlx.TableMetadata),
// never from a list kept by hand. A shipped table is put into a model by a
// copy into the model's own tables/ folder, at its path in the library
// (P24: a copy, never a link into the program). A file already there is
// never overwritten. The engine never reads the library: a run reads only
// the files its model names.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// Kind is a kind a table may be tagged with and its words.
type Kind struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// KindLabels are the kinds' words, as a page or the command line shows
// them.
var KindLabels = map[string]string{
	yamlx.TableKindMortality:   "Mortality",
	yamlx.TableKindImprovement: "Mortality improvement",
	yamlx.TableKindLapse:       "Lapse",
	yamlx.TableKindAsset:       "Asset",
	yamlx.TableKindMargin:      "Margin",
	yamlx.TableKindOther:       "Other",
}

// KindChoices are the kinds a table may be tagged with, in the list's
// order (Other last), each with its words.
func KindChoices() []Kind {
	out := make([]Kind, 0, len(yamlx.TableKinds))
	for _, k := range yamlx.TableKinds {
		out = append(out, Kind{Kind: k, Label: KindLabels[k]})
	}
	return out
}

// LibraryTable is one table of the library: its path under tables/ (the
// path a model's copy has under its own tables/), its header's name (the
// file's name for none), kind (other for none), what it is for, source and
// date, its SHA-256 and its bytes. Err is why the file could not be read.
type LibraryTable struct {
	Path      string
	Name      string
	Kind      string
	KindLabel string
	For       string
	Source    string
	Date      string
	SHA256    string
	Raw       []byte
	Err       error
}

// shipped is the library's tables, by path, read once from the embedded
// files' headers.
var shipped = sync.OnceValue(func() []LibraryTable { return ReadLibrary(tables.Library) })

// Library is the shipped library's tables, by path.
func Library() []LibraryTable { return shipped() }

// ReadLibrary lists the tables of lib, by path.
func ReadLibrary(lib fs.FS) []LibraryTable {
	var out []LibraryTable
	_ = fs.WalkDir(lib, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(path.Ext(p), ".csv") {
			return err
		}
		raw, err := fs.ReadFile(lib, p)
		t := LibraryTable{Path: p, Raw: raw}
		if err != nil {
			t.Err = err
			out = append(out, t)
			return nil
		}
		sum := sha256.Sum256(raw)
		t.SHA256 = hex.EncodeToString(sum[:])
		m, _, _, err := yamlx.TableMetadataReader(bytes.NewReader(raw))
		if err != nil {
			m = yamlx.TableMetadata{} // header lines it cannot read: none (the GUI says why)
		}
		t.Name, t.Kind, t.For, t.Source, t.Date = m.Name, m.KindOrOther(), m.For, m.Source, m.TableDate
		t.KindLabel = KindLabels[t.Kind]
		if t.Name == "" {
			t.Name = strings.TrimSuffix(path.Base(p), path.Ext(p))
		}
		out = append(out, t)
		return nil
	})
	return out
}

// LibraryAt is the shipped library's table at path (under tables/).
func LibraryAt(p string) (LibraryTable, bool) {
	for _, t := range Library() {
		if t.Path == p {
			return t, true
		}
	}
	return LibraryTable{}, false
}

// LibraryNameOf is the name of the library table a file is a copy of by
// its place: a path ending tables/<its library path> (a model's copy, or
// the program's own folder); "" for any other file.
func LibraryNameOf(file string) string {
	f := "/" + strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(file))), "/")
	for _, t := range Library() {
		if strings.HasSuffix(f, "/tables/"+t.Path) {
			return t.Name
		}
	}
	return ""
}

// TablesFolder is the model's tables folder, the model's own library (D2),
// for the model whose folder is root.
func TablesFolder(root string) string { return filepath.Join(root, "tables") }

// CopyPath is where a library table's copy sits in the model whose folder
// is root.
func CopyPath(root, p string) string {
	return filepath.Join(TablesFolder(root), filepath.FromSlash(p))
}

// InModel is whether the model whose folder is root has a file at the
// library table's path under its tables/ (file), and whether that file is
// the shipped table byte for byte (same).
func InModel(files Files, root string, t LibraryTable) (in, same bool, file string) {
	p := CopyPath(root, t.Path)
	fi, err := files.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false, false, ""
	}
	if fi.Size() == int64(len(t.Raw)) {
		have, err := files.Read(p)
		same = err == nil && bytes.Equal(have, t.Raw)
	}
	return true, same, p
}

// The states of a use.
const (
	// UseCopied: the table was copied into the model.
	UseCopied = "copied"
	// UseInModel: the model's copy is the shipped table, used as it is.
	UseInModel = "in_model"
	// UseOwn: the model has its own version at that path, used and left as
	// it is.
	UseOwn = "own"
)

// Used is what a use did: the model's file (absolute), the link to it from
// the folder of the file that will name it (or from the model's folder),
// the state and that in words.
type Used struct {
	File  string `json:"file"`
	Link  string `json:"link"`
	State string `json:"state"`
	Words string `json:"words"`
}

// Use puts the library table t into the model whose folder is root: copied
// into its tables/ folder through the atomic write, unless a file is there
// already: the same bytes are used as they are (every input that uses the
// table shares the one copy), a different file is the model's own version,
// never overwritten. from is the file that will name the table (absolute;
// "" for the model's folder), which the link is relative to.
func Use(files Files, root string, t LibraryTable, from string) (Used, error) {
	dst := CopyPath(root, t.Path)
	resp := Used{File: dst, Link: filepath.ToSlash(yamlx.RelTo(root, dst))}
	if from != "" {
		resp.Link = filepath.ToSlash(yamlx.RelTo(filepath.Dir(from), dst))
	}
	switch have, err := files.Read(dst); {
	case err == nil && bytes.Equal(have, t.Raw):
		resp.State = UseInModel
	case err == nil || files.Exists(dst):
		resp.State = UseOwn
	default:
		if err := files.Write(dst, t.Raw); err != nil {
			return Used{}, err
		}
		resp.State = UseCopied
	}
	resp.Words = UseWords(resp.State, t.Name)
	return resp, nil
}

// UseWords says a use's state of the table named name, done (Use) or
// before it is done (the picker's note: UseInModel and UseOwn only).
func UseWords(state, name string) string {
	switch state {
	case UseInModel:
		return "This model already has " + name + " in its tables folder: that copy is used."
	case UseOwn:
		return "This model has its own version of " + name + " in its tables folder, with other rates than the shipped table's: that version is used, as it is."
	case UseCopied:
		return "Copied " + name + " into this model's tables folder."
	}
	return ""
}
