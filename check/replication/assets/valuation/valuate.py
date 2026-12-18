#!/usr/bin/env python3
"""Independent holding market valuation. No engine imports or output reads."""
import argparse
import bisect
import calendar
import csv
from datetime import date
from pathlib import Path

import yaml
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from starter_projection import settings as starter_settings  # noqa: E402

HERE = Path(__file__).resolve().parent
CONFIG = HERE.parents[3] / 'examples/starter/model/config'
KNOWN_SPREAD = .01  # ASSUMED.md A1
DATES = range(4)  # opening and next three month-ends
TENORS = (3, 12, 60, 120, 360)
TENOR_NAMES = ('3m', '1y', '5y', '10y', '30y')


def as_date(value):
    return value if isinstance(value, date) else date.fromisoformat(value)


def month_number(d):
    d = as_date(d)
    return 12 * d.year + d.month - 1


def end_of_month(n):
    y, m = divmod(n, 12)
    return date(y, m + 1, calendar.monthrange(y, m + 1)[1])


def anchored_date(anchor, n):
    # §2.1 coupon dates counted back, keeping the day or the month's last day.
    # ASSUMED.md A2 specifies month-end anchor treatment.
    d = end_of_month(n)
    return d if anchor == end_of_month(month_number(anchor)) else d.replace(day=min(anchor.day, d.day))


def lerp(knots, values, point):
    i = bisect.bisect_right(knots, point)
    if i == 0 or i == len(knots):
        return values[0 if i == 0 else -1]
    return values[i - 1] + (values[i] - values[i - 1]) * (point - knots[i - 1]) / (knots[i] - knots[i - 1])


class Curve:
    def __init__(self, carry_forward=False):
        self.carry_forward = carry_forward
        with (CONFIG / 'scenarios/interest_scenarios.csv').open(newline='') as f:
            rows = [r for r in csv.DictReader(f) if r['scenario'] == '1']
        self.times = [int(r['time']) for r in rows]
        self.rates = [[float(r[name]) for r in rows] for name in TENOR_NAMES]

    def at(self, month):
        # ASSUMED.md A3 for interpolation across observation months.
        if self.carry_forward:
            i = max(0, bisect.bisect_right(self.times, month) - 1)
            return tuple(along_tenor[i] for along_tenor in self.rates)
        return tuple(lerp(self.times, along_tenor, month) for along_tenor in self.rates)


def spot(curve, term):
    # §2.1 "read in a straight line between its tenors and flat beyond" endpoints.
    return lerp(TENORS, curve, term)


def discount(curve, term, spread=0.0):
    # §2.1 discounting a payment months ahead.
    return (1 + spot(curve, term) + spread) ** (-term / 12)


def reset_rate(curve, forward_start, tenor, margin):
    # §5 calls for the forward index plus the index margin; ASSUMED.md A4 defines forward math.
    return (discount(curve, forward_start) / discount(curve, forward_start + tenor)) ** (12 / tenor) - 1 + margin


def add_csv_case(out, class_id, file, asset_id):
    path = CONFIG / 'assets' / file
    with path.open(newline='') as f:
        row = next(r for r in csv.DictReader(f) if r['asset_id'] == asset_id)
    out.append((class_id, f'starter config/assets/{file}', row))


def regular_cashflows(class_id, holding, origin, valuation_month, curves):
    initial_par = float(holding['par'])
    frequency = int(holding.get('frequency', holding.get('payment_frequency')))
    step = 12 // frequency  # §2.1 coupon dates every 12 / payments a year months.
    anchor = as_date(holding.get('maturity_date', holding.get('window_end_date')))
    final = month_number(anchor) - origin
    coupon_months = range(final % step, final + 1, step)
    coupons = set(coupon_months)
    rate = float(holding['coupon_rate'])
    par = initial_par
    first_coupon = next(m for m in coupon_months if m > 0)
    # §2.1 blank opening accrued: per-month interest times whole months since preceding coupon.
    accrued = par * rate / 12 * (step - first_coupon)
    window = []
    if class_id in ('cmbs', 'clo', 'abs'):
        # §3.3 window dates, CLO reinvestment constraint, and expected call.
        window = []
        for m in coupon_months:
            if m <= 0:
                continue
            d = anchored_date(anchor, origin + m)
            start, reinvest = holding.get('window_start_date'), holding.get('reinvestment_end_date')
            if (not start or d >= as_date(start)) and (not reinvest or d > as_date(reinvest)):
                window.append(m)
        if holding.get('expected_call_date'):
            final = next((m for m in coupon_months if m > 0 and
                          anchored_date(anchor, origin + m) >= as_date(holding['expected_call_date'])), final)
    if class_id == 'mortgage':
        # §3.2 level payment on par and remaining amortization payments. ASSUMED.md A5.
        remaining = (int(holding['amortization_months'])
                     - (origin - month_number(holding['origination_date']))) // step
        assert remaining > 0 and int(holding['io_months']) == 0
        period_rate = rate / frequency
        fixed_payment = par * period_rate / (1 - (1 + period_rate) ** -remaining)
    floating = holding['coupon_type'] == 'float'
    if floating:
        raw_index = holding['index']
        index_tenor = int(raw_index[:-1]) * (12 if raw_index.endswith('y') else 1)
        margin = float(holding['spread'])
    cashflows = []
    accrued_at_valuation = accrued
    for m in range(1, final + 1):
        # §2.2.3 and §5. ASSUMED.md A4 dates actual and prospective resets.
        if floating and m > first_coupon and m - 1 in coupons:
            reset = m - 1
            if reset <= valuation_month:
                rate = reset_rate(curves.at(reset), 0, index_tenor, margin)
            else:
                rate = reset_rate(curves.at(valuation_month), reset - valuation_month, index_tenor, margin)
        # §2.2.3 par × coupon / 12 and §2.2.5 payment of accrued interest.
        accrued += par * rate / 12
        if m in coupons:
            interest, accrued = accrued, 0.0
            if m == final:
                principal = par  # §§3.1–3.3 final principal as remaining par.
            elif class_id == 'mortgage':
                principal = min(par, fixed_payment - par * period_rate)  # §3.2 scheduled principal.
            elif m in window:
                principal = par / sum(p >= m for p in window)  # §3.3 straight-line principal.
            else:
                principal = 0.0
            par -= principal
            if m > valuation_month:
                cashflows.append((m - valuation_month, interest + principal))
        if m == valuation_month:
            accrued_at_valuation = accrued
    assert abs(par) < 1e-7
    return cashflows, accrued_at_valuation


def external_cashflows(holding, valuation_month):
    # §4 cash is interest, principal and recovery (noncash default writedowns excluded).
    schedule = holding['flows']
    assert abs(sum(p + r + d for _, _, p, r, d in schedule) - holding['par']) < 1e-7
    remaining = [(m - valuation_month, interest + principal + recovery)
                 for m, interest, principal, recovery, _ in schedule if m > valuation_month]
    # §4 spread interest accrual evenly between payments, less opening accrued on first.
    preceding = 0
    accrued = float(holding['accrued_interest'])
    for month, interest, *_ in schedule:
        if valuation_month < month:
            accrued += (interest - accrued) * (valuation_month - preceding) / (month - preceding)
            break
        preceding, accrued = month, 0.0
    return remaining, accrued


def clean_value(curve, flows, accrued, spread):
    # §5 clean market value = PV of the remaining expected flows less accrued.
    return sum(amount * discount(curve, term, spread) for term, amount in flows) - accrued


def solve(curve, flows, accrued, quoted):
    # §5 spread interval; ASSUMED.md A6 sets the numerical method and accuracy.
    low, high = -.5, 2.0
    assert flows and all(amount >= 0 for _, amount in flows)
    if not clean_value(curve, flows, accrued, high) <= quoted <= clean_value(curve, flows, accrued, low):
        raise ValueError(f'no spread bracket found for quote {quoted}')
    for _ in range(80):
        mid = (low + high) / 2
        if clean_value(curve, flows, accrued, mid) > quoted:
            low = mid
        else:
            high = mid
    return (low + high) / 2


FIELDS = ('case_id', 'asset_class', 'asset_id', 'holding_source', 'valuation_date',
          'projection_month', 'curve_id', 'spot_3m', 'spot_1y', 'spot_5y', 'spot_10y', 'spot_30y',
          'accrued_interest', 'input_market_spread', 'input_market_value', 'market_value',
          'solved_spread', 'opening_solved_spread', 'market_value_at_opening_solved_spread',
          'solve_repricing_error', 'status')


def generate(carry_forward=False, actual_spreads=None):
    fixtures = yaml.safe_load((HERE / 'fixtures.yaml').read_text())
    projection = starter_settings(CONFIG)
    origin = month_number(projection['valuation_date'])
    cases = []
    for class_id, file, asset_id in (
        ('bond', 'holdings_us_term.csv', 'b5_0000'),
        ('mortgage', 'mortgages_us_term.csv', 'm5_0000'),
        ('clo', 'clo_us_term.csv', 'c5_0000'),
        ('abs', 'abs_us_term.csv', 'a5_0000'),
    ):
        add_csv_case(cases, class_id, file, asset_id)
    for class_id, holding in fixtures.items():
        cases.append((class_id, 'fixtures.yaml', holding))
    curves = Curve(carry_forward)
    for class_id, source, holding in cases:
        opening_spread = None
        for month in DATES:
            curve = curves.at(month)
            flows, accrued = (external_cashflows(holding, month) if class_id == 'external'
                              else regular_cashflows(class_id, holding, origin, month, curves))
            common = dict(
                asset_class=class_id, asset_id=holding['asset_id'], holding_source=source,
                valuation_date=end_of_month(origin + month), projection_month=month, curve_id='starter-1',
                **{f'spot_{name}': value for name, value in zip(TENOR_NAMES, curve)},
                accrued_interest=accrued, status='ok')
            market = clean_value(curve, flows, accrued, KNOWN_SPREAD)
            assert abs(solve(curve, flows, accrued, market) - KNOWN_SPREAD) < 1e-12
            yield dict(common, case_id=f'{class_id}_from_spread',
                       input_market_spread=KNOWN_SPREAD, market_value=market)
            quote = float(holding['market_value'])  # ASSUMED.md A1 later-date quote.
            solved = solve(curve, flows, accrued, quote)
            if month == 0:
                opening_spread = solved
            reproduced = clean_value(curve, flows, accrued, solved)
            if actual_spreads is not None:
                common['engine_spread_price_impact'] = (
                    clean_value(curve, flows, accrued, actual_spreads[class_id, month]) - quote)
            assert abs(reproduced - quote) < 1e-7
            yield dict(common, case_id=f'{class_id}_from_market_value', input_market_value=quote,
                       solved_spread=solved, solve_repricing_error=reproduced - quote,
                       opening_solved_spread=opening_spread,
                       market_value_at_opening_solved_spread=clean_value(curve, flows, accrued, opening_spread))
    # §1 treats cash as opening cash and a cash rate, not as a priced security.
    # ASSUMED.md A7 selects the starter opening balance and constant cash case.
    segments = yaml.safe_load((CONFIG / 'segments.yaml').read_text())
    opening_cash = float(next(s['opening_cash'] for s in segments['segments'] if s['name'] == 's_bm_myga'))
    for month in DATES:
        common = dict(asset_class='cash', asset_id='s_bm_myga_opening_cash',
                      holding_source='starter config/segments.yaml', valuation_date=end_of_month(origin + month),
                      projection_month=month, curve_id='not_applicable')
        yield dict(common, case_id='cash_carrying_value', market_value=opening_cash,
                   status='balance_only_no_market_spread')
        yield dict(common, case_id='cash_from_market_value', input_market_value=opening_cash,
                   status='spread_not_defined_for_cash')


def validate(rows):
    assert len(rows) == 64 and len({(r['case_id'], r['valuation_date']) for r in rows}) == 64
    # Independent simple identities for monthly discounting and inverse.
    flat = (.04,) * len(TENORS)
    assert abs(clean_value(flat, [(12, 105.0)], 0, .01) - 100.0) < 1e-12
    assert abs(solve(flat, [(12, 105.0)], 0, 100.0) - .01) < 1e-12
    assert abs(reset_rate(flat, 7, 3, .01) - .05) < 1e-12


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--out', type=Path, default=HERE / 'valuation.csv')
    parser.add_argument('--carry-forward', action='store_true',
                        help='match the loader’s sparse scenario month convention')
    args = parser.parse_args()
    rows = list(generate(args.carry_forward))
    validate(rows)
    with args.out.open('w', newline='') as f:
        writer = csv.DictWriter(f, fieldnames=FIELDS, lineterminator='\n')
        writer.writeheader()
        writer.writerows(rows)
    print(f'Wrote {len(rows)} rows to {args.out}')


if __name__ == '__main__':
    main()
