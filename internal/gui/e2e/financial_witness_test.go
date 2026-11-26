//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/goccy/go-yaml"
)

// financialCaptureWitness copies retained evidence out before test cleanup.
// It never rewrites a snapshot, substitutes inputs or recalculates finances.
func financialCaptureWitness(t *testing.T, modelDir, date, group, inventory string, frames []string) {
	t.Helper()
	shots := os.Getenv("E2E_SHOTS")
	if shots == "" {
		return
	}
	revision, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	source := strings.TrimSpace(string(revision))
	run := fmt.Sprintf("%s-%d", source, os.Getpid())
	root := filepath.Join(filepath.Dir(shots), "input-witnesses", run)
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	setup, err := reporting.LoadSetup(filepath.Join(modelDir, "reporting/setup.yaml"), "ebs")
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(setup.Periods, date)
	if _, err := os.Stat(directory); os.IsNotExist(err) {
		directory += ".tmp"
	} else if err != nil {
		t.Fatal(err)
	}
	inputFile := filepath.Join(directory, period.InputsFile)
	raw, err := os.ReadFile(inputFile)
	if err != nil {
		t.Fatal(err)
	}
	digest := func(body []byte) string { sum := sha256.Sum256(body); return hex.EncodeToString(sum[:]) }
	inputs, err := (&period.Period{Dir: directory}).Inputs()
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := store.Open(reporting.DefaultStore(filepath.Join(modelDir, "projection.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	type inputWitness struct {
		Role string `json:"role"`
		File string `json:"file"`
		SHA  string `json:"sha256"`
		Size int64  `json:"size_bytes"`
	}
	rows, csvs := []inputWitness{}, []inputWitness{}
	var active map[string]any
	for _, input := range inputs {
		row := inputWitness{input.Role, input.File, string(input.Hash), input.Size}
		rows = append(rows, row)
		if strings.EqualFold(filepath.Ext(input.File), ".csv") {
			csvs = append(csvs, row)
		}
		if input.Role == period.RoleSetup && filepath.Clean(input.File) == filepath.Clean(setup.File) {
			reader, err := blobs.Open(input.Hash)
			if err != nil {
				t.Fatal(err)
			}
			body, readErr := io.ReadAll(reader)
			closeErr := reader.Close()
			if readErr != nil {
				t.Fatal(readErr)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
			if digest(body) != string(input.Hash) {
				t.Fatal("frozen setup blob does not match its retained hash")
			}
			var document map[string]any
			if err := yaml.Unmarshal(body, &document); err != nil {
				t.Fatal(err)
			}
			active = map[string]any{"file": input.File, "sha256": string(input.Hash), "settings": document["settings"]}
			if settings, ok := document["settings"].(map[string]any); ok {
				value, present := settings["lapse_sigma"]
				active["lapse_sigma"] = map[string]any{"present": present, "value": value}
			}
		}
	}
	if active == nil {
		t.Fatal("capture did not identify its actual frozen reporting setup")
	}
	base := group + "-" + date + "-" + digest(raw)[:12]
	copied := filepath.Join(root, base+"-inputs.csv")
	if err := os.WriteFile(copied, raw, 0644); err != nil {
		t.Fatal(err)
	}
	signed := ""
	if body, err := os.ReadFile(filepath.Join(directory, period.SignedFile)); err == nil {
		signed = strings.TrimSpace(string(body))
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	record := map[string]any{"scenario_group": group, "test": t.Name(), "source_sha": source, "captured_at_utc": time.Now().UTC().Format(time.RFC3339Nano), "period": date, "signed_hash": signed, "canonical_frozen_financial_baseline": false, "synthetic_inventory_variant": inventory, "inputs_csv": map[string]any{"source": inputFile, "copy": copied, "sha256": digest(raw)}, "role_blob_hashes": rows, "snapshot_csv_hashes": csvs, "frozen_reporting_setup": active, "frames": frames}
	writeJSON := func(path string, value any) {
		body, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(body, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
	recordFile := filepath.Join(root, base+".json")
	writeJSON(recordFile, record)
	// Each frame references one compact shared scenario group. The two-period
	// case records its January witness before applying any April mutations.
	groupFile := filepath.Join(root, group+".json")
	type frameReference struct {
		ScenarioGroup string `json:"scenario_group"`
		Witness       string `json:"witness"`
	}
	var existing struct {
		Witnesses  []string                  `json:"witnesses"`
		References map[string]frameReference `json:"frame_scenario_references"`
	}
	if body, err := os.ReadFile(groupFile); err == nil {
		if err := json.Unmarshal(body, &existing); err != nil {
			t.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if !slices.Contains(existing.Witnesses, recordFile) {
		existing.Witnesses = append(existing.Witnesses, recordFile)
	}
	if existing.References == nil {
		existing.References = map[string]frameReference{}
	}
	for _, frame := range frames {
		existing.References[frame+".png"] = frameReference{groupFile, recordFile}
	}
	writeJSON(groupFile, map[string]any{"scenario_group": group, "source_sha": source, "canonical_frozen_financial_baseline": false, "witnesses": existing.Witnesses, "frame_scenario_references": existing.References})
}
