package gui

// A file row (kind vkFile, IP2c §0.3): a file the run reads that the model
// does not otherwise import (a close's actuals, a table of correlations),
// named where its place saves it; choosing one copies nothing into the
// model. Its row shows the file's name and its count of rows after the
// row's small print; a file that cannot be found or read is the page's one
// red line, by the file's name; a file the program reads but does not
// understand has the program's refusal in words as the row's line beneath
// (the row's own check, valuationFileChecks). Drawn by
// web/pages/valuation_file.js on the frame's file row; its choices are a
// file picked as it is and none. A kind any basis could use: a row of it
// is a place for where it is saved (In/Kind) and, where the program reads
// the file, one line in valuationFileChecks.
//
// The place here is a file the current close's own entry names
// (vinClose, Key the at_close key: reporting.ActualsKey), never carried
// to another close. A file the valuation's settings name would be a
// setting's place of its own.

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// vkFile is a file row's kind.
const vkFile = "file"

// The file row's words.
const (
	textFileRow     = "1 row"
	textFileRows    = "%d rows"
	textFileMissing = "%s cannot be found."
	textFileBad     = "%s cannot be read."
)

// fileRowWords are what a file row says of its file: its name, its small
// print (the row's own, then its count of rows), the program's refusal of
// a file it does not understand (Line, the row's line beneath), a file
// that cannot be found or read (Error, the page's one red line).
type fileRowWords struct {
	Name  string `json:"name"`
	Small string `json:"small"`
	Line  string `json:"line,omitempty"`
	Error string `json:"error,omitempty"`
}

// valuationFileChecks are the file rows the program reads, by input
// ("<in>:<key>"): what it makes of the file at path, "" when it takes it,
// else its refusal in the page's words. One line each; a row with none is
// counted by its rows only.
var valuationFileChecks = map[string]func(s *Server, vc *valuationCtx, path string) string{
	vinClose + ":" + reporting.ActualsKey:    actualsFileCheck,       // IP2c: valuation_actuals.go
	vinCloseInput + ":" + period.RoleOpening: openingFileCheck,       // IP2c: valuation_opening.go
	vinSetting + ":ra_correlation":           ifrs17CorrelationCheck, // IP2d: valuation_ifrs17_inputs.go
}

// fileChoices are a file row's choices (valuation_filechoice.js): a file
// picked as it is, none.
var fileChoices = []choiceItem{{Value: pickChoice, Label: textPickFile}, {Value: "", Label: textNoFile}}

// fileSaid is what the row h says of the file at path (absolute).
func (s *Server) fileSaid(vc *valuationCtx, h valuationHome, path string) fileRowWords {
	out := fileRowWords{Name: filepath.Base(path)}
	f, err := s.files().Open(path)
	if err != nil {
		if s.files().Exists(path) {
			out.Error = fmt.Sprintf(textFileBad, out.Name)
		} else {
			out.Error = fmt.Sprintf(textFileMissing, out.Name)
		}
		return out
	}
	n, err := csvRows(f)
	f.Close()
	if err != nil {
		out.Error = fmt.Sprintf(textFileBad, out.Name)
		return out
	}
	count := textFileRow
	if n != 1 {
		count = fmt.Sprintf(textFileRows, n)
	}
	out.Small = count
	if h.Small != "" {
		out.Small = h.Small + " · " + count
	}
	if check := valuationFileChecks[homeID(h)]; check != nil {
		out.Line = check(s, vc, path)
	}
	return out
}

// csvRows counts a CSV file's rows below its header: '#' lines and fully
// blank rows are not counted.
func csvRows(r io.Reader) (int, error) {
	cr := yamlx.NewCSVReader(r)
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return 0, err
	}
	n := 0
	for i, row := range rows {
		if i > 0 && slices.ContainsFunc(row, func(v string) bool { return strings.TrimSpace(v) != "" }) {
			n++
		}
	}
	return n, nil
}

// fileRow fills a file row: the file (absolute) by its name and what it
// holds; blank, the row's small print with its blank's words (also its
// Words, which the page shows once a file is taken off); its choices.
func (s *Server) fileRow(vc *valuationCtx, h valuationHome, file string, r *valuationRow) {
	r.Value = nil
	r.Words = h.Small + " · Blank: " + h.Blank
	if h.Small == "" {
		r.Words = "Blank: " + h.Blank
	}
	r.Options = fileChoices
	if file == "" {
		r.Small = r.Words
		return
	}
	said := s.fileSaid(vc, h, file)
	r.Value, r.ValueName, r.Error, r.Small = file, said.Name, said.Error, said.Small
	if said.Line != "" {
		r.Note = said.Line
	}
}

// fileSaveProblem is why a file row cannot take the file at path (a file
// that cannot be found or read), "" when it can.
func (s *Server) fileSaveProblem(vc *valuationCtx, h valuationHome, path string) string {
	return s.fileSaid(vc, h, path).Error
}

// closeFilePlace is a file the current close's own entry names: read from
// the entry of the close's date only, saved there relative to the
// valuation's file (blank: taken out).
var closeFilePlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		v, _ := p.vc.setup.AtClose[p.vc.date][h.Key].(string)
		return v
	},
	Row: func(p *plainReader, h valuationHome, _ string, raw any, r *valuationRow) {
		file, _ := raw.(string)
		p.s.fileRow(p.vc, h, file, r)
	},
	Save: func(sv *valuationSaving, h valuationHome, in string, v any) error {
		path, _ := v.(string)
		if path == "" {
			putPath(sv.file, "at_close."+sv.vc.date+"."+h.Key, nil)
			return nil
		}
		path = yamlx.Resolve(filepath.Dir(sv.vc.setup.File), path)
		if why := sv.s.fileSaveProblem(sv.vc, h, path); why != "" {
			sv.Refuse(in, why, true)
			return nil
		}
		putPath(sv.file, "at_close."+sv.vc.date+"."+h.Key, relTo(filepath.Dir(sv.vc.setup.File), path))
		return nil
	},
}

// valuationFile answers POST /api/valuation/file?name=: a file picked on a
// file row (input), not saved yet, in the row's words.
func (s *Server) valuationFile(r *http.Request, vc *valuationCtx) (any, error) {
	req, err := decode[struct {
		Path  string `json:"path" path:"file"`
		Input string `json:"input"`
	}](r)
	if err != nil {
		return nil, err
	}
	for _, h := range valuationHomesFor(vc.regime) {
		if homeID(h) != req.Input || h.Kind != vkFile {
			continue
		}
		if strings.TrimSpace(req.Path) == "" {
			return fileRowWords{}, nil
		}
		return s.fileSaid(vc, h, yamlx.Resolve(filepath.Dir(vc.setup.File), req.Path)), nil
	}
	return nil, notFound(fmt.Errorf("%s", textNoInput))
}
