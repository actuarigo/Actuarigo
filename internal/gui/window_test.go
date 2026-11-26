package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func windowServer(t *testing.T) *Server {
	t.Helper()
	s, err := New("run.yaml", Options{ConfigDir: t.TempDir(), HomeDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The page's unsaved mark reaches Pending and the window's title.
func TestUnsavedMark(t *testing.T) {
	s := windowServer(t)
	var told []bool
	s.OnUnsaved(func(on bool) { told = append(told, on) })
	for _, on := range []bool{true, false} {
		body := `{"unsaved":false}`
		if on {
			body = `{"unsaved":true}`
		}
		req := httptest.NewRequest("POST", "/api/unsaved", strings.NewReader(body))
		req.Header.Set("X-Token", s.Token())
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("POST /api/unsaved: %d %s", rec.Code, rec.Body)
		}
		if running, unsaved := s.Pending(); running || unsaved != on {
			t.Errorf("after unsaved=%v: Pending is running %v, unsaved %v", on, running, unsaved)
		}
	}
	if len(told) != 2 || !told[0] || told[1] {
		t.Errorf("OnUnsaved heard %v, want [true false]", told)
	}
	req := httptest.NewRequest("POST", "/api/unsaved", strings.NewReader(`{"unsaved":true}`))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("without the token: %d, want 403", rec.Code)
	}
}

// A run going on is pending; StopAndWait stops it as Stop does and waits
// for it to end, or says it did not within the limit.
func TestStopAndWait(t *testing.T) {
	s := windowServer(t)
	if !s.StopAndWait(time.Second) {
		t.Fatal("StopAndWait with nothing going on is false")
	}
	stopped := make(chan bool, 1)
	s.run.claim(func() {
		stopped <- true
		go func() { time.Sleep(100 * time.Millisecond); s.run.finish(nil) }()
	}, nil)
	if running, _ := s.Pending(); !running {
		t.Fatal("a run going on is not pending")
	}
	if !s.StopAndWait(5 * time.Second) {
		t.Fatal("StopAndWait did not see the run end")
	}
	if len(stopped) != 1 {
		t.Error("the run was not stopped")
	}
	if running, _ := s.Pending(); running {
		t.Error("the run is still pending after it ended")
	}

	_, cancel := context.WithCancel(context.Background())
	s.gen.claim(cancel, nil) // a generation that never ends
	if s.StopAndWait(150 * time.Millisecond) {
		t.Error("StopAndWait is true with the generation still going")
	}
}

// Home carries the fallback's note only once the window has failed.
func TestHomeWindowNote(t *testing.T) {
	s := windowServer(t)
	if n := s.home().WindowNote; n != "" {
		t.Errorf("before any fallback Home's note is %q", n)
	}
	s.OpenedInBrowser()
	if n := s.home().WindowNote; n != fallbackNote {
		t.Errorf("after the fallback Home's note is %q, want %q", n, fallbackNote)
	}
}

// FirstPing closes at the first ping, and later pings leave it be.
func TestFirstPing(t *testing.T) {
	s := windowServer(t)
	first := s.FirstPing()
	select {
	case <-first:
		t.Fatal("closed before any ping")
	default:
	}
	now := time.Now()
	s.tabs.ping("a", now)
	s.tabs.ping("b", now.Add(time.Second))
	select {
	case <-first:
	default:
		t.Fatal("not closed after the first ping")
	}
	if s.FirstPing() != first {
		t.Error("FirstPing is a new channel after the ping")
	}
}

// An outside link opens through the opener (the system browser), with the
// token only; only a web or mail address opens.
func TestOpenLink(t *testing.T) {
	var opened []string
	s, err := New("run.yaml", Options{ConfigDir: t.TempDir(), HomeDir: t.TempDir(), Opener: func(u string) error { opened = append(opened, u); return nil }})
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string, token bool) int {
		req := httptest.NewRequest("POST", "/api/open-link", strings.NewReader(body))
		if token {
			req.Header.Set("X-Token", s.Token())
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, u := range []string{"https://example.com/a?b=1", "http://example.org/", "mailto:someone@example.com"} {
		if code := post(`{"url":"`+u+`"}`, true); code != 200 {
			t.Errorf("%s: %d", u, code)
		}
	}
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "/Applications/Calculator.app", "https:///nohost", ""} {
		if code := post(`{"url":"`+u+`"}`, true); code == 200 {
			t.Errorf("%q opened", u)
		}
	}
	if code := post(`{"url":"https://example.com/"}`, false); code != 403 {
		t.Errorf("without the token: %d, want 403", code)
	}
	if strings.Join(opened, " ") != "https://example.com/a?b=1 http://example.org/ mailto:someone@example.com" {
		t.Errorf("opened %v", opened)
	}
}

// fakePicker is the window's Open dialog: it answers path (or err) and
// keeps what it was asked.
type fakePicker struct {
	path  string
	err   error
	asked [][3]string // title, mode, dir
}

func (f *fakePicker) Pick(title, mode, dir string) (string, error) {
	f.asked = append(f.asked, [3]string{title, mode, dir})
	return f.path, f.err
}

// POST /api/pick: with no dialog set, native false (the page shows its
// own); with one, its path or "" on Cancel, the title and mode passed
// through and the dialog opened at the start's folder; with the token only.
func TestPick(t *testing.T) {
	s := windowServer(t)
	home := s.homeFolder()
	dir := filepath.Join(home, "model")
	file := filepath.Join(dir, "inforce.csv")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(file, []byte("x\n"), 0o644)
	pick := func(body string, token bool) (int, pickResp) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/pick", strings.NewReader(body))
		if token {
			req.Header.Set("X-Token", s.Token())
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		var r pickResp
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, r
	}
	if code, r := pick(`{"title":"T","start":"`+file+`"}`, true); code != 200 || r.Native || r.Path != "" {
		t.Errorf("no dialog: %d %+v, want native false", code, r)
	}

	f := &fakePicker{path: "/chosen/file.csv"}
	s.SetPicker(f)
	cases := []struct {
		body    string
		want    [3]string
		path    string
		comment string
	}{
		{`{"title":"In-force file for term","start":"` + file + `"}`, [3]string{"In-force file for term", "file", dir}, "/chosen/file.csv", "a file opens its folder"},
		{`{"title":"Folder for the copy","mode":"dir","start":"` + dir + `/"}`, [3]string{"Folder for the copy", "dir", dir}, "/chosen/file.csv", "a folder opens itself"},
		{`{"title":"T","start":"~/model/inforce.csv"}`, [3]string{"T", "file", dir}, "/chosen/file.csv", "~ is home"},
		{`{"title":"T","start":"` + filepath.Join(home, "nowhere", "x.csv") + `"}`, [3]string{"T", "file", ""}, "/chosen/file.csv", "nothing there: the system's choice"},
		{`{"title":"T"}`, [3]string{"T", "file", ""}, "/chosen/file.csv", "no start"},
	}
	for _, c := range cases {
		f.asked = nil
		code, r := pick(c.body, true)
		if code != 200 || !r.Native || r.Path != c.path {
			t.Errorf("%s: %d %+v", c.comment, code, r)
		}
		if len(f.asked) != 1 || f.asked[0] != c.want {
			t.Errorf("%s: the dialog was asked %q, want %q", c.comment, f.asked, c.want)
		}
	}

	f.path, f.asked = "", nil
	if code, r := pick(`{"title":"T","start":"`+file+`"}`, true); code != 200 || !r.Native || r.Path != "" {
		t.Errorf("Cancel: %d %+v, want native with no path", code, r)
	}
	f.err = errors.New("no dialog today")
	if code, _ := pick(`{"title":"T"}`, true); code != 400 {
		t.Errorf("the dialog failing: %d, want 400 (the page shows its own)", code)
	}
	f.err, f.asked = nil, nil
	if code, _ := pick(`{"title":"T","mode":"save"}`, true); code != 400 || len(f.asked) != 0 {
		t.Errorf("an unknown mode: %d, asked %q", code, f.asked)
	}
	if code, _ := pick(`{"title":"T"}`, false); code != 403 || len(f.asked) != 0 {
		t.Errorf("without the token: %d, asked %q; want 403", code, f.asked)
	}
	s.SetPicker(nil)
	if _, r := pick(`{"title":"T"}`, true); r.Native {
		t.Error("the dialog unset still answers native")
	}
}
