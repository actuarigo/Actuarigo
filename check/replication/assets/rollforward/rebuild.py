"""Docs-only contractual runoff of the bm_myga opening portfolio (not the starter strategy)."""

import csv
from calendar import monthrange
from collections import Counter
from dataclasses import dataclass
from datetime import date
from math import fsum, isclose
from pathlib import Path

import yaml
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from starter_projection import settings as starter_settings  # noqa: E402


HERE = Path(__file__).resolve().parent
CONFIG = HERE.parents[3] / "examples/starter/model/config"
BLOCK = "bm_myga"
SCENARIO = 1


def config(path):
    return yaml.safe_load(path.read_text())


def rows(path):
    with path.open(newline="") as f:
        return list(csv.DictReader(f))


def month_index(day):
    # asset_classes §2.1: "Which month a date is in | The projection month that holds the date."
    return day.year * 12 + day.month - 1


def month_end(index):
    # asset_classes §2.1: "Coupons, principal, calls, prepayments and penalties are all month-end amounts."
    year, offset = divmod(index, 12)
    month = offset + 1
    return date(year, month, monthrange(year, month)[1])


def read_month(raw):
    day = date.fromisoformat(raw)
    assert day == month_end(month_index(day)), "This case supports only month-end dates"
    return month_index(day)


@dataclass
class Holding:
    kind: str
    par: float
    accrued: float
    coupon: float
    frequency: int
    end: int
    fixed: bool
    spread: float
    start: int = 0
    level_payment: float = 0
    sink: float = 0
    sink_step: int = 0

    @property
    def step(self):
        # asset_classes §2.1: "every 12 / payments a year months."
        assert 12 % self.frequency == 0
        return 12 // self.frequency

    def load_accrued(self, origin):
        # asset_classes §2.1: "par × coupon rate / 12 × whole months since the last coupon date."
        elapsed = (origin - self.end) % self.step
        self.accrued = self.par * self.coupon / 12 * elapsed

    def roll(self, month, prior_month_index_rate):
        if self.par == 0:
            return (0.0,) * 4
        assert month <= self.end
        # asset_classes §2.1: "Coupon dates | Counted back from the maturity date (a tranche's window end date)."
        coupon_due = (self.end - month) % self.step == 0
        # asset_classes §2.2: "A floating coupon resets at the start of each coupon period
        # to the scenario's rate at the index tenor plus the spread". See ASSUMED.md A2 for boundary.
        if not self.fixed and (self.end - (month - 1)) % self.step == 0:
            self.coupon = prior_month_index_rate + self.spread
        # asset_classes §2.2: "Interest accrues: par × coupon rate / 12."
        interest = self.par * self.coupon / 12
        self.accrued += interest
        # asset_classes §3.1: "Whatever is left is repaid at maturity."
        # §3.2: "the par left at maturity as a balloon." §3.3: "Nothing is paid after the window end date."
        principal = self.par if month == self.end else 0.0
        if month < self.end:
            if self.kind == "bonds" and self.sink and month >= self.start:
                # asset_classes §3.1: "repays a sink amount on dates from its start date
                # every 12 / sinks a year months" and "Each sink is capped at the par left."
                if (month - self.start) % self.sink_step == 0:
                    principal = min(self.sink, self.par)
            elif self.kind == "cml" and coupon_due:
                # asset_classes §3.2: "Scheduled principal | level payment − par × period rate."
                principal = self.level_payment - self.par * self.coupon / self.frequency
            elif self.kind in {"clo", "abs"} and coupon_due and month >= self.start:
                # asset_classes §3.3: "par outstanding divided by the number of window payment dates left, that one included."
                principal = self.par / (1 + (self.end - month) // self.step)
        assert 0 <= principal <= self.par
        self.par -= principal
        # asset_classes §2.2: "In a coupon month the accrued interest is paid as the coupon."
        # "When all of par is repaid, whatever interest has accrued is paid with the last principal."
        received = 0.0
        if coupon_due or self.par == 0:
            received, self.accrued = self.accrued, 0.0
        # asset_classes §2.2 and §5; ASSUMED.md A4 derives zero amortization for initial par.
        return received, principal, interest, self.accrued


def load_holding(kind, r, origin):
    fixed = r["coupon_type"] == "fixed"
    assert fixed or (r["coupon_type"] == "float" and r["index"] == "3m")
    par = float(r["par"])
    assert par == float(r["book_value"]) > 0
    coupon = float(r["coupon_rate"])
    assert coupon > 0 and not r.get("default_rate")
    end = read_month(r.get("maturity_date") or r["window_end_date"])
    assert end > origin
    freq = int(r.get("frequency") or r["payment_frequency"])
    h = Holding(kind, par, 0.0, coupon, freq, end, fixed, float(r.get("spread") or 0))
    if kind == "bonds" and r["sink_amount"]:
        assert fixed
        h.start = read_month(r["sink_start_date"])
        # ASSUMED.md A3: starter's sink_amount is interpreted as currency, not a fraction.
        h.sink = float(r["sink_amount"])
        sink_freq = int(r["sink_frequency"])
        assert 12 % sink_freq == 0
        h.sink_step = 12 // sink_freq  # asset_classes §3.1: "every 12 / sinks a year months".
    elif kind == "cml":
        assert fixed and freq == 12 and int(r["io_months"]) == 0
        # asset_classes §3.2: "a level payment on the current par over the amortizing payments left
        # in the amortization term". ASSUMED.md A3 defines elapsed loan months for this case.
        months_left = int(r["amortization_months"]) - (origin - read_month(r["origination_date"]))
        assert months_left >= end - origin
        # asset_classes §3.2: "par × period rate / (1 − (1 + period rate)^(−amortizing payments left))".
        period_rate = coupon / freq
        h.level_payment = par * period_rate / (1 - (1 + period_rate) ** -months_left)
    elif kind in {"clo", "abs"}:
        # asset_classes §3.3: "The window holds those on or after the window start date and after
        # the valuation date", CLO: "the first payment date after [reinvestment end], or at the
        # window start date if that is later." Month-end data make a strict cutoff equivalent to +1.
        cutoffs = [origin + 1]
        if r["window_start_date"]:
            cutoffs.append(read_month(r["window_start_date"]))
        if r["reinvestment_end_date"]:
            cutoffs.append(read_month(r["reinvestment_end_date"]) + 1)
        h.start = max(cutoffs)
        assert h.start <= end
    h.load_accrued(origin)
    return h


def rate_at(curve, month, *, staircase=False):
    # ASSUMED.md A2: linear by time between observations and last row held; staircase is a sensitivity.
    for (t0, r0), (t1, r1) in zip(curve, curve[1:]):
        if t0 <= month < t1:
            return r0 if staircase else r0 + (r1 - r0) * (month - t0) / (t1 - t0)
    assert month >= curve[-1][0]
    return curve[-1][1]


def project(staircase=False):
    projection = starter_settings(CONFIG)
    assert projection["time_step"] == "monthly"
    as_of = projection["valuation_date"]
    origin = month_index(as_of)
    assert as_of == month_end(origin)
    selected = next(b for b in config(CONFIG / "blocks.yaml")["blocks"] if b["name"] == BLOCK)
    segment = next(s for s in config(CONFIG / "segments.yaml")["segments"] if s["name"] == selected["segment"])
    assert len(segment["portfolios"]) == 1
    portfolio = next(p for p in projection["asset_portfolios"] if p["name"] == segment["portfolios"][0])
    inputs = portfolio["classes"]
    assets = []
    for group in inputs:
        class_config = config(CONFIG / group["assumptions"])
        # ASSUMED.md A1: contractual class assumptions, not the EBS overlay.
        assert class_config["investment_expense"] == class_config["defaults"]["rate"] == 0
        assert not class_config.get("prepayment") and not class_config.get("extension")
        assets.extend(load_holding(group["type"], r, origin) for r in rows(CONFIG / group["file"]))
    assert Counter(a.kind for a in assets) == {"bonds": 225, "cml": 45, "clo": 15, "abs": 9}
    strategy_path = next(s["file"] for s in projection["asset_strategies"] if s["name"] == selected["strategy"])
    cash = float(segment["opening_cash"])
    # asset_classes §2.1: "Monthly cash rate | (1 + annual rate)^(1/12) − 1".
    monthly_cash_rate = (1 + config(CONFIG / strategy_path)["cash"]["rate"]) ** (1 / 12) - 1
    scenario_path = CONFIG / projection["scenarios"]["interest"]
    scenario_config = config(scenario_path)
    scenario_csv = scenario_path.parent / scenario_config["file"]["path"]
    curve = sorted((int(r["time"]), float(r["3m"])) for r in rows(scenario_csv) if int(r["scenario"]) == SCENARIO)
    assert curve and curve[0][0] == 0
    # ASSUMED.md A5: CSV has an opening point with no period flows, and clean vs inclusive book is explicit.
    book = fsum(a.par for a in assets)
    assert book == 98_000_000 and cash == 2_000_000
    accrued = fsum(a.accrued for a in assets)
    output = [(0, as_of, 0.0, 0.0, 0.0, 0.0, 0.0, book, accrued, cash, book + cash)]
    # asset_classes §2.1: "Projection month 1 is the calendar month after [the valuation date]."
    for m in range(1, projection["horizon_years"] * 12 + 1):
        prev_cash, prev_book, prev_accrued = cash, book, accrued
        # asset_classes §2.1: "Cash earns interest only on its balance at the start of the month."
        cash_interest = cash * monthly_cash_rate
        rates = rate_at(curve, m - 1, staircase=staircase)
        coupons, principal, interest, accrued = map(fsum, zip(*(a.roll(origin + m, rates) for a in assets)))
        # ASSUMED.md A5: total asset cash flow is receipts plus cash interest in this no-trade, asset-only case.
        flow = coupons + principal + cash_interest
        cash += flow
        book = fsum(a.par for a in assets)
        # asset_classes §2.2: "interest accrued + amortization + prepayment penalties − investment
        # expenses − default losses + cash interest − borrowing cost − trading costs"; here only
        # accruals and cash interest survive. ASSUMED.md A4 explains the par book value.
        nii = interest + cash_interest
        assert isclose(book, prev_book - principal, rel_tol=0, abs_tol=2e-8)
        assert isclose(accrued, prev_accrued + interest - coupons, rel_tol=0, abs_tol=2e-8)
        assert isclose(cash + book + accrued, prev_cash + prev_book + prev_accrued + nii, rel_tol=3e-15)
        output.append((m, month_end(origin + m), coupons, principal, cash_interest, flow, nii,
                       book, accrued, cash, book + cash))
    assert output[-1][7:9] == (0.0, 0.0)
    assert isclose(fsum(row[3] for row in output), output[0][7], rel_tol=1e-13)
    return output


def main():
    base = project()
    alternative = project(staircase=True)
    with (HERE / "bm_myga_scenario_1_static_runoff.csv").open("w", newline="") as f:
        writer = csv.writer(f, lineterminator="\n")
        writer.writerow(("block", "scenario", "scope", "month", "month_end", "coupon_cash", "principal_cash",
                         "cash_interest", "total_asset_cash_flow", "net_investment_income",
                         "ending_holdings_book", "ending_accrued_interest", "ending_cash",
                         "ending_book_including_cash_excluding_accrued"))
        for m, day, *values in base:
            writer.writerow((BLOCK, SCENARIO, "static_opening_holdings_no_liabilities_or_trades",
                             m, day, *(f"{v:.8f}" for v in values)))
    print(f"{len(base) - 1} months; principal {fsum(row[3] for row in base):,.2f}; "
          f"last principal month {max(row[0] for row in base if row[3]):d}; final cash {base[-1][9]:,.2f}")
    # ASSUMED.md A2: compare paths solely to isolate temporal interpolation sensitivity.
    for label, i in [("cash flow", 5), ("net investment income", 6), ("cash balance", 9)]:
        print(f"Staircase sensitivity, {label}: max absolute difference "
              f"{max(abs(x[i] - y[i]) for x, y in zip(base, alternative)):,.2f}")


if __name__ == "__main__":
    main()
