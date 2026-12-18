//go:build audit

package gui

import (
	"context"
	"testing"
)

func TestAuditCloseCheckMustNotOutliveSignature(t *testing.T) {
	s, dir := valuationServer(t, false)
	const name, date = "ebs", "2026-01-31"
	const closeURL = "/api/reporting/periods/" + date
	const q = "?valuation=" + name
	ebsCloseMade(t, dir, name)
	if end := runValuationOf(t, s, name); end.Error != "" {
		t.Fatalf("run: %+v", end)
	}
	signVia(t, s, name, date, "First reviewer")
	f := ebsFolderOf(t, dir, name, s.version)
	signature := func() string {
		t.Helper()
		p, err := f.Get(date)
		if err != nil {
			t.Fatal(err)
		}
		h, err := p.Signed()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	before := signature()
	firstTotal := closesOf(t, s, name, date).Cells[0].Total
	reportingOK(t, s, "POST", closeURL+"/verify"+q, map[string]any{})
	if end := waitJob(t, s); end.Error != "" {
		t.Fatalf("Check: %+v", end)
	}
	if c := closesOf(t, s, name, date); c.Check != "The 2026-01-31 close is as it was signed." {
		t.Fatalf("control: Check result for the first signature: %+v", c)
	}
	reportingOK(t, s, "POST", closeURL+"/reopen"+q, map[string]string{"reason": "Review handover"})
	if h := signature(); h != "" {
		t.Fatalf("re-open did not remove signature: %q", h)
	}
	// The first Check compared a specific signed folder. An open close
	// has no current signature, so no successful verification of it exists.
	if c := closesOf(t, s, name, date); c.Check != "" {
		t.Errorf("open close, Check line = %q, want no verification of an unsigned close", c.Check)
	}
	// Restate through the engine, as a command-line run can do while the
	// app is open (the signed-run browser test uses the same flow).
	reportingOK(t, s, "POST", "/api/valuation?name="+name, map[string]any{
		"values": map[string]any{"setting:coc_rate": 0.12},
	})
	p, err := f.Get(date)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.RefreshFromModel(name); err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil || len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("restatement failed: %+v %v", res, err)
	}
	signVia(t, s, name, date, "Second reviewer")
	if h := signature(); h == "" || h == before {
		t.Fatalf("did not create a new signature: old %q, new %q", before, h)
	}
	// Same date, different signature, with no Check in between.
	if c := closesOf(t, s, name, date); c.Cells[0].Total == firstTotal {
		t.Fatalf("restatement did not change the total %s", firstTotal)
	} else if c.Check != "" {
		t.Errorf("new signature with revised total %s (was %s), Check line = %q, want no result until its own Check", c.Cells[0].Total, firstTotal, c.Check)
	}
}
