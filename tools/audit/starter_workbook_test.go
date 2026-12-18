package audit_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

type workbookProbe struct{ name, py string }

var starterWorkbookProbes = []workbookProbe{
	{"FixedCompetitorRate", dynamicMarketProbe},
}

// TestStarterWorkbookEngineHandoff builds the same CLI used for the workbook's
// Reference sheet, then recalculates the generated XLSX in LibreOffice. Its
// scripts copy the tracked starter into temporary folders and change only the
// named projection input for their particular check.
func TestStarterWorkbookEngineHandoff(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	check := exec.Command("python3", "-c", `
import sys
from importlib.util import find_spec
if not find_spec("openpyxl") or not find_spec("yaml"):
    sys.exit(77)
sys.path.insert(0, "tools/audit")
from check_workbook import find_soffice
if not find_soffice():
    sys.exit(77)
`)
	check.Dir = root
	if out, err := check.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		const dependencies = "workbook calculation needs Python 3 with openpyxl and PyYAML, and LibreOffice"
		if errors.Is(err, exec.ErrNotFound) || (errors.As(err, &exit) && exit.ExitCode() == 77) {
			if os.Getenv("AUDIT_REQUIRED") == "1" {
				t.Fatal(dependencies)
			}
			t.Skip(dependencies)
		}
		t.Fatalf("check workbook dependencies: %v\n%s", err, out)
	}
	engine := os.Getenv("ACTUARIGO_WORKBOOK_AUDIT_ENGINE")
	if engine == "" {
		engine = filepath.Join(t.TempDir(), "actuarigo")
		build := exec.Command("go", "build", "-trimpath", "-p", "1", "-o", engine, "./cmd/actuarigo")
		build.Dir = root
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build pinned CLI: %v\n%s", err, out)
		}
	}
	for _, tc := range starterWorkbookProbes {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("python3", "-c", tc.py, engine)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+t.TempDir())
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("workbook calculation: %v\n%s", err, out)
			} else {
				t.Log(string(out))
			}
		})
	}
}

// F0000517 is in policy year one and credited 4.4%. With a fixed 6%
// competitor rate, the expected annual lapse is 2% * (1 + 20*(6%-4.4%))
// = 2.64%. The dynamic lapse multiplier falls between its floor and cap.
const dynamicMarketProbe = `
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

import openpyxl

root = Path.cwd()
sys.path.insert(0, str(root / "tools/audit"))
from check_workbook import Recalc, find_soffice

engine = Path(sys.argv[1]).resolve()
with tempfile.TemporaryDirectory(prefix="fda_fixed_competitor_") as td:
    p = Path(td)
    starter = p / "examples/starter"
    shutil.copytree(root / "examples/starter/model", starter / "model")
    (p / "tables").symlink_to(root / "tables", target_is_directory=True)
    # This probe checks the first month; one year is enough.
    cfg = starter / "model/config/projections/all_blocks.projection.yaml"  # the projection's own dates
    projection = cfg.read_text()
    assert projection.count("\nhorizon_years: 60\n") == 1
    cfg.write_text(projection.replace("\nhorizon_years: 60\n", "\nhorizon_years: 1\n"))
    af = starter / "model/config/assumptions/deferred_annuity.yaml"
    before = af.read_text()
    old = "market_rate: {tenor: 5y, scalar: 1.0, spread: -0.005}"
    assert before.count(old) == 1
    af.write_text(before.replace(old, "market_rate: {rate: 0.06}"))
    src = p / "us_fda.xlsx"
    subprocess.run(["python3", "tools/audit/build_workbook.py", str(p), "us_fda", str(src),
                    "--engine", str(engine), "--samples", "1"], check=True)
    fn = Recalc(find_soffice(), str(p / "calc"))(str(src), str(p / "out"))
    book = openpyxl.load_workbook(fn, data_only=True)
    def record(sheet, header_row, row):
        ws = book[sheet]
        return {k.value: v.value for k, v in zip(ws[header_row], ws[row])}
    proj = record("Projection", 6, 7)
    ref = record("Reference", 1, 2)
    base, credited = 0.02, 0.044
    assert proj["Lapse rate by policy year"] == base and ref["Credited rate"] == credited
    want = base * max(0.5, min(3, 1 + 20 * (0.06 - credited)))
    engine_rate = ref["Lapse rate, annual"]
    actual = proj["Lapse rate, annual"]
    print(f"Policy {book['Policy']['B3'].value}, first month: engine credited {credited}, base lapse {base}")
    print(f"Competitor rate: expected 0.06, workbook {proj['Lapse market rate']}; annual lapse: expected {want}, engine {engine_rate}, workbook {actual}")
    print(f"Month-one surrender payments: engine {ref['Surrender payments, partial withdrawals and maturity payments']}, workbook {proj['Surrender payments']}")
    assert abs(engine_rate - want) < 1e-10, (engine_rate, want)
    assert abs(actual - want) < 1e-10, (actual, want)
`
