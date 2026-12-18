//go:build audit

package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestAuditSignedChangeKeepsHistoricalBlock(t *testing.T) {
	s, dir := valuationServer(t, false)
	const name, first, second = "ebs", "2026-01-31", "2026-04-30"
	ebsCloseMade(t, dir, name)
	if end := runValuationOf(t, s, name); end.Error != "" {
		t.Fatalf("first run: %+v", end)
	}
	signVia(t, s, name, first, "Reviewer")
	reportingOK(t, s, "POST", "/api/valuation/close?name="+name, map[string]string{"date": second})
	if end := runValuationOf(t, s, name); end.Error != "" {
		t.Fatalf("second run: %+v", end)
	}
	signVia(t, s, name, second, "Reviewer")
	idx, err := period.Scan(filepath.Join(dir, "reporting", "periods"))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := idx.Get(second)
	if !ok || e.Signed == "" {
		t.Fatalf("second close not signed: %+v", e)
	}
	// The signed CSV's general block was valued under reinsurer_a.
	// The Results chooser must continue to expose that block and amount
	// irrespective of any ownership changes made for later closes.
	var want float64
	for _, r := range movementsOf(t, e.Dir) {
		if r["entity"] == "reinsurer_a" && r["block"] == "general" && r["unit"] == "" && r["component"] == "tp" && r["row"] == "closing" {
			want, err = strconv.ParseFloat(r["value"], 64)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if want == 0 {
		t.Fatal("fixture needs a nonzero block total")
	}
	check := func(phase string) {
		t.Helper()
		c, _ := changeOf(t, s, name, second)
		const key = "block:general"
		at := slices.IndexFunc(c.Views, func(v changeView) bool { return v.Key == key })
		if at == -1 || !slices.ContainsFunc(c.Choices, func(o choiceItem) bool { return o.Value == key }) {
			t.Fatalf("%s: signed general block missing from chooser (was valued %.2f): choices %+v; empty %q", phase, want, c.Choices, c.Empty)
		}
		got := closingLine(t, c.Views[at]).Cells[1].Value
		if got == nil || *got != want {
			t.Fatalf("%s: want %v, got %v", phase, want, got)
		}
	}
	check("before reassignment")
	update := func(file string, edit func(string) string) {
		t.Helper()
		p := filepath.Join(dir, file)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		c := []byte(edit(string(b)))
		if bytes.Equal(b, c) {
			t.Fatalf("%s did not change", file)
		}
		if err := os.WriteFile(p, c, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	update("entities.yaml", func(raw string) string { return raw + "  - {name: reinsurer_b}\n" })
	update("blocks.yaml", func(raw string) string {
		return strings.Replace(raw, "name: general, entity: reinsurer_a", "name: general, entity: reinsurer_b", 1)
	})
	h, err := period.Hash(e.Dir)
	if err != nil || h != e.Signed {
		t.Fatalf("live edit must not change signed close files: hash %q, signed %q, error %v", h, e.Signed, err)
	}
	check("after reassignment in live model, historical close unchanged")
}
