package gui

// Import from Excel… and Re-import from a workbook… (XL2b, D9 to D12):
// the Tables view's two actions, thin handlers over internal/modeltables,
// the code actuarigo workbook import|reimport calls. POST /api/tables/import
// answers the report (nothing written); POST /api/tables/import/apply works
// it out again and writes it, refusing to overwrite a table edited in
// Actuarigo without the overwrite choice. Every count and sentence is the
// package's; the page shows them as given.

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
)

// tablesImportReq is POST /api/tables/import's and .../apply's request: the
// workbook's path (absolute), the old workbook's file name for a re-import
// ("" for an import), and, to apply, the choice to overwrite tables edited
// in Actuarigo.
type tablesImportReq struct {
	Workbook       string `json:"workbook" path:"file"`
	Old            string `json:"old,omitempty"`
	OverwriteEdits bool   `json:"overwrite_edits,omitempty"`
	// Edited are, to apply, the files of the tables edited in Actuarigo
	// the report shown named (D10): another set found now writes nothing.
	Edited []string `json:"edited,omitempty"`
}

// importRequest is the shared code's request for the open model: its tables
// (modeltables.ImportTables, the command line's list too) with the places
// that use each, in words.
func (s *Server) importRequest(req tablesImportReq) (modeltables.ImportRequest, error) {
	root := s.libraryRoot()
	if root == "" {
		return modeltables.ImportRequest{}, errors.New("open a model first: tables are imported into the model's tables folder")
	}
	wb := strings.TrimSpace(s.expandHome(strings.TrimSpace(req.Workbook)))
	if wb == "" {
		return modeltables.ImportRequest{}, errors.New("choose a workbook to import")
	}
	if !filepath.IsAbs(wb) {
		return modeltables.ImportRequest{}, errors.New("internal error: the workbook must be absolute")
	}
	tables, err := s.importTables(root)
	if err != nil {
		return modeltables.ImportRequest{}, err
	}
	return modeltables.ImportRequest{Root: root, Tables: tables, Workbook: filepath.Clean(wb), Old: strings.TrimSpace(req.Old), Uses: true}, nil
}

// importTables are the model's tables the import matches among
// (modeltables.ImportTables, the command line's list too), each with the
// places that use it in this page's words (the Used-by walk, tableUses).
func (s *Server) importTables(root string) ([]modeltables.ModelTable, error) {
	tables, err := modeltables.ImportTables(s.walkReader(), s.openModelPath())
	if err != nil {
		return nil, err
	}
	_, _, uses := s.modelTableFiles(root)
	for i := range tables {
		for _, u := range uses[tables[i].File] {
			if u.Words != "" && !slices.Contains(tables[i].UsedBy, u.Words) {
				tables[i].UsedBy = append(tables[i].UsedBy, u.Words)
			}
		}
	}
	return tables, nil
}

// tablesImport answers POST /api/tables/import: the report (D11), nothing
// written.
func (s *Server) tablesImport(r *http.Request) (any, error) {
	req, err := decode[tablesImportReq](r)
	if err != nil {
		return nil, err
	}
	ir, err := s.importRequest(req)
	if err != nil {
		return nil, err
	}
	return modeltables.PlanImport(s.files(), ir)
}

// tablesImportApply answers POST /api/tables/import/apply: the import
// worked out again and written (D10: with tables edited in Actuarigo among
// them, only with overwrite_edits and only when they are the ones the
// report shown named, edited; else nothing is written and the answer says
// so).
func (s *Server) tablesImportApply(r *http.Request) (any, error) {
	req, err := decode[tablesImportReq](r)
	if err != nil {
		return nil, err
	}
	ir, err := s.importRequest(req)
	if err != nil {
		return nil, err
	}
	ir.Confirm, ir.ConfirmedEdits = true, req.Edited
	return modeltables.ApplyImport(s.files(), ir, req.OverwriteEdits)
}
