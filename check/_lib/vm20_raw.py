"""VM-20 NPR raw fixture readers and rate functions (2026 VM-20 3.B, 3.C).

This API takes paths to shipped input files; no engine output is read here.
S3 may import ``read_csv``, ``load_yaml``, ``mortality_table``, ``q_at`` and
``valuation_rate`` independently of S2's comparison script.
"""
import csv
from .tables import decrement_dicts
import datetime as dt
import math
from pathlib import Path

import yaml


def read_csv(path):
    with open(path, newline="") as handle:
        reader = csv.DictReader(row for row in handle if not row.startswith("#"))
        fields = reader.fieldnames
        if not fields or len(fields) != len(set(fields)):
            raise ValueError(f"missing or duplicate CSV header: {path}")
        rows = list(reader)
    if not rows or any(None in row or None in row.values() for row in rows):
        raise ValueError(f"empty or malformed CSV: {path}")
    return rows


def load_yaml(path):
    path = Path(path)
    document = yaml.safe_load(path.read_text()) or {}
    if "extends" not in document:
        return document
    parent = load_yaml(path.parent / document.pop("extends"))
    def merged(a, b):
        out = dict(a)
        for key, value in b.items():
            out[key] = merged(out[key], value) if isinstance(value, dict) and isinstance(out.get(key), dict) else value
        return out
    return merged(parent, document)


def mortality_table(path):
    """Return select/ultimate blocks keyed by sex, smoking, underwriting."""
    rows = decrement_dicts(path)
    fields = list(rows[0])
    keys = [field for field in fields if field in ("sex", "smoker", "uw_class")]
    durations = [field for field in fields if field.startswith("dur")]
    if not durations or "issue_age" not in fields or "ultimate" not in fields:
        raise ValueError(f"unsupported mortality table: {path}")
    blocks = {}
    for row in rows:
        key = tuple(row.get(field, "").strip() for field in ("sex", "smoker", "uw_class"))
        select, ultimate, period = blocks.setdefault(key, ({}, {}, len(durations)))
        age = int(row["issue_age"])
        select[age] = [float(row[field]) for field in durations]
        ultimate[age + period] = float(row["ultimate"])
        if not all(math.isfinite(x) and 0 <= x <= 1 for x in select[age] + [ultimate[age + period]]):
            raise ValueError(f"invalid mortality rate: {path} age {age}")
    return blocks


def q_at(block, issue_age, policy_year):
    select, ultimate, period = block
    if policy_year <= period and issue_age in select:
        return select[issue_age][policy_year - 1]
    return ultimate.get(issue_age + policy_year - 1, 1.0)


def valuation_rate(spec, rate_tables, basis_path, issue_year, guarantee_years,
                   calendar=False):
    """VM-20 3.C.2 issue calendar rate or reserve rate, decimal per year."""
    if "fixed" in spec:
        result = float(spec["fixed"])
        if not math.isfinite(result):
            raise ValueError("nonfinite fixed valuation rate")
        return result
    if spec.get("formula") not in ("vm20_npr", "life_svl"):
        raise ValueError(f"unsupported valuation rate: {spec}")
    table = Path(rate_tables.get(spec["series"], spec["series"]))
    if not table.is_absolute():
        table = Path(basis_path).parent / table
    averages = {int(row["year"]): min(float(row["moodys_12m"]), float(row["moodys_36m"]))
                for row in read_csv(table)}
    band = "le10" if guarantee_years <= 10 else "10to20" if guarantee_years <= 20 else "gt20"
    weight = {"le10": .50, "10to20": .45, "gt20": .35}[band]
    rate = float(spec["seed"][band])
    def quarter(value, tie_up):
        units = value / .0025
        return math.floor(units + .5 + (1e-10 if tie_up else -1e-10)) * .0025
    for year in range(int(spec["seed"]["year"]) + 1, issue_year + 1):
        reference = averages[year - 1]
        candidate = quarter(.03 + weight * (min(reference, .09) - .03)
                            + weight / 2 * max(reference - .09, 0), False)
        if abs(candidate - rate) >= .005 - 1e-12:
            rate = candidate
    if calendar or spec["formula"] == "life_svl":
        return rate
    return quarter(min(rate + .015, 1.25 * rate), True)


def traditional_counts(record, assumptions, table_path, months, valuation_date,
                       final_policy_month):
    """Independent monthly lives, before and after each month, from source rates.

    This is the ordinary traditional life projection for the shipped VM-20
    fixtures, which have no paid-up election or rider. In-force is projected
    from the raw count, not taken from the reserve output.
    """
    table = decrement_dicts(table_path)
    by_age = {int(row["issue_age"]): row for row in table if row["sex"] == record["sex"]}
    duration_fields = [name for name in table[0] if name.startswith("dur")]
    ultimate = {age + len(duration_fields): float(row["ultimate"])
                for age, row in by_age.items()}
    issue = dt.date.fromisoformat(record["issue_date"])
    start = valuation_date.replace(day=1) + dt.timedelta(days=32)
    duration = (start.year - issue.year) * 12 + start.month - issue.month
    mort = assumptions["mortality"]
    def rule(value):
        if not isinstance(value, list) or not value or not isinstance(value[0], dict):
            return value
        for item in value:
            def matches(key):
                expected = item[key]
                if key == "issue_age":
                    return int(expected[0]) <= int(record[key]) <= int(expected[1])
                observed = ({"M": "male", "F": "female"}[record["sex"]] if key == "sex"
                            else record["plan_code"] if key == "plan" else record[key])
                choices = expected if isinstance(expected, list) else [expected]
                return any(str(observed).lower() == str(choice).lower() for choice in choices)
            if all(matches(key) for key in item if key != "value"):
                return item["value"]
        raise ValueError(f"no assumption rule for {record['id']}")
    scalar = float(rule(mort["scalar"]))
    improvement = mort["improvement"]
    lapse = rule(assumptions["lapse"]["rates_by_policy_year"])
    n = float(record["policy_count"])
    result = []
    x = int(record["issue_age"])
    for t in range(months):
        k = duration + t
        if k >= final_policy_month:
            n = 0.0
        py = k // 12 + 1
        age = x + py - 1
        annual = float(by_age[x][f"dur{py}"]) if py <= len(duration_fields) else ultimate.get(age, 1.0)
        year = start.year + (start.month - 1 + t) // 12
        qa = min(1.0, annual * scalar * (1 - float(improvement["rate"])) **
                 max(0, year - int(improvement["base_year"])))
        qm = 1 - (1 - qa) ** (1 / 12)
        wa = float(lapse[min(py - 1, len(lapse) - 1)]) if lapse else 0.0
        wm = 1 - (1 - wa) ** (1 / 12)
        before = n
        n = (n - n * qm) * (1 - wm)
        if k + 1 >= final_policy_month or n < 1e-9:
            n = 0.0
        result.append((before, n))
    return duration, result
