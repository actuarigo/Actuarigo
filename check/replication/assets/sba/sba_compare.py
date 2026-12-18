#!/usr/bin/env python3
"""ACT-32 diagnostic, engine-assisted: compares the independent rebuild (sba_rebuild.py) with the
engine's solve, month by month, to trace any difference to its cause.

These calculations have not been vetted. Do not rely on them for valuation reporting.

The rebuild itself reads no engine output but the liability cash flows. This script is separate:
it reads the engine's bm_myga solve (bm_myga_engine.json, written by capture.sh) and
  1. projects the rebuild at the engine's own scale in each scenario and compares cash and
     market value + accrued + cash in every month (same scale: any gap is a modeling difference);
  2. reports, for the rebuild's exact root, what stops the scale going lower (the binding month);
  3. sizes the gap that the engine's stopping rule alone explains: the engine stops at the first
     scale whose terminal value is in [0, tolerance], the rebuild at the root.

Usage: python check/replication/assets/sba/sba_compare.py WORK/native/bm_myga_engine.json
Writes check/replication/assets/sba/sba_compare.csv.
"""

import csv
import json
import os
import sys

import numpy as np

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import sba_rebuild as rb  # noqa: E402


def main(path):
    eng = json.load(open(path))["Solve"]
    scenarios, _ = rb.build()
    rows = []
    for k, sc in scenarios.items():
        r = eng["Results"][k - 1]
        last = sc.last
        e_scale = r["OpeningPar"] / sc.par0
        cash, value = sc.project(e_scale)
        e_cash = np.array(r["Cash"])
        e_value = np.array(r["MarketValue"]) + np.array(r["AccruedInterest"]) + e_cash
        dc = cash[1:last + 1] - e_cash[:last]
        dv = value[1:last + 1] - e_value[:last]
        rel = np.abs(dv) / np.maximum(np.abs(e_value[:last]), 1.0)
        # Opening position at the engine's scale.
        e_open = r["OpeningMarketValue"] + r["OpeningAccruedInterest"] + r["OpeningCash"]
        mine_open = e_scale * sc.unscaled_position()
        # The rebuild's root and what binds just below it.
        root = sc.solve()
        below = root - 2e-11
        c_below, v_below = sc.project(below)
        worst = min(range(1, last + 1), key=lambda t: c_below[t])
        c_root, v_root = sc.project(root)
        # Sensitivity of the terminal value to the starting assets near the root.
        h = 1e-6
        _, v_up = sc.project(root + h)
        dterm_dstart = (v_up[last] - v_root[last]) / (h * sc.unscaled_position())
        e_term = e_value[last - 1]
        rows.append({
            "scenario": k,
            "engine_scale": f"{e_scale:.15f}",
            "opening_position_diff_at_engine_scale": f"{mine_open - e_open:.6f}",
            "max_abs_cash_diff_months_1_to_last": f"{np.abs(dc).max():.6f}",
            "max_abs_value_diff_months_1_to_last": f"{np.abs(dv).max():.6f}",
            "max_rel_value_diff_months_1_to_last": f"{rel.max():.3e}",
            "engine_terminal_value": f"{e_term:.4f}",
            "rebuilt_terminal_at_engine_scale": f"{value[last]:.4f}",
            "terminal_diff_at_engine_scale": f"{value[last] - e_term:.4f}",
            "rebuilt_root_required_start": f"{root * sc.unscaled_position():.2f}",
            "rebuilt_terminal_at_root": f"{v_root[last]:.4f}",
            "binding_month_below_root": worst,
            "cash_below_root_at_binding_month": f"{c_below[worst]:.6f}",
            "terminal_value_per_dollar_of_start": f"{dterm_dstart:.6f}",
            "start_gap_explained_by_stopping_rule": f"{(e_term - v_root[last]) / dterm_dstart:.2f}",
            "required_start_diff": f"{root * sc.unscaled_position() - eng['PerScenario'][k - 1]:.2f}",
        })
        print(rows[-1], flush=True)
    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "sba_compare.csv")
    with open(out, "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0]), lineterminator="\n")
        w.writeheader()
        w.writerows(rows)

    # Sizing the one ambiguous point that moves numbers: bought bonds valued at their purchase
    # spread, not the table's spread at their years left (asset classes §6).
    rb.HOLD_PURCHASE_SPREAD = True
    alt, _ = rb.build()
    rb.HOLD_PURCHASE_SPREAD = False
    with open(os.path.join(os.path.dirname(out), "sba_compare_variants.csv"), "w", newline="") as f:
        w = csv.writer(f, lineterminator="\n")
        w.writerow(["scenario", "rebuilt_required_start", "purchase_spread_reading", "difference"])
        base = {int(r["scenario"]): float(r["rebuilt_root_required_start"]) for r in rows}
        for k, sc in alt.items():
            v = sc.solve() * sc.unscaled_position()
            w.writerow([k, f"{base[k]:.2f}", f"{v:.2f}", f"{v - base[k]:.2f}"])


if __name__ == "__main__":
    main(sys.argv[1])
