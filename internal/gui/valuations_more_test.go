package gui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// Rename onto a name whose file a removed valuation left: aa keeps its own
// file and closes, never the removed bb's.
func TestValuationRenameKeepsOwnCloses(t *testing.T) {
	s, dir := starterServer(t)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "aa", "date": "2026-01-31"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "bb", "date": "2026-03-31"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "bb"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "rename", "name": "aa", "to": "bb"})
	raw, err := os.ReadFile(filepath.Join(dir, "valuations/aa.yaml"))
	if err != nil || !strings.Contains(string(raw), "closes: aa/closes") {
		t.Fatalf("aa's file: %q %v", raw, err)
	}
	model, _ := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	if !strings.Contains(string(model), "{name: bb, file: valuations/aa.yaml}") {
		t.Fatalf("the model's list: %s", model)
	}
	rows := homeRows(homeOf(t, s))
	if len(rows) != 1 || rows[0]["name"] != "bb" || rows[0]["date"] != "2026-01-31" {
		t.Fatalf("bb shows another valuation's close: %v", rows)
	}
	// A new aa takes a free file and folder, never the renamed one's.
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "aa", "date": "2026-01-31"})
	raw, _ = os.ReadFile(filepath.Join(dir, "valuations/aa_2.yaml"))
	if !strings.Contains(string(raw), "closes: aa_2/closes") {
		t.Fatalf("a new aa: %q", raw)
	}
}

// Create then Remove takes the model back byte for byte.
func TestValuationCreateRemoveByteIdentical(t *testing.T) {
	s, dir := starterServer(t)
	model := filepath.Join(dir, "projection.yaml")
	before, _ := os.ReadFile(model)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "one", "date": "2026-01-31"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "two", "date": "2026-01-31"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "rename", "name": "two", "to": "deux"})
	mid, _ := os.ReadFile(model)
	if !strings.HasPrefix(string(mid), string(before)) {
		t.Fatalf("Create changed the model's other lines:\n%s", mid)
	}
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "one"})
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "deux"})
	after, _ := os.ReadFile(model)
	if string(after) != string(before) {
		t.Fatalf("the model after Create and Remove:\n%s\nwas:\n%s", after, before)
	}
}

// A projection run before a Create, Rename or Remove is still up to date:
// the valuations: list moves no projection's numbers.
func TestValuationsLeaveProjectionsFresh(t *testing.T) {
	t.Run("plain", func(t *testing.T) { valuationsLeaveProjectionsFresh(t, false) })
	t.Run("byte-order mark", func(t *testing.T) { valuationsLeaveProjectionsFresh(t, true) })
}

func valuationsLeaveProjectionsFresh(t *testing.T, marked bool) {
	s, dir := starterServer(t)
	model := filepath.Join(dir, "projection.yaml")
	if marked {
		markYAML(t, dir)
	}
	in := func() runInput {
		fi, _ := os.Stat(model)
		raw, _ := os.ReadFile(model)
		return runInput{role: "projection", path: model, size: fi.Size(), modified: fi.ModTime().UTC().Format(time.RFC3339), sha: shaHex(raw)}
	}
	ran := in()
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "one", "date": "2026-01-31"})
	if how := s.changed(s.files(), ran); how != "" {
		t.Fatalf("after Create: %q", how)
	}
	// A run made with the valuation listed, then another change to the list.
	ran = in()
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "rename", "name": "one", "to": "two"})
	if how := s.changed(s.files(), ran); how != "" {
		t.Fatalf("after Rename: %q", how)
	}
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "remove", "name": "two"})
	if how := s.changed(s.files(), ran); how != "" {
		t.Fatalf("after Remove: %q", how)
	}
	// Any other change still counts.
	raw, _ := os.ReadFile(model)
	os.WriteFile(model, []byte(strings.Replace(string(raw), "horizon_years: 30", "horizon_years: 31", 1)), 0o644)
	if how := s.changed(s.files(), ran); how != "changed" {
		t.Fatalf("a real change: %q", how)
	}
}

// A run valuation renamed (its list entry and its file moving together,
// its closes folder written into the file) is still up to date: a rename
// moves no number. A user's model input changed is named.
func TestValuationRenameStaysFresh(t *testing.T) {
	s, dir := starterServer(t)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "aa", "date": "2026-01-31"})
	model := filepath.Join(dir, "projection.yaml")
	st, _ := projection.LoadSettings(model)
	setup, err := period.LoadValuation(st, "aa")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("test", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(st.ValuationDate.Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r := homeRows(homeOf(t, s))[0]; r["state"] != "up_to_date" {
		t.Fatalf("run: %v", r)
	}
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "rename", "name": "aa", "to": "bb"})
	if _, err := os.Stat(filepath.Join(dir, "valuations/bb.yaml")); err != nil {
		t.Fatalf("the file did not follow: %v", err)
	}
	if r := homeRows(homeOf(t, s))[0]; r["name"] != "bb" || r["state"] != "up_to_date" {
		t.Fatalf("after Rename: %v", r)
	}
	// A file the user gave, changed: named in the status.
	layout := filepath.Join(dir, "inforce_layout.yaml")
	raw, _ := os.ReadFile(layout)
	os.WriteFile(layout, append(raw, []byte("\n# edited\n")...), 0o644)
	if r := homeRows(homeOf(t, s))[0]; r["status"] != "Out of date · inforce_layout.yaml changed" {
		t.Fatalf("a model input changed: %v", r)
	}
}

// A listed valuation whose file cannot be found is said as a file.
func TestValuationRowFileMissing(t *testing.T) {
	s, dir := starterServer(t)
	reportingOK(t, s, "POST", "/api/valuations", map[string]any{"action": "create", "name": "gone", "date": "2026-01-31"})
	os.Remove(filepath.Join(dir, "valuations/gone.yaml"))
	r := homeRows(homeOf(t, s))
	if len(r) != 1 || r[0]["file_error"] != true || !strings.Contains(r[0]["error"].(string), "The file for valuation gone cannot be found") || r[0]["label"] != "gone" || r[0]["state"] != "" || r[0]["status"] != "" || r[0]["date_sub"] != "" {
		t.Fatalf("a missing file: %v", r)
	}
}
