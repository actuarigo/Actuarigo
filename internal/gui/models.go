package gui

// Model folders (MF1b): what a model folder is (findModel), a model's name
// (modelName) and folder (modelFolder), opening one from the page (POST
// /api/models/open), and the recent models kept in the preferences (GET
// and POST /api/models/recent). The start-up order is OpenAtStart's
// (server.go). Nothing here creates or copies a model (MF2a).

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/modeltables"
)

// maxRecent is how many models Recent models keeps.
const maxRecent = 10

// errModelBusy is the refusal to switch models while a run, a generation
// or a reporting job is going.
var errModelBusy = errors.New("A run is going. Stop it or wait for it to finish, then open the model.")

// findModel is the model in path (P1), on the local disk: findModelIn.
func findModel(path string) (projectionFile string, ok bool) { return findModelIn(disk, path) }

// findModelIn is the projection file of the model path holds, read through
// files, and whether there is one:
//   - a folder holding config/projection.yaml;
//   - a config/ folder holding projection.yaml;
//   - a folder whose projection.yaml has lines_of_business at its top
//     (topFacts.hasLines);
//   - a file chosen directly: a run.yaml or projection.yaml is its folder,
//     as above; any other YAML file with lines_of_business at its top is
//     the model itself (a recent model whose projection file has its own
//     name).
//
// Anything else (an empty folder, a folder or file with no model) is not
// a model.
func findModelIn(files Files, path string) (string, bool) {
	if strings.TrimSpace(path) == "" {
		return "", false
	}
	path, _ = filepath.Abs(path)
	fi, err := files.Stat(path)
	if err != nil {
		return "", false
	}
	hasLines := func(p string) bool { return (*parseCache)(nil).top(files, p).hasLines }
	if !fi.IsDir() {
		switch n := filepath.Base(path); {
		case n == "run.yaml" || n == "projection.yaml":
			path = filepath.Dir(path)
		case strings.HasSuffix(n, ".yaml") && hasLines(path):
			return path, true
		default:
			return "", false
		}
	}
	isFile := func(p string) bool {
		fi, err := files.Stat(p)
		return err == nil && !fi.IsDir()
	}
	if p := filepath.Join(path, "config", "projection.yaml"); isFile(p) {
		return p, true
	}
	if p := filepath.Join(path, "projection.yaml"); isFile(p) && (filepath.Base(path) == "config" || hasLines(p)) {
		return p, true
	}
	return "", false
}

// modelFolder is the folder a model is (P3): the folder holding config/
// when the projection file sits in a folder named config, else the
// projection file's own folder.
func modelFolder(projectionFile string) string { return modeltables.ModelFolder(projectionFile) }

// modelName is a model's name: its folder's (modelFolder). Home, the top
// bar's model menu and Recent models show it.
func modelName(projectionFile string) string { return filepath.Base(modelFolder(projectionFile)) }

// openModelPath is the open model's projection file (absolute) when it
// exists on the disk, else "": no model is open (Home's start screen).
func (s *Server) openModelPath() string {
	m := s.modelPath()
	if m == "" {
		return ""
	}
	if fi, err := s.files().Stat(m); err != nil || fi.IsDir() {
		return ""
	}
	abs, _ := filepath.Abs(m)
	return abs
}

// openModelAt makes the model whose projection file is proj the open one,
// as start-up opens one: its own run.yaml beside it when that is a
// projection of it (OpenRunFile), else its first projection or none
// (OpenModel).
func (s *Server) openModelAt(proj string) {
	run := filepath.Join(filepath.Dir(proj), "run.yaml")
	if _, ok := readRunFileWith(s.files(), run); ok {
		s.OpenRunFile(run)
		s.prefs.Model = proj
		if m, _ := filepath.Abs(s.modelPath()); m == proj {
			return
		}
	}
	s.OpenModel(proj)
}

// noteRecent puts a model's projection file at the top of Recent models,
// at most maxRecent kept; "" changes nothing.
func (s *Server) noteRecent(proj string) {
	if proj == "" {
		return
	}
	list := []string{proj}
	for _, p := range s.prefs.Recent {
		if p != proj && len(list) < maxRecent {
			list = append(list, p)
		}
	}
	s.prefs.Recent = list
}

// recentModels are Recent models: the open model first, then those kept
// that still exist, at most maxRecent.
func (s *Server) recentModels() []string {
	cur := s.openModelPath()
	list := []string{}
	if cur != "" {
		list = append(list, cur)
	}
	for _, p := range s.prefs.Recent {
		if len(list) < maxRecent && !slices.Contains(list, p) && s.files().Exists(p) {
			list = append(list, p)
		}
	}
	return list
}

// recentModel is one model as GET /api/models/recent lists it.
type recentModel struct {
	Name       string `json:"name"`
	Folder     string `json:"folder"`
	Projection string `json:"projection"`
	Current    bool   `json:"current"`
	// CreatedWith is the version of Actuarigo that made the model (its
	// created_with, P11), "" when the file does not say.
	CreatedWith string `json:"created_with,omitempty"`
}

// recentModelOf is a model's row; current marks the open model.
func (s *Server) recentModelOf(proj string, current bool) recentModel {
	r := recentModel{Name: modelName(proj), Folder: modelFolder(proj), Projection: proj, Current: current}
	if v, ok := yamlTop(s.files(), proj)["created_with"]; ok && v != nil {
		r.CreatedWith = strings.TrimSpace(fmt.Sprint(v))
	}
	return r
}

// recentRows are the recent models as the page lists them.
func (s *Server) recentRows() []recentModel {
	cur := s.openModelPath()
	rows := []recentModel{}
	for _, p := range s.recentModels() {
		rows = append(rows, s.recentModelOf(p, p == cur))
	}
	return rows
}

// getRecentModels is GET /api/models/recent: [{name, folder, projection,
// current, created_with}], the open model first.
func (s *Server) getRecentModels(r *http.Request) (any, error) {
	return s.recentRows(), nil
}

// postRecentModels is POST /api/models/recent {remove: projection}: that
// model taken off the list, saved in the preferences; nothing on the disk
// is touched. It answers the list.
func (s *Server) postRecentModels(r *http.Request) (any, error) {
	var req struct {
		Remove string `json:"remove"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	s.ForgetRecent(req.Remove)
	return s.recentRows(), nil
}

// ForgetRecent takes the model whose projection file is projection off
// Recent models and saves the preferences; nothing on the disk is touched.
// The model menu's × (POST /api/models/recent) and the Mac's File › Open
// Recent › Clear Menu, one model at a time (MF2b), both come here.
func (s *Server) ForgetRecent(projection string) {
	s.prefs.Recent = slices.DeleteFunc(slices.Clone(s.prefs.Recent), func(p string) bool { return p == projection })
	s.savePrefs()
}

// ClearRecent empties Recent models, the open model's place in it too,
// and saves the preferences (the Mac's File › Open Recent › Clear Menu,
// CL3 item 6); nothing on the disk is touched. The page is told by the
// window (shell.menuAction "recent-changed") and draws the list again.
func (s *Server) ClearRecent() {
	s.prefs.Recent = nil
	s.savePrefs()
}

// RefreshRecent reads Recent models again and tells OnRecent's fn when
// they changed: a model whose folder was removed on the disk is gone from
// the Mac's Open Recent (CL3 item 6).
func (s *Server) RefreshRecent() { s.notifyRecent() }

// openModelResp is POST /api/models/open's answer: NotModel and the
// folder when the path holds no model (nothing changed), else Model, the
// model found, and Opened once it is the open one.
type openModelResp struct {
	NotModel bool         `json:"not_model,omitempty"`
	Folder   string       `json:"folder,omitempty"`
	Opened   bool         `json:"opened,omitempty"`
	Model    *recentModel `json:"model,omitempty"`
}

// postOpenModel is POST /api/models/open {path, dry}: the model in path
// (findModel) opened (openModelAt), saved to the preferences and put at
// the top of Recent models, the model left kept on the list below it. A
// path with no model answers not_model and changes nothing; dry only says
// which. Refused while a run, a generation or a reporting job is going
// (holdJob), nothing changed.
func (s *Server) postOpenModel(r *http.Request) (any, error) {
	var req struct {
		Path string `json:"path" path:"file"`
		Dry  bool   `json:"dry"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	path := s.expandHome(strings.TrimSpace(req.Path))
	if path != "" {
		path, _ = filepath.Abs(path)
	}
	proj, ok := findModelIn(s.files(), path)
	if !ok {
		folder := path
		if fi, err := s.files().Stat(path); err == nil && !fi.IsDir() {
			folder = filepath.Dir(path)
		}
		return openModelResp{NotModel: true, Folder: folder}, nil
	}
	if req.Dry {
		m := s.recentModelOf(proj, proj == s.openModelPath())
		return openModelResp{Model: &m}, nil
	}
	if s.gen.isRunning() {
		return nil, conflict(errModelBusy)
	}
	release, err := s.holdJob("Opening a model")
	if err != nil {
		return nil, conflict(errModelBusy)
	}
	defer release()
	s.noteRecent(s.openModelPath())
	s.openModelAt(proj)
	s.noteRecent(s.openModelPath())
	s.startNote = ""
	s.savePrefs()
	m := s.recentModelOf(s.openModelPath(), true)
	return openModelResp{Opened: true, Model: &m}, nil
}
