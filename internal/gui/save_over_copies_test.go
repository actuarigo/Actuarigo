package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

const lateDestinationText = "# written after the destination check\n"

// lateDestinationFiles models another writer taking a name after the
// preflight checks, before the action publishes an exclusive write.
type lateDestinationFiles struct {
	Files
	path string
}

func (f lateDestinationFiles) WriteNew(path string, data []byte) error {
	if path == f.path {
		if err := f.Files.WriteNew(path, []byte(lateDestinationText)); err != nil {
			return err
		}
	}
	return f.Files.WriteNew(path, data)
}

func TestSensitivityCopyCollisionLeavesNoOrphan(t *testing.T) {
	s, dir := newModel(t)
	const list = "format_version: 2\nsensitivities:\n  - name: source\n    lines: {a: a.yaml, b: b.yaml}\n"
	for name, text := range map[string]string{"a.yaml": "format_version: 2\n", "b.yaml": "format_version: 2\n", "sensitivities.yaml": list} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "sensitivities.yaml")
	other := filepath.Join(dir, "sens", "b_copy.yaml")
	s.fs = lateDestinationFiles{Files: disk, path: other}
	out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: path, Name: "copy", From: "source"})
	if out["ok"] != false || !strings.Contains(fmt.Sprint(out["errors"]), "already in use") {
		t.Errorf("wanted an occupied-name refusal, got %v", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "sens", "a_copy.yaml")); !os.IsNotExist(err) {
		t.Errorf("first override was not rolled back: %v", err)
	}
	for p, want := range map[string]string{path: list, other: lateDestinationText} {
		if got, err := os.ReadFile(p); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", p, got, err, want)
		}
	}
}

func TestProjectionRenameCollisionLeavesNoOrphan(t *testing.T) {
	s, dir := projectionsModel(t)
	pdir := filepath.Join(dir, "projections")
	from := filepath.Join(pdir, "p3.yaml")
	taken := filepath.Join(pdir, "renamed.yaml")
	s.fs = lateDestinationFiles{Files: disk, path: taken}
	code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "rename", RunFile: from, Name: "renamed"})
	if code == 200 || !strings.Contains(body, "already in use") {
		t.Errorf("wanted an occupied-name refusal, got %d %s", code, body)
	}
	if _, err := os.Stat(filepath.Join(pdir, "renamed.projection.yaml")); !os.IsNotExist(err) {
		t.Errorf("settings copy was not rolled back: %v", err)
	}
	for _, name := range []string{"p3.yaml", "p3.projection.yaml"} {
		if _, err := os.Stat(filepath.Join(pdir, name)); err != nil {
			t.Errorf("original %s was not kept: %v", name, err)
		}
	}
	if got, err := os.ReadFile(taken); err != nil || string(got) != lateDestinationText {
		t.Errorf("reserved run file = %q, %v, want %q", got, err, lateDestinationText)
	}
}

func TestProjectionRenameKeepsQuotedRunReader(t *testing.T) {
	s, dir := projectionsModel(t)
	pdir := filepath.Join(dir, "projections")
	run := filepath.Join(pdir, "another reader #2.yaml")
	inherited := filepath.Join(pdir, "reader.projection.yaml")
	for path, text := range map[string]string{
		run:       "'projection': reader.projection.yaml\nout: ../../output/reader\n",
		inherited: "extends: p3.projection.yaml\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil || rf.Options(run).Projection != inherited {
		t.Fatalf("control: quoted run does not point to the inherited settings: %+v, %v", rf, err)
	}
	if _, err := projection.LoadSettings(inherited); err != nil {
		t.Fatalf("control: settings do not load before the rename: %v", err)
	}
	code, _, body := postProjectionsOf(t, s, projectionsReq{Action: "rename", RunFile: filepath.Join(pdir, "p3.yaml"), Name: "renamed"})
	if code != 200 {
		t.Fatalf("rename: %d %s", code, body)
	}
	if _, err := projection.LoadSettings(inherited); err != nil {
		t.Errorf("the quoted run's inherited settings no longer load after the rename: %v", err)
	}
}
