package gui

// Two kinds of row any basis could use (IP2c §2.2, §2.3), each a place of
// its own whose content one line of a map gives, by the row's input:
//
// save_file (vkSaveFile, In vinText): a button that writes a file the
// server makes (a blank file to fill in) to where the user chooses. The
// row's value is the folder the folder browser opens on and the name it
// offers; POST /api/valuation/save-file writes it there, never over a
// file (a taken name gets " (2)"), and answers with its one line and the
// file. Drawn by web/pages/valuation_savefile.js.
//
// amounts (vkAmounts, In vinComputed): a read-only table of amounts the
// server reads and words, in the kit's amounts table, with the row's
// small print above and its note beneath, a quiet line under it; with no
// lines, one line in its place. Drawn by web/pages/valuation_amounts.js.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const (
	vkSaveFile = "save_file"
	vkAmounts  = "amounts"
)

// The save_file row's words.
const (
	textSavedFile  = "Saved %s in %s."
	textSaveName   = "Give the file a name, such as %s."
	textSaveFolder = "Choose a folder for the file."
)

// saveFile is a file a save_file row writes: the name offered and its
// content.
type saveFile struct {
	Name string
	Data []byte
}

// valuationSaveFiles are the save_file rows' files, by input. One line
// each.
var valuationSaveFiles = map[string]func(s *Server, vc *valuationCtx) saveFile{
	vinText + ":" + actualsTemplateKey: actualsTemplate, // IP2c: valuation_actuals.go
}

// amountsValue is an amounts row's value: the kit's amounts table's
// columns (numeric: a flag per column, true where it holds amounts) and
// lines, the quiet line beneath it, and the line said in the table's place
// when it has no lines ("" none: nothing is drawn).
type amountsValue struct {
	Columns []string      `json:"columns"`
	Numeric []bool        `json:"numeric"`
	Lines   []resultsLine `json:"lines,omitempty"`
	Foot    string        `json:"foot,omitempty"`
	Empty   string        `json:"empty,omitempty"`
}

// valuationAmounts are the amounts rows' tables, by input. One line each.
var valuationAmounts = map[string]func(s *Server, vc *valuationCtx) amountsValue{
	vinComputed + ":" + actualsGivenKey: actualsGiven, // IP2c: valuation_actuals.go
}

// saveFileWhere is a save_file row's value: the folder the browser opens
// on (the valuation's file's) and the name offered.
type saveFileWhere struct {
	Dir  string `json:"dir"`
	Name string `json:"name"`
}

var saveFilePlace = valuationPlace{
	Row: func(p *plainReader, h valuationHome, _ string, _ any, r *valuationRow) {
		fileOf := valuationSaveFiles[homeID(h)]
		if fileOf == nil {
			return
		}
		r.Value = saveFileWhere{Dir: filepath.Dir(p.vc.setup.File), Name: fileOf(p.s, p.vc).Name}
		r.ActionLabel = h.Blank
	},
}

var amountsPlace = valuationPlace{
	Row: func(p *plainReader, h valuationHome, _ string, _ any, r *valuationRow) {
		if table := valuationAmounts[homeID(h)]; table != nil {
			r.Value = table(p.s, p.vc)
		}
	},
}

// valuationSaveFile answers POST /api/valuation/save-file?name=: the file
// of the save_file row input, written into the folder dir under name.
func (s *Server) valuationSaveFile(r *http.Request, vc *valuationCtx) (any, error) {
	req, err := decode[struct {
		Input string `json:"input"`
		Dir   string `json:"dir" path:"file"`
		Name  string `json:"name"`
	}](r)
	if err != nil {
		return nil, err
	}
	fileOf := valuationSaveFiles[req.Input]
	if fileOf == nil {
		return nil, notFound(errors.New(textNoInput))
	}
	file := fileOf(s, vc)
	dir := filepath.Clean(strings.TrimSpace(s.expandHome(strings.TrimSpace(req.Dir))))
	if fi, err := s.files().Stat(dir); !filepath.IsAbs(dir) || err != nil || !fi.IsDir() {
		return nil, errors.New(textSaveFolder)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return nil, fmt.Errorf(textSaveName, file.Name)
	}
	if ext := filepath.Ext(file.Name); ext != "" && !strings.EqualFold(filepath.Ext(name), ext) {
		name += ext
	}
	path := modeltables.FreeName(s.files(), filepath.Join(dir, name))
	if err := yamlx.WriteFileSet(s.files(), []yamlx.FileChange{{Path: path, Data: file.Data}}); err != nil {
		return nil, err
	}
	return map[string]string{"words": fmt.Sprintf(textSavedFile, filepath.Base(path), dir), "file": path}, nil
}
