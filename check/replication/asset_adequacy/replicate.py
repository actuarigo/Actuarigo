"""These calculations have not been vetted. Do not rely on them for valuation reporting."""
import argparse
import csv
import json
from math import isclose, isfinite
from pathlib import Path

HERE = Path(__file__).resolve().parent
CASES = json.loads((HERE / "fixtures.json").read_text())["cases"]
EPS = 1e-9
NY = ("level", "up", "hill", "jump", "down", "valley", "drop")


def equal(actual, expected, label):
    if not isfinite(actual) or not isclose(actual, expected, abs_tol=EPS, rel_tol=0):
        raise ValueError(f"{label}: {actual} != {expected}")


def ny_rate(base, path, t, floor=False, reduction=0):
    # End-of-month knots. Reduction is in percentage points of peak shock.
    ramp = min(t / 120, 1)
    triangle = max(0, 1 - abs(t - 60) / 60)
    weight = (0, ramp, triangle, 1, -ramp, -triangle, -1)[NY.index(path)]
    peak = 3 if path in ("jump", "drop") else 5
    rate = base + weight * (peak - reduction) / 100
    return max(base / 2, rate) if floor else rate


def step(schedule, t):
    return schedule[str(max(int(k) for k in schedule if int(k) <= t))]


def liabilities(c, basis):
    n = c["months"]
    paid = [0] + [c["override"].get(str(t), c["payment"]) for t in range(1, n+1)]
    if "pv_monthly" in c:
        reserve = [0.] * (n+1)
        for t in reversed(range(n)):
            reserve[t] = (reserve[t+1] + paid[t+1]) / (1 + c["pv_monthly"])
    else:
        reserve = [step(c["reserves"], t) for t in range(n+1)]
        if basis != "input":
            ratio = reserve[0] / c["npr"]["0"] if basis == "scaled" else 1
            reserve[1:] = [ratio * step(c["npr"], t) for t in range(1, n+1)]
    return paid, reserve


def project(name, path="level", *, basis="input", funding=1, term=None,
            floor=False, reduction=0, extra=0):
    c = CASES[name]
    n = c["months"]
    paid, reserve = liabilities(c, basis)
    imr = c.get("imr", 0)
    avr = c.get("avr", 0)
    scale = (reserve[0] + funding * imr + avr + extra) / (c["bond"] + c["deposit"])
    face, deposit = c["bond"] * scale, c["deposit"] * scale
    surplus = face + deposit - reserve[0] - imr
    opening = surplus
    due = [0.] * (n+1)
    df = earned_df = 1.
    rows = []
    for t in range(1, n+1):
        if name == "ny":
            rate = ny_rate(c["market"], path, t, floor, reduction)
        else:
            shock = {"rise": .06, "fall": -.06, "level": 0}[path]
            rate = c["market"] + (shock if t >= (12 if name == "imr" else 2) else 0)
        i = rate / 12
        start_face, start_cash, start_imr = face, deposit, imr
        loss = c.get("credit_loss", 0) if t == 1 else 0
        face -= loss
        coupon = face * c["coupon"] / 12
        interest = deposit * i
        principal = face if t == n else 0
        face -= principal
        net = coupon + principal + interest - paid[t]
        deposit += net
        left = n - t
        price = sum(c["coupon"]/12 / (1+i)**j for j in range(1, left+1)) + (1+i)**(-left)
        sold = min(face, max(0, -deposit) / price)
        proceeds = sold * price
        face -= sold
        deposit += proceeds
        gain = proceeds - sold
        transfer = gain if name == "imr" else 0
        if transfer:
            life = term or left
            for j in range(t+1, min(n, t+life)+1):
                due[j] += transfer / life
        release = c["annual_release"][(t-1)//12] / 12 if "annual_release" in c else 0
        imr += transfer - release - due[t]
        income = coupon + interest + gain - transfer + release + due[t] - loss
        assets = face + deposit
        previous = surplus
        surplus = assets - imr - reserve[t]
        earned = income / (start_face + start_cash - start_imr)
        earned_df /= 1 + earned
        df /= 1 + i
        equal(start_face, face + principal + sold + loss, (name, t, "par"))
        equal(assets, start_face + start_cash + coupon + interest + gain - paid[t] - loss,
              (name, t, "assets"))
        equal(surplus, previous + income - paid[t] + reserve[t-1] - reserve[t],
              (name, t, "surplus"))
        equal(start_imr + transfer, imr + release + due[t], (name, t, "IMR"))
        equal(deposit, start_cash + net + proceeds, (name, t, "cash"))
        rows.append(dict(month=t, rate=rate, face_bom=start_face, deposit_bom=start_cash,
                         credit_loss=loss, coupon=coupon, principal=principal, interest=interest,
                         payment=paid[t], net=net, price=price, sold=sold, proceeds=proceeds,
                         gain=gain, face=face, deposit=deposit, assets=assets, imr_bom=start_imr,
                         transfer=transfer, opening_release=release, new_release=due[t], imr=imr,
                         reserve_bom=reserve[t-1], change=reserve[t]-reserve[t-1],
                         reserve=reserve[t], surplus=surplus,
                         earned=earned, earned_df=earned_df, market_df=df,
                         pv=surplus*earned_df, market_pv=surplus*df))
    equal(imr, 0, (name, "unreleased IMR"))
    return rows, dict(scale=scale, opening=opening, avr=avr, **metrics(rows))


def metrics(rows):
    annual = rows[11::12]
    def deficiency(value):
        return -value if value < -EPS else 0
    terminal = rows[-1]["surplus"]
    worst = min(annual, key=lambda r: r["pv"])
    return dict(terminal=terminal, terminal_pass=int(terminal >= -EPS),
                annual_pass=int(worst["pv"] >= -EPS),
                gpv=deficiency(worst["pv"]), binding=worst["month"] if worst["pv"] < -EPS else 0,
                market_gpv=deficiency(min(r["market_pv"] for r in annual)),
                monthly_gpv=deficiency(min(r["pv"] for r in rows)))


def runs():
    yield "match", "level", {}
    for path in ("level", "rise", "fall"):
        yield "mismatch", path, {}
        yield "imr", path, {}
    yield "imr", "rise", {"term": 6}
    yield "imr", "level", {"funding": -1}
    yield "negative", "level", {}
    yield "negative", "level", {"funding": -1}
    for basis in ("input", "scaled", "raw"):
        yield "reserve", "level", {"basis": basis}
    yield "recovery", "level", {}
    for path in NY:
        yield "ny", path, {}
    for path in ("down", "valley"):
        yield "ny", path, {"floor": True}
    yield "weak", "level", {}
    yield "strong", "level", {}


def calculate():
    monthly, summaries, followup = [], [], []
    blocks = {}
    for name, path, options in runs():
        rows, results = project(name, path, **options)
        variant = next((f"{k}={v}" for k, v in options.items() if v != "input"), "base")
        key = dict(case=name, scenario=path, variant=variant)
        monthly.extend(dict(**key, **r) for r in rows)
        summaries.append(dict(**key, **results))
        if name in ("weak", "strong"):
            blocks[name] = rows
        if name == "ny" and not options and results["terminal"] < -EPS:
            # At runoff market surplus equals cash. Each extra dollar compounds like the deposit.
            extra = -results["terminal"] * rows[-1]["market_df"]
            equal(project(name, path, extra=extra)[1]["terminal"], 0, (path, "top-up"))
            for points in range(1, 6):
                end = project(name, path, reduction=points)[1]["terminal"]
                followup.append(dict(scenario=path, extra_original=extra,
                                     reduction_bp=points*100, modified_terminal=end))
                if end > EPS:
                    break
            else:
                raise ValueError(f"{path} did not recover")
    combined = []
    for a, b in zip(blocks["weak"], blocks["strong"], strict=True):
        total = a["surplus"] + b["surplus"]
        # Both have zero market yield. Recalculate the pooled earned return.
        income = a["coupon"] + b["coupon"]
        capital = sum(r["face_bom"] + r["deposit_bom"] for r in (a, b))
        discount = (combined[-1]["earned_df"] if combined else 1) / (1 + income / capital)
        combined.append(dict(month=a["month"], surplus=total, earned_df=discount,
                             pv=total*discount, market_pv=total))
    summaries.append(dict(case="combined", scenario="level", variant="base",
                          scale=1, opening=0, avr=0, **metrics(combined)))
    groups = []
    for name, variant in dict.fromkeys((r["case"], r["variant"]) for r in summaries):
        group = [r for r in summaries if (r["case"], r["variant"]) == (name, variant)]
        if name == "ny" and variant != "base":
            continue  # floor sensitivity only
        worst = max(group, key=lambda r: r["gpv"])
        groups.append(dict(case=name, variant=variant, scenarios=len(group),
                           terminal_pass=min(r["terminal_pass"] for r in group),
                           annual_pass=min(r["annual_pass"] for r in group),
                           indicated=worst["gpv"], driver=worst["scenario"] if worst["gpv"] > EPS else "-"))
    return dict(monthly=monthly, summary=summaries, groups=groups, followup=followup)


def render(rows):
    def fmt(x):
        if isinstance(x, float):
            if not isfinite(x):
                raise ValueError("nonfinite result")
            return f"{x:.12f}" if abs(x) >= 5e-13 else "0"
        return str(x)
    return [{k: fmt(v) for k, v in row.items()} for row in rows]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--write", action="store_true", help="replace local reference tables")
    args = parser.parse_args()
    print(__doc__)
    from verify import checks
    from acceptance import check
    check(HERE / "acceptance.csv", __doc__)
    tables = calculate()
    checks(tables, equal, project)
    for name, rows in tables.items():
        path = HERE / (name + ".csv")
        data = render(rows)
        if args.write:
            with path.open("w", newline="") as f:
                print("#", __doc__, file=f)
                writer = csv.DictWriter(f, fieldnames=data[0], lineterminator="\n")
                writer.writeheader()
                writer.writerows(data)
        with path.open(newline="") as f:
            if f.readline().strip() != "# " + __doc__:
                raise ValueError(f"{path.name} disclaimer")
            reader = csv.DictReader(f)
            if reader.fieldnames != list(data[0]):
                raise ValueError(f"{path.name} header")
            for line, (found, expected) in enumerate(zip(reader, data, strict=True), 3):
                if found.keys() != expected.keys() or None in found.values():
                    raise ValueError(f"{path.name}:{line} row width")
                for field, value in expected.items():
                    label = (path.name, line, field)
                    if isinstance(rows[line-3][field], float):
                        equal(float(found[field]), float(value), label)
                    elif found[field] != value:
                        raise ValueError(f"{label} expected {value}")
        print(f"PASS {name}: {len(rows)} rows")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, ArithmeticError, OSError, KeyError) as error:
        raise SystemExit(f"FAIL {error}")
