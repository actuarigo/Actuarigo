"""Independent December 14 CF2a and CF2b component checks for the hand ledger."""
import csv
from fractions import Fraction


def backing(total, nonadmitted, avr, book, accrued, cash):
    # AVR is disclosed only. Neither the target nor the asset supply includes it.
    admitted = total - nonadmitted
    target = 100 + admitted
    available = book + accrued + cash
    assets = min(target, available)
    scale = Fraction(assets, available)
    return dict(admitted=admitted, target=target, scale=scale,
                book=book*scale, accrued=accrued*scale, cash=cash*scale,
                gap=target-assets, surplus=assets-target)


def ledger(opening, releases, event, term):
    # These fixtures have one eligible sale in month 1 or an opening schedule.
    previous = opening
    for month, release in enumerate(releases, 1):
        opening -= release
        # Compute unexpired principal directly, independently of the roll-forward.
        unpaid = event * Fraction(max(0, term-month+1), term)
        balance = opening + unpaid
        admitted = max(balance, min(0, opening))
        installment = Fraction(event, term) if 1 < month <= term+1 else 0
        effect = (event if month == 1 else 0) - (admitted - previous)
        yield month, dict(release=release+installment, balance=balance,
                          admitted=admitted, surplus_effect=effect)
        previous = admitted


def references():
    yield "positive", 0, backing(5, 0, 9, 110, 2, 8)
    yield "short", 0, backing(-8, -3, 0, 90, 0, 0)
    for case, rows in (
        ("gain", ledger(0, [0]*4, Fraction(104-98, 2), 3)),
        ("loss", ledger(0, [0]*3, -6, 2)),
        ("opening", ledger(-4, [-2, -2], 0, 1)),
    ):
        for month, fields in rows:
            yield case, month, fields


def check(path, disclaimer):
    expected = ((case, str(month), field, value)
                for case, month, fields in references() for field, value in fields.items())
    with path.open(newline="") as source:
        if source.readline().strip() != "# " + disclaimer:
            raise ValueError("acceptance.csv disclaimer")
        reader = csv.reader(source)
        if next(reader, None) != ["case", "month", "field", "value"]:
            raise ValueError("acceptance.csv header")
        for count, (row, (case, month, field, value)) in enumerate(zip(reader, expected, strict=True), 1):
            if len(row) != 4 or row[:3] != [case, month, field] or Fraction(row[3]) != value:
                raise ValueError(f"acceptance.csv:{count+2} {row} expected {case} {month} {field} {value}")
    print(f"PASS acceptance: {count} component values")
