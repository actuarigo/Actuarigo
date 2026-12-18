"""Checks one audit workbook: every sample record agrees with the engine.

Usage: python3 check_workbook.py WORKBOOK.xlsx [--soffice PATH] [--keep DIR] [--samples N] [--recalculated DIR]

For each record on the Inforce sheet: writes a copy of the workbook with that record selected (the
yellow cell on the Policy sheet), recalculates it with LibreOffice (headless, in a profile of its own
that recalculates every formula on load), and reads the Check sheet. It fails when:

- a sheet the workbooks share is missing, or the Check sheet compares no column;
- a compared column has no reference column of the same label, or its header row is incomplete;
- a column the line's workbook must compare (REQUIRED, by the file's name, the line's) is missing;
- any cell of any sheet holds a formula error (#VALUE!, #REF!, #NAME?, #DIV/0!, #N/A, #NUM!, Err:...);
- the result cell does not say the workbook matches the engine;
- a compared column's largest difference is above the tolerance on the Check sheet.

Prints one line a record and the largest difference over all records for each column; exits 1 on any
failure. LibreOffice is found as soffice (or libreoffice) on the path, or the macOS application.

--samples N checks only the first N records (the planted-error test). --recalculated DIR writes the
workbook as built (its first record selected), recalculated so it opens with its values showing, into DIR.
"""
import argparse
import os
import shutil
import subprocess
import sys
import tempfile

import openpyxl

SHEETS = ["Read me", "Policy", "Projection", "Check", "Inforce", "Assumptions", "Reference"]
ERRORS = ("#VALUE!", "#REF!", "#NAME?", "#DIV/0!", "#N/A", "#NUM!", "#NULL!", "Err:")
MATCH = "Matches the engine"
RESERVE = "Reserve at month-end: present value of later cash flows"
COMMON = ["Policies in force at the start", "Deaths", "Net cash flow", "Present value of the net cash flow", RESERVE]
_DA = ["Surrenders", "Credited rate", "Death benefits", "Surrender payments, partial withdrawals and maturity payments",
       "Account value in force at month-end", "Cash value in force at month-end", "Maturity payments"]
REQUIRED = {
    "us_fda": _DA, "bm_myga": _DA,
    "us_preneed": ["Premiums", "Death benefits", "Face per policy", "Death rate, annual"],
    "us_wl": ["Premiums", "Death benefits", "Lapses", "Surrender payments", "Cash value in force at month-end"],
    "us_term": ["Premiums", "Death benefits", "Expiries", "Shock lapses", "Premium jump ratio", "Mortality deterioration factor"],
    "bm_spia": ["Annuity payments", "Certain group at the start", "Certain group ending"],
    "us_ulsg": ["Gross premiums", "Death benefits", "Surrender payments", "Maturity payments", "Closing policy count",
                "Opening account value", "Closing account value", "Closing cash value", "COI charges",
                "Specified-premium test passes", "Total waived deductions", "Forced lapses"],
    "bm_fia": ["Policies in force at month-end", "Death benefits", "Full surrender payments", "Maturity payments",
               "Account value in force at the start", "Account value in force at month-end", "Cash value in force at month-end",
               "Indexed credit for survivors and maturities", "Option budget", "Hedge cost", "Hedge payoff"],
}
# the payout annuity's in-force count is of living annuitants
REQUIRED_COMMON = {
    "bm_spia": [c for c in COMMON if c != "Policies in force at the start"] + ["Annuitants alive at the start"],
    "bm_fia": [c for c in COMMON if c != RESERVE],
}
# Forced recalculation can give incorrect prior-row links in long roll-forwards
# when Calc vectorizes formula groups. Use the sequential evaluator in this private profile.
PROFILE = """<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Calc/Formula/Load"><prop oor:name="OOXMLRecalcMode" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Formula/Load"><prop oor:name="ODFRecalcMode" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Formula/Calculation"><prop oor:name="UseThreadedCalculationForFormulaGroups" oor:op="fuse"><value>false</value></prop></item>
</oor:items>
"""


def find_soffice(given=None):
    for c in ([given] if given else []) + ["soffice", "libreoffice", "/Applications/LibreOffice.app/Contents/MacOS/soffice"]:
        p = shutil.which(c) if c and not os.path.isabs(c) else c
        if p and os.path.exists(p):
            return p
    return None


class Recalc:
    """LibreOffice in a profile of its own that recalculates every formula when it opens a file."""

    def __init__(self, soffice, work):
        self.soffice, self.work = soffice, work
        prof = os.path.join(work, "profile", "user")
        os.makedirs(prof, exist_ok=True)
        with open(os.path.join(prof, "registrymodifications.xcu"), "w") as f:
            f.write(PROFILE)
        self.profile = "file://" + os.path.join(work, "profile")

    def __call__(self, src, out_dir):
        """Writes src, recalculated, into out_dir under the same name and returns its path."""
        os.makedirs(out_dir, exist_ok=True)
        r = subprocess.run([self.soffice, f"-env:UserInstallation={self.profile}", "--headless", "--calc",
                            "--convert-to", "xlsx", "--outdir", out_dir, src], capture_output=True, text=True)
        out = os.path.join(out_dir, os.path.basename(src))
        if r.returncode != 0 or not os.path.exists(out):
            raise RuntimeError(f"LibreOffice could not recalculate {src}:\n{r.stdout}\n{r.stderr}")
        return out


def select(src, policy_id, dst):
    wb = openpyxl.load_workbook(src)
    wb["Policy"]["B3"].value = policy_id
    wb.save(dst)


def errors_in(wb):
    out = []
    for ws in wb.worksheets:
        for row in ws.iter_rows():
            for c in row:
                if isinstance(c.value, str) and c.value.startswith(ERRORS):
                    out.append(f"{ws.title}!{c.coordinate} {c.value}")
                    if len(out) >= 5:
                        return out
    return out


def structure(path):
    """The sample ids and the compared labels, with any structural failures."""
    wb = openpyxl.load_workbook(path, read_only=True)
    fails = [f"sheet {s} is missing" for s in SHEETS if s not in wb.sheetnames]
    if fails:
        return [], [], fails
    ids = [r[0] for r in wb["Inforce"].iter_rows(min_row=2, max_col=1, values_only=True) if r[0]]
    ids = ids[:next((k for k, v in enumerate(ids) if " " in str(v)), len(ids))]  # the note below the table is not an id
    check = [list(r) for r in wb["Check"].iter_rows(min_row=9, max_row=9, values_only=True)][0]
    ref = [list(r) for r in wb["Reference"].iter_rows(min_row=1, max_row=1, values_only=True)][0]
    labels = [v for v in check[1:] if v and v != "At the valuation date"]
    labels = labels[:labels.index(None)] if None in labels else labels
    if not labels:
        fails.append("the Check sheet compares no column")
    refl = [v for v in ref[2:] if v]
    for lab in labels:
        if lab not in refl:
            fails.append(f"compared column {lab!r} has no reference column")
    if labels != refl[:len(labels)]:
        fails.append("the Check sheet's columns are not the Reference sheet's, in order")
    if not ids:
        fails.append("the Inforce sheet has no sample record")
    stem = os.path.splitext(os.path.basename(path))[0]
    for lab in REQUIRED_COMMON.get(stem, COMMON) + REQUIRED.get(stem, []):
        if lab not in labels:
            fails.append(f"the Check sheet does not compare {lab!r}")
    return ids, labels, fails


def check(path, soffice, keep=None, samples=None):
    ids, labels, fails = structure(path)
    if fails:
        return fails, {}
    ids = ids[:samples] if samples else ids
    work = tempfile.mkdtemp(prefix="audit_check_")
    worst = {}
    try:
        recalc = Recalc(soffice, work)
        for i in ids:
            sel = os.path.join(work, "in", os.path.basename(path))
            os.makedirs(os.path.dirname(sel), exist_ok=True)
            select(path, i, sel)
            out = recalc(sel, os.path.join(work, "out"))
            if keep:
                os.makedirs(keep, exist_ok=True)
                shutil.copy(out, os.path.join(keep, f"{os.path.splitext(os.path.basename(path))[0]}_{i}.xlsx"))
            wb = openpyxl.load_workbook(out, data_only=True)
            errs = errors_in(wb)
            wc = wb["Check"]
            tol = wc["B3"].value
            result = wc["B4"].value
            diffs = {}
            for k, lab in enumerate(labels, start=2):
                v = wc.cell(row=6, column=k).value
                diffs[lab] = v
                if not isinstance(v, (int, float)) or v > tol:
                    fails.append(f"{i}: {lab}: largest difference {v} above the tolerance {tol}")
                if isinstance(v, (int, float)) and v > worst.get(lab, (-1,))[0]:
                    worst[lab] = (v, i)
            # the values at the valuation date, beside the monthly table
            hdr = [c.value for c in wc[9]]
            ob = hdr.index("At the valuation date") + 1
            for r in range(10, 20):
                lab, v = wc.cell(row=r, column=ob).value, wc.cell(row=r, column=ob + 1).value
                if not lab:
                    break
                lab = "At the valuation date: " + lab
                if not isinstance(v, (int, float)) or abs(v) > tol:
                    fails.append(f"{i}: {lab}: difference {v} above the tolerance {tol}")
                elif abs(v) > worst.get(lab, (-1,))[0]:
                    worst[lab] = (abs(v), i)
            for e in errs:
                fails.append(f"{i}: formula error at {e}")
            if result != MATCH:
                fails.append(f"{i}: the Check sheet says {result!r}")
            big = max(diffs.values(), key=lambda v: v if isinstance(v, (int, float)) else float("inf"), default=None)
            print(f"  {i}: {result}; largest difference {big}")
    finally:
        shutil.rmtree(work, ignore_errors=True)
    return fails, worst


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("workbook"); ap.add_argument("--soffice"); ap.add_argument("--keep")
    ap.add_argument("--samples", type=int); ap.add_argument("--recalculated")
    a = ap.parse_args()
    so = find_soffice(a.soffice)
    if not so:
        print("FAIL LibreOffice (soffice) not found"); sys.exit(1)
    if a.recalculated:
        work = tempfile.mkdtemp(prefix="audit_recalc_")
        try:
            Recalc(so, work)(os.path.abspath(a.workbook), os.path.abspath(a.recalculated))
        finally:
            shutil.rmtree(work, ignore_errors=True)
        return
    print(os.path.basename(a.workbook))
    fails, worst = check(a.workbook, so, a.keep, a.samples)
    for lab, (v, i) in worst.items():
        print(f"  largest {lab}: {v:.3g} ({i})")
    for f in fails:
        print("FAIL", os.path.basename(a.workbook), f)
    sys.exit(1 if fails else 0)


if __name__ == "__main__":
    main()
