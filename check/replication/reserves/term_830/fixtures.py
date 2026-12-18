"""Build Model 830 fixtures from starter contracts and documented input formats."""
import csv
import json
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[3]
CONFIG = ROOT / "examples/starter/model/config"
MORT = ROOT / "tables/USA_Mortality"
CLOSE = "2025-12-31"
MODES = {"annual": 1, "semiannual": 2, "quarterly": 4, "monthly": 12}
RATE_BANDS = ["le10", "10to20", "gt20"]


def rows(path):
    with path.open(encoding="utf-8-sig", newline="") as f:
        return list(csv.DictReader(line for line in f if not line.startswith("#")))


def write_csv(path, records):
    with path.open("w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(records[0]))
        w.writeheader()
        w.writerows(records)


def fixtures():
    source = rows(CONFIG / "inforce/us_term.csv")
    source_ids = {r["id"]: r for r in source[:3]}
    assert min(r["issue_date"] for r in source) >= "2020-01-01"
    typical = source_ids["T0000000"] | {"id": "T830-TYP", "issue_date": "2019-02-01", "cohort": "2019"}
    featured = source_ids["T0000002"] | {
        "id": "T830-FTR", "issue_date": "2016-11-01", "cohort": "2016",
        "premium_mode": "quarterly", "modal_premium": "41.25", "uw_class": "standard",
    }
    groups = {"typical": [typical], "featured": [featured], "cohort": []}
    years = [2000, 2003, 2004, 2006, 2009, 2011, 2013, 2015, 2016, 2017, 2018, 2019,
             2001, 2005, 2008, 2010, 2012, 2014, 2016, 2017, 2018, 2019, 2019, 2019, 2018]
    for n, year in enumerate(years, 1):
        size = 90000 + 5000 * n
        age = 25 + ((7 * n) % 41)
        term = next(t for t in [10, 15, 20, 25, 30] if t >= 2026 - year + (n % 6))
        if year == 2009:
            term = 25
        if n == 24:
            # Modal term-to-age rather than a fixed period.
            term = 18
        if n == 25:
            term = 20
        sex = ("F", "M")[n % 2]
        smoker = "smoker" if n % 4 in (1, 2) else "nonsmoker"
        risk = (["standard", "preferred"] if smoker == "smoker" else
                ["standard", "preferred", "super_preferred"])[n // 2 % (2 if smoker == "smoker" else 3)]
        mode = tuple(MODES)[(n - 1) % len(MODES)]
        art = n in (9, 10, 19) and (age + term >= 50)
        issue_date = f"{year}-{(3 * n) % 12 + 1:02d}-01"
        pay_years = term - 3 if n in (7, 13, 23) else term
        modal = (105 + 4 * n + size * (age - 20) / (1850 if smoker == "smoker" else 3000)) / MODES[mode]
        if n in (2, 9, 11, 16, 21, 25):
            modal *= 0.38
        groups["cohort"].append(typical | {
            "id": f"T830-{n:02d}", "plan_code": "T10P" if art else ("T65" if n == 24 else f"T{term}"),
            "sex": sex, "issue_age": str(age), "issue_date": issue_date, "cohort": str(year),
            "face": str(size), "premium_mode": mode, "pay_years": str(pay_years), "modal_premium": f"{modal:.2f}",
            "coverage_years": "" if n == 24 else str(term), "coverage_to_age": str(age + term) if n == 24 else "",
            "plt_to_age": "95" if art else "", "smoker": smoker, "uw_class": risk,
            "graded": "Y" if n in (17, 25) else "N", "graded_pcts": "0.4|0.75|1.0" if n in (17, 25) else "",
        })
    return groups


def rate_entries():
    starter = {(int(r["issue_year"]), r["duration_band"]): float(r["rate"])
               for r in rows(CONFIG / "reserves/table_a_valuation_rates.csv")}
    rates = {}
    # A-820 ¶¶7–9 and US statutory §4 "Rate" and "Rounding": fixture-only
    # synthetic June reference values for cells absent from starter Table A.
    prior = [0.055, 0.0525, 0.0475]
    for year in range(2000, 2020):
        reference = 0.082 - 0.0018 * (year - 2000)
        for idx, (band, weight) in enumerate(zip(RATE_BANDS, (0.50, 0.45, 0.35))):
            raw = 0.03 + weight * (min(reference, 0.09) - 0.03) + weight / 2 * max(0, reference - 0.09)
            rounded = int(raw / 0.0025 + 0.5) * 0.0025
            prior[idx] = starter.get((year, band), rounded if abs(rounded - prior[idx]) >= 0.005 - 1e-12 else prior[idx])
            rates[year, band] = (round(prior[idx], 4), "starter Table A" if (year, band) in starter else "synthetic A-820 example")
    return rates


def basis(year, group):
    return {
        "table": "1980_cso_anb" if year < 2004 else "2001_cso_anb" if year < 2017 else "2017_cso_loaded_anb",
        "timing": "mean" if group == "featured" else "terminal_interpolated_plus_unearned",
        "segment_adjustment": 0.01 if group == "featured" else 0.0,
        "deficiency": group != "typical",
    }


def renewal_scale():
    config = (CONFIG / "assumptions/term.yaml").read_text()
    m = re.search(r"guaranteed_art_premium_per_1000: \{start_age: (\d+), rates: \[(.*?)\]\}", config)
    return (int(m[1]), [float(s) for s in m[2].split(",")],
            float(re.search(r"guaranteed_art_policy_fee_annual: (\d+(?:\.\d+)?)", config)[1]))


def materialize(directory, groups):
    """Export the matching basis, including the unusual cash schedule."""
    directory.mkdir(parents=True, exist_ok=True)
    rates = rate_entries()
    rate_file = directory / "table_a.csv"
    write_csv(rate_file, [dict(issue_year=y, duration_band=b, rate=v[0]) for (y, b), v in rates.items()])
    model = [
        "format_version: 2", f"valuation_date: {CLOSE}", "horizon_years: 60", "time_step: monthly",
        "cash_flow_timing: 0.5", "lines_of_business:",
    ]
    for group, records in groups.items():
        write_csv(directory / f"{group}_inforce.csv", records)
        config = ["label: {valuation_basis: 'US statutory, legacy formulaic', regulatory_regime: 'US statutory (NAIC), unvetted'}",
                  f"rate_tables: {{table_a: {rate_file.name}}}",
                  "products:", "  term:", "    bands:"]
        for year in sorted({int(r["cohort"]) for r in records}):
            b = basis(year, group)
            opts = {"method": "crvm", "policy_age_basis": "anb", "table_age_basis": "anb",
                    "cash_value_floor": "true"}
            if b["deficiency"]:
                opts["deficiency"] = "svl"
            if b["timing"] == "mean":
                opts["timing"] = "mean"
                opts["deferred_premium_asset"] = "true"
            if b["segment_adjustment"]:
                opts["segment_mortality_adjustment"] = b["segment_adjustment"]
            opt_text = ", ".join(f"{k}: {v}" for k, v in opts.items())
            config += [
                f"      - name: '{group}-{year}'",
                f"        issued_from: {year}-01-01", f"        issued_to: {year}-12-31",
                f"        mortality: {MORT / (b['table'] + '.csv')}",
                "        valuation_rate: {table: table_a}", "        nonforfeiture_rate: {formula: life_nf_125, floor: none, tie: half_up}",
                "        options: {" + opt_text + "}",
            ]
        (directory / f"{group}_basis.yaml").write_text("\n".join(config) + "\n")
        assumptions = CONFIG / "assumptions/term.yaml"
        sublines = [(group, records, assumptions)]
        if group == "cohort":
            cash = records[-1]
            assert cash["id"] == "T830-25"
            cash_basis = directory / "cohort_assumptions.yaml"
            schedule = [0.0] * 8 + [5500 / float(cash["face"])] * 3 + [0.0] * 9
            cash_basis.write_text(
                f"format_version: 2\nextends: {assumptions}\ncash_values:\n"
                f"  pct_of_face: {{by_policy_year: {schedule}, interpolate: true}}\n"
            )
            sublines = [(group, records[:-1], assumptions), ("cohort_cash", [cash], cash_basis)]
        for label, points, assumptions_file in sublines:
            write_csv(directory / f"{label}_inforce.csv", points)
            model.extend([
                f"  - name: term_830_{label}", "    product: term",
                f"    inforce: {label}_inforce.csv", f"    inforce_layout: {CONFIG / 'inforce/term_layout.yaml'}",
                f"    assumptions: {assumptions_file}", f"    reserve_method: us_stat", f"    statutory_basis: {group}_basis.yaml",
            ])
    (directory / "projection.yaml").write_text("\n".join(model) + "\n")


def write_manifest(groups):
    result = {"valuation_date": CLOSE,
              "starter_templates": {"T830-TYP": "T0000000", "T830-FTR": "T0000002"},
              "feature_exercises": {"T830-25": {"cash_values_at_anniversaries": {"9": 5500, "10": 5500, "11": 5500},
                                                "builder_only_cash_schedule": False}},
              "policies": {group: [record | basis(int(record["cohort"]), group) for record in records]
                           for group, records in groups.items()}}
    (HERE / "fixtures.json").write_text(json.dumps(result, indent=2) + "\n")
