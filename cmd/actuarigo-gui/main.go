// Command actuarigo-gui is the Actuarigo desktop app. It opens a page for
// setting up runs (the run file and the projection YAML), editing and
// checking the config YAMLs, running the projection, and viewing the
// results. Built with -tags desktop it shows the page in its own window
// and quits when the window closes (launch.go, window_desktop.go; the page
// opens in the browser if the window cannot start); without the tag, in the
// default browser, quitting a little after the browser tab is closed.
//
// Build a Windows exe with no console window, its version shown in Help ›
// About:
//
//	GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui -X main.version=1.2.0" -o actuarigo.exe ./cmd/actuarigo-gui
//	GOOS=windows GOARCH=amd64 go build -tags desktop -ldflags "-H=windowsgui -X main.version=1.2.0" -o actuarigo.exe ./cmd/actuarigo-gui
//
// The packages (actuarigo.exe with its icon and version, Actuarigo.app) are
// built by tools/package_beta.sh.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo"
	"github.com/actuarigo/actuarigo/internal/buildstamp"
	"github.com/actuarigo/actuarigo/internal/gui"
)

// version is the build's version, set with -ldflags "-X main.version=…".
var version = "dev"

func main() {
	runFile := flag.String("run", "", "run file to open (default: none, the start screen)")
	modelDir := flag.String("model", "", "model folder to open at start, found as Open model folder finds it (default: none, the start screen; -run wins)")
	noBrowser := flag.Bool("no-browser", false, "print the URL instead of opening the window or the browser")
	smoke := flag.Bool("smoke", false, "self-check: open the window (else the browser), wait for the page to load, print which (\"window\" or \"browser\"), and quit")
	showVersion := flag.Bool("version", false, "print the build's stamp (version and commit) and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(buildstamp.Stamp(version))
		return
	}

	docs, err := fs.Sub(actuarigo.Docs, actuarigo.DocsRoot)
	if err != nil {
		fail(err)
	}
	dirs := launchDirs()
	srv, err := gui.New(defaultRunFile(dirs), gui.Options{Docs: docs, Version: version})
	if err != nil {
		fail(err)
	}
	srv.OpenAtStart(*runFile, *modelDir, dirs)
	win := newWindow(version)
	if *noBrowser || (win == nil && !*smoke) {
		// The browser, as the program has always opened (or, with
		// -no-browser, nothing: the address printed).
		if err := srv.ListenAndOpen(!*noBrowser); err != nil {
			fail(err)
		}
		return
	}
	os.Exit(stdLauncher(srv, win, gui.OpenInBrowser, *smoke).start())
}

// launchDirs are the folders the app was launched from: the working
// directory, the executable's folder and, on the Mac, the folder holding
// Actuarigo.app (launchDirsFrom).
func launchDirs() []string {
	wd, err := os.Getwd()
	if err != nil {
		wd = ""
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		exe = ""
	}
	return launchDirsFrom(wd, exe)
}

// launchDirsFrom is launchDirs for the working directory wd and the
// executable exe (either "" when unknown): wd, exe's folder, then, when exe
// is the program inside a Mac app (NAME.app/Contents/MacOS/…), the folder
// that holds NAME.app, so that config/ beside Actuarigo.app is offered on the
// start screen as config/ beside actuarigo.exe is on Windows. An app the
// system runs from a temporary copy (App Translocation, a quarantined
// download not moved) has no config/ there: the start screen then has no
// row for it. The app opens no model by itself (OpenAtStart, CL3): the
// start screen offers the model found in these folders.
func launchDirsFrom(wd, exe string) []string {
	var dirs []string
	if wd != "" {
		dirs = append(dirs, wd)
	}
	if exe != "" {
		dirs = append(dirs, filepath.Dir(exe))
		if app := appFolder(exe); app != "" {
			dirs = append(dirs, app)
		}
	}
	return dirs
}

// appFolder is the folder holding the Mac app whose program exe is
// (NAME.app/Contents/MacOS/PROGRAM), else "".
func appFolder(exe string) string {
	macOS := filepath.Dir(exe)
	contents := filepath.Dir(macOS)
	app := filepath.Dir(contents)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" || !strings.HasSuffix(app, ".app") {
		return ""
	}
	return filepath.Dir(app)
}

// defaultRunFile is config/run.yaml in the first of dirs that has a config
// folder, else in the last of them: New's default run file, which
// OpenAtStart then replaces (with none, unless -run or -model names one).
func defaultRunFile(dirs []string) string {
	for _, d := range dirs {
		if fi, err := os.Stat(filepath.Join(d, "config")); err == nil && fi.IsDir() {
			return filepath.Join(d, "config", "run.yaml")
		}
	}
	if len(dirs) > 0 {
		return filepath.Join(dirs[len(dirs)-1], "config", "run.yaml")
	}
	return "run.yaml"
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "actuarigo-gui:", err)
	os.Exit(1)
}
