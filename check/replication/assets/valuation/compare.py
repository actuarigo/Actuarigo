#!/usr/bin/env python3
"""Compare the independent values to actual-engine probe output."""
import argparse
import json
from pathlib import Path

from valuate import generate

CENT = .01
RATE_TOL = 1e-10  # annual decimal (one millionth of a basis point)


def compare(path, carry_forward):
    rows = json.loads(path.read_text())
    actual = {(r['Name'], r['Month']): r for r in rows}
    assert len(rows) == len(actual) == 32
    spreads = {(name, m): r['RebasedSpread' if m else 'QuoteSpread']
               for (name, m), r in actual.items() if name != 'cash'}
    counts = {}
    breaks = []
    diagnostics = [0, 0]
    rebased = [0, 0]
    max_by_field = {}
    for own in generate(carry_forward, spreads):
        name, m, case = own['asset_class'], own['projection_month'], own['case_id']
        e = actual[name, m]
        passed, compared, unsupported = counts.setdefault(case, [0, 0, 0])
        if own['status'] == 'spread_not_defined_for_cash':
            counts[case] = [passed, compared, unsupported + 1]
            continue
        checks = {}
        if name != 'cash':
            checks['accrued_interest'] = (e['Accrued'], own['accrued_interest'], CENT)
        if 'market_value' in own:
            checks['market_value'] = (e['KnownSpreadPrice'], own['market_value'], CENT)
        else:
            checks['market_value_at_opening_solved_spread'] = (
                e['QuoteSpreadPrice'], own['market_value_at_opening_solved_spread'], CENT)
            if m == 0:
                checks['opening_solved_spread'] = (e['QuoteSpread'], own['opening_solved_spread'], RATE_TOL)
                checks['opening_solve_price_impact'] = (own['engine_spread_price_impact'], 0, CENT)
            else:
                # A true new-close solve, distinct from the uninterrupted in-run roll.
                checks['rebased_solved_spread'] = (e['RebasedSpread'], own['solved_spread'], RATE_TOL)
                checks['rebased_solve_price_impact'] = (own['engine_spread_price_impact'], 0, CENT)
                checks['rebased_vs_live_known_spread_price'] = (
                    e['RebasedKnownSpreadPrice'], e['KnownSpreadPrice'], CENT)
                rebased[0] += all(abs(got - want) < tol for field, (got, want, tol) in checks.items()
                                  if field.startswith('rebased_'))
                rebased[1] += 1
                field = 'AlignedDiagnosticPrice' if carry_forward else 'BaselineDiagnosticPrice'
                checks['price_at_independently_solved_spread'] = (
                    e[field], own['input_market_value'], CENT)
                diagnostics[0] += abs(e[field] - own['input_market_value']) < CENT
                diagnostics[1] += 1
        for field, (got, want, _) in checks.items():
            max_by_field[field] = max(max_by_field.get(field, 0), abs(got - want))
        errors = [(field, got, want) for field, (got, want, tol) in checks.items()
                  if abs(got - want) >= tol]
        for field, got, want in errors:
            ref = own.get('input_market_value', 0) if field.endswith('solve_price_impact') else want
            pct = f'{(got - want) / ref:+.8%}' if ref else 'not defined'
            impact = (f'; spread price impact {own["engine_spread_price_impact"]:+.9g}'
                      if field.endswith('solved_spread') else '')
            print(f'{own["valuation_date"]} {case} {field}: actual {got:.12g}, '
                  f'independent {want:.12g}, delta {got - want:+.9g} ({pct}){impact}')
        counts[case] = [passed + int(not errors), compared + 1, unsupported]
        breaks.extend(errors)
    for case, (passed, compared, unsupported) in counts.items():
        print(f'{case}: {passed}/{compared} tied/compared, {unsupported} unsupported inverses')
    total = [sum(n[i] for n in counts.values()) for i in range(3)]
    print(f'Total: {total[0]}/{total[1]} tied/compared, {total[2]} unsupported inverses')
    print(f'Rebased later close solves: {rebased[0]}/{rebased[1]}')
    print(f'Cross-priced later diagnostic quotes: {diagnostics[0]}/{diagnostics[1]}')
    for field, delta in max_by_field.items():
        print(f'Max absolute difference, {field}: {delta:.9g}')
    return 1 if breaks else 0


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('actual', type=Path)
    parser.add_argument('--carry-forward', action='store_true')
    args = parser.parse_args()
    raise SystemExit(compare(args.actual, args.carry_forward))
