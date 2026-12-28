package modeltables

// Adding CSV files to a model (D16): each file is copied into the model's
// tables/ folder (or a subfolder of it the caller names) through the atomic
// write, never linked. A file of the same name already there with the same
// bytes is used as it is; one with different bytes is never replaced: the
// copy is named <stem>_2.csv, _3, and so on. A file the table readers
// cannot open is refused with the reason, and nothing is copied for it. A
// CSV with no header lines is copied as it is: nothing asks for a name or
// a kind.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The states of an added file.
const (
	// AddCopied: the file was copied in under its own name.
	AddCopied = "copied"
	// AddRenamed: the name was taken by a different file, so the copy has
	// a new name (<stem>_2.csv).
	AddRenamed = "renamed"
	// AddInModel: the model already has the same bytes under that name
	// (or under a name an earlier add gave it), used as it is.
	AddInModel = "in_model"
	// AddRefused: the file is not a CSV the table readers can open;
	// nothing was copied.
	AddRefused = "refused"
)

// Added is what adding one file did: the file given (Source), where it went
// (File, absolute; "" when refused), its link from the model's folder
// (tables/budget_2.csv), the state, the reason a file was refused, and the
// line that says it.
type Added struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	File   string `json:"file,omitempty"`
	Link   string `json:"link,omitempty"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Words  string `json:"words"`
	// Failed: refused because the file, or the tables folder, could not be
	// read or written, not for what the file is.
	Failed bool `json:"-"`
}

// AddReport is what adding several files did: each file's Added, in the
// order given, and the one line that says all of it (the Tables view's
// note).
type AddReport struct {
	Files []Added `json:"files"`
	Words string  `json:"words"`
	// Refused is how many files were refused.
	Refused int `json:"refused"`
}

// AddCSVs copies the CSV files srcs (paths on the disk files reads) into the
// tables/ folder of the model whose folder is root, or into its subfolder
// folder (relative to tables/, "" for tables/ itself). An error is for the
// call itself (no model, a folder outside tables/); a file that cannot be
// added is refused in the report.
func AddCSVs(files Files, root, folder string, srcs []string) (AddReport, error) {
	if root == "" {
		return AddReport{}, errors.New("open a model first: CSV files are copied into the model's tables folder")
	}
	dir, err := addFolder(root, folder)
	if err != nil {
		return AddReport{}, err
	}
	rep := AddReport{Files: []Added{}}
	for _, src := range srcs {
		a := addOne(files, root, dir, src)
		if a.State == AddRefused {
			rep.Refused++
		}
		rep.Files = append(rep.Files, a)
	}
	rep.Words = addWords(rep.Files)
	return rep, nil
}

// addFolder is the folder files are added to: tables/, or the subfolder of
// it folder names (never outside tables/).
func addFolder(root, folder string) (string, error) {
	base := TablesFolder(root)
	f := strings.TrimSpace(folder)
	if f == "" {
		return base, nil
	}
	if filepath.IsAbs(f) || filepath.VolumeName(f) != "" {
		return "", fmt.Errorf("the folder %s must be a folder inside the model's tables folder, named from it", f)
	}
	dir := filepath.Join(base, filepath.FromSlash(f))
	if rel, err := filepath.Rel(base, dir); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("the folder %s must be a folder inside the model's tables folder, named from it", f)
	}
	return dir, nil
}

// addOne adds one file into dir.
func addOne(files Files, root, dir, src string) Added {
	name := filepath.Base(src)
	a := Added{Source: src, Name: name}
	refuse := func(reason string) Added {
		a.State, a.Reason = AddRefused, reason
		a.Words = name + " was not added: " + reason + "."
		return a
	}
	if !strings.EqualFold(filepath.Ext(name), ".csv") {
		return refuse("it is not a CSV file")
	}
	if fi, err := files.Stat(src); err != nil {
		a.Failed = true
		return refuse("it cannot be found or read")
	} else if fi.IsDir() {
		return refuse("it is a folder, not a CSV file")
	} else if fi.Size() > yamlx.MaxTableBytes {
		return refuse("it is larger than " + strconv.FormatInt(yamlx.MaxTableBytes>>20, 10) + " MB, the most a table may be")
	}
	raw, err := files.Read(src)
	if err != nil {
		a.Failed = true
		return refuse("it cannot be read")
	}
	if reason := CheckCSV(raw); reason != "" {
		return refuse(reason)
	}
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	ext := filepath.Ext(name)
	for n := 1; ; n++ {
		at := name
		if n > 1 {
			at = stem + "_" + strconv.Itoa(n) + ext
		}
		dst := filepath.Join(dir, at)
		a.File, a.Link = dst, filepath.ToSlash(yamlx.RelTo(root, dst))
		have, err := files.Read(dst)
		switch {
		case err == nil && bytes.Equal(have, raw):
			a.State = AddInModel
			a.Words = name + " is already in this model's tables folder, as " + a.Link + ": that copy is used."
			if n == 1 {
				a.Words = name + " is already in this model's tables folder: that copy is used."
			}
			return a
		case err == nil || files.Exists(dst):
			continue // taken by a different file: never replaced
		}
		if err := files.Write(dst, raw); err != nil {
			a.File, a.Link, a.Failed = "", "", true
			return refuse("it could not be written into the tables folder")
		}
		a.State = AddCopied
		a.Words = name + " was added."
		if n > 1 {
			a.State = AddRenamed
			a.Words = name + " was added as " + at + ": the model already has a different " + name + "."
		}
		return a
	}
}

// Inside is file's path under the folder root ("" when it is not in it, at
// any depth). One reached through a link to a folder (a model opened through
// one, or a file picked through one) is named under root.
func Inside(root, file string) string {
	if inFolder(root, file) {
		return file
	}
	r, err := filepath.EvalSymlinks(root)
	f, err2 := filepath.EvalSymlinks(file)
	if err != nil || err2 != nil || !inFolder(r, f) {
		return ""
	}
	rel, _ := filepath.Rel(r, f)
	return filepath.Join(root, rel)
}

func inFolder(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// PickWords says what adding a table picked for an input did (a not
// refused): the copy the input reads, and that the original is not read.
func PickWords(a Added) string {
	out := "Copied " + a.Name + " into this model's tables."
	switch a.State {
	case AddRenamed:
		out = "Copied " + a.Name + " into this model's tables as " + filepath.Base(a.File) + ": the model already has a different " + a.Name + "."
	case AddInModel:
		out = "This model's tables already have this table, as " + filepath.Base(a.File) + ": that copy is used."
	}
	return out + " Later changes to the original file do not reach the model."
}

// CheckCSV is why raw is not a CSV the table readers can open ("" when it
// is): its header lines read by yamlx.TableMetadataReader without error,
// then its rows by yamlx.NewCSVReader, at least one row.
func CheckCSV(raw []byte) string {
	if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
		return "it is not a CSV file (it is not text)"
	}
	_, body, _, err := yamlx.TableMetadataReader(bytes.NewReader(raw))
	if err != nil {
		return "its header lines cannot be read (" + err.Error() + ")"
	}
	cr := yamlx.NewCSVReader(body)
	cr.FieldsPerRecord = -1
	rows := 0
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "it cannot be read as a CSV (" + err.Error() + ")"
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		rows++
	}
	if rows == 0 {
		return "it has no rows"
	}
	return ""
}

// addWords is the one line that says what an add did: the files added
// under their own names, then each renamed, already there or refused file's
// own words.
func addWords(as []Added) string {
	var plain []string
	var rest []string
	for _, a := range as {
		if a.State == AddCopied {
			plain = append(plain, a.Name)
		} else {
			rest = append(rest, a.Words)
		}
	}
	var out []string
	switch len(plain) {
	case 0:
	case 1:
		out = append(out, "Added "+plain[0]+" to this model's tables folder.")
	default:
		out = append(out, "Added "+strings.Join(plain[:len(plain)-1], ", ")+" and "+plain[len(plain)-1]+" to this model's tables folder.")
	}
	return strings.Join(append(out, rest...), " ")
}
