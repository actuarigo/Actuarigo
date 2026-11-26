package rungraph

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func checkPath(path []float64) error {
	if path != nil && len(path) == 0 {
		return fmt.Errorf("path needs year 0")
	}
	if len(path) > yamlx.MaxHorizonYears+1 {
		return fmt.Errorf("path has %d years, maximum %d", len(path)-1, yamlx.MaxHorizonYears)
	}
	for _, v := range path {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("path contains a non-finite value")
		}
	}
	return nil
}

func writePath(dir, base string, path []float64, months []int, notes []string) error {
	var body strings.Builder
	for _, note := range notes {
		if strings.Contains(note, yamlx.UnvettedNote) {
			body.WriteString("# " + strings.ReplaceAll(note, "\n", " ") + "\n")
		}
	}
	if months == nil {
		body.WriteString("year,value\n")
	} else {
		body.WriteString("month,value\n")
	}
	for year, value := range path {
		if months != nil {
			year = months[year]
		}
		fmt.Fprintf(&body, "%d,%s\n", year, strconv.FormatFloat(value, 'g', -1, 64))
	}
	folder := filepath.Join(dir, base)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return yamlx.WriteFileAtomic(filepath.Join(folder, "path.csv"), []byte(body.String()), 0o644)
}

// ReadPath reads a node's portable annual path. A missing part is an error,
// never an empty or zero-valued path. Node IDs use the shared safe encoding.
func ReadPath(dir, nodeID string) ([]float64, error) {
	return ReadPathWith(dir, nodeID, func(path string) (io.ReadCloser, error) { return yamlx.Open(path) })
}

// ReadPathWith uses a caller's file-access boundary and the same path codec.
func ReadPathWith(dir, nodeID string, open func(string) (io.ReadCloser, error)) ([]float64, error) {
	evidence, err := ReadPathEvidenceWith(dir, nodeID, open)
	if err != nil {
		return nil, err
	}
	return evidence.Values, nil
}

// PathEvidence retains the native time grid. Nil Months is the legacy annual codec.
type PathEvidence struct {
	Values []float64
	Months []int
}

func ReadPathEvidence(dir, nodeID string) (*PathEvidence, error) {
	return ReadPathEvidenceWith(dir, nodeID, func(path string) (io.ReadCloser, error) { return yamlx.Open(path) })
}

// ReadPathEvidenceWith decodes the retained month grid without interpolation.
func ReadPathEvidenceWith(dir, nodeID string, open func(string) (io.ReadCloser, error)) (*PathEvidence, error) {
	base, err := fileBase(nodeID)
	if err != nil {
		return nil, err
	}
	f, err := open(filepath.Join(dir, base, "path.csv"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, int64(yamlx.MaxYAMLBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > yamlx.MaxYAMLBytes {
		return nil, fmt.Errorf("node %s: path exceeds portable part size limit", nodeID)
	}
	reader := yamlx.NewCSVReader(bytes.NewReader(body))
	reader.Comment = '#'
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 || len(rows[0]) != 2 || (rows[0][0] != "year" && rows[0][0] != "month") || rows[0][1] != "value" {
		return nil, fmt.Errorf("node %s: path needs year,value and at least year 0", nodeID)
	}
	if len(rows) > yamlx.MaxHorizonYears+2 {
		return nil, fmt.Errorf("node %s: path exceeds maximum horizon", nodeID)
	}
	path := make([]float64, len(rows)-1)
	var months []int
	if rows[0][0] == "month" {
		months = make([]int, len(path))
	}
	for i, row := range rows[1:] {
		if len(row) != 2 {
			return nil, fmt.Errorf("node %s: path row %d needs year,value", nodeID, i+2)
		}
		year, err := strconv.Atoi(row[0])
		if err != nil || (months == nil && year != i) || (months != nil && (year < 0 || (i == 0 && year != 0) || (i > 0 && year <= months[i-1]))) {
			return nil, fmt.Errorf("node %s: path years must start at 0 and increase by one", nodeID)
		}
		if months != nil {
			months[i] = year
		}
		path[i], err = yamlx.ParseFinite(row[1])
		if err != nil {
			return nil, fmt.Errorf("node %s: path year %d: %w", nodeID, i, err)
		}
	}
	if err := checkPath(path); err != nil {
		return nil, err
	}
	if err := checkMonthGrid(months); err != nil {
		return nil, err
	}
	return &PathEvidence{Values: path, Months: months}, nil
}

func checkMonthGrid(months []int) error {
	if months == nil {
		return nil
	}
	if len(months) == 0 || months[0] != 0 {
		return fmt.Errorf("path months need month 0")
	}
	for i, month := range months {
		if month < 0 || month > yamlx.MaxHorizonYears*12 || (i > 0 && month <= months[i-1]) {
			return fmt.Errorf("path months must increase from 0 within maximum horizon")
		}
		if i < len(months)-1 && month != i*12 {
			return fmt.Errorf("path months need annual boundaries and the actual terminal month")
		}
	}
	return nil
}
func checkTemporalMetadata(months []int, monthly []float64, reason string) error {
	if reason != "" && (months != nil || monthly != nil) {
		return fmt.Errorf("unavailable path retains temporal values")
	}
	if (months == nil) != (monthly == nil) {
		return fmt.Errorf("timed path needs both month grid and authoritative monthly coverage")
	}
	if err := checkMonthGrid(months); err != nil {
		return err
	}
	if monthly == nil {
		return nil
	}
	if len(monthly) == 0 || len(monthly) > yamlx.MaxHorizonYears*12+1 {
		return fmt.Errorf("monthly path exceeds coverage limit or lacks month 0")
	}
	if months[len(months)-1] != len(monthly)-1 {
		return fmt.Errorf("path terminal month does not match monthly coverage")
	}
	for _, v := range monthly {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("monthly path contains a non-finite value")
		}
	}
	return nil
}

// ValidatePathEvidence checks retained aggregate proof without inventing coverage.
func ValidatePathEvidence(path []float64, months []int, monthly []float64, reason string) error {
	if err := checkPath(path); err != nil {
		return err
	}
	if err := checkTemporalMetadata(months, monthly, reason); err != nil {
		return err
	}
	if reason != "" && path != nil {
		return fmt.Errorf("unavailable path retains public values")
	}
	if months == nil {
		return nil
	}
	if len(path) != len(months) {
		return fmt.Errorf("path values and month grid lengths differ")
	}
	for i, month := range months {
		if path[i] != monthly[month] {
			return fmt.Errorf("path value at month %d contradicts monthly coverage", month)
		}
	}
	return nil
}

// ValidateRunOffTerminals checks retained producer proof against the actual
// raw aggregate endpoint; it neither changes that value nor extrapolates it.
func ValidateRunOffTerminals(monthly []float64, terminals []RunOffTerminal) error {
	if len(terminals) == 0 {
		return nil
	}
	if len(monthly) == 0 {
		return fmt.Errorf("run-off terminal proof lacks monthly coverage")
	}
	sum := 0.0
	seen := map[string]bool{}
	for _, terminal := range terminals {
		if terminal.Month != len(monthly)-1 || terminal.Month < 0 || terminal.CoveredThroughMonth < terminal.Month || terminal.CoveredThroughMonth > yamlx.MaxMonths || terminal.Source == "" || seen[terminal.Source] {
			return fmt.Errorf("run-off terminal proof has inconsistent month or source")
		}
		seen[terminal.Source] = true
		if math.IsNaN(terminal.Value) || math.IsInf(terminal.Value, 0) || math.IsNaN(terminal.Tolerance) || math.IsInf(terminal.Tolerance, 0) || terminal.Tolerance < 0 || math.Abs(terminal.Value) > terminal.Tolerance {
			return fmt.Errorf("run-off terminal proof exceeds its retained tolerance")
		}
		sum += terminal.Value
	}
	if sum != monthly[len(monthly)-1] {
		return fmt.Errorf("run-off terminal proof contradicts raw monthly endpoint")
	}
	return nil
}
