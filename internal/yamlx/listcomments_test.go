package yamlx

import (
	"strings"
	"testing"
)

func TestPreserveListComments(t *testing.T) {
	before := []byte("# Calendar notes\nformat_version: 1\nentities: # The legal entities\n  # Company annotation\n  - name: company # Identifier\n    label: Before # Display name\n    # Fiscal calendar\n    year_end: 12-31 # Calendar close\n  - {name: other, label: Other} # Other entity\n")
	after := []byte("format_version: 1\nentities:\n  - name: company\n    label: After\n    year_end: 12-31\n  - {name: other, label: Other}\n  - {name: added, label: Added}\n")
	got, err := PreserveListComments(before, after)
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range []string{"Calendar notes", "The legal entities", "Company annotation", "Identifier", "Display name", "Fiscal calendar", "Calendar close", "Other entity"} {
		if strings.Count(string(got), note) != 1 {
			t.Errorf("annotation %q missing or duplicated:\n%s", note, got)
		}
	}
	if !strings.Contains(string(got), "After") || !strings.Contains(string(got), "added") {
		t.Fatalf("edited values lost:\n%s", got)
	}
	if _, err := ParseText(got, ""); err != nil {
		t.Fatal(err)
	}
	unchanged, err := PreserveListComments(before, before)
	if err != nil || string(unchanged) != string(before) {
		t.Fatal("no-op changed bytes", err)
	}
}

func TestPreserveListCommentsReorderAndRemoval(t *testing.T) {
	before := []byte("entities:\n  - name: a # Note A\n    label: A\n  - name: b # Note B\n    label: B\n")
	reordered := []byte("entities:\n  - {name: b, label: B}\n  - {name: a, label: A}\n")
	got, err := PreserveListComments(before, reordered)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "Note A") || !strings.Contains(string(got), "Note B") {
		t.Fatalf("reordered annotations lost:\n%s", got)
	}
	if _, err = ParseText(got, ""); err != nil {
		t.Fatalf("reorder produced invalid YAML:\n%s\n%v", got, err)
	}
	if _, err = PreserveListComments(before, []byte("entities: [{name: a}]\n")); err == nil {
		t.Fatal("removal discarded annotated item")
	}
	inserted := []byte("entities:\n  - {name: added, label: New}\n  - {name: a, label: A}\n  - {name: b, label: B}\n")
	got, err = PreserveListComments(before, inserted)
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range []string{"Note A", "Note B"} {
		if strings.Count(string(got), note) != 1 {
			t.Fatalf("insertion duplicated/misplaced annotation %s:\n%s", note, got)
		}
	}
	if _, err = ParseText(got, ""); err != nil {
		t.Fatal(err)
	}
}

func TestPreserveListCommentsClearedFieldsAndAssignments(t *testing.T) {
	before := []byte("blocks:\n  - name: general\n    # Original allocation\n    lines: [a, b]\n    strategy: reinvest # User strategy\n  - name: moved\n    lines: []\n")
	after := []byte("blocks:\n  - name: general\n    lines: [b]\n  - name: moved\n    lines: [a]\n")
	got, err := PreserveListComments(before, after)
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range []string{"Original allocation", "User strategy"} {
		if !strings.Contains(string(got), note) {
			t.Fatalf("cleared annotation missing:\n%s", got)
		}
	}
	if _, err = ParseText(got, ""); err != nil {
		t.Fatal(err)
	}
}
