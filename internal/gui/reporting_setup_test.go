package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

// The catalog offers the built-in basis by name (EB1a); the package copy
// route is gone. (Turning a basis on, the setup page's save, went with the
// page, VP3c: a valuation's basis is chosen at New valuation.)
func TestReportingSetupBuiltinBasis(t *testing.T) {
	s, _ := reportingServer(t)
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	basis := dto["bases"].([]any)[0].(map[string]any)
	decls := basis["settings"].([]any)
	registered := false
	for _, v := range decls {
		d := v.(map[string]any)
		if d["registered"] == true && d["default"] != nil {
			registered = true
		}
	}
	if !registered {
		t.Fatal("registered defaults not declared")
	}
	var builtin map[string]any
	for _, v := range dto["catalog"].([]any) {
		if b := v.(map[string]any); b["relative_path"] == "ebs" {
			builtin = b
		}
	}
	if builtin == nil {
		t.Fatalf("the built-in basis is not in the catalog: %v", dto["catalog"])
	}
	if r := s.call("POST", "/api/reporting/setup/package", map[string]any{"path": builtin["path"]}); r.Code == http.StatusOK {
		t.Fatal("the package copy route still answers")
	}
}

type reportingDeniedRead struct {
	Files
	path string
}

func (f reportingDeniedRead) Read(path string) ([]byte, error) {
	if path == f.path {
		return nil, errors.New("injected reporting read failure")
	}
	return f.Files.Read(path)
}
func TestReportingFilesInjectedRead(t *testing.T) {
	s, _ := reportingServer(t)
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	s.fs = reportingDeniedRead{Files: Disk(), path: dto["file"].(string)}
	r := s.call("GET", "/api/reporting/setup", nil)
	if r.Code != 400 || !strings.Contains(r.Body.String(), "injected reporting read failure") {
		t.Fatalf("read bypassed Files: %d %s", r.Code, r.Body)
	}
}
func TestReportingSettingRequirementTarget(t *testing.T) {
	s, model := reportingServer(t)
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	basis := dto["bases"].([]any)[0].(map[string]any)
	path := filepath.Join(basis["path"].(string), "plan.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "settings:\n", "settings:\n  - {name: sigma, kind: number, per: block}\n", 1))
	raw = []byte(strings.Replace(string(raw), "steps:\n", "steps:\n  - {id: lapse_cost, kind: derived, per: block, fn: scale, args: {by: setting.sigma}}\n", 1))
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
	market := filepath.Join(filepath.Dir(model), "reporting", "market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	f, _, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	requirements := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31/requirements", nil)
	found := false
	for _, v := range requirements["items"].([]any) {
		item := v.(map[string]any)
		if item["ref"] == "sigma" {
			found = true
			if item["kind"] != "setting" || !strings.HasPrefix(item["target"].(string), "reporting/setup?setting=sigma&member=block%3D") {
				t.Fatal(item)
			}
		}
	}
	if !found {
		t.Fatal("missing sigma has no typed requirement")
	}
	// Injected requirement bytes must drive both the requirements list and the
	// period facts; neither can silently reread the real file through os.
	s.fs = reportingRequirementBytes{Files: Disk(), path: filepath.Join(p.Dir, period.RequirementsFile), raw: []byte("format_version: 1\nopen: ['legacy stress sigma text']\nfailed: []\n")}
	requirements = reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31/requirements", nil)
	item := requirements["items"].([]any)[0].(map[string]any)
	if item["target"] != "" || item["basis"] != "" {
		t.Fatal("legacy requirement guessed a link", item)
	}
	facts := reportingOK(t, s, "GET", "/api/reporting/periods/2026-01-31", nil)
	if facts["waiting"].([]any)[0] != "legacy stress sigma text" {
		t.Fatal("facts bypassed injected bytes", facts)
	}
}

type reportingRequirementBytes struct {
	Files
	path string
	raw  []byte
}

func (f reportingRequirementBytes) Read(path string) ([]byte, error) {
	if path == f.path {
		return f.raw, nil
	}
	return f.Files.Read(path)
}

// A valuation whose file is not written yet reads as the template, and the
// read writes nothing. (The first save, the setup page's, went with the
// page, VP3c.)
func TestReportingSetupFirstSaveAndOptionalStore(t *testing.T) {
	s, model := reportingServer(t)
	raw, err := os.ReadFile(model)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "reporting/setup.yaml", "fresh/setup.yaml", 1))
	if err := os.WriteFile(model, raw, 0644); err != nil {
		t.Fatal(err)
	}
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	if len(dto["bases"].([]any)) != 0 {
		t.Fatal(dto)
	}
	path := dto["file"].(string)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("GET created a setup", err)
	}
}
func TestReportingSetupUsesBoundMarketSnapshot(t *testing.T) {
	s, model := reportingServer(t)
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	if len(dto["curves"].([]any)) != 0 {
		t.Fatal("nearby market file was silently selected", dto["curves"])
	}
	found := false
	for _, entry := range dto["sources"].([]any) {
		source := entry.(map[string]any)
		if source["role"] == "market" {
			found = true
			if source["origin"] != "unbound" || source["can_bind"] != true {
				t.Fatal(source)
			}
		}
	}
	if !found {
		t.Fatal("plan market source missing")
	}
	market := filepath.Join(filepath.Dir(model), "reporting", "market.yaml")
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {market}})
	raw, err := os.ReadFile(market)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(market, []byte(strings.ReplaceAll(string(raw), "ebs_risk_free", "changed_after_snapshot")), 0644); err != nil {
		t.Fatal(err)
	}
	dto = reportingOK(t, s, "GET", "/api/reporting/setup?period=2026-01-31", nil)
	curves := dto["curves"].([]any)
	if len(curves) != 2 || curves[0] != "ebs_risk_free" || curves[1] != "ebs_sa" {
		t.Fatalf("picker used mutable model-folder candidate: %v", curves)
	}
	if dto["source_period"] != "2026-01-31" {
		t.Fatal(dto)
	}
}

func TestReportingSetupMalformedBoundMarketCanBeReplaced(t *testing.T) {
	s, _ := reportingServer(t)
	bad := filepath.Join(t.TempDir(), "malformed-market.yaml")
	if err := os.WriteFile(bad, []byte("curves: [\n"), 0644); err != nil {
		t.Fatal(err)
	}
	newTestPeriod(t, s, "2026-01-31", "none", map[string][]string{"market": {bad}})
	dto := reportingOK(t, s, "GET", "/api/reporting/setup?period=2026-01-31", nil)
	if len(dto["curves"].([]any)) != 0 || dto["market_message"] == "" || len(dto["checks"].([]any)) == 0 {
		t.Fatalf("bad market hidden or invented curves: %v", dto)
	}
	found := false
	for _, item := range dto["sources"].([]any) {
		source := item.(map[string]any)
		if source["role"] == "market" {
			found = true
			if source["can_bind"] != true || source["origin"] != "period" || len(source["files"].([]any)) != 1 || source["files"].([]any)[0] != bad {
				t.Fatal(source)
			}
		}
	}
	if !found || dto["source_target"] != "period/2026-01-31?inputs=1" {
		t.Fatalf("repair picker unavailable: %v", dto)
	}
	// Exercise an independent compiler failure alongside the bad snapshot:
	// neither error may disappear merely to keep the repair picker available.
	_, setup, err := s.reportingFolder("", nil)
	if err != nil {
		t.Fatal(err)
	}
	plans, err := s.reportingPlans(setup)
	if err != nil {
		t.Fatal(err)
	}
	setup.Settings[plans[0].Regime]["unknown_setting"] = 1
	value, err := s.decorateReportingSetup(setup, plans, &period.SetupReadback{Bases: []period.SetupBasisReadback{}}, "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	readback := value.(*period.SetupReadback)
	checks := strings.Join(readback.Checks, "\n")
	if !strings.Contains(checks, "unknown_setting") || !strings.Contains(checks, readback.MarketMessage) {
		t.Fatalf("an independent compiler error was hidden: %v", readback)
	}
}

// The catalog is the built-in bases and the setup's own plan folders
// (EB1a): a package under the model's regimes folder, readable or not, is
// not discovered, and the setup page and Home still read.
func TestReportingCatalogSkipsUnreadablePackage(t *testing.T) {
	s, model := reportingServer(t)
	bad := filepath.Join(filepath.Dir(model), "regimes", "broken")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "plan.yaml"), []byte("format_version: 1\nregime: broken\nsteps: [{id: x, kind: nosuchkind}]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	if dto["unreadable"] != nil && dto["unreadable"] != "" {
		t.Fatalf("unreadable line: %v", dto["unreadable"])
	}
	for _, b := range dto["catalog"].([]any) {
		if b.(map[string]any)["regime"] == "broken" {
			t.Fatal("an unreadable package offered")
		}
	}
}

// EB2a kickback 1: the setup page compiles the valuation as its close reads
// it. On the EBS fixture, whose ECR is a per-close value in at_close, the
// readback draws the ECR and lists no requirement for it; the horizon is
// the valuation's (15), its blank 50. (The save's check and the horizon's
// save went with the setup page, VP3c.)
func TestReportingSetupPerCloseECRNoRequirement(t *testing.T) {
	s, _ := reportingServerOn(t, "ebs")
	dto := reportingOK(t, s, "GET", "/api/reporting/setup", nil)
	ecr := dto["settings"].(map[string]any)["ebs"].(map[string]any)["ecr"].(map[string]any)["entities"].(map[string]any)["reinsurer_a"]
	if ecr != float64(5000) {
		t.Fatalf("ECR drawn %v", ecr)
	}
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"Modified ECR is not set", "ECR at valuation is not set", "ecr is not set"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("the readback lists %q", bad)
		}
	}
	if dto["horizon_years"] != float64(15) || dto["horizon_blank"] != float64(50) {
		t.Errorf("horizon %v, blank %v", dto["horizon_years"], dto["horizon_blank"])
	}
}

