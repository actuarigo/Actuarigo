package scenarios

// A scenario data file (the CSV) chosen where its layout (the description
// file) is wanted: said in plain words before the YAML decoder reads it,
// never by printing the file back (SCN_1).

import (
	"bufio"
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Example layouts the wrong-file message points at: the starter model's
// interest rate scenarios. The starter projects no index, so an index
// file's message names no example.
const (
	interestExample = "examples/starter/model/config/scenarios/interest_scenarios.yaml"
	indexExample    = ""
)

// DataFileError is the error for a scenario data file read as its layout.
type DataFileError struct {
	Path    string
	Example string // a layout to copy; "" none
}

func (e *DataFileError) Error() string {
	msg := fmt.Sprintf("%s is a scenario data file, not its description. Choose it in the GUI to describe it, or write a description file that points at it", filepath.Base(e.Path))
	if e.Example == "" {
		return msg + "."
	}
	return msg + " (see " + e.Example + ")."
}

// dataByName: a .csv or .txt file is data, whatever it holds.
func dataByName(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv", ".txt":
		return true
	}
	return false
}

// LooksLikeData reports whether raw reads as a delimited data file rather
// than YAML: its first line that is not blank or a comment splits on a
// comma, semicolon, tab or bar into three or more fields, and holds no
// colon (a YAML mapping's) nor opens a flow collection.
func LooksLikeData(raw []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\uFEFF"))
		if l == "" || strings.HasPrefix(l, "#") || l == "---" {
			continue
		}
		if strings.Contains(l, ":") || strings.HasPrefix(l, "[") || strings.HasPrefix(l, "{") || strings.HasPrefix(l, "-") {
			return false
		}
		for _, d := range []string{",", ";", "\t", "|"} {
			if len(strings.Split(l, d)) >= 3 {
				return true
			}
		}
		return false
	}
	return false
}

// checkLayoutBytes refuses a data file given as a layout (by its name or
// its first line).
func checkLayoutBytes(path string, raw []byte, example string) error {
	if dataByName(path) || LooksLikeData(raw) {
		return &DataFileError{Path: path, Example: example}
	}
	return nil
}

// readLayout reads a layout file for Load: a data file named as one is
// refused before it is read (it may be far larger than a YAML file may be).
func readLayout(path, example string) ([]byte, error) {
	if dataByName(path) {
		return nil, &DataFileError{Path: path, Example: example}
	}
	return yamlx.ReadYAMLBytes(path) // yamlx.Parse hashes them
}
