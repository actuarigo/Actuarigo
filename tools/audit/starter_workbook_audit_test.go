package audit_test

func init() {
	starterWorkbookProbes = append(starterWorkbookProbes, workbookProbe{"CertainContractsAtHorizon", spiaCertainProbe})
}

// S0000501 begins with one contract and 78 guaranteed installments. During
// the next 12 months none can expire or end on death, so the contract count
// must remain 1. The published engine detail also gives that roll-forward.
const spiaCertainProbe = `
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

import openpyxl

root = Path.cwd()
sys.path.insert(0, str(root / "tools/audit"))
from check_workbook import Recalc, find_soffice, select

engine = Path(sys.argv[1]).resolve()
with tempfile.TemporaryDirectory(prefix="spia_certain_count_") as td:
    p = Path(td)
    starter = p / "examples/starter"
    shutil.copytree(root / "examples/starter/model", starter / "model")
    (p / "tables").symlink_to(root / "tables", target_is_directory=True)
    cfg = starter / "model/config/projections/all_blocks.projection.yaml"  # the projection's own dates
    text, n = re.subn(r"(?m)^horizon_years: 60$", "horizon_years: 1", cfg.read_text())
    assert n == 1
    cfg.write_text(text)
    src = p / "bm_spia.xlsx"
    subprocess.run(["python3", "tools/audit/build_workbook.py", str(p), "bm_spia", str(src),
                    "--engine", str(engine)], check=True)
    orig = openpyxl.load_workbook(src)
    rec = next(r for r in orig["Inforce"].iter_rows(min_row=2, values_only=True)
               if r[0] == "S0000501")
    m = re.search(r"(\d+) certain payments left", str(rec[9]))
    assert int(m[1]) == 78 and rec[5] == 1
    selected = p / "selected.xlsx"
    select(src, rec[0], selected)
    fn = Recalc(find_soffice(), str(p / "calc"))(str(selected), str(p / "out"))
    book = openpyxl.load_workbook(fn, data_only=True)
    actual = next(r[1] for r in book["Policy"].values if r[0] == "Policies in force after 12 months")
    for r in book["Reference"].iter_rows(min_row=2, values_only=True):
        if r[:2] == (rec[0], 12):
            _, _, alive, certain, q, deaths, expiry, ended, *_ = r
            break
    engine_count = alive + certain - expiry - ended
    print(f"Policy {rec[0]}, {m[1]} guaranteed installments remaining at opening, opening count {rec[5]}")
    print(f"Engine month 12: {alive} alive and {certain} certain at opening, {deaths} deaths, {ended} ended on death, {expiry} expiries")
    print(f"After one year: expected {rec[5]}, engine roll-forward {engine_count}, workbook {actual}, check {book['Check']['B4'].value!r}")
    assert abs(engine_count - rec[5]) < 1e-9
    assert abs(actual - rec[5]) < 1e-9
`
