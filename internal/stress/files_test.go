package stress

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// W8: a CSV saved by Excel as "CSV UTF-8" starts with a byte-order mark; an
// in-force file and a scenario file read exactly as without it.
func TestW8ByteOrderMark(t *testing.T) {
	td := testdata(t)
	layout, err := projection.LoadInforceLayout(filepath.Join(td, "inforce", "actuarigo_standard.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints.csv"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := projection.ReadInforce(strings.NewReader(string(raw)), layout, projection.ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	marked, err := projection.ReadInforce(strings.NewReader("\xEF\xBB\xBF"+string(raw)), layout, projection.ProductPreneed)
	if err != nil {
		t.Fatalf("in-force with a byte-order mark: %v", err)
	}
	if len(marked) != len(plain) || marked[0].ID != plain[0].ID || marked[0].Face != plain[0].Face {
		t.Errorf("in-force with a byte-order mark reads differently")
	}

	dir := t.TempDir()
	csv, err := os.ReadFile(filepath.Join(td, "assets", "interest_scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	layoutYAML, err := os.ReadFile(filepath.Join(td, "assets", "interest_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	read := func(text string) scenarios.InterestRates {
		write(t, filepath.Join(dir, "interest_scenarios.csv"), text)
		write(t, filepath.Join(dir, "interest_scenarios.yaml"), string(layoutYAML))
		r, err := scenarios.LoadInterestRates(filepath.Join(dir, "interest_scenarios.yaml"))
		if err != nil {
			t.Fatalf("scenarios: %v", err)
		}
		return r
	}
	a, b := read(string(csv)), read("\xEF\xBB\xBF"+string(csv))
	if len(a.Scenarios) != len(b.Scenarios) || len(a.Scenarios[0].Rates) != len(b.Scenarios[0].Rates) || a.Scenarios[0].Rates[0][0] != b.Scenarios[0].Rates[0][0] {
		t.Errorf("scenarios with a byte-order mark read differently")
	}
}

// W9: a save that fails leaves the file as it was, and no temp file.
func TestW9AtomicWrites(t *testing.T) {
	s := guiServer(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "nonforfeiture.yaml")
	write(t, p, "method: net_premium\n")
	restore := yamlx.SetWriteFailureForTest()
	rec := call(s, "POST", "/api/file", map[string]string{"path": p, "content": "method: account_value\n", "kind": "nonforfeiture"})
	restore()
	if rec.Code == http.StatusOK {
		t.Errorf("the failed save answered 200: %s", rec.Body)
	}
	if raw, _ := os.ReadFile(p); string(raw) != "method: net_premium\n" {
		t.Errorf("after a failed save the file is %q", raw)
	}
	if des, _ := os.ReadDir(dir); len(des) != 1 {
		t.Errorf("files left: %v", des)
	}
}

// E9: the GUI's CSV preview of a huge file, or of one with no line breaks,
// reads its start only and says so.
func TestE9CSVPreview(t *testing.T) {
	s := guiServer(t)
	dir := t.TempDir()
	huge := filepath.Join(dir, "huge.csv")
	f, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	row := strings.Repeat("1.5,", 30) + "2\n"
	for range (40 << 20) / len(row) {
		f.WriteString(row)
	}
	f.Close()
	oneLine := filepath.Join(dir, "one_line.csv")
	write(t, oneLine, "a,b\n"+strings.Repeat("x", 5<<20)+"\n")
	for _, c := range []struct{ path, note string }{{huge, "larger than 1 MB"}, {oneLine, "Line 2 is longer than 64 KB"}} {
		limitMemory(t, func() {
			rec := call(s, "GET", "/api/csv?limit=5000&path="+url.QueryEscape(c.path), nil)
			var got struct {
				Rows [][]string `json:"rows"`
				More bool       `json:"more"`
				Note string     `json:"note"`
			}
			json.Unmarshal(rec.Body.Bytes(), &got)
			if rec.Code != http.StatusOK || !got.More || !strings.Contains(got.Note, c.note) || len(got.Rows) == 0 {
				t.Errorf("%s: %d, %d rows, more %v, note %q", filepath.Base(c.path), rec.Code, len(got.Rows), got.More, got.Note)
			}
		})
	}
}
