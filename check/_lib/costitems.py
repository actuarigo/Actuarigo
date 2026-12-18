"""The expenses' and commissions' items (EC1: expenses.items, commissions.items) read as the
rates the independent checks compute with.

Each reader returns the raw YAML value of the first item that matches (a number, a list by
policy year, or a varies-by rule list, as the file holds it), else the default: the items'
own blanks are a base of per_policy (expenses) or premium (commissions), counts_as
maintenance, a rate of 0, and every policy year.

- expense(basis, counts_as, on): the rate of the first expense item that counts as
  counts_as ("maintenance" or "acquisition") and is charged on `on` ("per_policy",
  "per_1000_face", "premium", "account_value").
- expense_inflation(basis): the first expense item's inflation (the engine's one index).
- commission(basis, on, years): the rate of the first commission item charged on `on`
  ("premium", "account_value", "premium_up_to_target", "premium_excess_of_target") and
  paid in `years`: "first" (to policy year 1), "renewal" (from policy year 2) or "all"
  (neither bound).
- with_items(basis, expenses=None, commissions=None): a copy of basis with its lists
  replaced (the converter's item order and names), for a check that writes a basis.
"""

import copy

EXPENSE_BLANK = "per_policy"
COMMISSION_BLANK = "premium"


def _items(basis, block):
    b = (basis or {}).get(block) or {}
    return b.get("items") or []


def rate_of(item):
    """An item's rate: rate_by_policy_year when it has one, else rate (0 when blank)."""
    if "rate_by_policy_year" in item:
        return item["rate_by_policy_year"]
    return item.get("rate", 0) if item.get("rate") is not None else 0


def expense(basis, counts_as, on, default=0.0):
    for it in _items(basis, "expenses"):
        if (it.get("counts_as") or "maintenance") == counts_as and (it.get("charged_on") or EXPENSE_BLANK) == on:
            return rate_of(it)
    return default


def expense_inflation(basis, default=0.0):
    for it in _items(basis, "expenses"):
        if it.get("inflation") is not None:
            return it["inflation"]
    return default


def _years(it):
    return it.get("from_policy_year") or 1, it.get("to_policy_year")


def commission(basis, on, years="all", default=0.0):
    for it in _items(basis, "commissions"):
        if (it.get("charged_on") or COMMISSION_BLANK) != on:
            continue
        frm, to = _years(it)
        if years == "first" and to == 1 or years == "renewal" and frm == 2 or years == "all" and frm == 1 and to is None:
            return rate_of(it)
    return default


def premium_tax(basis, default=0.0):
    return ((basis or {}).get("expenses") or {}).get("premium_tax", default)


def with_items(basis, expenses=None, commissions=None):
    out = copy.deepcopy(basis)
    if expenses is not None:
        out.setdefault("expenses", {})["items"] = expenses
    if commissions is not None:
        out.setdefault("commissions", {})["items"] = commissions
    return out


def _nonzero(v):
    if isinstance(v, list):
        return any(_nonzero(x.get("value") if isinstance(x, dict) else x) for x in v)
    return bool(v)


def any_cost(basis):
    """Whether any expense or commission item charges something (a rate or an inflation not 0)."""
    return any(_nonzero(rate_of(it)) or _nonzero(it.get("inflation")) for blk in ("expenses", "commissions") for it in _items(basis, blk))


def scaled(basis, block, counts_as, on, factor):
    """basis' items of a block with the first matching item's rate times factor (an operator
    on one item, written out: a list in a file over a base is replaced whole)."""
    items = copy.deepcopy(_items(basis, block))
    for it in items:
        if block == "commissions" or (it.get("counts_as") or "maintenance") == counts_as:
            if (it.get("charged_on") or (EXPENSE_BLANK if block == "expenses" else COMMISSION_BLANK)) == on:
                it["rate"] = it.get("rate", 0) * factor
                break
    return items


def items_yaml(block, items):
    """A block's items as YAML text, for a file over a base."""
    import yaml
    return yaml.safe_dump({block: {"items": items}}, sort_keys=False)


def view(basis):
    """Every rate the converter's items carry, by a name of its own (the audit workbooks'
    reader): each the first matching item's raw value, else 0 (a list by policy year: [])."""
    return dict(
        maint_per_policy=expense(basis, "maintenance", "per_policy"),
        maint_premium=expense(basis, "maintenance", "premium"),
        maint_av=expense(basis, "maintenance", "account_value"),
        inflation=expense_inflation(basis),
        premium_tax=premium_tax(basis),
        acq_per_policy=expense(basis, "acquisition", "per_policy"),
        acq_per_1000=expense(basis, "acquisition", "per_1000_face"),
        acq_premium=expense(basis, "acquisition", "premium"),
        comm_first=commission(basis, "premium", "first"),
        comm_renewal=commission(basis, "premium", "renewal", []),
        comm_first_av=commission(basis, "account_value", "first"),
        comm_renewal_av=commission(basis, "account_value", "renewal", []),
        comm_target=commission(basis, "premium_up_to_target", "all", []),
        comm_excess=commission(basis, "premium_excess_of_target", "all", []),
    )
