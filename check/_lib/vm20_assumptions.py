"""Independent VM-20 assumption arithmetic from raw table and holding inputs.

VM-20 2026, sections 9.C.6, 9.C.7 and 9.F.1-9.F.3. The caller supplies
table cells and asset attributes; no engine result is an input here.
"""

from __future__ import annotations

import csv
import math
from pathlib import Path


def finite(value: float) -> float:
    value = float(value)
    if not math.isfinite(value):
        raise ValueError(f"nonfinite assumption: {value}")
    return value


def rows(path: str | Path) -> list[dict[str, str]]:
    with open(path, newline="", encoding="utf-8-sig") as source:
        return list(csv.DictReader(line for line in source if not line.startswith("#")))


def grading_limits(a: int, b: int, c: int, claims_duration: int,
                   issue_age: int, company_to: int | None = None,
                   grade_to: int | None = None) -> tuple[int, int, int, int, int]:
    """Return S, M, Z, E, G (9.C.7.b.iii-iv)."""
    s = min(a, claims_duration)
    m = max(0, min(s + b, 100 - issue_age))
    z = max(0, min(s + c, 100 - issue_age))
    e = m if company_to is None else min(company_to, m)
    g = z if grade_to is None else min(grade_to, z)
    return s, m, z, e, max(g, e)


def grading_weight(policy_year: int, credibility: float, grading: tuple[int, int, int],
                   claims_duration: int, issue_age: int, company_to: int | None = None,
                   grade_to: int | None = None) -> float:
    """Company share (9.C.7), with under-20% credibility industry-only."""
    if policy_year < 1:
        raise ValueError("policy year must be positive")
    credibility = finite(credibility)
    if not 0 <= credibility <= 1:
        raise ValueError("credibility outside [0, 1]")
    if math.floor(credibility * 100 + .5) < 20:
        return 0.0
    _, _, _, e, g = grading_limits(*grading, claims_duration, issue_age, company_to, grade_to)
    if policy_year <= e:
        return 1.0
    if policy_year > g:
        return 0.0
    return finite((g + 1 - policy_year) / (g + 1 - e))


def band(rows_: list[dict[str, str]], age: int, credibility_percent: int | None = None) -> float:
    """Read a margin band at attained age and rounded credibility percent."""
    eligible = [r for r in rows_ if int(r["attained_age"]) <= age and
                (credibility_percent is None or int(r["credibility"]) <= credibility_percent)]
    if not eligible:
        eligible = rows_
    r = max(eligible, key=lambda x: (int(x["attained_age"]), int(x.get("credibility", 0))))
    return finite(r["margin"])


def blend(company_q: float, industry_q: float, weight: float,
          company_margin: float = 0, industry_margin: float = 0,
          company_improvement: float = 1, industry_improvement: float = 1) -> float:
    """Improve each source from its own date, margin, cap, then blend."""
    w = finite(weight)
    if not 0 <= w <= 1:
        raise ValueError("company weight outside [0, 1]")
    c = min(1.0, max(0.0, finite(company_q) * finite(company_improvement) * (1 + finite(company_margin))))
    i = min(1.0, max(0.0, finite(industry_q) * finite(industry_improvement) * (1 + finite(industry_margin))))
    return finite(w * c + (1 - w) * i)


def annual_improvement(rate: float, start_year: int, end_year: int) -> float:
    return finite((1 - finite(rate)) ** (end_year - start_year))


def nearest_wal(table: dict[float, float], wal: float) -> float:
    if not table:
        raise ValueError("empty WAL table")
    at = min(finite(wal), 30.0)
    key = min(table, key=lambda x: (abs(x - at), -x))
    return finite(table[key])


def default_components(a: float, f: float, h: float, maximum_net_spread: float = 0,
                       year: int = 1, starting_asset: bool = True) -> tuple[float, float, float]:
    """Return annual baseline, spread related, and maximum net spread costs."""
    a, f, h = finite(a), finite(f), finite(h)
    s = min(max(.25 * (f - h), -a), 2 * a)
    grade = max(4 - year, 0) / 3
    m = finite(maximum_net_spread) if starting_asset else 0.0
    return a, s * grade, m * grade


def maximum_net_spread(assets: list[tuple[float, float, float, float, float, float]],
                       threshold: tuple[float, float, float]) -> float:
    """Assets: statement value, WAL, OAS, A, S, expense; threshold: F,A,S."""
    weights = [finite(v) * min(3, finite(w)) for v, w, *_ in assets]
    if not weights or sum(weights) <= 0:
        return 0.0
    net = sum(weight * (finite(oas) - finite(a) - finite(s) - finite(expense))
              for weight, (_, _, oas, a, s, expense) in zip(weights, assets)) / sum(weights)
    f9, a9, s9 = map(finite, threshold)
    return finite(max(0.0, net - (f9 - a9 - s9 - .001)))
