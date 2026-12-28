package gui

// The Tables view's Export to Excel… (XL2a item 4): every table the open
// model uses written to one workbook by modeltables.Export, the code
// actuarigo workbook export calls. GET /api/tables/export is where the
// folder browser opens and the name it offers; POST /api/tables/export
// writes, never over a file (a taken name gets " (2)"), and answers with
// the export's report as given: its one line, the tabs and the named files
// left out.

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
)

// tablesExportStart answers GET /api/tables/export (?dir= a folder; blank:
// the model's folder): the folder and the name offered there.
func (s *Server) tablesExportStart(r *http.Request) (any, error) {
	root := s.libraryRoot()
	if root == "" {
		return nil, errors.New("open a model to export its tables")
	}
	dir := strings.TrimSpace(s.expandHome(strings.TrimSpace(r.URL.Query().Get("dir"))))
	if dir == "" {
		dir = root
	}
	return map[string]string{"dir": dir, "name": modeltables.ExportName(s.files(), dir, root)}, nil
}

// tablesExportReq is POST /api/tables/export's request: the folder
// (absolute) and the workbook's file name.
type tablesExportReq struct {
	Dir  string `json:"dir" path:"file"`
	Name string `json:"name"`
}

// tablesExport answers POST /api/tables/export: the workbook written into
// the folder under the name given (.xlsx added when it has none), " (2)",
// " (3)" when the name is taken there.
func (s *Server) tablesExport(r *http.Request) (any, error) {
	req, err := decode[tablesExportReq](r)
	if err != nil {
		return nil, err
	}
	model := s.openModelPath()
	if model == "" {
		return nil, errors.New("open a model to export its tables")
	}
	dir := filepath.Clean(strings.TrimSpace(s.expandHome(strings.TrimSpace(req.Dir))))
	if !filepath.IsAbs(dir) {
		return nil, errors.New("choose a folder for the workbook")
	}
	if fi, err := s.files().Stat(dir); err != nil || !fi.IsDir() {
		return nil, errors.New(dir + " is not a folder")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return nil, errors.New("give the workbook a file name, such as tables.xlsx")
	}
	if !strings.EqualFold(filepath.Ext(name), ".xlsx") {
		name += ".xlsx"
	}
	return modeltables.Export(s.walkReader(), s.files(), model, modeltables.FreeName(s.files(), filepath.Join(dir, name)), false)
}
