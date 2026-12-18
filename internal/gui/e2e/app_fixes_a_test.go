//go:build e2e

package e2e

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

func appFixStarter(t *testing.T) *env {
	t.Helper()
	bin := needChrome(t)
	root := t.TempDir()
	model := filepath.Join(root, "examples", "starter", "model")
	copyExcept(t, "../../../examples/starter/model", model, "")
	copyExcept(t, "../../../tables", filepath.Join(root, "tables"), "")
	return startServer(t, bin, model, userDirs{config: filepath.Join(root, "prefs"), home: root}, nil, func(s *gui.Server) {
		s.OpenRunFile(filepath.Join(model, "config", "projections", "all_blocks.yaml"))
	})
}

func (e *env) appFixSave() {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.t.Fatal("Save did not clear the draft")
	}
}

func (e *env) appFixValue(sel string) string {
	e.t.Helper()
	var val string
	e.js(`document.querySelector(`+jsString(sel)+`)?.value ?? ""`, &val)
	return val
}
