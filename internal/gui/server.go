// Package gui serves the Actuarigo desktop GUI: a page embedded in the binary,
// served on 127.0.0.1 and opened in the user's browser. The page edits the run
// file and the projection YAML, edits and validates the other config YAMLs,
// runs the projection, and shows the results.
//
// Every API call must carry the random token handed to the browser in the
// launch URL, so other web pages cannot reach the API.
package gui

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"time"
)

//go:embed web
var webFS embed.FS

// Server is the GUI's HTTP server.
type Server struct {
	treatyShares editorShareCache
	tableSaves   tableSaves // the tables the pages' saves wrote, until each save ends (tableTakeBack)
	pendingSales sync.Map   // temporary receipt -> *pendingSale, until the product confirms or cancels a link

	token   string
	mux     *http.ServeMux
	run     runState
	gen     genState // the scenario generation (generators.go)
	prefs   prefs
	tabs    tabs        // the open pages, for quitting when the last has gone
	win     windowState // the page's unsaved mark and the browser fallback, for the window (window.go)
	fs      Files       // the disk (files.go); nil is the local disk
	docs    fs.FS       // the Help menu's documentation (Options.Docs); nil is none
	version string      // the build's version (Options.Version)
	hashes  hashCache   // the inputs' hashes Home compares (freshness.go)
	editsMu sync.Mutex  // guards prefs.ModelEdits (recordModelEdit, valuations_home.go)
	// prefsMu guards prefs.OutputSpeeds, which a finished run's goroutine
	// writes (recordSpeed), and every write of the preferences file.
	prefsMu sync.Mutex
	parsed  parseCache // what the loaders returned for files unchanged since (parsecache.go)
	// earlier are the texts this session has seen of each file a save
	// wrote (savehistory.go), guarded by earlierMu.
	earlier   map[string][][]byte
	earlierMu sync.Mutex
	// lastText is the text each file was left at by this session's last
	// save (a file changed since, outside the app, drops its memory).
	lastText map[string][]byte
	// noEarlier turns the memory off: tests only (the every-field replay
	// reports how the save path itself writes a key put back).
	noEarlier bool
	// opener opens a file with the system's default application
	// (Options.Opener; nil is openURL).
	opener func(path string) error
	// configDir and homeDir are Options.ConfigDir and Options.HomeDir.
	configDir, homeDir string
	// launchDirs are the folders the app was launched from (OpenAtStart):
	// the start screen's Start list offers the model in them.
	launchDirs []string
	// startNote is the start screen's note: -model named a folder with no
	// model (OpenAtStart); cleared when a model opens.
	startNote string
	// model fixes the model of a server that only builds a close's results
	// workbook (workbookServer, valuation_workbook.go): no run file, no
	// preferences.
	model string
}

// Options are what the GUI's command hands the server.
type Options struct {
	// Docs is the actuarial documentation, rooted at docs/actuarial (the
	// module root's actuarigo.Docs; a test passes an fstest.MapFS); the Help
	// menu shows the files help.go lists (helpShown). Nil shows none.
	Docs fs.FS
	// Version is the build's version, shown in About ("dev" unset).
	Version string
	// Files is the disk the handlers that take it use (Server.files); nil
	// is the local disk. A test passes a fake that fails on purpose.
	Files Files
	// Opener opens a file with the system's default application (POST
	// /api/open); nil is the system's own. A test passes a stub.
	Opener func(path string) error
	// ConfigDir is the folder the preferences are kept under
	// (ConfigDir/Actuarigo/gui.json); "" is the user's config folder
	// (os.UserConfigDir). A test passes its own, so that servers in one
	// process keep separate preferences.
	ConfigDir string
	// HomeDir is the home folder the file picker's ~ and its Home,
	// Desktop, Documents and Downloads places name; "" is the user's
	// (os.UserHomeDir).
	HomeDir string
}

// New returns a server. defaultRunFile is the run file the page opens when
// the user has not opened one before.
func New(defaultRunFile string, opts Options) (*Server, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	s := &Server{token: hex.EncodeToString(b), mux: http.NewServeMux(), docs: opts.Docs, version: opts.Version, fs: opts.Files, opener: opts.Opener, configDir: opts.ConfigDir, homeDir: opts.HomeDir}
	s.run.instance = rand.Text()
	if s.opener == nil {
		s.opener = openURL
	}
	if s.version == "" {
		s.version = "dev"
	}
	s.prefs = s.loadPrefs()
	if s.prefs.RunFile == "" {
		s.prefs.RunFile = defaultRunFile
	}
	web, _ := fs.Sub(webFS, "web")
	s.mux.Handle("GET /", http.FileServerFS(web))
	s.routes()
	return s, nil
}

// Token is the token a page sends with every API request (the page's URL
// carries it as ?t=).
func (s *Server) Token() string { return s.token }

// OpenRunFile makes path the run file the page opens with.
func (s *Server) OpenRunFile(path string) {
	if abs, err := filepath.Abs(path); err == nil {
		s.prefs.RunFile = abs
	}
}

// RunFile is the run file the page opens with.
func (s *Server) RunFile() string { return s.prefs.RunFile }

// OpenAtStart chooses what the app starts on (CL3 item 0, replacing MF's
// D4 and P6: no model opens by itself):
//  1. runFlag (-run) when given;
//  2. else modelFlag (-model), the model in that folder as Open model
//     folder finds it (findModel), opened and put at the top of Recent
//     models; a folder with no model leaves none open and the start screen
//     says so (startNote);
//  3. else no model: the start screen. The last model opened and the
//     model in the program's folder (dirs) open only when asked: the start
//     screen lists them.
func (s *Server) OpenAtStart(runFlag, modelFlag string, dirs []string) {
	s.launchDirs = dirs
	sweepTableChecks(time.Now())
	switch {
	case runFlag != "":
		s.OpenRunFile(runFlag)
	case modelFlag != "":
		folder, _ := filepath.Abs(s.expandHome(modelFlag))
		proj, ok := findModelIn(s.files(), folder)
		if !ok {
			s.closeModel()
			s.startNote = notModelThere(folder)
			return
		}
		s.openModelAt(proj)
		s.noteRecent(s.openModelPath())
		s.savePrefs()
	default:
		s.closeModel()
	}
}

// OpenModel opens a model with no run file named: its first projection
// (the one beside it first), else none (a place-holder run file).
func (s *Server) OpenModel(model string) {
	abs, err := filepath.Abs(model)
	if err != nil {
		return
	}
	s.prefs.Model = abs
	s.prefs.RunFile = s.placeholderRun(filepath.Dir(abs))
	rows := s.projections().Projections
	for _, p := range rows {
		if !p.Editable {
			s.prefs.RunFile = p.RunFile
			return
		}
	}
	if len(rows) > 0 {
		s.prefs.RunFile = rows[0].RunFile
	}
}

// launchModel is config/projection.yaml in the first of dirs that holds
// one with products and no run.yaml beside it (LaunchRunFile takes those):
// a model whose projections were renamed or removed. Read through
// findModel: the folder's model, when it is its config/projection.yaml and
// lists lines_of_business.
func launchModel(dirs []string) string {
	for _, d := range dirs {
		p, ok := findModel(d)
		if ok && p == filepath.Join(d, "config", "projection.yaml") && (*parseCache)(nil).top(disk, p).hasLines {
			return p
		}
	}
	return ""
}

// LaunchRunFile is config/run.yaml in the first of dirs that holds one, ""
// when none does: a config folder without run.yaml is not a model. (Not
// read through findModel: a launch folder's run.yaml opens even before its
// projection file exists.)
func LaunchRunFile(dirs []string) string {
	for _, d := range dirs {
		p := filepath.Join(d, "config", "run.yaml")
		if fi, err := disk.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// ListenAndOpen serves on a free local port, opens the page in the default
// browser, and returns when the page has been closed for a while: Listen,
// then the browser, QuitWhenIdle and Serve.
func (s *Server) ListenAndOpen(openBrowser bool) error {
	ln, url, err := s.Listen()
	if err != nil {
		return err
	}
	fmt.Println("Close the browser tab to quit.")
	if openBrowser {
		if err := openURL(url); err != nil {
			fmt.Println("could not open a browser:", err)
		}
	}
	go s.QuitWhenIdle()
	return s.Serve(ln)
}

// Listen listens on a free local port and returns the listener and the
// page's address, its token included, which it prints.
func (s *Server) Listen() (net.Listener, string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	url := fmt.Sprintf("http://%s/?t=%s", ln.Addr(), s.token)
	fmt.Println(time.Now().Format("15:04:05"), "Actuarigo GUI at", url)
	return ln, url, nil
}

// Serve serves the pages and the API on ln (from Listen); it returns only
// when ln fails.
func (s *Server) Serve(ln net.Listener) error { return http.Serve(ln, s) }

// QuitWhenIdle exits the program once every page has gone (ExitWhenIdle,
// ticking each second); it returns only if the ticks stop.
func (s *Server) QuitWhenIdle() {
	s.ExitWhenIdle(time.Tick(time.Second), func(why string) {
		fmt.Println(time.Now().Format("15:04:05"), why+"; exiting")
		os.Exit(0)
	})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tok := r.Header.Get("X-Token")
	if r.URL.Path == "/api/bye" {
		tok = r.URL.Query().Get("t") // sent with sendBeacon, which cannot set headers
	}
	if len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/" && tok != s.token {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// tabs are the open pages. Each page makes a random id when it loads and
// sends it with every ping and with its bye; a bye removes the id. The app
// quits when every page has gone (ExitWhenIdle).
//
// Times are wall-clock (the monotonic reading stripped): the monotonic clock
// leaves out sleep on some systems and not on others (Windows), and the rules
// must see a sleep to set it aside.
type tabs struct {
	mu    sync.Mutex
	last  map[string]time.Time // live id → its last ping
	seen  time.Time            // the last ping from any page; zero before the first
	byeAt time.Time            // the last bye
	first chan struct{}        // closed at the first ping (firstPing)
}

func (t *tabs) ping(id string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil {
		t.last = map[string]time.Time{}
	}
	if t.seen.IsZero() {
		close(t.firstLocked())
	}
	t.last[id] = now.Round(0)
	t.seen = now.Round(0)
}

// firstPing is closed at the first ping from any page.
func (t *tabs) firstPing() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.firstLocked()
}

// firstLocked is t.first, made when first asked for; the caller holds t.mu.
func (t *tabs) firstLocked() chan struct{} {
	if t.first == nil {
		t.first = make(chan struct{})
	}
	return t.first
}

func (t *tabs) bye(id string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.last, id)
	t.byeAt = now.Round(0)
}

const (
	quitAfterBye   = 5 * time.Second  // a reload pings again well within it
	quitAfterQuiet = 10 * time.Minute // a background tab's pings can be a minute apart
	wakeGap        = 30 * time.Second // a longer gap between two ticks is a sleep
)

// check is one tick of the quit rules at now (prev is the previous tick, zero
// on the first). It returns why the app should quit, or "" to stay:
//   - after a bye: when no page is live and none has pinged since the bye,
//     quitAfterBye on (a reload pings again within it);
//   - after silence: when no page has pinged for quitAfterQuiet, for a
//     browser killed without a bye (a Windows exe has no console to close);
//   - never before the first ping, nor during a run or a save (busy);
//   - a gap of over wakeGap between two ticks is a wake from sleep, when no
//     page could ping: every time kept is set to now.
func (t *tabs) check(now, prev time.Time, busy bool) string {
	now, prev = now.Round(0), prev.Round(0)
	t.mu.Lock()
	defer t.mu.Unlock()
	if !prev.IsZero() {
		if gap := now.Sub(prev); gap > wakeGap || gap < -wakeGap {
			for id := range t.last {
				t.last[id] = now
			}
			for _, at := range []*time.Time{&t.seen, &t.byeAt} {
				if !at.IsZero() {
					*at = now
				}
			}
			return ""
		}
	}
	if t.seen.IsZero() || busy {
		return ""
	}
	switch {
	case len(t.last) == 0 && !t.byeAt.IsZero() && !t.seen.After(t.byeAt) && now.Sub(t.byeAt) > quitAfterBye:
		return "every browser tab closed"
	case now.Sub(t.seen) > quitAfterQuiet:
		return fmt.Sprintf("no contact from the browser for %s", quitAfterQuiet)
	}
	return ""
}

// ExitWhenIdle calls exit when every page has gone, so a double-clicked exe
// does not linger: tabs.check holds the rules, run at each of ticks (a tick's
// value is the time). A panic in the loop is logged (to stderr, and to the
// run log during a run) and the loop starts again: nothing else would quit
// the app. It returns once exit has returned (a test's exit) or ticks closes.
func (s *Server) ExitWhenIdle(ticks <-chan time.Time, exit func(why string)) {
	for done := false; !done; {
		done = func() bool {
			defer func() {
				if r := recover(); r != nil {
					msg := fmt.Sprintf("internal error in the idle check: %v\n%s", r, debug.Stack())
					fmt.Fprintln(os.Stderr, msg)
					if s.run.isRunning() {
						fmt.Fprintln(&s.run, msg)
					}
				}
			}()
			var prev time.Time
			for now := range ticks {
				if why := s.tabs.check(now, prev, s.busy()); why != "" {
					exit(why)
					return true
				}
				prev = now
			}
			return true
		}()
	}
}

// busy reports a run, a generation or a save going on, when the app must
// not quit.
func (s *Server) busy() bool {
	return s.run.isRunning() || s.gen.isRunning() || savesInProgress.Load() > 0
}

// prefs are remembered between sessions in the user's config folder.
type prefs struct {
	RunFile string `json:"run_file"`
	// Model is the model the current run file reads: kept so that a model
	// with no projection (its run file a place-holder that does not exist)
	// stays open (heldModel, projections.go).
	Model string `json:"model,omitempty"`
	// Outputs are the output folders runs from this app wrote, newest
	// first, at most maxOutputs (runs.go); gone folders are dropped when read.
	Outputs []string `json:"outputs,omitempty"`
	// OutputRuns are the run file each remembered output folder was last
	// written by (All runs' Projection column).
	OutputRuns map[string]string `json:"output_runs,omitempty"`
	// OutputSpeeds are how fast the last finished run into each remembered
	// output folder went (the projection page's run size turns it into a
	// time).
	OutputSpeeds map[string]runSpeed `json:"output_speeds,omitempty"`
	// ModelEdits are model files' hashes after a change this app made to
	// their valuations: list alone, each mapped to the hash before: a
	// projection run on the earlier text is still up to date (freshness).
	ModelEdits map[string]string `json:"model_edits,omitempty"`
	// Recent are the models opened (their projection files), newest first,
	// at most maxRecent (models.go); gone ones are kept (the start screen
	// marks them).
	Recent []string `json:"recent,omitempty"`
	// SignedBy is the name a close was last signed off with, the Sign
	// off… dialog's name filled in (CL1a); kept here, not in the model.
	SignedBy string `json:"signed_by,omitempty"`
}

// prefsPath is the preferences file, under Options.ConfigDir or else the
// user's config folder; "" when there is none. Under go test the user's
// config folder is refused ("": nothing read, nothing written) unless it
// lies in the temporary folder (CL3 item 7): a test's server keeps its
// preferences under its own ConfigDir, or under the temporary home the
// package's TestMain sets, never in the user's own gui.json.
func (s *Server) prefsPath() string {
	dir := s.configDir
	if dir == "" {
		var err error
		if dir, err = os.UserConfigDir(); err != nil {
			return ""
		}
		if testing.Testing() && !inside(os.TempDir(), dir) {
			return ""
		}
	}
	return filepath.Join(dir, "Actuarigo", "gui.json")
}

// homeFolder is the home folder: Options.HomeDir, else the user's ("" when
// there is none).
func (s *Server) homeFolder() string {
	if s.homeDir != "" {
		return s.homeDir
	}
	home, _ := os.UserHomeDir()
	return home
}

func (s *Server) loadPrefs() prefs {
	var p prefs
	if path := s.prefsPath(); path != "" {
		if raw, err := disk.Read(path); err == nil {
			json.Unmarshal(raw, &p)
		}
	}
	if p.RunFile != "" {
		if _, err := disk.Stat(filepath.Dir(p.RunFile)); err != nil {
			p.RunFile = "" // its folder is gone; fall back to the default
		}
	}
	if p.Model != "" {
		if _, err := disk.Stat(p.Model); err != nil {
			p.Model = ""
		}
	}
	// Recent models whose folder is gone stay listed: the start screen
	// shows them grayed, "Folder not found" (CL3 item 0); the model menu
	// and the Mac's Open Recent leave them out (recentModels).
	return p
}

func (s *Server) savePrefs() {
	// Every change of Recent models or of the open model is saved here, so
	// the Mac's File menu hears of it here too (OnRecent).
	defer s.notifyRecent()
	// The model the current run file reads, while it exists to say.
	if run := s.prefs.RunFile; run != "" && s.files().Exists(run) {
		if m := s.modelPath(); m != "" {
			s.prefs.Model = m
		}
	}
	path := s.prefsPath()
	if path == "" {
		return
	}
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	p := s.prefs // OutputSpeeds is replaced, never changed in place
	disk.MkdirAll(filepath.Dir(path))
	raw, _ := json.MarshalIndent(p, "", "  ")
	disk.Write(path, raw)
}

// saveSpeeds writes speeds into the preferences file as it stands on disk,
// leaving the rest of it alone: the run goroutine's save, which never reads
// the preferences the request handlers change. Called with prefsMu held.
func (s *Server) saveSpeeds(speeds map[string]runSpeed) {
	path := s.prefsPath()
	if path == "" {
		return
	}
	var file map[string]json.RawMessage
	if raw, err := disk.Read(path); err == nil {
		if json.Unmarshal(raw, &file) != nil {
			file = nil
		}
	}
	if file == nil {
		file = map[string]json.RawMessage{}
	}
	sp, _ := json.Marshal(speeds)
	file["output_speeds"] = sp
	disk.MkdirAll(filepath.Dir(path))
	raw, _ := json.MarshalIndent(file, "", "  ")
	disk.Write(path, raw)
}

// speedOf is the speed kept for the run folder dir.
func (s *Server) speedOf(dir string) (runSpeed, bool) {
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	sp, ok := s.prefs.OutputSpeeds[dir]
	return sp, ok
}

// openURL opens a URL, or a file, with the system's default application,
// its arguments passed as a list, never through a shell.
func openURL(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

// revealPath opens a folder (or a file's folder) in the system file browser.
func revealPath(path string) error {
	if fi, err := disk.Stat(path); err != nil {
		return err
	} else if !fi.IsDir() {
		path = filepath.Dir(path)
	}
	switch runtime.GOOS {
	case "windows":
		// explorer exits with status 1 even on success.
		exec.Command("explorer", path).Run()
		return nil
	case "darwin":
		return exec.Command("open", path).Run()
	default:
		return exec.Command("xdg-open", path).Run()
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": uiErr(err)})
}

// readJSON reads the request's body into v, its paths as pagePath does.
func readJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return errors.New("bad request: " + err.Error())
	}
	readBodyPaths(reflect.ValueOf(v))
	return nil
}
