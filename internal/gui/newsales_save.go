package gui

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// salesSaveReq is the plan and (when tabular) cells the editor saves
// together. Create holds the settings for a new line's assumptions file.
type salesSaveReq struct {
	Provisional bool           `json:"provisional"`
	Confirm     string         `json:"confirm"`
	Cancel      string         `json:"cancel"`
	Line        string         `json:"line"`
	Path        string         `json:"path"`
	Values      map[string]any `json:"values"`
	Cells       string         `json:"cells"`
	Copied      string         `json:"copied"`
	Create      *productsReq   `json:"create"`
}

func (s *Server) saveSalesPlan(r *http.Request) (any, error) {
	return postChange(r, func(req salesSaveReq) (map[string]any, error) {
		if req.Confirm != "" {
			s.pendingSales.Delete(req.Confirm)
			return map[string]any{"ok": true}, nil
		}
		if req.Cancel != "" {
			return map[string]any{"ok": true}, s.cancelPendingSale(req.Cancel)
		}
		model := s.modelPath()
		assumptions, err := s.writeSalesPlan(req)
		out := map[string]any{"ok": true, "assumptions": assumptions}
		if err != nil || !req.Provisional || req.Create == nil || req.Create.Parent == "" {
			return out, err
		}
		// Creation uses WriteNew for each destination. Only those new
		// files can be undone, never a path supplied by a cancel request.
		files := []string{req.Path, resolve(filepath.Dir(model), assumptions)}
		if req.Cells != "" {
			files = append(files, filepath.Join(filepath.Dir(req.Path), "sales_"+req.Line+"_cells.csv"))
		}
		pending := &pendingSale{model: model, line: req.Line, files: map[string][sha256.Size]byte{}}
		for _, path := range files {
			raw, err := s.files().Read(path)
			if err != nil {
				return nil, err
			}
			pending.files[path] = sha256.Sum256(raw)
		}
		receipt := rand.Text()
		s.pendingSales.Store(receipt, pending)
		out["receipt"] = receipt
		return out, nil
	})
}

type pendingSale struct {
	mu          sync.Mutex
	model, line string
	files       map[string][sha256.Size]byte
}

// A lost response may mean the line was actually linked. Never remove
// files while the model names them, or if any has changed since creation.
func (s *Server) cancelPendingSale(receipt string) error {
	entry, ok := s.pendingSales.Load(receipt)
	if !ok {
		return nil
	} // already canceled
	p := entry.(*pendingSale)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.model != s.modelPath() || s.run.isRunning() {
		return errors.New("cannot undo sales creation while running or in another model")
	}
	doc, err := s.loadDoc(docProjection, p.model, "")
	if err != nil {
		return err
	}
	lines, ok := doc.Values["lines_of_business"].([]any)
	if !ok {
		return errors.New("cannot check the model's sales lines")
	}
	files := s.files()
	for _, item := range lines {
		line, ok := item.(map[string]any)
		if !ok || line["name"] == p.line {
			return fmt.Errorf("cannot undo sales creation: %s may still be linked", p.line)
		}
		for _, key := range []string{"new_business", "assumptions"} {
			if rel, _ := line[key].(string); rel != "" {
				for path := range p.files {
					if yamlx.SamePath(files.Stat, resolve(filepath.Dir(p.model), rel), path) {
						return fmt.Errorf("%s is still in use", path)
					}
				}
			}
		}
	}
	for path, sum := range p.files {
		raw, err := files.Read(path)
		if errors.Is(err, fs.ErrNotExist) {
			delete(p.files, path)
			continue
		}
		if err != nil {
			return err
		}
		if sha256.Sum256(raw) != sum {
			return fmt.Errorf("%s changed after creation: the sales files were kept", path)
		}
	}
	for path := range p.files {
		if err := files.Remove(path); err != nil {
			return err
		}
		delete(p.files, path)
	}
	s.pendingSales.Delete(receipt)
	return nil
}

func (s *Server) writeSalesPlan(req salesSaveReq) (string, error) {
	create := req.Create != nil
	if !filepath.IsAbs(req.Path) || req.Line == "" || create && !productName.MatchString(req.Line) {
		return "", errors.New("the sales plan needs a product name and a file path")
	}
	files := s.files()
	var cells, oldCells string
	if create {
		if err := checkDestination(files, req.Path); err != nil {
			return "", err
		}
	} else {
		plan, err := runner.ReadPlanParts(req.Path)
		if err != nil {
			return "", err
		}
		if plan.Mix == nil {
			oldCells = strings.TrimSpace(plan.Cells)
		}
	}
	if req.Cells != "" {
		cellFile := oldCells
		if cellFile == "" {
			cellFile = "sales_" + req.Line + "_cells.csv"
		}
		cells = yamlx.Rel(req.Path, cellFile)
		if oldCells == "" {
			if err := checkDestination(files, cells, req.Path); err != nil {
				return "", err
			}
		} else if yamlx.SamePath(files.Stat, cells, req.Path) {
			return "", yamlx.DestinationInUse(cells)
		}
		if req.Values == nil {
			req.Values = map[string]any{}
		}
		req.Values["cells"] = cellFile
	}
	raw, _, err := s.emitDoc(docReq{Kind: docPlan, Path: req.Path, Values: req.Values, New: create})
	if err != nil {
		return "", err
	}
	raw = salesCopyComment(raw, req.Copied)

	// Both new names must be free before writing either file. If a
	// subsequent write or validation fails, restore only what we wrote.
	var undo []func() error
	write := func(path string, text []byte, newFile bool) error {
		if !newFile {
			// Edit the actual file when the plan or cells is named through
			// a symbolic link, so the aliases keep reading the same mix.
			path = salesWritePath(path)
			before, existed, err := readDoc(files, path)
			if err != nil {
				return err
			}
			if existed {
				if bytes.Equal(text, before) {
					return nil
				}
				if err := files.Write(path, text); err != nil {
					return err
				}
				undo = append(undo, func() error { return files.Write(path, before) })
				return nil
			}
		}
		if err := files.WriteNew(path, text); err != nil {
			return err
		}
		undo = append(undo, func() error { return files.Remove(path) })
		return nil
	}
	save := func() error {
		if cells != "" {
			if err := write(cells, []byte(req.Cells), oldCells == ""); err != nil {
				return err
			}
		}
		if err := write(req.Path, raw, create); err != nil {
			return err
		}
		return runner.CheckPlanFile(req.Path)
	}
	var assumptions string
	if create {
		p := *req.Create
		p.Action, p.Name = "assumptions", req.Line
		assumptions, err = s.changeProductsWith(p, save)
	} else {
		err = save()
	}
	if err != nil {
		for i := len(undo) - 1; i >= 0; i-- {
			if restore := undo[i](); restore != nil {
				err = errors.Join(err, fmt.Errorf("could not put the sales files back: %w", restore))
			}
		}
	}
	return assumptions, err
}

// salesWritePath is the directory entry an edit updates. Separate hard
// links are separate names when an edit publishes atomically.
func salesWritePath(path string) string {
	if target, err := resolvedPath(path); err == nil {
		return target
	}
	if dir, err := resolvedPath(filepath.Dir(path)); err == nil {
		return filepath.Join(dir, filepath.Base(path))
	}
	return filepath.Clean(path)
}

const salesCopyPrefix = "# Kinds of policy copied from "

// salesCopyComment records where pasted-in policy kinds were copied from,
// without altering the rest of an existing plan's text.
func salesCopyComment(raw []byte, copied string) []byte {
	lines := strings.Split(string(raw), "\n")
	out := make([]string, 0, len(lines)+1)
	if copied != "" {
		out = append(out, salesCopyPrefix+copied+".")
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, salesCopyPrefix) {
			out = append(out, line)
		}
	}
	return []byte(strings.Join(out, "\n"))
}
