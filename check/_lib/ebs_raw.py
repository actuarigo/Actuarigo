"""Raw fixture inventory and finite comparison for the synthetic EBS close.

The fixture is synthetic.  This module deliberately does not infer liability
cash flows from reporting outputs.  BMA Schedule XXVI paras 27-29 and 36
govern the methods whose full independent reproduction remains open.
"""
import csv
import math
from pathlib import Path
from copy import deepcopy
from datetime import date

import yaml
from . import term_raw, whole_life_raw


def csv_rows(path, key):
    with Path(path).open(newline="") as stream:
        reader = csv.DictReader(stream)
        if not reader.fieldnames or len(reader.fieldnames) != len(set(reader.fieldnames)):
            raise ValueError(f"missing or duplicate columns: {path}")
        rows = list(reader)
    ids = [row[key] for row in rows]
    if not ids or any(not value for value in ids) or len(ids) != len(set(ids)):
        raise ValueError(f"missing or duplicate {key}: {path}")
    return rows


def finite(value, label):
    number = float(value)
    if not math.isfinite(number):
        raise ValueError(f"{label}: nonfinite number {value}")
    return number


def compare(want, got, label, tolerance=1e-9):
    want, got = finite(want, label+" expected"), finite(got, label+" actual")
    error = abs(got-want)/max(1., abs(want))
    if error > tolerance:
        raise ValueError(f"{label}: expected {want:.12g}, actual {got:.12g}, error {error:.3g}")
    return error


def excluded_market_value(holdings):
    return sum(finite(row["market_value"], row["asset_id"]+" market value")
               for row in holdings if row["sba_category"] == "not_eligible")


def certain_spia_outgo(record, valuation, months):
    """Gross certain SPIA payments, from the single shipped EBS record.

    This is one liability component, not the coupled SBA starting asset solve.
    The full payout helper for other fixtures requires IAM/Scale G2 while this
    synthetic certain contract uses a different mortality file (unused here).
    """
    assert record['annuity_form'] == 'certain' and record['annuity_frequency'] == 'monthly'
    assert record['payment_timing'] == '' and record['first_payment_date'] == ''
    assert not record['cola_rate'] and not record['refund_type']
    issue, val = date.fromisoformat(record['issue_date']), date.fromisoformat(valuation)
    elapsed = (val.year-issue.year)*12 + val.month-issue.month
    certain = int(record['certain_years'])*12
    if elapsed < 0 or elapsed+months > certain:
        raise ValueError('certain SPIA needs general payment calendar')
    amount = finite(record['annuity_payment'], 'SPIA payment')*finite(record['policy_count'], 'SPIA count')
    return [amount]*months


def general_standard_bel(root, fixture):
    """Direct month-end PV of raw term and whole-life liability outgo.

    The close gives no nonforfeiture basis; therefore its term and whole-life
    lapses have no cash value. Existing raw traditional projectors supply the
    independent mortality, premium and expense path. Their SNFL cash value
    calculation is used only to remove the non-existent surrender payment.
    """
    fixture = Path(fixture)
    nfpath = Path(root) / 'testdata/nonforfeiture/preneed_us_snfl.yaml'
    nf = yaml.safe_load(nfpath.read_text())
    market = yaml.safe_load((fixture/'reporting/market.yaml').read_text())
    sa = next(curve for curve in market['curves'] if curve['name'] == 'sa')
    spots = [finite(sa['values'][f'{m}m'], f'SA month {m}') for m in range(1, 181)]
    amounts = {}
    monthly = [0.] * 180
    for name in ('term', 'wl'):
        basispath = fixture / (name+'.yaml')
        basis = yaml.safe_load(basispath.read_text())
        for mp in csv_rows(fixture/'inforce'/f'{name}.csv', 'id'):
            if name == 'term':
                raw, _, _ = term_raw.project(mp, basis, nf, root, fixture, 180, .5)
                outgo = [r['_outgo']-r['surrenders'] for r in raw]
            else:
                adapted = deepcopy(basis)
                adapted.pop('accidental_death_share', None)
                for option in adapted.get('limited_death_benefit', []):
                    if isinstance(option.get('value'), dict):
                        option['value'].pop('accidental_deaths', None)
                raw, _ = whole_life_raw.project(mp, adapted, basispath, nf, nfpath, 180, .5)
                outgo = [r['_net']-r['surrenders']+r['maturities'] for r in raw]
                if mp['plan_code'] == 'WLGD':
                    periods = next(r['value']['periods'] for r in basis['limited_death_benefit'] if r.get('plan') == 'WLGD')
                    shares = basis['accidental_death_share'][0]['value']
                    age0 = int(mp['issue_age'])
                    issue = __import__('datetime').date.fromisoformat(mp['issue_date'])
                    duration = (2026-issue.year)*12 + 2-issue.month
                    for t, r in enumerate(raw):
                        k = duration+t
                        limited = next((p['face_share'] for p in periods if k < p['to_month']), 1.)
                        age = age0+k//12
                        accidental = next((p['share'] for p in shares if age <= p.get('to_age', 999)), 0.)
                        if limited < 1 and r['deaths']:
                            face = float(mp['face'])*(1+float(mp['face_growth']))**(t/12)
                            outgo[t] += r['deaths']*face*(1-limited)*accidental
            amounts[mp['id']] = sum(value/(1+spots[t])**((t+1)/12) for t, value in enumerate(outgo))
            for t, value in enumerate(outgo):
                monthly[t] += value
    discount = [1.] + [(1+spots[t-1])**(-t/12) for t in range(1, 181)]
    path = [sum(amounts.values())]
    for month in range(12, 181, 12):
        path.append(sum(monthly[j]*discount[j+1]/discount[month] for j in range(month, 180)))
    return amounts, path
