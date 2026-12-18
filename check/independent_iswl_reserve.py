"""Independent check of interest-sensitive whole life's legacy formula reserve (UC2a).

Runs the engine on the fixture line testdata/us_stat/fixture_iswl.yaml (us_iswl, method us_stat)
and recomputes, for every record on a legacy band (a method other than vm20_npr), the reserve at
the valuation date and at every projected month-end from Model 585's §5A and §5B for fixed premium
universal life (check/_lib/iswl_reserve.py, written from the formulas: r = 1, the scheduled
premium as the guaranteed maturity premium, the guaranteed maturity fund rolled from issue on the
contract's guarantees, the annuities and the CRVM allowance over the premium-paying period, §5B
year by year, the increased sum assured in (A) at its paid-up value), on the band's table and rate
read from the shipped basis, the contract read from the shipped assumptions, the guaranteed cost
of insurance and valuation tables read from their CSVs. The anniversaries on each side of a
month-end are interpolated on its fund and increased sum assured. The engine supplies the
projected fund, increased sum assured and policy counts (the ISWL projection itself is checked by
check/independent_iswl.py) and the values compared. The records on the VM-20 band are checked by
check/independent_vm20_npr.py.

Gates: FAIL and exit 1 when any reserve differs by more than 1e-6 per 1,000 of face, when no
record is recomputed, or when the policy summary's method label lacks the unvetted note.

These calculations have not been vetted. Do not rely on them for valuation reporting.
Usage: python3 check/independent_iswl_reserve.py ROOT [MODEL]
"""
import datetime as dt
import os
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.scratch import mkdtemp  # noqa: E402
from _lib.model import engine as engine_cmd, paths as model_paths, statutory_basis  # noqa: E402
from _lib import vm20_raw  # noqa: E402
from _lib import iswl_raw  # noqa: E402
from _lib import iswl_reserve  # noqa: E402

root, MODEL = model_paths()
TOL = 1e-6  # per 1,000 of face
PROJECTION = os.path.join(MODEL, "us_stat", "fixture_iswl.yaml")


def rel(base, p):
    return p if os.path.isabs(p) else os.path.normpath(os.path.join(os.path.dirname(base), p))


def band_for(bands, rec):
    issue = dt.date.fromisoformat(rec["issue_date"])
    return next(b for b in bands if dt.date.fromisoformat(str(b["issued_from"])) <= issue
                <= dt.date.fromisoformat(str(b["issued_to"])))


def contract_of(assumptions_path, scenarios):
    """The ISWL contract terms, the guaranteed cost of insurance table and the increased sum
    assured's cash value rates from the shipped assumptions, on the projection's scenarios
    ((layout, run), its scenarios: block)."""
    c = iswl_raw.basis(assumptions_path, os.path.dirname(assumptions_path), scenarios)
    block = iswl_raw.load(assumptions_path)["interest_sensitive_whole_life"]
    coi = iswl_reserve.select_table(rel(assumptions_path, block["coi"]["table"]))
    cv = block.get("pua_cash_value_rate") or block["pua_purchase_rate"]
    return c, coi, iswl_reserve.age_rates(rel(assumptions_path, cv["table"]))


def run_engine(proj, line):
    external = os.environ.get("AUDIT2_OUTPUT_ROOT")
    if external:
        return os.path.join(external, line)
    tmp = mkdtemp()
    cmd = engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "-projection", proj, "-lines", line,
                             "-out", tmp, "-detail", "all", "-seriatim", "-nonforfeiture", "none",
                             "-financials", "none"])
    run = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if run.returncode:
        raise RuntimeError(f"engine run failed for {line}: {run.stderr[-1000:]}")
    return os.path.join(tmp, line)


def per_1000(got, want, face):
    return abs(got - want) * 1000 / face


def main():
    if not os.path.exists(PROJECTION):
        print("no interest-sensitive whole life fixture line")
        return 0
    proj = vm20_raw.load_yaml(PROJECTION)
    worst, records, comparisons, fail = 0.0, 0, 0, False
    for line in proj["lines_of_business"]:
        if line["product"] != "iswl":
            continue
        basis_path = statutory_basis(PROJECTION, line)
        bands = vm20_raw.load_yaml(basis_path)["products"]["iswl"]["bands"]
        contract, coi, cv = contract_of(rel(PROJECTION, line["assumptions"]),
                                        (rel(PROJECTION, proj["scenarios"]["interest"]), int(proj["scenarios"]["run"])))
        out = run_engine(PROJECTION, line["name"])
        summary = {r["id"]: r for r in vm20_raw.read_csv(os.path.join(out, "policy_summary.csv"))}
        for rec in vm20_raw.read_csv(rel(PROJECTION, line["inforce"])):
            band = band_for(bands, rec)
            opts = band["options"]
            if opts["method"] == "vm20_npr":
                continue
            if set(opts) - {"method", "table_age_basis", "policy_age_basis"} or opts["table_age_basis"] != opts["policy_age_basis"]:
                raise ValueError(f"{rec['id']}: band options this check does not recompute: {opts}")
            table = vm20_raw.mortality_table(rel(basis_path, band["mortality"]))
            block = table[(rec["sex"], "", "")]
            i = float(band["valuation_rate"]["fixed"])
            pol = iswl_reserve.policy_for(rec, block, vm20_raw.q_at, i, 1.0, contract, coi,
                                          crvm=opts["method"] == "crvm")
            face, x = float(rec["face"]), int(rec["issue_age"])
            s = summary[rec["id"]]
            label = s["reserve_method"]
            if "Model 585 fixed premium" not in label or "unvetted" not in label:
                print(f"FAIL {rec['id']}: reserve_method {label!r}")
                fail = True
            dur = int(s["duration_months_at_start"])
            count = float(rec["policy_count"])
            fund0, inc0 = float(rec["account_value"]), float(rec["increased_face"] or 0)
            want = count * pol.month_end(dur, fund0, inc0)
            worst = max(worst, per_1000(float(s["opening_reserve"]), want, face))
            comparisons += 1
            rows = vm20_raw.read_csv(os.path.join(out, rec["id"] + "_cashflows.csv"))
            for t, r in enumerate(rows):
                lives = float(r["inforce_bom"])
                stay = lives - float(r["deaths"]) - float(r["lapses"])
                want = 0.0
                if stay > 0:
                    fund = float(r["fund_eom"]) / stay
                    inc = float(r["increased_face_bom"]) / lives + float(r["pua_purchased"]) / stay
                    want = stay * pol.month_end(dur + t + 1, fund, inc)
                worst = max(worst, per_1000(float(r["reserve_eom"]), want, face))
                comparisons += 1
            records += 1
            if os.environ.get("CHECK_VERBOSE") == "1":
                print(f"  {rec['id']}: pay {pol.m}, allowance {pol.E:.6f}, vnp {pol.vnp:.6f}, worst {worst:.3e}")
    print(f"fixture_iswl.yaml: {records} legacy records, {comparisons} comparisons, worst {worst:.2e} per 1,000")
    if records == 0:
        print("FAIL: no interest-sensitive whole life legacy records recomputed")
        fail = True
    if not worst <= TOL:
        print(f"FAIL: difference {worst:.2e} above {TOL:g} per 1,000")
        fail = True
    return 1 if fail else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (AssertionError, FileNotFoundError, KeyError, ValueError, RuntimeError,
            OverflowError, ZeroDivisionError, StopIteration) as exc:
        print(f"FAIL interest-sensitive whole life reserve: {exc}")
        sys.exit(1)
