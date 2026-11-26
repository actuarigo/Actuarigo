package aoc

import (
	"encoding/csv"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
)

// New issues on a rolled file with added columns (VB01_13b, Q90): each new
// record is laid onto the rolled file's columns, its values under their
// names and the added column blank; none is dropped.
func TestNewIssuesWithAddedRolledColumns(t *testing.T) {
	c := newChain(t, ladderPlan, "")
	curDir := filepath.Dir(c.model.Projection)
	m, err := runner.LoadModel(runner.Options{Projection: c.model.Projection, Reserves: "none", Nonforfeiture: "none", Financials: "none"})
	if err != nil {
		t.Fatal(err)
	}
	var line projection.Line
	for _, l := range m.Lines() {
		if l.Name == "term" {
			line = l
		}
	}
	raw, err := os.ReadFile(line.Inforce)
	if err != nil {
		t.Fatal(err)
	}
	header := strings.SplitN(string(raw), "\n", 2)[0]
	cols := strings.Split(header, ",")
	// The rolled file: the in-force's columns with one added (as a roll
	// adds a column for a field the layout does not map), and one record.
	added := append(slices.Clone(cols[:2]), append([]string{"loan_balance"}, cols[2:]...)...)
	first := strings.Split(strings.SplitN(string(raw), "\n", 3)[1], ",")
	rolledRow := append(slices.Clone(first[:2]), append([]string{"12.50"}, first[2:]...)...)
	rel, _ := filepath.Rel(curDir, line.Inforce)
	body := strings.Join(added, ",") + "\n" + strings.Join(rolledRow, ",") + "\n"
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &rolled{inforce: map[string]string{"term": rel}, bodies: map[string][]byte{"term": []byte(body)}}
	files, notes, n, err := newIssues(st, r, m, curDir, time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if n != 10 || len(notes) != 0 {
		t.Fatalf("added %d new issues, notes %v", n, notes)
	}
	rc, err := st.Open(files[rel].hash)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	rows, err := csv.NewReader(rc).ReadAll()
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if len(rows) != 12 || !slices.Equal(rows[0], added) || !slices.Equal(rows[1], rolledRow) {
		t.Fatalf("rows %d, header %v", len(rows), rows[0])
	}
	for _, row := range rows[2:] {
		if len(row) != len(added) || row[2] != "" || row[0] == "" {
			t.Errorf("new issue %v: the added column is not blank, or its values are not under their names", row)
		}
	}
}
