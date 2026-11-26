package docscheck

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A product overview's worked example is checked against the engine. Its
// inputs are a folder, testdata/docs/<product>/ (the engine id), holding a
// projection.yaml with one line of business, the line's in-force file of
// one record, its layout and its assumptions. A line's own reserves: and
// nonforfeiture: settings apply; nothing else is read.
//
// The document tags each checked figure with an HTML comment on the
// figure's line, after the figure:
//
//	| Deaths | 1,000 × 0.000456983 | 0.456983 <!-- check: deaths month=1 --> |
//
// The figure is the last number before the comment (after any earlier
// comment on the line). The tag names the output column, then optionally:
//
//	month=<n>    the row of projection month n (files with a month column)
//	file=<name>  the line's output file <name>.csv (policy_summary,
//	             aggregate_cashflows ...); the default is the record's
//	             monthly detail, <id>_cashflows.csv
//
// A file without month= must have one row (or one group ALL row). A
// figure in brackets or with a minus is negative; a figure with % is a
// percentage. The engine's value must round to the figure at the decimals
// printed: within half a unit of the figure's last digit.
var (
	checkTagRe = regexp.MustCompile(`<!--\s*check:\s*(.*?)\s*-->`)
	commentRe  = regexp.MustCompile(`<!--.*?-->`)
	figureRe   = regexp.MustCompile(`(\()?([-−])?(\d[\d,]*)(?:\.(\d+))?(\))?(%)?`)
)

// checkTag is one tagged figure.
type checkTag struct {
	line     int // 1-based
	column   string
	file     string // "" for the record's monthly detail
	month    int    // 0 for none
	figure   string // as printed
	value    float64
	decimals int
}

func (c checkTag) String() string {
	s := fmt.Sprintf("line %d: %s %s", c.line, c.figure, c.column)
	if c.month > 0 {
		s += fmt.Sprintf(" month=%d", c.month)
	}
	if c.file != "" {
		s += " file=" + c.file
	}
	return s
}

// parseTags reads every check tag in a document, outside fenced code.
func parseTags(text string) ([]checkTag, error) {
	var out []checkTag
	var errs []error
	lines := splitLines(text)
	forEachProse(lines, func(i int) {
		prev := 0
		for _, m := range checkTagRe.FindAllStringSubmatchIndex(lines[i], -1) {
			before := commentRe.ReplaceAllString(lines[i][prev:m[0]], " ")
			prev = m[1]
			c, err := parseTag(lines[i][m[2]:m[3]], before)
			if err != nil {
				errs = append(errs, fmt.Errorf("line %d: %w", i+1, err))
				continue
			}
			c.line = i + 1
			out = append(out, c)
		}
	})
	return out, errors.Join(errs...)
}

// parseTag reads one tag's words and the figure at the end of before.
func parseTag(words, before string) (checkTag, error) {
	var c checkTag
	f := strings.Fields(words)
	if len(f) == 0 {
		return c, errors.New("a check tag names no column")
	}
	c.column = f[0]
	for _, kv := range f[1:] {
		k, v, ok := strings.Cut(kv, "=")
		switch {
		case ok && k == "month":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return c, fmt.Errorf("check tag %q: month=%s is not a month", words, v)
			}
			c.month = n
		case ok && k == "file" && v != "":
			c.file = v
		default:
			return c, fmt.Errorf("check tag %q: %q is not month=<n> or file=<name>", words, kv)
		}
	}
	all := figureRe.FindAllStringSubmatch(before, -1)
	if len(all) == 0 {
		return c, fmt.Errorf("check tag %q: no figure before it", words)
	}
	m := all[len(all)-1]
	c.figure = strings.TrimSpace(m[0])
	v, err := strconv.ParseFloat(strings.ReplaceAll(m[3], ",", "")+"."+m[4]+"0", 64)
	if err != nil {
		return c, fmt.Errorf("check tag %q: figure %q: %w", words, c.figure, err)
	}
	c.decimals = len(m[4])
	if (m[1] != "" && m[5] != "") || m[2] != "" {
		v = -v
	}
	if m[6] != "" {
		v /= 100
		c.decimals += 2
	}
	c.value = v
	return c, nil
}

// runExample runs the example whose inputs are in dir, writing to out, and
// returns the one line's output folder and its record's detail file.
func runExample(dir, out string) (lineDir, detail string, err error) {
	o := runner.Options{
		Projection:    filepath.Join(dir, "projection.yaml"),
		Reserves:      "none",
		Nonforfeiture: "none",
		Financials:    "none",
		Out:           out,
		Detail:        "all",
		PolicySummary: true,
		Workers:       1,
		Log:           io.Discard,
	}
	if err := runner.Check(o); err != nil {
		return "", "", err
	}
	if err := runner.Run(context.Background(), o); err != nil {
		return "", "", err
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", "", err
	}
	var lines []string
	for _, e := range entries {
		if e.IsDir() {
			lines = append(lines, filepath.Join(out, e.Name()))
		}
	}
	if len(lines) != 1 {
		return "", "", fmt.Errorf("the example has %d lines of business, want 1", len(lines))
	}
	details, _ := filepath.Glob(filepath.Join(lines[0], "*_cashflows.csv"))
	var own []string
	for _, d := range details {
		if filepath.Base(d) != "aggregate_cashflows.csv" {
			own = append(own, d)
		}
	}
	if len(own) != 1 {
		return "", "", fmt.Errorf("the example writes %d records' monthly detail, want 1 record", len(own))
	}
	return lines[0], own[0], nil
}

// readCSV reads an output file as its header and rows.
func readCSV(path string) ([]string, [][]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, nil, fmt.Errorf("%s: %v", filepath.Base(path), err)
	}
	return rows[0], rows[1:], nil
}

// CheckExample runs the example in dir (writing to out) and compares every
// tagged figure in the document's text with the engine's value. It returns
// how many figures it checked.
func CheckExample(text, dir, out string) (int, error) {
	tags, err := parseTags(text)
	if err != nil {
		return 0, err
	}
	if len(tags) == 0 {
		return 0, errors.New("no figure is tagged <!-- check: <column> month=<n> -->")
	}
	lineDir, detail, err := runExample(dir, out)
	if err != nil {
		return 0, fmt.Errorf("the example in %s does not run: %w", dir, err)
	}
	type table struct {
		col  map[string]int
		rows [][]string
	}
	files := map[string]table{}
	var errs []error
	for _, c := range tags {
		path := detail
		if c.file != "" {
			path = filepath.Join(lineDir, c.file+".csv")
		}
		tb, ok := files[path]
		if !ok {
			head, rows, err := readCSV(path)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", c, err))
				continue
			}
			tb = table{col: map[string]int{}, rows: rows}
			for i, h := range head {
				tb.col[h] = i
			}
			files[path] = tb
		}
		col, ok := tb.col[c.column]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: %s has no column %s", c, filepath.Base(path), c.column))
			continue
		}
		var rows [][]string
		for _, r := range tb.rows {
			if c.month > 0 {
				mi, ok := tb.col["month"]
				if !ok {
					errs = append(errs, fmt.Errorf("%s: %s has no month column", c, filepath.Base(path)))
					rows = nil
					break
				}
				if r[mi] != strconv.Itoa(c.month) {
					continue
				}
			}
			rows = append(rows, r)
		}
		if gi, ok := tb.col["group"]; ok && len(rows) > 1 {
			var all [][]string
			for _, r := range rows {
				if r[gi] == "ALL" {
					all = append(all, r)
				}
			}
			rows = all
		}
		if len(rows) != 1 {
			errs = append(errs, fmt.Errorf("%s: %d rows of %s match, want 1", c, len(rows), filepath.Base(path)))
			continue
		}
		got, err := strconv.ParseFloat(rows[0][col], 64)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: the engine's %s is %q, not a number", c, c.column, rows[0][col]))
			continue
		}
		tol := 0.5*math.Pow(10, -float64(c.decimals)) + 1e-12*math.Max(1, math.Abs(c.value))
		if math.Abs(got-c.value) > tol {
			errs = append(errs, fmt.Errorf("%s: the engine gives %s (to %d decimals: %.*f)", c, rows[0][col], c.decimals, c.decimals, got))
		}
	}
	return len(tags), errors.Join(errs...)
}
