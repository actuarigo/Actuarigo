// Convert legacy mortality, COI, YRT and rider CSVs to the generic layout.
// Use -units and -source when the filename or existing comment does not
// supply the appropriate metadata.
package main

import (
	"bytes"
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func main() {
	dry := flag.Bool("dry-run", false, "report files that would change")
	source := flag.String("source", "", "source for the converted table")
	units := flag.String("units", "", "rate, per 1,000, multiple, or amount")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: go run ./tools/convert_select_ultimate [-dry-run] [-source text] [-units units] file.csv ...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	failed := false
	for _, path := range flag.Args() {
		changed, err := convert(path, *source, *units, *dry)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
			failed = true
		} else if changed {
			fmt.Println(path)
		}
	}
	if failed {
		os.Exit(1)
	}
}

func convert(path, source, units string, dry bool) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	src := strings.TrimPrefix(string(raw), "\ufeff")
	var comments []string
	for strings.HasPrefix(src, "#") {
		line, rest, _ := strings.Cut(src, "\n")
		comments = append(comments, strings.TrimSuffix(line, "\r"))
		src = rest
	}
	records, err := yamlx.NewCSVReader(strings.NewReader(src)).ReadAll()
	if err != nil {
		return false, err
	}
	if len(records) < 2 {
		return false, fmt.Errorf("need a header and at least one row")
	}
	rows, selectTable, err := reshape(records)
	if err != nil || rows == nil {
		return false, err
	}
	name := strings.TrimSuffix(filepath.Base(path), ".csv")
	if source == "" && len(comments) > 0 {
		source = strings.TrimSpace(strings.TrimPrefix(comments[0], "#"))
		if label, value, ok := strings.Cut(source, ":"); ok && strings.EqualFold(strings.TrimSpace(label), "source") {
			source = strings.TrimSpace(value)
		}
	}
	if source == "" {
		switch {
		case strings.Contains(filepath.ToSlash(path), "testdata/"):
			source = "Actuarigo test fixture"
		case strings.Contains(filepath.ToSlash(path), "examples/"):
			source = "Actuarigo starter example"
		case strings.HasPrefix(name, "ssa_"):
			source = "U.S. Social Security Administration"
		case name == "no_mortality":
			source = "Actuarigo zero-mortality table"
		case strings.Contains(filepath.ToSlash(path), "tables/USA_Mortality/"):
			source = "Society of Actuaries mortality table collection"
		default:
			source = "Source not recorded"
		}
	}
	if units == "" {
		units = inferredUnits(name)
	}
	metadata := yamlx.TableMetadata{Name: strings.ReplaceAll(name, "_", " "), Source: source, Units: units,
		Between: "step", PastLastRow: "hold", PastLastColumn: "hold"}
	if selectTable {
		metadata.PastLastColumn = yamlx.PastColumnContinueByAge
	}
	var head, data bytes.Buffer
	if _, err := metadata.WriteTo(&head); err != nil {
		return false, err
	}
	w := csv.NewWriter(&data)
	if err := w.WriteAll(rows); err != nil {
		return false, err
	}
	eol := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		eol = "\r\n"
	}
	header := strings.ReplaceAll(head.String(), "\n", eol)
	if len(comments) > 0 {
		header = strings.Join(comments, eol) + eol + header
	}
	if bytes.HasPrefix(raw, []byte("\ufeff")) {
		header = "\ufeff" + header
	}
	body := strings.ReplaceAll(data.String(), "\n", eol)
	if !bytes.HasSuffix(raw, []byte("\n")) {
		body = strings.TrimSuffix(body, eol)
	}
	if dry {
		return true, nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return true, yamlx.WriteFileAtomic(path, []byte(header+body), fi.Mode().Perm())
}

func inferredUnits(name string) string {
	switch {
	case strings.Contains(name, "_coi") || strings.HasPrefix(name, "coi_") ||
		strings.Contains(name, "yrt") || strings.Contains(name, "per_1000"):
		return "per 1,000"
	case strings.Contains(name, "selection_factors"):
		return "multiple"
	default:
		return "rate"
	}
}

func reshape(records [][]string) (rows [][]string, selectTable bool, err error) {
	header := records[0]
	keys := 0
	for keys < len(header) && slices.Contains([]string{"sex", "smoker", "uw_class"}, word(header[keys])) {
		keys++
	}
	h := header[keys:]
	switch {
	case len(h) >= 2 && word(h[len(h)-1]) == "rate" && (word(h[0]) == "attained_age" || len(h) == 3 && word(h[1]) == "policy_year"):
		return nil, false, nil
	case keys == 0 && len(h) == 3 && word(h[0]) == "age" &&
		slices.Contains([]string{"m", "male"}, word(h[1])) && slices.Contains([]string{"f", "female"}, word(h[2])):
		rows = [][]string{{"sex", "attained_age", "rate"}}
		for j, sex := range []string{"male", "female"} {
			for _, r := range records[1:] {
				rows = append(rows, []string{sex, r[0], r[j+1]})
			}
		}
	case len(h) == 2 && (word(h[0]) == "age" || word(h[0]) == "issue_age"):
		rows = [][]string{append(slices.Clone(header[:keys]), "attained_age", "rate")}
		rows = append(rows, records[1:]...)
	case len(h) > 2 && word(h[0]) == "issue_age":
		for j, name := range h[1 : len(h)-1] {
			if word(name) != "dur"+strconv.Itoa(j+1) {
				return nil, false, fmt.Errorf("missing select duration %d", j+1)
			}
		}
		rows = [][]string{append(slices.Clone(header[:keys]), "issue_age", "policy_year", "rate")}
		for _, r := range records[1:] {
			for j, value := range r[keys+1:] {
				rows = append(rows, append(slices.Clone(r[:keys+1]), strconv.Itoa(j+1), value))
			}
		}
		selectTable = true
	default:
		return nil, false, fmt.Errorf("give a select and ultimate or attained-age table")
	}
	return rows, selectTable, nil
}

func word(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
