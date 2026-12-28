package gui

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// salesSaveReq is the plan and (when tabular) cells the editor saves
// together. Create holds the settings for a new line's assumptions file.
type salesSaveReq struct {
	RequestID   string         `json:"request_id"`
	Provisional bool           `json:"provisional"`
	Confirm     string         `json:"confirm"`
	Cancel      string         `json:"cancel"`
	Line        string         `json:"line"`
	Path        string         `json:"path" path:"file"`
	Values      map[string]any `json:"values"`
	Cells       string         `json:"cells"`
	Copied      string         `json:"copied"`
	Create      *productsReq   `json:"create"`
	// UseKept uses the files an earlier set-up kept under these names, as
	// they are: a new line's plan, cells and assumptions, or an existing
	// line's cells file (keptfiles.go). CellsName names a new cells file for
	// an existing line, without its .csv (blank: sales_<line>_cells).
	UseKept   bool   `json:"use_kept"`
	CellsName string `json:"cells_name"`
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
		if !req.Provisional || req.Create == nil || req.Create.Parent == "" {
			assumptions, _, err := s.writeSalesPlan(req)
			return map[string]any{"ok": true, "assumptions": assumptions}, err
		}

		// Publish the rollback key before writing. Cancellation must wait
		// for the whole set, even if the browser has stopped waiting.
		receipt := req.RequestID
		if receipt == "" {
			receipt = rand.Text() // older editors
		}
		model := s.modelPath()
		pending := &pendingSale{model: model, line: req.Line}
		pending.mu.Lock()
		defer pending.mu.Unlock()
		if _, loaded := s.pendingSales.LoadOrStore(receipt, pending); loaded {
			return nil, errors.New("this sales request was already used")
		}
		assumptions, files, err := s.writeSalesPlan(req)
		if err != nil {
			s.pendingSales.Delete(receipt)
			return nil, err
		}
		// Creation uses WriteNew for each destination. Only those new
		// files can be undone, never a path supplied by a cancel request
		// nor a kept file the new line uses.
		created := make(map[string]saleFile)
		for _, path := range files {
			raw, err := s.files().Read(path)
			if err != nil {
				return nil, err
			}
			info, err := s.files().Stat(path)
			if err != nil {
				return nil, err
			}
			created[path] = saleFile{info, sha256.Sum256(raw)}
		}
		pending.files = created
		return map[string]any{"ok": true, "assumptions": assumptions, "receipt": receipt}, nil
	})
}

type saleFile struct {
	info fs.FileInfo
	sum  [sha256.Size]byte
}

type pendingSale struct {
	mu          sync.Mutex
	model, line string
	files       map[string]saleFile
}

// A lost response may mean the line was actually linked. Never remove
// files while the model names them, or if any has changed since creation.
func (s *Server) cancelPendingSale(receipt string) error {
	// If cancellation beats the POST to the server, fence off its ID
	// so a delayed request cannot recreate the files after a clean Save.
	entry, _ := s.pendingSales.LoadOrStore(receipt, &pendingSale{})
	p := entry.(*pendingSale)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.model == "" {
		return nil
	}
	if current, ok := s.pendingSales.Load(receipt); !ok || current != p {
		return nil
	}
	if p.files == nil {
		return errors.New("could not verify the newly created sales files")
	}
	if p.model != s.modelPath() || s.run.isRunning() {
		return errors.New("cannot undo sales creation while running or in another model")
	}
	files := s.files()
	raw, err := files.Read(p.model)
	if err != nil {
		return err
	}
	lines, err := linesOf(raw)
	if err != nil || lines == nil {
		return errors.New("cannot check the model's sales lines")
	}
	// Another line can also use the new cells through a different plan.
	var reads []fileRead
	plans := map[string]salesPlanRead{}
	sens := map[string][]runner.Sensitivity{}
	for _, set := range s.lineFileSets(p.model, lines) {
		dir := filepath.Dir(set.path)
		for _, line := range set.lines {
			if line.Name == "" || line.Name == p.line {
				return fmt.Errorf("cannot undo sales creation: %s may still be linked", p.line)
			}
			reads = append(reads, fileRead{path: resolve(dir, line.Assumptions), inherits: true},
				fileRead{path: resolve(dir, line.Inforce)})
		}
		for _, sale := range set.salesPlanFiles(sens) {
			reads = append(reads, fileRead{path: sale.path, inherits: true},
				fileRead{path: readSalesPlan(plans, sale.path).cells})
		}
	}
	for path := range p.files {
		if len(fileUsers(files, reads, s.inputExtendsChain, path)) != 0 {
			return fmt.Errorf("%s is still in use", path)
		}
	}
	for path, original := range p.files {
		raw, err := files.Read(path)
		if errors.Is(err, fs.ErrNotExist) {
			delete(p.files, path)
			continue
		}
		if err != nil {
			return err
		}
		info, err := files.Stat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(original.info, info) || sha256.Sum256(raw) != original.sum {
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

// writeSalesPlan writes a sales line's files and answers a new line's
// assumptions file, as the model writes it, and the files it created.
func (s *Server) writeSalesPlan(req salesSaveReq) (string, []string, error) {
	create := req.Create != nil
	if !filepath.IsAbs(req.Path) || req.Line == "" || create && !productName.MatchString(req.Line) {
		return "", nil, errors.New("the sales plan needs a product name and a file path")
	}
	if create {
		return s.createSalesPlan(req)
	}
	files := s.files()
	plan, err := runner.ReadPlanParts(req.Path)
	if err != nil {
		return "", nil, err
	}
	var cells, oldCells string
	if plan.Mix == nil {
		oldCells = strings.TrimSpace(plan.Cells)
	}
	keep := false // the cells file is a kept one, read as it is
	if req.Cells != "" {
		cellFile := oldCells
		if cellFile == "" {
			if cellFile = salesCellsName(req.Line); req.CellsName != "" {
				if !productName.MatchString(req.CellsName) {
					return "", nil, errors.New("the file name may use only letters, digits, _ and -")
				}
				cellFile = req.CellsName + ".csv"
			}
		}
		cells = yamlx.Rel(req.Path, cellFile)
		setSalesCells(&req, cellFile)
		if oldCells != "" {
			if yamlx.SamePath(files.Stat, cells, req.Path) {
				return "", nil, yamlx.DestinationInUse(cells)
			}
		} else if err := checkDestination(files, cells, req.Path); errors.Is(err, fs.ErrExist) && !yamlx.SamePath(files.Stat, cells, req.Path) {
			if keep, err = s.keptCells(&req, cells); err != nil {
				return "", nil, err
			}
		} else if err != nil {
			return "", nil, err
		}
	}
	raw, _, err := s.emitDoc(docReq{Kind: docPlan, Path: req.Path, Values: req.Values})
	if err != nil {
		return "", nil, err
	}
	w := salesWriter{files: files}
	if cells != "" && !keep {
		err = w.write(cells, []byte(req.Cells), oldCells == "")
	}
	if err == nil {
		err = w.write(req.Path, salesCopyComment(raw, req.Copied), false)
	}
	if err == nil {
		err = runner.CheckPlanFile(req.Path)
	}
	return "", nil, w.undone(err)
}

// setSalesCells names the plan's cells file.
func setSalesCells(req *salesSaveReq, file string) {
	if req.Values == nil {
		req.Values = map[string]any{}
	}
	req.Values["cells"] = file
}

// keptCells settles a cells file kept from an earlier table: used as it is
// when it holds the very points being saved, or when the user chose it (the
// points saved are then the file's own). Anything else asks (keptFiles),
// and so does a file another line reads or the plan could not be read with.
func (s *Server) keptCells(req *salesSaveReq, cells string) (bool, error) {
	files := s.files()
	free := !s.cellsRead(cells)
	text, err := files.Read(cells)
	usable := free && err == nil && len(text) > 0
	if usable && string(text) == req.Cells {
		return true, nil
	}
	usable = usable && s.checkKeptCells(*req, string(text)) == nil
	if usable && req.UseKept {
		req.Cells, req.Copied = string(text), ""
		return true, nil
	}
	dir := filepath.Dir(req.Path)
	name := freeName(strings.TrimSuffix(filepath.Base(cells), ".csv"), func(n string) bool {
		return checkDestination(files, filepath.Join(dir, n+".csv")) == nil
	})
	return false, &keptFiles{Files: []string{relTo(filepath.Dir(s.modelPath()), cells)}, Name: name, Usable: usable}
}

// createSalesPlan writes a new line's plan, cells and assumptions, or, when
// the user chose the files kept under those names, checks the plan and
// writes only the assumptions file if it is not there.
func (s *Server) createSalesPlan(req salesSaveReq) (string, []string, error) {
	files := s.files()
	targets := []string{req.Path}
	cells := ""
	if req.Cells != "" && !req.UseKept {
		cells = filepath.Join(filepath.Dir(req.Path), salesCellsName(req.Line))
		targets = append(targets, cells)
		setSalesCells(&req, filepath.Base(cells))
	}
	raw, _, err := s.emitDoc(docReq{Kind: docPlan, Path: req.Path, Values: req.Values, New: true})
	if err != nil {
		return "", nil, err
	}
	w := salesWriter{files: files}
	var created []string
	// Every name must be free before any file is written. If a subsequent
	// write or validation fails, only what was written is taken back.
	save := func(assumptions string, asmKept bool) error {
		all := append(slices.Clone(targets), assumptions)
		if req.UseKept {
			if err := s.checkKeptPlan(req, assumptions); err != nil {
				return err
			}
			all = []string{assumptions}
		} else {
			kept, err := keptOf(files, filepath.Dir(s.modelPath()), all...)
			if err != nil {
				return err
			}
			if len(kept) > 0 {
				return s.keptSales(req, kept, assumptions)
			}
			if cells != "" {
				if err := w.write(cells, []byte(req.Cells), true); err != nil {
					return err
				}
			}
			if err := w.write(req.Path, salesCopyComment(raw, req.Copied), true); err != nil {
				return err
			}
		}
		if !asmKept || !req.UseKept {
			created = all
		}
		return runner.CheckPlanFile(req.Path)
	}
	p := *req.Create
	p.Action, p.Name = "assumptions", req.Line
	assumptions, err := s.changeProductsWith(p, save)
	return assumptions, created, w.undone(err)
}

// salesWriter writes the sales files, keeping how to take each back.
type salesWriter struct {
	files Files
	undo  []func() error
}

func (w *salesWriter) write(path string, text []byte, newFile bool) error {
	files := w.files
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
			w.undo = append(w.undo, func() error { return files.Write(path, before) })
			return nil
		}
	}
	if err := files.WriteNew(path, text); err != nil {
		return err
	}
	w.undo = append(w.undo, func() error { return files.Remove(path) })
	return nil
}

// undone takes back what was written when err says the save failed.
func (w *salesWriter) undone(err error) error {
	if err != nil {
		for i := len(w.undo) - 1; i >= 0; i-- {
			if restore := w.undo[i](); restore != nil {
				err = errors.Join(err, fmt.Errorf("could not put the sales files back: %w", restore))
			}
		}
	}
	return err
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
