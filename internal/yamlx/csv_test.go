package yamlx

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

// readHeaded reads every row of a headed CSV.
func readHeaded(body string, name string, names ...string) (*HeadedCSV, [][]string, []int, error) {
	h, err := ReadHeadedCSV(strings.NewReader(body), name, strings.Join(names, ","), names...)
	if err != nil {
		return nil, nil, nil, err
	}
	var rows [][]string
	var lines []int
	for {
		row, err := h.Next()
		if err == io.EOF {
			return h, rows, lines, nil
		}
		if err != nil {
			return h, rows, lines, err
		}
		rows, lines = append(rows, row), append(lines, h.Line())
	}
}

func TestHeadedCSV(t *testing.T) {
	// A byte-order mark, the header in another case, a whitespace-only line
	// and a quoted cell over two lines: the line numbers are the file's.
	h, rows, lines, err := readHeaded("\xef\xbb\xbf Tenor ,RATE\n1y,0.04\n  \n\"5\ny\",0.05\n10y, 0.06,extra\n", "c.csv", "tenor", "rate")
	if err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"1y", "0.04"}, {"5\ny", "0.05"}, {"10y", "0.06", "extra"}}; !reflect.DeepEqual(rows, want) {
		t.Errorf("rows %q, want %q", rows, want)
	}
	if want := []int{2, 4, 6}; !reflect.DeepEqual(lines, want) {
		t.Errorf("lines %v, want %v", lines, want)
	}
	if h.Header[0] != "Tenor " {
		t.Errorf("header %q", h.Header)
	}
	for _, c := range []struct{ body, want string }{
		{"", "c.csv: the file is empty; the header must be tenor,rate"},
		{"date,rate\n", "c.csv: line 1: the header must be tenor,rate"},
		{"tenor\n", "c.csv: line 1: the header must be tenor,rate"},
		{"tenor,rate\n\"a\nb\",1\n3y\n", "c.csv: line 4: the row has 1 cells, expected at least 2"},
	} {
		if _, _, _, err := readHeaded(c.body, "c.csv", "tenor", "rate"); err == nil || err.Error() != c.want {
			t.Errorf("%q: %v, want %q", c.body, err, c.want)
		}
	}
	// An exact width, and no name: the caller names the file.
	h, err = ReadHeadedCSV(strings.NewReader("rating,1,5\nA,1,2\nB,1\n"), "", "rating,...", "rating")
	if err != nil {
		t.Fatal(err)
	}
	h.Min, h.Max = 3, 3
	if _, err := h.Next(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Next(); err == nil || err.Error() != "line 3: the row has 2 cells, expected 3" {
		t.Errorf("short row: %v", err)
	}
}
