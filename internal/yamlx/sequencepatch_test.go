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

// A field a block map gains goes after the field before it in the rendered
// order that the map keeps, so a field swapped for another and back again
// returns to its place: the file as it was.
func TestPatchSourceValuesFieldReturnsToItsPlace(t *testing.T) {
	before := "list:\n  - name: a\n    kind: k   # the kind\n    to_age: 100\n    rate: 0.050\n    catch_up: allowed\n"
	swapped := "list: [{name: a, kind: k, to_policy_year: 25, catch_up: allowed, rate: 0.05}]\n"
	mid, err := PatchSourceValues([]byte(before), []byte(swapped))
	if err != nil {
		t.Fatal(err)
	}
	if want := "list:\n  - name: a\n    kind: k   # the kind\n    to_policy_year: 25\n    rate: 0.050\n    catch_up: allowed\n"; string(mid) != want {
		t.Fatalf("swapped:\ngot  %q\nwant %q", mid, want)
	}
	back, err := PatchSourceValues(mid, []byte("list: [{name: a, kind: k, to_age: 100, catch_up: allowed, rate: 0.05}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != before {
		t.Fatalf("put back:\ngot  %q\nwant %q", back, before)
	}
	// A field with none kept before it goes first.
	first, err := PatchSourceValues([]byte("m:\n  b: 2\n"), []byte("m: {a: 1, b: 2}\n"))
	if err != nil || string(first) != "m:\n  a: 1\n  b: 2\n" {
		t.Fatalf("first: %q %v", first, err)
	}
}

// A number the file writes 1.0 and the rendered value 1 is the same value:
// the file's spelling stays.
func TestPatchSourceValuesSameNumber(t *testing.T) {
	before := "m:\n  - {plan: A, value: {scalar: 1.0}}\n  - {value: 2}\nx: 1\n"
	got, err := PatchSourceValues([]byte(before), []byte("m: [{value: {scalar: 1}, plan: A}, {value: 2}]\nx: 2\n"))
	if err != nil || string(got) != "m:\n  - {plan: A, value: {scalar: 1.0}}\n  - {value: 2}\nx: 2\n" {
		t.Fatalf("%q %v", got, err)
	}
}

// A block list a map's key holds, emptied, is written key: [] on its line.
func TestPatchSourceValuesEmptiedList(t *testing.T) {
	before := "e:\n  benefits:\n    - {year: 5, pct: 0.2} # first\n    - {year: 10, pct: 0.2}\n  after: unchanged\n"
	got, err := PatchSourceValues([]byte(before), []byte("e: {benefits: [], after: unchanged}\n"))
	if err != nil || string(got) != "e:\n  benefits: []\n  after: unchanged\n" {
		t.Fatalf("%q %v", got, err)
	}
}

// A field changed to a value of another kind and then put back gives the
// file byte for byte as it was: the value written in between takes its
// form from the value it replaces (on the key's line, or a block at its
// indentation), and the value put back takes its form from that one; the
// key line's note stays on the key's line. Each case runs both ways: the
// original, a value of another kind, the original again; and from that
// other value to the original and back. page writes a value as the app's
// renderer does (rules as a block of {…}, a list as a block, a read as a
// flow map).
func TestPatchSourceValuesKindRoundTrips(t *testing.T) {
	type form struct{ file, page string }
	doc := func(field, after string) string {
		return "items:\n  - name: a\n    kind: k\n" + field + after
	}
	const afterKey = "    to: 1\n"
	blockRules := form{"    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n", "    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n"}
	flowRules := form{"    rate: [{sex: female, value: 0.07}, {value: 0.04}]\n", blockRules.page}
	column := form{"    rate: {from_inforce: c}\n", "    rate: {from_inforce: c}\n"}
	table := form{"    rate: {from_table: t.csv}\n", "    rate: {from_table: t.csv}\n"}
	scalar := form{"    rate: 0.06\n", "    rate: 0.06\n"}
	noted := form{"    rate: 0.06   # first year only\n", scalar.page}
	notedRules := form{"    rate:   # by sex\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n", blockRules.page}
	blockList := form{"    rate:\n      - 0.0025\n      - 0.001\n", "    rate:\n      - 0.0025\n      - 0.001\n"}
	flowList := form{"    rate: [0.0025, 0.001]\n", blockList.page}
	empty := form{"    rate:\n", "    rate: null\n"}
	zeroRules := form{"    rate:\n    - {sex: female, value: 0.07}\n    - {value: 0.04}\n", blockRules.page}
	kvRules := form{"    rate:\n      - sex: female\n        value: 0.07\n      - value: 0.04\n", blockRules.page}
	for _, c := range []struct {
		name      string
		orig, mid form
		after     string
		notBack   bool // the other way round is not a case here
	}{
		{"flow rules, a column (R1)", flowRules, column, afterKey, false},
		{"flow rules, a table (R1)", flowRules, table, afterKey, false},
		{"block rules, a column", blockRules, column, afterKey, false},
		{"block rules, a table", blockRules, table, afterKey, false},
		{"block rules, a number", blockRules, scalar, afterKey, false},
		{"a number with a note, rules (R2)", noted, blockRules, afterKey, true},
		{"a number with a note, a column (R2)", noted, column, afterKey, true},
		{"rules with a note on the key's line, a number", notedRules, noted, afterKey, true},
		{"rules with a note on the key's line, a column", notedRules, column, afterKey, true},
		{"a block list, rules (R3)", blockList, blockRules, afterKey, false},
		{"a flow list, rules (R3)", flowList, blockRules, afterKey, true},
		{"a flow list, a column", flowList, column, afterKey, false},
		{"a block list, a column", blockList, column, afterKey, false},
		{"empty, rules", empty, blockRules, afterKey, true},
		{"empty, a column", empty, column, afterKey, true},
		{"flow rules, a number", flowRules, scalar, afterKey, false},
		{"a flow list, a number", flowList, scalar, afterKey, false},
		{"a block list, a number", blockList, scalar, afterKey, false},
		{"block rules, a number, the item's last key", blockRules, scalar, "", false},
		{"block rules, a column, the item's last key", blockRules, column, "", false},
		{"block rules, a column, a block after", blockRules, column, "    renewal:\n      limit: 0.1\n", false},
		{"rules as key: value lines, a list, others so beside", kvRules, blockList, "    to:\n      - sex: male\n        value: 3\n", true},
		{"zero-indented rules, a list", zeroRules, blockList, afterKey, true},
		{"zero-indented rules, a column, others so beside", zeroRules, column, "    to:\n    - {sex: male, value: 3}\n", true},
	} {
		ways := [][2]form{{c.orig, c.mid}}
		if !c.notBack {
			ways = append(ways, [2]form{c.mid, c.orig})
		}
		for i, w := range ways {
			orig := doc(w[0].file, c.after)
			mid, err := PatchSourceValues([]byte(orig), []byte(doc(w[1].page, c.after)))
			if err != nil {
				t.Errorf("%s (way %d): %v", c.name, i+1, err)
				continue
			}
			back, err := PatchSourceValues(mid, []byte(doc(w[0].page, c.after)))
			if err != nil || string(back) != orig {
				t.Errorf("%s (way %d): put back\n%s\nin between\n%s\nwant\n%s (%v)", c.name, i+1, back, mid, orig, err)
			}
		}
	}
}

// A block keeps its own indentation through a change of kind, whatever
// the file's other values use: rules 4 in (the item's other rules 2 in)
// through a read and back; a read written as a block 4 in through rules
// or a list and back; a list 4 in through a read and back; and a flow list
// elsewhere in the item gives no indentation. LF and CRLF.
func TestPatchSourceValuesBlockOwnIndentation(t *testing.T) {
	head := "items:\n  - name: a\n"
	other := "    to:\n      - {sex: male, value: 3}\n      - {value: 4}\n"
	flowOther := "    yrs: [1, 2]\n"
	rules4 := "    rate:\n        - {sex: female, value: 0.07}\n        - {value: 0.04}\n"
	rulesPage := "    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n"
	col4 := "    rate:\n        from_inforce: d\n"
	colPage := "    rate: {from_inforce: d}\n"
	tab4 := "    rate:\n        from_table: t.csv\n"
	tabPage := "    rate: {from_table: t.csv}\n"
	list4 := "    rate:\n        - 0.0025\n        - 0.001\n"
	listPage := "    rate:\n      - 0.0025\n      - 0.001\n"
	for _, c := range []struct{ name, orig, origPage, midPage, rest string }{
		{"rules 4 in, a column", rules4, rulesPage, colPage, other},
		{"rules 4 in, a table", rules4, rulesPage, tabPage, other},
		{"a column 4 in, rules", col4, colPage, rulesPage, other},
		{"a table 4 in, rules", tab4, tabPage, rulesPage, other},
		{"a column 4 in, a list, a flow list beside", col4, colPage, listPage, flowOther},
		{"a list 4 in, a column, a flow list beside", list4, listPage, colPage, flowOther},
		{"rules 4 in, a column, the item's last key", rules4, rulesPage, colPage, ""},
	} {
		for _, crlf := range []bool{false, true} {
			nl := func(x string) string {
				if crlf {
					return strings.ReplaceAll(x, "\n", "\r\n")
				}
				return x
			}
			orig := nl(head + c.orig + c.rest)
			mid, err := PatchSourceValues([]byte(orig), []byte(head+c.midPage+c.rest))
			if err != nil {
				t.Errorf("%s (CRLF %v): %v", c.name, crlf, err)
				continue
			}
			back, err := PatchSourceValues(mid, []byte(head+c.origPage+c.rest))
			if err != nil || string(back) != orig {
				t.Errorf("%s (CRLF %v): put back\n%q\nin between\n%q\nwant\n%q (%v)", c.name, crlf, back, mid, orig, err)
			}
		}
	}
}

// An empty list (or map) through a change of kind (owner's review of
// #547): a read written as a block, with a note on its line, set to []
// is written [] where the block stood, the note kept, and the read put
// back gives the file as it was; a number and flow rules each to [] and
// back; [] to each kind and back; block rules emptied and a block read
// emptied.
func TestPatchSourceValuesEmptyKinds(t *testing.T) {
	head := "items:\n  - name: a\n"
	after := "    to: 1\n"
	read := "    rate:\n      from_table: rates.csv # note\n"
	readPage := "    rate: {from_table: rates.csv}\n"
	number := "    rate: 0.06\n"
	flowRules := "    rate: [{sex: female, value: 0.07}, {value: 0.04}]\n"
	blockRules := "    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n"
	empty := "    rate: []\n"
	// Block rules emptied are key: [] on the key's line (#538's
	// emptiedBlockList, as main writes it): the rules put back are then
	// written inline. A block read emptied is key: {}.
	for _, c := range []struct{ orig, midPage, mid string }{
		{blockRules, empty, empty},
		{"    rate:\n      from_table: rates.csv\n", "    rate: {}\n", "    rate: {}\n"},
	} {
		mid, err := PatchSourceValues([]byte(head+c.orig+after), []byte(head+c.midPage+after))
		if err != nil || string(mid) != head+c.mid+after {
			t.Errorf("%q emptied: %q (%v)", c.orig, mid, err)
		}
	}
	for _, c := range []struct{ name, orig, origPage, midPage, mid string }{
		{"a block read with a note, []", read, readPage, empty, "    rate:\n      [] # note\n"},
		{"a number, []", number, number, empty, empty},
		{"flow rules, []", flowRules, blockRules, empty, empty},
		{"[], a number", empty, empty, number, number},
		{"[], flow rules", empty, empty, blockRules, flowRules},
		{"[], a read", empty, empty, readPage, readPage},
		{"block rules with a note on the last, a read", "    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}  # rest\n", blockRules, readPage, "    rate:\n      from_table: rates.csv  # rest\n"},
	} {
		orig := head + c.orig + after
		mid, err := PatchSourceValues([]byte(orig), []byte(head+c.midPage+after))
		if err != nil || string(mid) != head+c.mid+after {
			t.Errorf("%s: in between\n%q\nwant\n%q (%v)", c.name, mid, head+c.mid+after, err)
			continue
		}
		back, err := PatchSourceValues(mid, []byte(head+c.origPage+after))
		if err != nil || string(back) != orig {
			t.Errorf("%s: put back\n%q\nwant\n%q (%v)", c.name, back, orig, err)
		}
	}
}

// Rules over a number take their form from where the number stands: on
// the key's line, a flow list there; below the key (where a block stood),
// a block.
func TestPatchSourceValuesRulesOverANumber(t *testing.T) {
	head := "items:\n  - name: a\n"
	page := head + "    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n    to: 1\n"
	for _, c := range []struct{ name, number, rules string }{
		{"on the key's line", "    rate: 0.06\n", "    rate: [{sex: female, value: 0.07}, {value: 0.04}]\n"},
		{"below the key", "    rate:\n      0.06\n", "    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n"},
	} {
		got, err := PatchSourceValues([]byte(head+c.number+"    to: 1\n"), []byte(page))
		if err != nil || string(got) != head+c.rules+"    to: 1\n" {
			t.Errorf("%s:\n%s\nwant\n%s (%v)", c.name, got, head+c.rules+"    to: 1\n", err)
		}
	}
}

// Two items changed at once, in a file with CRLF line ends: each put back.
func TestPatchSourceValuesKindTwoItemsCRLF(t *testing.T) {
	orig := "items:\r\n  - name: a\r\n    rate:\r\n      - {sex: female, value: 0.07}\r\n      - {value: 0.04}\r\n    to: 1\r\n  - name: b\r\n    rate: 0.06   # b's\r\n"
	page := "items:\n  - name: a\n    rate:\n      - {sex: female, value: 0.07}\n      - {value: 0.04}\n    to: 1\n  - name: b\n    rate: 0.06\n"
	midPage := "items:\n  - name: a\n    rate: {from_inforce: c}\n    to: 1\n  - name: b\n    rate:\n      - {sex: male, value: 0.05}\n      - {value: 0.06}\n"
	mid, err := PatchSourceValues([]byte(orig), []byte(midPage))
	if err != nil {
		t.Fatal(err)
	}
	back, err := PatchSourceValues(mid, []byte(page))
	if err != nil || string(back) != orig {
		t.Errorf("put back\n%q\nin between\n%q\nwant\n%q (%v)", back, mid, orig, err)
	}
}
