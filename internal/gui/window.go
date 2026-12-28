package gui

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// The desktop window's side of the server (DW1; the window itself is
// cmd/actuarigo-gui's, behind -tags desktop): what closing the window would
// lose, stopping the work going on before a quit, the page's unsaved state
// (POST /api/unsaved, from shell.js's setDirty), the first ping -smoke
// waits for, and the note Home shows when the window could not start and
// the page opened in the browser instead; and (DW2a) a link to an outside
// address, which opens in the system browser, never in the window.

// fallbackNote is Home's note when the program opened in the browser
// because its window could not start (homeResp.WindowNote).
const fallbackNote = "Actuarigo opened in your browser because its own window could not start on this computer."

// windowState is the page's unsaved mark, as the page last said it, and
// whether the program fell back to the browser.
type windowState struct {
	mu        sync.Mutex
	unsaved   bool
	onUnsaved func(bool)
	fallback  bool
	picker    Picker // the window's Open dialog (SetPicker); nil: none
	// onRecent is told of Recent models when they change (OnRecent);
	// lastRecent is what it was last told.
	onRecent   func([]RecentModel)
	lastRecent []RecentModel
}

// Pending says what closing the window would lose: a run or a generation
// going on (running), and changes the page has not saved (unsaved).
func (s *Server) Pending() (running, unsaved bool) {
	s.win.mu.Lock()
	unsaved = s.win.unsaved
	s.win.mu.Unlock()
	return s.run.isRunning() || s.gen.isRunning(), unsaved
}

// StopAndWait stops a run and a generation going on, as the Stop button
// does (a stopped run's output folder stays marked incomplete), and waits
// until nothing is busy (busy: a save finishing too), at most limit. It is
// false when the work was still going at limit.
func (s *Server) StopAndWait(limit time.Duration) bool {
	s.run.stop()
	s.gen.stop()
	for end := time.Now().Add(limit); s.busy(); {
		if time.Now().After(end) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
	return true
}

// OnUnsaved calls fn with the page's unsaved state each time the page says
// it changed: the window shows it in its title.
func (s *Server) OnUnsaved(fn func(unsaved bool)) {
	s.win.mu.Lock()
	s.win.onUnsaved = fn
	s.win.mu.Unlock()
}

// RecentModel is one of Recent models as the Mac's File menu lists it
// (MF2b): the model's name, its projection file (what opening it takes)
// and whether it is the open model. The list is the model menu's
// (recentModels): the open model first, then the others kept.
type RecentModel struct {
	Name       string
	Projection string
	Current    bool
}

// OnRecent calls fn with Recent models now, and again each time the list
// or the open model changes (each change is saved to the preferences,
// savePrefs, which tells it; the same list twice is not told): the Mac's
// File › Open Recent is rebuilt from it (MF2b), as OnUnsaved tells the
// window's title. fn is called on the goroutine that made the change.
func (s *Server) OnRecent(fn func([]RecentModel)) {
	s.win.mu.Lock()
	s.win.onRecent = fn
	s.win.lastRecent = nil
	s.win.mu.Unlock()
	s.notifyRecent()
}

// menuRecent is Recent models as RecentModel rows.
func (s *Server) menuRecent() []RecentModel {
	cur := s.openModelPath()
	rows := []RecentModel{}
	for _, p := range s.recentModels() {
		rows = append(rows, RecentModel{Name: modelName(p), Projection: p, Current: p == cur})
	}
	return rows
}

// notifyRecent tells OnRecent's fn of Recent models when they differ from
// what it was last told; nothing without one.
func (s *Server) notifyRecent() {
	s.win.mu.Lock()
	fn := s.win.onRecent
	s.win.mu.Unlock()
	if fn == nil {
		return
	}
	rows := s.menuRecent()
	s.win.mu.Lock()
	same := s.win.lastRecent != nil && slices.Equal(s.win.lastRecent, rows)
	if !same {
		s.win.lastRecent = rows
	}
	s.win.mu.Unlock()
	if !same {
		fn(rows)
	}
}

// OpenedInBrowser records that the window could not start and the page
// opened in the browser: Home says so, once (homeResp.WindowNote).
func (s *Server) OpenedInBrowser() {
	s.win.mu.Lock()
	s.win.fallback = true
	s.win.mu.Unlock()
}

// windowNote is Home's note on the browser fallback, "" when there was none.
func (s *Server) windowNote() string {
	s.win.mu.Lock()
	defer s.win.mu.Unlock()
	if s.win.fallback {
		return fallbackNote
	}
	return ""
}

// FirstPing is closed when a page first pings: the page has loaded and
// runs (-smoke waits for it).
func (s *Server) FirstPing() <-chan struct{} { return s.tabs.firstPing() }

// postUnsaved is POST /api/unsaved {unsaved}: the page's unsaved mark, sent
// when it changes.
func (s *Server) postUnsaved(r *http.Request) (any, error) {
	var req struct {
		Unsaved bool `json:"unsaved"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	s.win.mu.Lock()
	s.win.unsaved = req.Unsaved
	fn := s.win.onUnsaved
	s.win.mu.Unlock()
	if fn != nil {
		fn(req.Unsaved)
	}
	return "ok", nil
}

// postOpenLink is POST /api/open-link {url}: a link to an address that is
// not the program's own, opened in the system browser (the opener), so the
// page stays where it is. shell.js sends every such click here, in the
// browser as in the window, where the link would otherwise replace the
// page with no way back. Only web and mail addresses open.
func (s *Server) postOpenLink(r *http.Request) (any, error) {
	var req struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	u, err := url.Parse(req.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto") || (u.Scheme != "mailto" && u.Host == "") {
		return nil, fmt.Errorf("%q is not a web address", req.URL)
	}
	if err := s.opener(u.String()); err != nil {
		return nil, fmt.Errorf("the browser could not be opened on %s: %v", u.String(), err)
	}
	return "ok", nil
}

// OpenInBrowser opens url in the default browser (the window's fallback).
func OpenInBrowser(url string) error { return openURL(url) }

// Picker is the system's own Open dialog, which the window has and a
// browser tab does not (DW4). Pick shows it titled title, choosing a file
// (mode "file") or a folder ("dir"), opened at the folder dir ("" leaves
// it to the system), and returns the path chosen, "" on Cancel.
type Picker interface {
	Pick(title, mode, dir string) (path string, err error)
}

// SetPicker gives the server the window's Open dialog (the launcher, in
// the window build); nil is none, as in the browser and its fallback.
func (s *Server) SetPicker(p Picker) {
	s.win.mu.Lock()
	s.win.picker = p
	s.win.mu.Unlock()
}

// pickResp is POST /api/pick's answer: Native false when there is no
// system dialog (the page shows its own browser), else Path, "" on Cancel.
type pickResp struct {
	Native bool   `json:"native"`
	Path   string `json:"path"`
}

// postPick is POST /api/pick {title, mode, start}: the window's Open
// dialog (ui.js pickFile asks it first), opened at start's folder (pickDir).
// It answers when the dialog closes; the other requests go on meanwhile.
func (s *Server) postPick(r *http.Request) (any, error) {
	var req struct {
		Title string `json:"title"`
		Mode  string `json:"mode"`
		Start string `json:"start" path:"file"`
	}
	if err := readJSON(r, &req); err != nil {
		return nil, err
	}
	s.win.mu.Lock()
	p := s.win.picker
	s.win.mu.Unlock()
	if p == nil {
		return pickResp{}, nil
	}
	mode := req.Mode
	if mode == "" {
		mode = "file"
	}
	if mode != "file" && mode != "dir" {
		return nil, fmt.Errorf("%q is not a picker mode (file or dir)", req.Mode)
	}
	path, err := p.Pick(req.Title, mode, s.pickDir(req.Start))
	if err != nil {
		return nil, fmt.Errorf("the system's file dialog could not open: %v", err)
	}
	return pickResp{Native: true, Path: path}, nil
}

// pickDir is the folder the Open dialog opens at for start (a field's file
// or a folder, ~ the home folder, as the page's own browser reads it): the
// file's folder, the folder itself, else "" (nothing there: the system's
// choice).
func (s *Server) pickDir(start string) string {
	start = s.expandHome(strings.TrimSpace(start))
	if start == "" {
		return ""
	}
	start, _ = filepath.Abs(start)
	fi, err := s.files().Stat(start)
	switch {
	case err != nil:
		return ""
	case fi.IsDir():
		return start
	default:
		return filepath.Dir(start)
	}
}

// inWindow reports whether the page is in the desktop window: the server
// has the window's Open dialog (SetPicker), which the browser and the
// browser fallback do not. The page takes Ctrl+N and Cmd+N only there
// (shell.js; GET /api/state's window).
func (s *Server) inWindow() bool {
	s.win.mu.Lock()
	defer s.win.mu.Unlock()
	return s.win.picker != nil
}
