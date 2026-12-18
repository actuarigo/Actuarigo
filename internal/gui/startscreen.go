package gui

// The start screen (CL3 item 0): what the app shows with no model open,
// and it opens no model by itself. GET /api/models/start answers every
// word of it: the heading, Start (New model…, Open model folder… and the
// model in the program's own folder, the packaged starter or any other),
// Recent (the recent models, newest first, a gone one kept and marked)
// and the note when -model named a folder with no model. The page
// (web/modelmenu.js startScreen) draws what it is told. Also the window's
// and the page's title (WindowTitle, item 1).

import (
	"bufio"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
)

// The start screen's words.
const (
	startHeading     = "Open a model"
	startColumn      = "Start"
	recentColumn     = "Recent"
	noRecentModels   = "No recent models."
	folderNotFound   = "Folder not found"
	starterLabel     = "Open the starter"
	starterSmall     = "The example model that came with this download"
	besideSmall      = "In the folder Actuarigo is in"
	starterReadMe    = "README.txt"
	starterFirstLine = "Starter model"
)

// appName is the title with no model open.
const appName = "Actuarigo"

// WindowTitle is the window's and the page's title (CL3 item 1): "<model>
// — Actuarigo" with a model open, "Actuarigo" with none.
func WindowTitle(model string) string {
	if model == "" {
		return appName
	}
	return model + " — " + appName
}

// title is WindowTitle for the open model.
func (s *Server) title() string {
	if p := s.openModelPath(); p != "" {
		return WindowTitle(modelName(p))
	}
	return WindowTitle("")
}

// notModelThere is the page's own "no model there" sentence (modelmenu.js
// openModelFolder's), for -model naming a folder with no model.
func notModelThere(folder string) string {
	return fmt.Sprintf("There is no Actuarigo model in %s.", folder)
}

// closeModel leaves no model open: no run file, no remembered model.
func (s *Server) closeModel() {
	s.prefs.RunFile, s.prefs.Model = "", ""
}

// launchFolderModel is the model in the program's own folder (the launch
// folders OpenAtStart was given), found as launchModel finds one at start:
// the first folder holding config/run.yaml (LaunchRunFile) or
// config/projection.yaml listing products (launchModel), read through
// findModel; "" when none holds a model.
func (s *Server) launchFolderModel() string {
	for _, d := range s.launchDirs {
		one := []string{d}
		if LaunchRunFile(one) == "" && launchModel(one) == "" {
			continue
		}
		if p, ok := findModelIn(s.files(), d); ok {
			return p
		}
	}
	return ""
}

// isStarter identifies the packaged starter by its read-me, README.txt,
// whose first line is "Starter model" (written by
// tools/starter/gen_starter.py; tools/package_beta.sh puts it beside
// config/).
func (s *Server) isStarter(folder string) bool {
	f, err := s.files().Open(filepath.Join(folder, starterReadMe))
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	return sc.Scan() && strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff")) == starterFirstLine
}

// startRow is one of the Start list's rows: what it says and what a click
// does (a shell.menuAction name, with the projection to open for
// "open-recent").
type startRow struct {
	Label      string `json:"label"`
	Small      string `json:"small"`
	Action     string `json:"action"`
	Projection string `json:"projection,omitempty"`
	Starter    bool   `json:"starter,omitempty"`
}

// startRecent is one of the Recent list's rows: the model's name, its
// folder under it, and when its folder is gone State says so (the row is
// grayed and opens nothing). Remove is its ×'s words.
type startRecent struct {
	Name       string `json:"name"`
	Folder     string `json:"folder"`
	Projection string `json:"projection"`
	Gone       bool   `json:"gone,omitempty"`
	State      string `json:"state,omitempty"`
	Remove     string `json:"remove"`
}

// startResp is GET /api/models/start's answer.
type startResp struct {
	Heading      string        `json:"heading"`
	StartColumn  string        `json:"start_column"`
	RecentColumn string        `json:"recent_column"`
	Start        []startRow    `json:"start"`
	Recent       []startRecent `json:"recent"`
	// Empty is the Recent list's one line when it has no model.
	Empty string `json:"empty,omitempty"`
	// Note is "no model there" for a -model folder with no model.
	Note string `json:"note,omitempty"`
}

// startScreen is the start screen as the page draws it.
func (s *Server) startScreen() startResp {
	resp := startResp{Heading: startHeading, StartColumn: startColumn, RecentColumn: recentColumn, Note: s.startNote,
		Start: []startRow{
			{Label: "New model…", Small: "A blank model in a new folder", Action: "new-model"},
			{Label: "Open model folder…", Small: "Choose a folder on this computer", Action: "open-model"},
		},
		Recent: []startRecent{}}
	launch := s.launchFolderModel()
	if launch != "" {
		row := startRow{Label: "Open " + modelName(launch), Small: besideSmall, Action: "open-recent", Projection: launch}
		if s.isStarter(modelFolder(launch)) {
			row.Label, row.Small, row.Starter = starterLabel, starterSmall, true
		}
		resp.Start = append(resp.Start, row)
	}
	cur := s.openModelPath()
	for _, p := range s.prefs.Recent {
		if p == cur || p == launch {
			continue
		}
		r := startRecent{Name: modelName(p), Folder: modelFolder(p), Projection: p}
		r.Remove = "Remove " + r.Name + " from this list"
		if !s.files().Exists(r.Folder) {
			r.Gone, r.State = true, folderNotFound
		}
		resp.Recent = append(resp.Recent, r)
	}
	if len(resp.Recent) == 0 {
		resp.Empty = noRecentModels
	}
	return resp
}

// getStartScreen is GET /api/models/start: the start screen (startResp).
func (s *Server) getStartScreen(r *http.Request) (any, error) {
	return s.startScreen(), nil
}
