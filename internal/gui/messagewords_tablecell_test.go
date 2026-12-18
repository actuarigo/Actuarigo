package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestRejectedRateNamesTableCell(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rates with spaces.csv")
	const body = `# actuarigo table: 1
# name: Select mortality example
# kind: mortality

sex,issue_age,policy_year,rate
female,40,1,0.01

male,40,2,5
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := assumptions.LoadSelectUltimateCSV(path)
	if err == nil {
		t.Fatal("the existing reader should reject rate 5")
	}
	wrapped := fmt.Errorf("mortality.table: %w", err)
	const want = "Select mortality example: the rate 5 at Male, issue age 40, policy year 2 cannot be used."
	if got := tableRateRunWords(wrapped); got != want {
		t.Errorf("run message = %q, want %q", got, want)
	}
	m := uiMessage(wrapped)
	if !strings.Contains(m.Text, `bad rate "5"`) || strings.Contains(m.Text, "Select mortality example") {
		t.Errorf("setup message changed: %q", m.Text)
	}
	if len(m.Refs) == 0 || m.Refs[0].Key != "mortality.table" {
		t.Errorf("field reference lost: %+v", m.Refs)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got := tableRateRunWords(err)
	if !strings.Contains(got, "rates with spaces.csv") || !strings.Contains(got, "CSV line 8, column 4") {
		t.Errorf("message without editor coordinates = %q", got)
	}
}
