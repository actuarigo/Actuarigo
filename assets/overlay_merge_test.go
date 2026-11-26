package assets

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// writeNamedOverlay writes an overlay file called name in dir.
func writeNamedOverlay(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("format_version: 1\nasset_overlay: "+name+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func loadOverlayT(t *testing.T, p string) *Overlay {
	t.Helper()
	o, err := LoadOverlay(p)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// Two overlays merged (EB2b §1.1): a key the later one gives replaces the
// earlier one's, a key it leaves blank or omits keeps the earlier one's;
// forbid is both files'. Applied, the merge is the one file holding the
// same keys, to the byte; its hash is its own, and its blanks are the keys
// neither file gives.
func TestMergeOverlays(t *testing.T) {
	dir := t.TempDir()
	base := loadOverlayT(t, writeNamedOverlay(t, dir, "base.yaml", `replace:
  defaults: {method: par_decrement, rate: 0.0100}
  transaction_costs_bps: 5
forbid: [borrowing]
`))
	user := loadOverlayT(t, writeNamedOverlay(t, dir, "user.yaml", `replace:
  defaults:
  strategy:
    kind: invest_new_money
    weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}
    shortfall: sell_pro_rata
  transaction_costs_bps: 2
  spreads:
cash:
  minimum_pct: 0.02
  maximum_pct:
`))
	one := loadOverlayT(t, writeNamedOverlay(t, dir, "one.yaml", `replace:
  defaults: {method: par_decrement, rate: 0.0100}
  strategy:
    kind: invest_new_money
    weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}
    shortfall: sell_pro_rata
  transaction_costs_bps: 2
cash:
  minimum_pct: 0.02
forbid: [borrowing]
`))
	m := MergeOverlays(base, user)
	if MergeOverlays(base) != base {
		t.Fatal("one overlay is not itself")
	}
	if !slices.Equal(m.Forbid, []string{ForbidBorrowing}) || m.File != user.File || !slices.Equal(m.Files, []string{base.File, user.File}) || m.DefaultsFrom != base.File {
		t.Fatalf("merged %+v", m)
	}
	if want := []string{"replace.spreads", "cash.maximum_pct"}; !slices.Equal(m.Blank, want) {
		t.Fatalf("blank %v, want %v", m.Blank, want)
	}
	if m.SHA256() == base.SHA256() || m.SHA256() == user.SHA256() || m.SHA256() == MergeOverlays(user, base).SHA256() {
		t.Fatal("the merge's hash is not its own")
	}
	c := overlayBase(t)
	a, err := m.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	b, err := one.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if ra, rb := projectOverlay(t, a), projectOverlay(t, b); !reflect.DeepEqual(ra, rb) {
		t.Fatal("the merged overlay is not the one file holding the same keys")
	}
	// The later file's own defaults replace the earlier's.
	own := loadOverlayT(t, writeNamedOverlay(t, dir, "own.yaml", "replace:\n  defaults: {method: haircut, rate: 0.002}\n"))
	if mm := MergeOverlays(base, own); mm.DefaultsFrom != own.File || *mm.replace.Defaults.Rate != 0.002 {
		t.Fatalf("later defaults: %+v", mm.replace.Defaults)
	}
	// A share given from outside is kept and hashed.
	if s := MergeOverlays(base, user).WithDowngradeShare(0.6); s.SHA256() == m.SHA256() {
		t.Fatal("share not in the merged hash")
	}
}
