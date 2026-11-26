"""Diagnostic raw-input attempt for the 11 FIA GLWB records.

Run manually: python3 check/_lib/glwb_raw.py ROOT MODEL BASE_OUTPUT

This imports the independent FIA cash-flow projection and removes only the
GLWB rider to calculate a raw no-rider counterfactual. The differences below
identify the rider-dependent account and exit path that a prospective GLWB
reserve must rebuild. They are NOT expected GLWB values and do not gate the
engine. In particular, independent_glwb.py currently reads engine pool AV,
premium, q and lapse state, so its rider amounts cannot close a raw reserve.
"""

import copy
import csv
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(__file__)))
from independent_fia import load_yaml, project  # reuses the actual raw FIA arithmetic


def attempt(root, model, output):
    records = 0
    for basis_name, output_line in (("fia_glwb", "glwb/fia_glwb"),
                                    ("fia_glwb_income", "glwb_income/fia_glwb_income")):
        doc = load_yaml(os.path.join(model, basis_name + ".yaml"))
        no_rider = copy.deepcopy(doc)
        no_rider["fixed_indexed_annuity"]["contract"].pop("glwb")
        for point in csv.DictReader(open(os.path.join(model, "modelpoints_" + basis_name + ".csv"))):
            _, path, _ = project(no_rider, point)
            observed_path = os.path.join(output, output_line, point["id"] + "_cashflows.csv")
            with open(observed_path) as f:
                observed = next(csv.DictReader(f))
            no_rider_av = path[0]["account_value_eom"]
            rider_av = float(observed["account_value_eom"])
            print(f"{point['id']}: raw no-rider AV month 1 {no_rider_av:.2f}; GLWB observed AV {rider_av:.2f}; "
                  f"unresolved rider-path difference {rider_av - no_rider_av:+.2f}")
            records += 1
    assert records == 11, f"expected all 11 GLWB records, got {records}"
    print("BLOCKED: 11 raw GLWB prospective reserves; two-pool rider account paths remain to be derived from raw inputs")


if __name__ == "__main__":
    if len(sys.argv) != 4:
        sys.exit("usage: python3 check/_lib/glwb_raw.py ROOT MODEL BASE_OUTPUT")
    attempt(*sys.argv[1:])
