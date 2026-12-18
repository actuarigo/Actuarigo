package gui

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The decrement reader reports a rejected rate at its physical CSV line
// and column. An editor user sees the table name and the slice and axes of
// that cell instead. Translate only errors the reader has already raised.
var badTableRateCell = regexp.MustCompile(`(?i)(\.csv) line ([0-9]+) col ([0-9]+): bad rate ("(?:[^"\\]|\\.)*")$`)

// tableRateRunWords returns a cell diagnostic for a refused run. Setup
// pages keep the ordinary loader message.
func tableRateRunWords(err error) string {
	for _, raw := range splitErr(err) {
		for _, line := range strings.Split(raw, "\n") {
			if words := tableRateErrorWords(line); words != "" {
				return words
			}
		}
	}
	return ""
}

func tableRateErrorWords(raw string) string {
	match := badTableRateCell.FindStringSubmatchIndex(raw)
	if match == nil {
		return ""
	}
	path := raw[:match[3]]
	if i := strings.LastIndex(path, ": "); i >= 0 {
		path = path[i+2:]
	}
	path = strings.TrimPrefix(path, "COI rate table ")
	line, _ := strconv.Atoi(raw[match[4]:match[5]])
	col, _ := strconv.Atoi(raw[match[6]:match[7]])
	rate, _ := strconv.Unquote(raw[match[8]:match[9]])
	name, cell := csvTableCell(path, line, col, rate)
	if name == "" {
		name = filepath.Base(path)
	}
	if cell == "" {
		cell = fmt.Sprintf("CSV line %d, column %d", line, col)
	}
	return fmt.Sprintf("%s: the rate %s at %s cannot be used.", name, rate, cell)
}

func csvTableCell(path string, line, col int, rate string) (string, string) {
	f, err := disk.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	m, body, skipped, err := yamlx.TableMetadataReader(f)
	if err != nil {
		return "", ""
	}
	r := yamlx.NewCSVReader(body)
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil || col < 1 || col > len(header) {
		return m.Name, ""
	}
	for {
		row, err := r.Read()
		if err != nil {
			return m.Name, ""
		}
		rowLine, _ := r.FieldPos(0)
		rowLine += skipped
		if rowLine < line {
			continue
		}
		if rowLine != line || len(row) != len(header) || strings.TrimSpace(row[col-1]) != strings.TrimSpace(rate) {
			return m.Name, ""
		}
		var at []string
		for i, h := range header {
			if i == col-1 {
				continue
			}
			h, v := strings.ToLower(strings.TrimSpace(h)), strings.TrimSpace(row[i])
			switch h {
			case "sex", "smoker", "uw_class":
				if v == "" {
					at = append(at, "Any other "+strings.ReplaceAll(h, "_", " "))
				} else {
					first, n := utf8.DecodeRuneInString(v)
					at = append(at, string(unicode.ToUpper(first))+v[n:])
				}
			default:
				at = append(at, strings.ReplaceAll(h, "_", " ")+" "+v)
			}
		}
		if len(at) == 0 {
			return m.Name, ""
		}
		return m.Name, strings.Join(at, ", ")
	}
}
