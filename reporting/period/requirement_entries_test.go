package period

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestRequirementEntriesRoundTrip(t *testing.T) {
	in := compile.MissingInput{Basis: "basis", What: "sigma is not set for block deal: lapse cost not computed", Kind: "setting", Ref: "sigma", Member: "block=deal", Nodes: []string{"basis/lapc/block=deal"}}
	req := compile.Requirements{Inputs: []compile.MissingInput{in}}
	rf := requirementsOf(req, &rungraph.Report{})
	if !reflect.DeepEqual(rf.Open, req.Sentences()) {
		t.Fatal("legacy requirement sentence changed")
	}
	raw, err := rf.bytes()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := DecodeRequirementEntries(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Kind != "setting" || entries[0].Ref != "sigma" || entries[0].Member != "block=deal" || entries[0].Basis != "basis" {
		t.Fatalf("metadata lost: %+v", entries)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, RequirementsFile), raw, 0644); err != nil {
		t.Fatal(err)
	}
	p := &Period{Dir: dir}
	again, err := p.RequirementEntries()
	if err != nil || !reflect.DeepEqual(entries, again) {
		t.Fatalf("engine/files parser mismatch: %+v %v", again, err)
	}
	legacy := []byte("format_version: 1\nopen: ['basis: stress sigma is missing']\nfailed: []\n")
	entries, err = DecodeRequirementEntries(legacy)
	if err != nil || len(entries) != 1 || entries[0].Basis != "" || entries[0].Kind != "" || entries[0].Ref != "" {
		t.Fatalf("legacy text guessed as metadata: %+v %v", entries, err)
	}
}
