package yamlx

import (
	"bytes"
	"strings"
	"testing"
)

func TestPatchNamedSequencePreservesSource(t *testing.T) {
	for _, tc := range []struct{ name, before, next, want string }{
		{"block delete", "# Heading\nentities:\n  - name: a # remove\n    label: Gone\n  # Keep this\n  - {name: b,  label: 'Keep'} # inline\n\nother: {odd:  3} # untouched\n", "entities: [{name: b, label: Keep}]\n", "# Heading\nentities:\n  # Keep this\n  - {name: b,  label: 'Keep'} # inline\n\nother: {odd:  3} # untouched\n"},
		{"block edit", "entities:\n  - name: a # Identity\n    label: Old     # Label\n    year_end: '12-31'\n  - {name: b, label: 'Keep'} # untouched\n", "entities: [{name: a, label: New, year_end: '12-31'}, {name: b, label: Keep}]\n", "entities:\n  - name: a # Identity\n    label: New     # Label\n    year_end: '12-31'\n  - {name: b, label: 'Keep'} # untouched\n"},
		{"flow edit", "entities: [ {name: a,  label: Old}, {name: b, label: 'Keep'} ] # note\n", "entities: [{name: a, label: New}, {name: b, label: Keep}]\n", "entities: [ {name: a,  label: New}, {name: b, label: 'Keep'} ] # note\n"},
		{"flow delete", "entities: [ {name: a},   {name: b,  label: 'Keep'} , {name: c} ] # note\n", "entities: [{name: b, label: Keep}, {name: c}]\n", "entities: [   {name: b,  label: 'Keep'} , {name: c} ] # note\n"},
		{"rename", "entities:\n - name: a # identity\n   label: 'Same'  # keep\n", "entities: [{name: renamed, label: Same}]\n", "entities:\n - name: renamed # identity\n   label: 'Same'  # keep\n"},
		{"comma label", "entities:\n - name: a\n   label: Old, Company # keep\n", "entities: [{name: a, label: New}]\n", "entities:\n - name: a\n   label: New # keep\n"},

		{"last delete", "entities:\n - {name: a} # Gone\n", "entities: []\n", "entities:\n []\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PatchNamedSequence([]byte(tc.before), []byte(tc.next), "entities")
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("source changed:\ngot:  %q\nwant: %q", got, tc.want)
			}
		})
	}
}
func TestPatchNamedSequenceNoOp(t *testing.T) {
	raw := "entities: [{name: a,  label: 'A'}] # Keep\n"
	got, err := PatchNamedSequence([]byte(raw), []byte("entities:\n - name: a\n   label: A\n"), "entities")
	if err != nil || string(got) != raw {
		t.Fatalf("%q %v", got, err)
	}
}
func TestPatchNamedSequenceAdd(t *testing.T) {
	raw := "entities:\n - name: a # keep\n   label: A\nother:  1\n"
	next := "entities:\n - name: a\n   label: A\n - name: b\n   label: B\n"
	got, err := PatchNamedSequence([]byte(raw), []byte(next), "entities")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), " - name: a # keep\n   label: A\n") || !strings.HasSuffix(string(got), "other:  1\n") {
		t.Fatalf("%s", got)
	}
}

func TestPatchSourceValuesProjection(t *testing.T) {
	before := "# model\nstructure: {entities: entities.yaml,  blocks: old.yaml} # files\nlines_of_business: [ {name: a,  product: term} ] # keep\n"
	next := "structure:\n  entities: entities.yaml\n  blocks: blocks.yaml\n  segments: segments.yaml\nlines_of_business: [{name: a, product: term}]\n"
	got, err := PatchSourceValues([]byte(before), []byte(next))
	if err != nil {
		t.Fatal(err)
	}
	want := "# model\nstructure: {entities: entities.yaml,  blocks: blocks.yaml, segments: segments.yaml} # files\nlines_of_business: [ {name: a,  product: term} ] # keep\n"
	if string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestPatchNamedSequenceMembershipComments(t *testing.T) {
	before := "blocks:\n - name: a\n   lines:\n    - term # retain this product\n    - fda # remove this assignment\n   strategy: 'Stable'  # exact\n - {name: b,  lines: [spia]} # unchanged\n"
	next := "blocks: [{name: a, lines: [term], strategy: Stable}, {name: b, lines: [spia]}]\n"
	want := "blocks:\n - name: a\n   lines:\n    - term # retain this product\n   strategy: 'Stable'  # exact\n - {name: b,  lines: [spia]} # unchanged\n"
	got, err := PatchNamedSequence([]byte(before), []byte(next), "blocks")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestPatchNamedSequenceDeleteLiteralItem(t *testing.T) {
	before := "entities:\n - {name: keep,  label: Stable} # untouched\n - name: remove\n   label: |\n     One line\n     Another line\nother: {spacing:  3}\n"
	next := "entities: [{name: keep, label: Stable}]\n"
	got, err := PatchNamedSequence([]byte(before), []byte(next), "entities")
	if err != nil {
		t.Fatal(err)
	}
	want := "entities:\n - {name: keep,  label: Stable} # untouched\nother: {spacing:  3}\n"
	if string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestPatchNamedSequenceSourceEncodings(t *testing.T) {
	for _, tc := range []struct{ name, before, next, want string }{
		{"utf8 before token", "entities: [{name: a, label: '保険会社 Café',  year_end: 12-31}] # retain\n", "entities: [{name: a, label: '保険会社 Café', year_end: 06-30}]\n", "entities: [{name: a, label: '保険会社 Café',  year_end: 06-30}] # retain\n"},
		{"crlf", "# Calendar\r\nentities:\r\n  - name: a\r\n    label: 'Company' # keep\r\n    year_end: 12-31\r\n  - {name: b,  label: Stable} # untouched\r\n", "entities: [{name: a, label: Company, year_end: 06-30}, {name: b, label: Stable}]\n", "# Calendar\r\nentities:\r\n  - name: a\r\n    label: 'Company' # keep\r\n    year_end: 06-30\r\n  - {name: b,  label: Stable} # untouched\r\n"},
		{"no final newline", "entities:\n - {name: a, label: Stable, year_end: 12-31} # keep\n - {name: b,  label: Unchanged} # last", "entities: [{name: a, label: Stable, year_end: 06-30}, {name: b, label: Unchanged}]\n", "entities:\n - {name: a, label: Stable, year_end: 06-30} # keep\n - {name: b,  label: Unchanged} # last"},
		{"cross row anchor", "entities:\n - name: a\n   label: &co 'Company' # first label\n   year_end: 12-31\n - name: b\n   label: *co # same company\n", "entities: [{name: a, label: Company, year_end: 06-30}, {name: b, label: Company}]\n", "entities:\n - name: a\n   label: &co 'Company' # first label\n   year_end: 06-30\n - name: b\n   label: *co # same company\n"},
		{"literal anchor", "entities:\n - name: a\n   year_end: 12-31\n   label: &co | # shared label\n     Company\n     Second line\n - {name: b, label: *co} # keep alias\n", "entities: [{name: a, year_end: 06-30, label: \"Company\\nSecond line\\n\"}, {name: b, label: \"Company\\nSecond line\\n\"}]\n", "entities:\n - name: a\n   year_end: 06-30\n   label: &co | # shared label\n     Company\n     Second line\n - {name: b, label: *co} # keep alias\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PatchNamedSequence([]byte(tc.before), []byte(tc.next), "entities")
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

// A file written with CRLF keeps CRLF on every line a patch writes: an
// inserted item, an added field, and the lines around a removed item.
func TestPatchNamedSequenceCRLF(t *testing.T) {
	before := []byte("# Blocks\r\nblocks:\r\n  - name: a # keep A\r\n    entity: e\r\n  - name: b\r\n    entity: e\r\n")
	rendered := []byte("blocks:\n  - name: a\n    entity: e\n    lines: [x]\n  - name: c\n    entity: e\n")
	got, err := PatchNamedSequence(before, rendered, "blocks")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(bytes.ReplaceAll(got, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatalf("a line without CRLF:\n%q", got)
	}
	if !bytes.Contains(got, []byte("keep A")) || !bytes.Contains(got, []byte("name: c")) || bytes.Contains(got, []byte("name: b")) {
		t.Fatalf("patch:\n%s", got)
	}
}
