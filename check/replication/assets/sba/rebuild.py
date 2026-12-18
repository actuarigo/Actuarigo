"""Independent partial replication for the starter bm_myga EBS close."""
import csv
import math
from collections import defaultdict
from datetime import date
from decimal import Decimal
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
CONFIG = HERE.parents[3] / "examples/starter/model/config"
SCENARIOS = range(1, 10)
LETTERS = "abcdefghi"
TENORS = (1, 3, 12, 60, 120, 360)


def config(path):
    return yaml.safe_load(path.read_text())


def csv_rows(path):
    with path.open(newline="") as source:
        return list(csv.DictReader(source))


def interpolate(term, points):
    # ebs.md §§2.2, 3.1: linear interpolation between tenors for spots and twists.
    if term <= points[0][0]:
        return points[0][1]
    for (a, low), (b, high) in zip(points, points[1:]):
        if term <= b:
            return low + (high - low) * (term - a) / (b - a)
    return points[-1][1]


def month_tenor(label):
    n = int(label[:-1])
    return n if label.endswith("m") else 12 * n


def month_offset(first, second):
    return 12 * (second.year - first.year) + second.month - first.month


def annual_effective(quoted, compounding):
    # ebs.md §2.2: convert the given compounding to annual effective after interpolation.
    if compounding == "annual":
        return quoted
    if compounding == "semiannual":
        return (1 + quoted / 2) ** 2 - 1
    if compounding == "continuous":
        return math.expm1(quoted)
    raise ValueError(compounding)


class Curve:
    """Any prescribed scenario spot at a positive integer months-to-term."""

    def __init__(self, base):
        self.compounding = base.get("compounding", "annual")
        if base.get("quoted_as", "spot") != "spot":
            raise ValueError("Spot input required (ebs.md §2.2).")
        self.points = sorted((month_tenor(k), v) for k, v in base["values"].items())
        self.last = self.points[-1][0]
        # ebs.md §§2.2, 2.4: spot -> discount factors, then "last one-month forward rate."
        self.last_log_forward_df = self.origin_log_df(self.last) - self.origin_log_df(self.last - 1)

    def origin_log_df(self, term):
        if term == 0:
            return 0.0
        if term > self.last:
            # ebs.md §2.2: extend by the final one-month forward rate, not the terminal spot.
            return self.origin_log_df(self.last) + (term - self.last) * self.last_log_forward_df
        spot = annual_effective(interpolate(term, self.points), self.compounding)
        return -(term / 12) * math.log1p(spot)

    @staticmethod
    def shift(scenario, month, term):
        # ebs.md §3.1: completed annual steps only, shocks persist after year 10.
        steps = min(month // 12, 10)
        if scenario in (2, 3):
            return steps * (-0.0015 if scenario == 2 else 0.0015)
        if scenario in (4, 5):
            steps = min(steps, 10 - steps)  # First five increments, then five offsets.
            return steps * (-0.003 if scenario == 4 else 0.003)
        twist = {
            6: (-0.0015, -0.0010, -0.0005),
            7: (-0.0005, -0.0010, -0.0015),
            8: (0.0005, 0.0010, 0.0015),
            9: (0.0015, 0.0010, 0.0005),
        }
        if scenario in twist:
            return steps * interpolate(term, tuple(zip((12, 120, 360), twist[scenario])))
        if scenario != 1:
            raise ValueError(scenario)
        return 0.0

    def spot(self, scenario, month, term):
        # ebs.md §§2.4, 3.1: forward roll D(0,m+t)/D(0,m), then add the annual-effective shift
        # (the starter quotes annual effective rates). No anticipation, floor, or cap.
        assert self.compounding == "annual"
        base_log_df = self.origin_log_df(month + term) - self.origin_log_df(month)
        return math.expm1(-12 / term * base_log_df) + self.shift(scenario, month, term)


def opening_position(block, valuation_date):
    block_row = next(row for row in config(CONFIG / "blocks.yaml")["blocks"] if row["name"] == block)
    segment = next(row for row in config(CONFIG / "segments.yaml")["segments"]
                   if row["name"] == block_row["segment"])
    portfolios = {p["name"]: p for p in config(CONFIG / "projection.yaml")["asset_portfolios"]}
    counts = defaultdict(int)
    sums = defaultdict(Decimal)
    ratings = set()
    for name in segment["portfolios"]:
        for group in portfolios[name]["classes"]:
            for row in csv_rows(CONFIG / group["file"]):
                market = Decimal(row["market_value"])
                # ebs.md §§2.1, 3.2: exclude holdings explicitly marked not eligible.
                category = row.get("sba_category", "").lower().replace(" ", "_")
                if category == "not_eligible":
                    counts["excluded_holding_count"] += 1
                    sums["excluded_market_value"] += market
                    continue
                assert category in ("", "acceptable", "approval", "limited"), category
                counts["eligible_holding_count"] += 1
                sums["eligible_clean_market_value"] += market
                ratings.add(row["rating"])
                # asset_classes.md §§2.1, 3.3: coupon dates are anchored at maturity/window end,
                # and blank accrual is par × annual rate / 12 × months since last coupon.
                frequency = int(row.get("payment_frequency") or row["frequency"])
                anchor = date.fromisoformat(row.get("maturity_date") or row["window_end_date"])
                months_since_coupon = -month_offset(valuation_date, anchor) % (12 // frequency)
                accrued = row.get("accrued_interest")
                sums["eligible_opening_accrued"] += (
                    Decimal(accrued) if accrued else
                    Decimal(row["par"]) * Decimal(row["coupon_rate"]) * months_since_coupon / 12
                )
    # ebs.md §§2.1, 3.2: standalone opening cash adds to clean value plus accrued interest.
    sums["opening_cash"] = Decimal(str(segment["opening_cash"])) if block_row["fungibility"] == "standalone" else Decimal()
    sums["unscaled_opening_position"] = sums["eligible_clean_market_value"] + sums["eligible_opening_accrued"] + sums["opening_cash"]
    result = {k: counts[k] for k in ("eligible_holding_count", "excluded_holding_count")}
    result |= {"excluded_market_value": sums["excluded_market_value"], **sums}
    result["eligible_ratings"] = "|".join(sorted(ratings))
    return result


def funding_proxy(curve, scenario, outflows):
    """ASSUMED.md A1: all-cash risk-free funding comparator; never an SBA solve."""
    horizon = len(outflows) - 1
    last = max((m for m in range(1, horizon + 1) if outflows[m] != 0), default=0)
    discount = 1.0
    terms, prefix = [], [0.0]
    rows = []
    for month in range(1, horizon + 1):
        # ASSUMED.md A1 + asset_classes.md §2.1: earn opening-month cash return before
        # paying the end-of-month outflow. Discount through the path of realized returns.
        spot = curve.spot(scenario, month - 1, 1)
        discount /= (1 + spot) ** (1 / 12)
        terms.append(outflows[month] * discount)
        prefix.append(math.fsum(terms))
        rows.append({"cash_proxy_discount_factor": discount,
                     "liability_net_outflow": outflows[month],
                     "cash_proxy_discounted_outflow": terms[-1],
                     "cash_proxy_cumulative_outflow_pv": prefix[-1]})
        if scenario == 1:
            # ebs.md §3.1: base forward roll must telescope.
            assert math.isclose(discount, math.exp(curve.origin_log_df(month)), rel_tol=1e-12)
    # ASSUMED.md A1: opening cash >= greatest discounted cumulative outflow implies no borrowing.
    binding_month = max(range(last + 1), key=prefix.__getitem__)
    required = prefix[binding_month]
    end_cash = required
    for month, row in enumerate(rows, 1):
        end_cash = end_cash * (1 + curve.spot(scenario, month - 1, 1)) ** (1 / 12) - outflows[month]
        assert math.isclose(end_cash, (required - prefix[month]) / row["cash_proxy_discount_factor"],
                            abs_tol=2e-6, rel_tol=1e-11)
        assert end_cash >= -2e-6
        row["cash_proxy_ending_cash"] = end_cash
    return rows, required, binding_month, last


def verify_curves(curve):
    # ebs.md §3.1: boundary checks for year 1, 5, 10, after year 10, and twist tenors.
    for s in SCENARIOS:
        for t in TENORS:
            assert curve.spot(s, 0, t) == curve.spot(1, 0, t)
            assert curve.spot(s, 11, t) == curve.spot(1, 11, t)
            assert curve.shift(s, 120, t) == curve.shift(s, 121, t)
    for s, shifts in {
        1: (0, 0, 0), 2: (-.015, -.015, -.015), 3: (.015, .015, .015),
        4: (0, 0, 0), 5: (0, 0, 0), 6: (-.015, -.01, -.005),
        7: (-.005, -.01, -.015), 8: (.005, .01, .015), 9: (.015, .01, .005),
    }.items():
        for term, expected in zip((12, 120, 360), shifts):
            assert math.isclose(curve.spot(s, 120, term) - curve.spot(1, 120, term), expected,
                                abs_tol=1e-14)
    for s, sign in ((4, -1), (5, 1)):
        for month, shift in ((12, .003), (60, .015), (72, .012), (120, 0)):
            assert math.isclose(curve.spot(s, month, 12) - curve.spot(1, month, 12), sign * shift,
                                abs_tol=1e-14)
    assert curve.spot(2, 12, 12) < curve.spot(1, 12, 12) < curve.spot(3, 12, 12)


def main():
    input_valuation = config(CONFIG / "bermuda/valuation.yaml")
    valuation_date = date(2025, 12, 31)
    close = input_valuation["at_close"][valuation_date]
    market = config(CONFIG / "bermuda" / close["market"])
    assert market["valuation_date"] == valuation_date
    horizon = 12 * input_valuation["horizon_years"]
    curve = Curve(next(c for c in market["curves"] if c["name"] == input_valuation["settings"]["sba_curve"]))
    verify_curves(curve)
    cashflows = {}
    for source in csv_rows(HERE / "liabilities.csv"):
        key = int(source["scenario"]), int(source["month"])
        amount = float(source["liability_net_outflow"])
        assert key not in cashflows and math.isfinite(amount)
        cashflows[key] = amount
    assert set(cashflows) == {(s, m) for s in SCENARIOS for m in range(1, horizon + 1)}

    start = opening_position("bm_myga", valuation_date)
    result = []
    summaries = {}
    for scenario in SCENARIOS:
        outflows = [0.0] + [cashflows[scenario, m] for m in range(1, horizon + 1)]
        proxy, required, peak, last = funding_proxy(curve, scenario, outflows)
        # ebs.md §§3.2–3.4: actual prescribed values unavailable, not zero (ASSUMED.md B1).
        metadata = {"scenario": scenario, "bma_letter": LETTERS[scenario - 1]}
        summary = {"row_type": "scenario", **metadata, "month": 0,
                   **{f"prescribed_spot_{t}m": curve.spot(scenario, 0, t) for t in TENORS},
                   "last_nonzero_liability_month": last,
                   "cash_proxy_required_start": required, "cash_proxy_peak_month": peak,
                   "sba_required_start": "", "status": "blocked_missing_bma_credit_cost_inputs"}
        summaries[scenario] = summary
        result.append(summary)
        for month, row in enumerate(proxy, 1):
            result.append({"row_type": "month", **metadata, "month": month, **row,
                           **{f"prescribed_spot_{t}m": curve.spot(scenario, month, t) for t in TENORS}})
    # ebs.md §3.2: max across the nine is the aggregation; here applied only to the proxy.
    worst = max(SCENARIOS, key=lambda s: summaries[s]["cash_proxy_required_start"])
    result.append({"row_type": "overall", "scenario": 0, "month": 0, **start,
                   "cash_proxy_max": summaries[worst]["cash_proxy_required_start"],
                   "cash_proxy_max_scenario": worst, "sba_best_estimate_liability": "",
                   "status": "blocked_missing_bma_credit_cost_inputs"})
    assert len({(r["scenario"], r["month"]) for r in result}) == len(result)
    fields = list(dict.fromkeys(k for row in result for k in row))
    with (HERE / "replication.csv").open("w", newline="") as output:
        writer = csv.DictWriter(output, fieldnames=fields, lineterminator="\n")
        writer.writeheader()
        writer.writerows(result)
    for row in summaries.values():
        print(f"Scenario {row['scenario']}: cash proxy {row['cash_proxy_required_start']:,.2f}, "
              f"peak month {row['cash_proxy_peak_month']}; SBA not independently calculated")
    print(f"Maximum cash proxy: {summaries[worst]['cash_proxy_required_start']:,.2f} (scenario {worst})")
    print(f"Eligible: {start['eligible_holding_count']} holdings, "
          f"unscaled dirty opening position incl. cash {start['unscaled_opening_position']:,.2f}")
    print(f"Wrote {len(result):,} rows.")


if __name__ == "__main__":
    main()
