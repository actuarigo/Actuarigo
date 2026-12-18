package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditSBA05LargeLowCountTail(t *testing.T) {
	runYears := func(y string) (*Period, *RunResult) {
		return sbaAuditPeriod(t, func(dir string) {
			p := filepath.Join(dir, "reporting/setup.yaml")
			sbaAuditReplace(t, p, "horizon_years: 15", "horizon_years: "+y)
			sbaAuditReplace(t, p, "  sa_curve: sa", "  sa_curve: sa\n  solve_tolerance: 0")
			p = filepath.Join(dir, "inforce/spia.csv")
			head, _, _ := strings.Cut(readText(t, p), "\n")
			write(t, p, head+"\n"+"SMALL,SPIA_C,M,65,2025-06-01,300,1,certain,1,monthly,1,,test"+strings.Repeat(",", 14)+"\n"+"LARGE,SPIA_C,M,65,2025-12-01,1,1,certain,10000,monthly,2,,test"+strings.Repeat(",", 14)+"\n")
			writeNine(t, dir, "given", []int{1})
		})
	}
	short, r := runYears("1")
	_, long := runYears("2")
	if err := short.Sign("audit"); err != nil {
		t.Fatalf("low-count short close did not sign: %v", err)
	}
	before := reportResult(t, r.Report, givenSBA)
	after := reportResult(t, long.Report, givenSBA)
	if len(before.Scalars) != 1 || len(after.Scalars) != 1 {
		t.Fatalf("missing BEL short: %+v long: %+v", before, after)
	}
	a, b := before.Scalars[0].Value, after.Scalars[0].Value
	if b-a < 10000 {
		t.Fatalf("control does not have material omitted tail: %.5f vs %.5f", a, b)
	}
	info := readText(t, filepath.Join(short.Dir, RequirementsFile))
	var notices []string
	for _, l := range strings.Split(info, "\n") {
		if strings.Contains(l, "spia: ") && strings.Contains(l, "are still in force at the horizon") {
			notices = append(notices, l)
		}
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "0.3% of policies") || !strings.Contains(notices[0], "in net cash outflow (100.000% of the projected total)") {
		t.Errorf("signed short close needs one SPIA horizon notice with the amount and share, BEL %.5f vs %.5f over two years, got %q", a, b, notices)
	}
}

func sbaAuditReplace(t *testing.T, path, old, new string) {
	t.Helper()
	raw := readText(t, path)
	if !strings.Contains(raw, old) {
		t.Fatalf("fixture lacks %q in %s", old, path)
	}
	write(t, path, strings.Replace(raw, old, new, 1))
}

func sbaAuditPeriod(t *testing.T, edit func(string)) (*Period, *RunResult) {
	t.Helper()
	p, r := sbaAuditPeriodAllowFailed(t, edit)
	if len(r.Failed) > 0 {
		t.Fatalf("failed nodes: %v", r.Failed)
	}
	return p, r
}
func sbaAuditPeriodAllowFailed(t *testing.T, edit func(string)) (*Period, *RunResult) {
	t.Helper()
	model, _, dir := ebsFixture(t)
	edit(dir)
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("run %+v: %v", run, err)
	}
	return p, run
}
