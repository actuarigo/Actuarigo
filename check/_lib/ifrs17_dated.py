"""Raw IFRS 17 contingent dividends and dated held service (ACT-216).

Run: python3 check/independent_ifrs17.py --dated ROOT [MODEL]
Set ACTUARIGO_BIN to reuse a built executable. --evidence writes comparison CSV.
--scope checks dated treaties limited to existing or new business instead, and
reports every failing comparison.
The raw inputs live in testdata/reporting/ifrs17/act216. Only the observed side
reads signed-close outputs.
"""
import argparse
import csv
from math import copysign, fsum
import os
from pathlib import Path
import re
import subprocess
import sys

import yaml

from . import ifrs17_dated_raw as raw
from .ebs_raw import compare
from .model import paths, engine, GO_RUN
from .scratch import mkdtemp


# Whether the ordinary gate (check/independent_ifrs17.py with no --dated) also runs
# the scoped treaties. --dated . --scope runs them alone either way.
SCOPE_IN_GATE = True

RESULT_ERRORS = (OSError, KeyError, ValueError, TypeError)


class Gate:
    """Compares, and stops at the first failure unless keep_going collects them."""

    def __init__(self, verbose, keep_going=False):
        self.keep_going = keep_going
        self.failures = []
        self.results = []
        self.worst = 0
        self.controls = []
        self.verbose = verbose

    def __call__(self, label, want, got, rounding=0):
        # Policy detail prints ten decimals. Allow half the last place
        # alongside the standard 1e-9 relative comparison.
        got = float(got)
        difference = got - want
        checked = got - copysign(min(abs(difference), rounding), difference)
        self.results.append((label, want, got, abs(difference), abs(difference) / max(1, abs(want))))
        try:
            self.worst = max(self.worst, compare(want, checked, label))
        except ValueError as error:
            self.fail(label, error)

    def fail(self, label, error):
        if not self.keep_going:
            raise error
        self.failures.append((label, " ".join(str(error).split())))

    def attempt(self, label, check):
        """Runs a check that may find its result missing or malformed."""
        try:
            return check()
        except RESULT_ERRORS as error:
            self.fail(label, error)

    def failure_groups(self):
        """The failures by comparison, its months together: count and first error."""
        groups = {}
        for label, error in self.failures:
            groups.setdefault(re.sub(r" month \d+", "", label), []).append(error)
        return [f"{name}: {len(errors)} failing. {errors[0]}" for name, errors in groups.items()]

    def show(self, line):
        if self.verbose:
            print(line)

    def rejects(self, label, check):
        end = len(self.results)
        try:
            check()
        except (ValueError, KeyError, OSError, TypeError):
            del self.results[end:]
            self.controls.append(label)
            return
        raise ValueError(f"negative control unexpectedly passed: {label}")


def positive(label, value):
    if not value > 1:
        raise ValueError(f"{label} must materially exercise the fixture, got {value}")


def file_yaml(folder, name, body):
    path = folder / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(yaml.safe_dump(body, sort_keys=False))
    return path


def assumption_file(folder, line, assumptions, rate, par=False):
    file = f"{line}-mortality.csv"
    with (folder / file).open("w", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(("sex", "issue_age", "policy_year", "rate"))
        writer.writerows(("M", age, year, assumptions["annual_mortality"])
                         for age in range(40, 43) for year in range(1, 5))
    basis = dict(format_version=2, discount_rate=rate, mortality={"table": file},
                 lapse={"rates_by_policy_year": [assumptions["annual_lapse"]]})
    if par:
        basis.update(maturity_age=assumptions["maturity_age"],
                     cash_values={"pct_of_face": {"by_policy_year": assumptions["cash_value_fractions"],
                                                  "interpolate": True}},
                     lapse_at_horizon=assumptions.get("lapse_at_horizon", False),
                     dividends=dict(method="scale", scale={"table": "scale.csv"},
                                    first_dividend_year=1, terminal_dividend_from_year=1,
                                    terminal_dividend_on_maturity=assumptions["terminal_on_maturity"],
                                    terminal_dividend_per_1000_by_policy_year=[assumptions["terminal_per_1000"]]))
        (folder / "scale.csv").write_text("issue_age,policy_year,rate\n" + "".join(
            f"40,{year},{assumptions['dividend_per_1000']}\n" for year in range(1, 4)))
    return file_yaml(folder, f"{line}.yaml", basis).name


FIELDS = ("id", "sex", "issue_age", "issue_date", "face", "policy_count", "premium_mode",
          "pay_years", "modal_premium", "dividend_option", "coverage_years")


def write_inforce(folder, line, policies, assumptions, first, par=False):
    with (folder / f"{line}.csv").open("w", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=FIELDS)
        writer.writeheader()
        for key, p in policies.items():
            if raw.month(p["issue_date"]) >= first:
                continue
            if par:
                count = p["policy_count"]
            else:
                count = raw.term(p, assumptions, first, 1)[0]["lives"]
            if count > 0:
                writer.writerow(dict(p, id=key, sex="M", premium_mode=p.get("premium_mode", "monthly"),
                                     policy_count=count,
                                     dividend_option="cash" if par else ""))


def make_model(folder, dates, years, rate, timing, lines, product):
    file_yaml(folder, "layout.yaml", dict(name="Synthetic IFRS 17", file=dict(
        type="delimited", delimiter=",", header=True), fields={key: {"column": key} for key in FIELDS}))
    file_yaml(folder, "entities.yaml", {"entities": [{"name": "co", "year_end": "12-31"}]})
    file_yaml(folder, "blocks.yaml", {"blocks": [dict(name="policies", entity="co",
                                                     fungibility="pooled", lines=list(lines))]})
    for d in dates:
        file_yaml(folder, f"market-{d}.yaml", dict(valuation_date=d, curves=[
            dict(name="rf", source="Synthetic flat curve", values={"1m": rate, "3y": rate})]))
    file_yaml(folder, "valuations/ifrs17.yaml", dict(
        basis="ifrs17", first_valuation_date=dates[0], horizon_years=years, closes="closes",
        settings=dict(current_curve="rf", ra_method="supplied", ra_supplied={"share": 0}),
        at_close={str(d): {"market": f"../market-{d}.yaml"} for d in dates}))
    return file_yaml(folder, "projection.yaml", dict(
        valuation_date=dates[0], horizon_years=years, time_step="monthly", cash_flow_timing=timing,
        valuations=[dict(name="ifrs17", file="valuations/ifrs17.yaml")],
        structure=dict(entities="entities.yaml", blocks="blocks.yaml"), lines_of_business=[
            dict(name=line, product=product, inforce=f"{line}.csv", inforce_layout="layout.yaml",
                 assumptions=f"{line}.yaml", **extra) for line, extra in lines.items()]))


def node(folder, name):
    path = folder / "results" / (name.replace("/", "__").replace("=", "-") + ".scalars.yaml")
    result = yaml.safe_load(path.read_text())
    if result["node"] != name or len(result["scalars"]) != 1:
        raise ValueError(f"{path}: expected a single scalar for {name}")
    return result


def scalar(result):
    return result["scalars"][0]["value"]


def check_path(gate, label, result, want):
    values = result["monthly_path"]
    if len(values) != len(want) + 1:
        raise ValueError(f"{label}: expected {len(want)} months with a leading zero")
    for index, (x, y) in enumerate(zip([0, *want], values, strict=True)):
        gate(f"{label} month {index}", x, y)


def check_unit(close, product, expected_ids, carried_ids=()):
    unit = f"policies/{product}/2025/other/co"
    with (close / "groups.csv").open(newline="") as stream:
        found = [(r["id"], r["unit"]) for r in csv.DictReader(line for line in stream if not line.startswith("#"))
                 if not r["unit"].startswith("held/")]
    must = {(id_, unit) for id_ in expected_ids}
    allowed = must | {(id_, unit) for id_ in carried_ids}
    if len(found) != len(set(found)) or not must <= set(found) <= allowed:
        raise ValueError(f"{close}: expected records {sorted(expected_ids)} in {unit}, found {sorted(found)}")
    return unit


def compare_part(gate, close, label, prefix, part, want, monthly=None):
    result = node(close, f"ifrs17/{prefix}/{part}")
    gate(f"{label} {part} PV", want, scalar(result))
    if monthly is not None:
        check_path(gate, f"{label} {part}", result, monthly)
    return result


def dividend_cases(gate, root, model, work, inputs, rate, timing, run_close):
    date, years = inputs["date"], inputs["horizon_years"]
    first, months = raw.month(date) + 1, 12 * years
    pv = {}
    for case, terms in inputs["cases"].items():
        folder = work / case
        folder.mkdir()
        basis = dict(inputs, count_month=first, terminal_on_maturity=False) | terms
        maturity = basis["terminal_on_maturity"]
        elections = maturity if isinstance(maturity, list) else [maturity]
        policies = {}
        for number, election in enumerate(elections, 1):
            line = f"whole{number}"
            policy = dict(inputs["policy"], policy_count=inputs["policy"]["policy_count"] / len(elections))
            policies[line] = policy
            assumption_file(folder, line, dict(basis, terminal_on_maturity=election), rate, par=True)
            write_inforce(folder, line, {line: policy}, basis, first, par=True)
        individual = {line: list(raw.whole_life(policy, basis, first, months, election))
                      for (line, policy), election in zip(policies.items(), elections, strict=True)}
        expected = raw.total_paths(individual.values())
        shift = fsum(row["contingent"] * raw.discount(rate, t + timing) for t, row in enumerate(expected))
        projection = make_model(folder, [date], years, rate, timing,
                                {line: {} for line in policies}, "whole_life")
        close = run_close(root, model, projection, str(date), None)
        unit = check_unit(close, "whole_life", policies)
        output = folder / "projection-output"
        project(root, model, projection, output)
        for line, flows in individual.items():
            projected = [dict(row, surrenders=row["contractual"] + row["surrender_terminal"]
                              + row["maturity"] + row["horizon_cash"] + row["horizon_terminal"])
                         for row in flows]
            detail(gate, output / line / f"{line}_cashflows.csv", projected,
                   {"lives": "inforce_bom", "deaths": "deaths", "death": "death_benefits",
                    "surrenders": "surrenders"})
        pv[case] = {}
        for part in ("claims", "investment_component"):
            total = fsum(row[part] * raw.discount(rate, t + timing)
                         + row[f"horizon_{part}"] * raw.discount(rate, t + 1)
                         for t, row in enumerate(expected))
            path = [row[part] + row[f"horizon_{part}"] for row in expected]
            pv[case][part] = total
            for step in ("fcf_current", "fcf_locked"):
                result = compare_part(gate, close, f"{case} {step}", f"{step}/unit={unit}", part, total, path)
            if case == "contingent":
                move = -shift if part == "claims" else shift
                bad = dict(result, scalars=[{"value": scalar(result) + move}])
                gate.rejects(f"contingent amount misclassified in {part}",
                             lambda: compare(total, scalar(bad), part))
                if part == "claims":
                    for description, value in [("NaN", float("nan")), ("infinite", float("inf"))]:
                        gate.rejects(f"{description} scalar", lambda: compare(total, value, part))
                    gate.rejects("missing result", lambda: node(close, "ifrs17/missing"))
                    gate.rejects("missing scalar field", lambda: scalar({"scalars": [{}]}))
                    gate.rejects("empty population", lambda: detail(gate, output / "whole1/whole1_cashflows.csv", [], {}))
                    gate.rejects("empty claims path", lambda: check_path(gate, part, {"monthly_path": []}, path))
        if case == "contingent":
            positive("concurrent deaths and surrenders", min(expected[0]["death"], expected[0]["lapses"]))
            positive("discounted contingent amount", shift)
            gate.show(f"Dividend recognition reclassification {shift:.9f}")
        if case == "horizon":
            positive("terminal paid at the horizon", expected[-1]["horizon_contingent"])
        if case == "mixed":
            positive("mixed contingent amount", expected[0]["contingent"])
            positive("mixed eligible amount", expected[0]["surrender_terminal"] - expected[0]["contingent"])
        gate.show(f"Whole life {case:17} claims {pv[case]['claims']:.9f}  investment "
              f"{pv[case]['investment_component']:.9f}")


def held_components(ceded, rate, timing):
    def pv(col, tau):
        return fsum(row[col] * raw.discount(rate, t + tau) for t, row in enumerate(ceded))

    return dict(premiums=pv("premiums", timing) + pv("initial_premium", 0),
                claims=pv("claims", timing),
                expenses=pv("allowance", timing) + pv("commission", 0) + pv("recapture", 1),
                cu_future=pv("cu_future", 0))


def compare_held(gate, close, label, unit, ceded, pvs, controls):
    for step in ("held_fcf_current", "held_fcf_locked"):
        prefix = f"{step}/unit={unit}"
        for part in ("premiums", "claims", "expenses", "cu_future"):
            columns = {"premiums": ("premiums", "initial_premium"),
                       "expenses": ("allowance", "commission", "recapture")}
            path = [fsum(r[key] for key in columns.get(part, (part,))) for r in ceded]
            checked = gate.attempt(f"{label} {step} {part}", lambda: compare_part(
                gate, close, f"{label} {step}", prefix, part, pvs[part], path if step == "held_fcf_locked" else path[:12]))
            if controls and step == "held_fcf_locked" and part == "cu_future":
                for title, index, added in controls:
                    bad = dict(checked, monthly_path=list(checked["monthly_path"]))
                    bad["monthly_path"][index + 1] += added
                    gate.rejects(title, lambda: check_path(gate, label, bad, path))


def expected_held(policies, cfg, date, treaty, rate, timing, previous, scope="all"):
    """A close's expected held flows and margin, from raw terms and the prior close's."""
    first, months = raw.month(date) + 1, 12 * cfg["horizon_years"]
    individual = [raw.term(policy, cfg, first, months) for policy in policies.values()]
    by_policy = [list(raw.coinsurance(policy, flows, date, treaty, rate, timing, scope))
                 for policy, flows in zip(policies.values(), individual, strict=True)]
    ceded = raw.total_paths(by_policy)
    pvs = held_components(ceded, rate, timing)
    fcf = pvs["claims"] + pvs["expenses"] - pvs["premiums"]
    n = raw.month(date) - raw.month(previous["date"]) if previous else 0
    provided = fsum(r["cu_future"] for r in previous["ceded"][:n]) if previous else 0
    accretion = previous["closing"] * (1 / raw.discount(rate, n) - 1) if previous else 0
    before = previous["closing"] + accretion if previous else -fcf
    release = (before * provided / (provided + pvs["cu_future"]) if pvs["cu_future"] else before) if previous else 0
    return dict(date=date, first=first, individual=individual, gross=raw.total_paths(individual),
                by_policy=by_policy, ceded=ceded, pvs=pvs, fcf=fcf, new=0 if previous else -fcf,
                accretion=accretion, provided=provided, before=before, release=release, closing=before - release)


def held_line(label, held):
    return (f"{label} FCF {held['fcf']:.6f} provided {held['provided']:.6f} future {held['pvs']['cu_future']:.6f} "
            f"before {held['before']:.9f} release {held['release']:.9f} closing {held['closing']:.9f}")


def compare_margin(gate, close, label, held, want):
    """The held CSM's opening, movements and close, and the balances it enters."""
    prefix = f"held_csm/unit={held}"
    result = {}
    for part, expected in dict(new=want["new"], accretion=want["accretion"],
                               model_setup=0, experience=0, non_economic=0,
                               release=want["release"], csm=want["closing"], loss_component=0).items():
        name = f"ifrs17/{prefix}" if part == "csm" else f"ifrs17/{prefix}/{part}"
        result[part] = gate.attempt(f"{label} held {part}", lambda: scalar(node(close, name)))
        if result[part] is not None:
            gate(f"{label} held {part}", expected, result[part])
    if result["csm"] is not None and result["release"] is not None:
        gate(f"{label} held margin before release", want["before"], result["csm"] + result["release"])
    for title, name, expected in (("fulfillment cash flows", "held_fcf_current", want["fcf"]),
                                  ("risk adjustment", "held_ra", 0),
                                  ("remaining coverage", "held_lrc", want["fcf"] + want["closing"])):
        gate.attempt(f"{label} held {title}", lambda: gate(
            f"{label} held {title}", expected, scalar(node(close, f"ifrs17/{name}/unit={held}"))))
    return result


def held_cases(gate, root, model, work, cfg, rate, timing, run_close):
    years, policies = cfg["horizon_years"], cfg["policies"]
    cfg = dict(cfg, count_month=raw.month(cfg["dates"][0]) + 1)
    for case, changes in cfg["cases"].items():
        dates = cfg["dates"] if case == "dated" else cfg["dates"][:2]
        folder = work / case
        folder.mkdir()
        treaty = {key: value for key, value in (cfg["treaty"] | changes).items() if value is not None}
        file_yaml(folder, "treaty.yaml", {"treaties": [treaty]})
        assumption_file(folder, "term", cfg, rate)
        projection = make_model(folder, dates, years, rate, timing, {
            "term": dict(reinsurance="treaty.yaml", reserve_method="pv_cash_flows")
        }, "term")
        previous = None
        for date in dates:
            want = expected_held(policies, cfg, date, treaty, rate, timing, previous)
            first, individual, gross, ceded = (want[key] for key in ("first", "individual", "gross", "ceded"))
            write_inforce(folder, "term", policies, cfg, first)
            close = run_close(root, model, projection, str(date), str(previous["date"]) if previous else None)
            label = f"{case} {date}"
            live_ids = [id_ for id_, flows in zip(policies, individual, strict=True) if flows[0]["lives"]]
            unit = check_unit(close, "term", live_ids, policies if previous else ())
            for part in ("claims", "premiums", "cu_future"):
                tau = 0 if part == "cu_future" else timing
                total = fsum(r[part] * raw.discount(rate, t + tau) for t, r in enumerate(gross))
                compare_part(gate, close, label + " gross", f"fcf_current/unit={unit}", part, total)
            cohort = treaty.get("effective", dates[0]).year
            held = f"held/{treaty['name']}/{cohort}/co"
            controls = []
            if case == "dated" and date == dates[0]:
                compare_ceded_detail(gate, root, model, projection, first, policies, individual, want["by_policy"])
                active = [t for t, row in enumerate(ceded) if row["cu_future"] > 0]
                blended_share = (fsum(ceded[t]["cu_future"] for t in active)
                                 / fsum(gross[t]["cu_future"] for t in active))
                start, last = active[0], active[-1]
                wrong_units = gross[start]["cu_future"] * blended_share - ceded[start]["cu_future"]
                positive("period-wide share mutation magnitude", abs(wrong_units))
                controls = [("service before inception", start - 1, 10000),
                            ("service after recapture", last + 1, 10000),
                            ("period-wide ceded share", start, wrong_units)]
                positive("held units in commencement month", ceded[start]["cu_future"])
                positive("inception commission", ceded[start]["commission"])
                positive("recapture payment magnitude", abs(ceded[last]["recapture"]))
            compare_held(gate, close, label, held, ceded, want["pvs"], controls)
            result = compare_margin(gate, close, label, held, want)
            if case == "dated" and date == dates[2]:
                positive("partial coverage held release magnitude", abs(want["release"]))
                gate.rejects("incorrect held release", lambda: compare(want["release"], result["release"] + 77, label))
            gate.show(held_line(f"Held {case:8} {date}", want))
            previous = want


def main(argv, run_close):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", nargs="?", default=".")
    parser.add_argument("model", nargs="?")
    parser.add_argument("--evidence", type=Path)
    parser.add_argument("--scope", action="store_true", help="check dated treaties with applies_to")
    args = parser.parse_args(argv)
    root, model = paths([sys.argv[0], args.root] + ([args.model] if args.model else []))
    check(root, model, run_close, evidence=args.evidence, verbose=True, scope=args.scope)


def check(root, model, run_close, evidence=None, verbose=False, scope=False):
    inputs = yaml.safe_load((Path(root) / "testdata/reporting/ifrs17/act216/inputs.yaml").read_text())
    work = Path(mkdtemp(prefix="act216_"))
    if not os.environ.get("ACTUARIGO_BIN"):
        binary = work / "actuarigo"
        subprocess.run(["go", "build", "-o", str(binary), GO_RUN[-1]], cwd=root, check=True)
        os.environ["ACTUARIGO_BIN"] = str(binary)
    gate, scoped = Gate(verbose), Gate(verbose, keep_going=True)
    try:
        if not scope:
            dividend_cases(gate, root, model, work, inputs["whole_life"], inputs["rate"], inputs["timing"], run_close)
            held_cases(gate, root, model, work, inputs["coinsurance"], inputs["rate"], inputs["timing"], run_close)
        if scope or SCOPE_IN_GATE:
            scope_cases(scoped, root, model, work, inputs, run_close)
            edge_cases(scoped, root, model, work, inputs)
    finally:
        if evidence:
            with evidence.open("w", newline="") as stream:
                writer = csv.writer(stream)
                writer.writerow(("comparison", "expected", "observed", "absolute_error", "scaled_relative_error"))
                writer.writerows(gate.results + scoped.results)
    if gate.results:
        gate.show(f"PASS ACT-216 raw-input gate: {len(gate.results)} comparisons, worst {gate.worst:.3g}")
    if gate.controls:
        gate.show(f"PASS {len(gate.controls)} negative controls: " + ", ".join(gate.controls))
    if scoped.failures:
        for line in scoped.failure_groups():
            gate.show("Scoped failure: " + line)
        raise ValueError(f"{len(scoped.failures)} scoped treaty failures, {len(scoped.results)} values compared. "
                         f"First: {scoped.failures[0][1]}")
    if scoped.results:
        gate.show(f"PASS ACT-216 scoped treaties: {len(scoped.results)} comparisons, worst {scoped.worst:.3g}")


def project(root, model, projection, directory):
    cmd = engine(model, GO_RUN + ["-projection", str(projection), "-out", str(directory),
                                  "-nonforfeiture", "none", "-financials", "none",
                                  "-seriatim", "-detail", "all"])
    run = subprocess.run(cmd, cwd=root, capture_output=True, text=True)
    if run.returncode:
        raise ValueError(f"standalone projection failed: {run.stderr[-1500:]} {run.stdout[-800:]}")


def detail(gate, path, expected, fields):
    with path.open(newline="") as stream:
        actual = list(csv.DictReader(line for line in stream if not line.startswith("#")))
    if not expected or len(actual) != len(expected):
        raise ValueError(f"{path}: expected {len(expected)} monthly detail rows, found {len(actual)}")
    for index, (want, got) in enumerate(zip(expected, actual, strict=True), 1):
        if int(got["month"]) != index:
            raise ValueError(f"{path}: detail row out of order at month {index}")
        for source, output in fields.items():
            gate(f"{path.parents[2].name} {path.parents[1].name} {path.stem} month {index} {output}", want[source],
                 got[output], rounding=5e-11)


def scope_setup(inputs):
    """The scoped fixture's assumptions, policies and one treaty per scope."""
    scope_inputs, cfg = inputs["scope"], inputs["coinsurance"]
    cfg = dict(cfg, count_month=raw.month(cfg["dates"][0]) + 1)
    policies = {id_: dict(cfg["policies"]["long"], issue_date=date, face=face)
                for (id_, date), face in zip(scope_inputs["issue_dates"].items(), (8000, 16000, 24000), strict=True)}
    treaties = {scope: dict(cfg["treaty"], applies_to=scope, effective=scope_inputs["effective"],
                            recapture_date=scope_inputs["recapture_date"])
                for scope in ("inforce_only", "new_business_only")}
    return scope_inputs["dates"], cfg, policies, treaties


def scope_cases(gate, root, model, work, inputs, run_close):
    rate, timing = inputs["rate"], inputs["timing"]
    dates, cfg, policies, treaties = scope_setup(inputs)
    for scope, treaty in treaties.items():
        folder = work / scope
        folder.mkdir()
        file_yaml(folder, "treaty.yaml", {"treaties": [treaty]})
        assumption_file(folder, "term", cfg, rate)
        projection = make_model(folder, dates, cfg["horizon_years"], rate, timing, {
            "term": dict(reinsurance="treaty.yaml", reserve_method="pv_cash_flows")
        }, "term")
        held = f"held/{treaty['name']}/{treaty['effective'].year}/co"
        members = sorted(f"{key}@{treaty['name']}" for key, p in policies.items()
                         if raw.cession_share(p, treaty, scope, dates[0]))
        previous = None
        for date in dates:
            label = f"{scope} {date}"
            want = expected_held(policies, cfg, date, treaty, rate, timing, previous, scope)
            write_inforce(folder, "term", policies, cfg, want["first"])
            close = run_close(root, model, projection, str(date), str(previous["date"]) if previous else None)
            gate.attempt(f"{label} standalone detail", lambda: compare_ceded_detail(
                gate, root, model, projection, want["first"], policies, want["individual"], want["by_policy"]))
            for policy_id, ceded in zip(policies, want["by_policy"], strict=True):
                gate.show(f"Scope {label} {policy_id} share {ceded[0]['share']:.9f}")
            gate.show(held_line(f"Scope {label}", want))
            gate.attempt(f"{label} held members", lambda: check_members(close, held, members))
            compare_held(gate, close, label, held, want["ceded"], want["pvs"], [])
            compare_margin(gate, close, label, held, want)
            previous = want


def edge_cases(gate, root, model, work, inputs):
    """Standalone projections of policies issued on either side of an effective date."""
    edges, (_, cfg, _, treaties) = inputs["scope"]["edges"], scope_setup(inputs)
    date, sales, rate, timing = edges["date"], edges["sales"], inputs["rate"], inputs["timing"]
    terms = cfg["policies"]["long"]
    records = {id_: dict(terms, issue_date=issued) for id_, issued in edges["issue_dates"].items()}
    start = raw.month(sales["from"])
    issued = {f"1_{day:%Y%m}": dict(terms, issue_date=day, policy_count=sales["policies_per_month"])
              for day in map(raw.calendar, range(start, start + sales["months"]))}
    first = raw.month(date) + 1
    for scope, base in treaties.items():
        for name, dates in edges["treaties"].items():
            treaty = dict(base, **dates)
            folder = work / f"edge-{name}-{scope}"
            folder.mkdir()
            file_yaml(folder, "treaty.yaml", {"treaties": [treaty]})
            assumption_file(folder, "term", cfg, rate)
            projection = make_model(folder, [date], cfg["horizon_years"], rate, timing, {
                "term": dict(reinsurance="treaty.yaml", reserve_method="pv_cash_flows")
            }, "term")
            model_file = yaml.safe_load(projection.read_text())
            model_file["lines_of_business"].append(dict(name="sales", new_sales_of="term", new_business="sales.yaml"))
            projection.write_text(yaml.safe_dump(model_file, sort_keys=False))
            blocks = yaml.safe_load((folder / "blocks.yaml").read_text())
            blocks["blocks"][0]["lines"].append("sales")
            file_yaml(folder, "blocks.yaml", blocks)
            write_inforce(folder, "term", records, cfg, first)
            cell = dict({key: value for key, value in terms.items() if key not in ("issue_date", "policy_count")},
                        sex="M", premium_mode="monthly", weight=1)
            with (folder / "cells.csv").open("w", newline="") as stream:
                csv.writer(stream).writerows((cell, cell.values()))
            file_yaml(folder, "sales.yaml", dict(cells="cells.csv", cells_layout="builtin:standard", issues=[{
                "from": f"{sales['from']:%Y-%m}", "to": f"{raw.calendar(start + sales['months'] - 1):%Y-%m}",
                "policies_per_month": sales["policies_per_month"]}]))
            policies = records | issued
            gross = [raw.term(p, cfg, first, 12 * cfg["horizon_years"]) for p in policies.values()]
            ceded = [list(raw.coinsurance(p, flows, date, treaty, rate, timing, scope))
                     for p, flows in zip(policies.values(), gross, strict=True)]
            for policy_id, rows in zip(policies, ceded, strict=True):
                for row in rows:
                    if row["start_month_value"]:
                        gate.show(f"Reported only, {folder.name} {policy_id}: initial premium "
                                  f"{abs(row['initial_premium']):.6f} on the reserve carried into the month, "
                                  f"{row['start_month_value']:.6f} if it valued the ceded flows from that month")
            gate.attempt(f"{folder.name} standalone detail", lambda: compare_ceded_detail(
                gate, root, model, projection, first, policies, gross, ceded, sales=issued))


def check_members(close, held, expected):
    with (close / "groups.csv").open(newline="") as stream:
        observed = sorted(row["id"] for row in csv.DictReader(line for line in stream if not line.startswith("#"))
                          if row["unit"] == held)
    if observed != expected:
        raise ValueError(f"expected held members {expected}, observed {observed}")


def compare_ceded_detail(gate, root, model, projection, first, policies, gross, ceded, sales=()):
    output = projection.parent / f"projection-{raw.calendar(first)}"
    project(root, model, projection, output)
    for policy_id, direct, held in zip(policies, gross, ceded, strict=True):
        expected = [dict(r, lives=g["lives"], gross_claims=g["claims"])
                    for r, g in zip(held, direct, strict=True)]
        fields = {"lives": "inforce_bom", "gross_claims": "death_benefits", "share": "quota_share",
                  "premiums": "quota_ceded_premiums", "claims": "quota_ceded_death_benefits",
                  "initial_premium": "quota_initial_premium", "commission": "quota_ceding_commission",
                  "recapture": "quota_recapture_payment"}
        detail(gate, output / ("sales" if policy_id in sales else "term") / f"{policy_id}_cashflows.csv", expected, fields)
