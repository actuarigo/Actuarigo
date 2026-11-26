"""Independent check of the scenario generators (actuarigo generate).

Runs the CLI on the generator test configs in testdata/generate and
recomputes every written value from the configs, with no code shared with
the engine:

  deterministic  testdata/generate/ny7_shape.config.yaml: a deterministic set
                 (graded and immediate shifts, a floor) on an annual spot
                 curve, with flat equity index levels
  forward        testdata/generate/forward.yaml: the par starting curve
                 bootstrapped to annual spots, rolled forward on its forwards
                 (flat forward beyond 30 years), quoted back as par yields,
                 shifted by 0, +1% and -1%, floored at 0
  airg           testdata/generate/airg.yaml: all five scenarios over 360
                 months, recomputed from the seed (the SplitMix64 counter
                 mixer and the AS 241 inverse normal), the AIRG's interest
                 model (stochastic log volatility, Nelson-Siegel curve, the
                 12-month fit to the starting curve, floors), the NAIC mean
                 reversion point from the 20-year history, and the nine funds

Values are written with 10 decimals; the tolerance is 2e-10 absolute on
rates and 1e-9 relative on index levels. Needs PyYAML.
Usage, from the repo root: python3 check/independent_generators.py ."""
import csv, math, os, shutil, statistics, subprocess, sys, tempfile
import yaml

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _lib.model import engine as engine_cmd, paths as model_paths  # noqa: E402
root, MODEL = model_paths()
td = f"{MODEL}/generate"
M64 = (1 << 64) - 1
fails = []


def table(path, cols=None):
    """A written CSV as {scenario: [[values by column] by month]}."""
    out = {}
    with open(path) as f:
        r = csv.DictReader(f)
        cols = cols or r.fieldnames[2:]
        for row in r:
            out.setdefault(int(row["scenario"]), []).append([float(row[c]) for c in cols])
    return out, cols


def compare(name, got, want, tol, rel=False):
    worst = 0.0
    for k in want:
        for t, row in enumerate(want[k]):
            for j, w in enumerate(row):
                g = got[k][t][j]
                d = abs(g - w) / (abs(w) if rel else 1)
                worst = max(worst, d)
                if d > tol:
                    fails.append(f"{name}: scenario {k} month {t} column {j}: written {g}, recomputed {w}")
                    return
    print(f"{name}: {sum(len(v) for v in want.values())} curves, worst {'relative ' if rel else ''}difference {worst:.2e}")


def generate(cfg, out):
    p = subprocess.run(engine_cmd(MODEL, ["go", "run", "./cmd/actuarigo", "generate", "-config", cfg]), cwd=root, capture_output=True, text=True)
    if p.returncode:
        sys.exit(f"{cfg}: the generator failed:\n{p.stderr}")


def tenor_months(label):
    n = int(label[:-1])
    return n * 12 if label[-1] == "y" else n


def interp(ts, vs, t):
    """Linear in the term between tenors, flat outside."""
    if t <= ts[0]:
        return vs[0]
    if t >= ts[-1]:
        return vs[-1]
    k = 1
    while ts[k] < t:
        k += 1
    w = (t - ts[k - 1]) / (ts[k] - ts[k - 1])
    return (1 - w) * vs[k - 1] + w * vs[k]


def curve_of(cfg):
    sc = cfg["starting_curve"]
    pts = sorted((tenor_months(k), k, v) for k, v in sc["values"].items())
    rates = sc.get("rates", {})
    return [p[0] for p in pts], [p[1] for p in pts], [p[2] for p in pts], rates.get("type", "spot"), rates.get("compounding", "annual")


tmp = tempfile.mkdtemp()
try:
    for f in os.listdir(td):
        shutil.copy(f"{td}/{f}", tmp)

    # --- deterministic ------------------------------------------------------------------
    cfg = yaml.safe_load(open(f"{tmp}/ny7_shape.config.yaml"))
    generate(f"{tmp}/ny7_shape.config.yaml", tmp)
    d = yaml.safe_load(open(f"{tmp}/ny7_shape.yaml"))
    ts, labels, start, _, _ = curve_of(cfg)
    months = cfg["months"]
    floor = d.get("floor", {}).get("absolute")
    want = {}
    for s in d["scenarios"]:
        shift = 0.0  # the definition's shifts here are parallel
        path = [start[:]]
        m = 0
        for st in s["steps"]:
            if "shift_immediate" in st:
                shift += st["shift_immediate"]
                continue
            for i in range(1, st["months"] + 1):
                if m >= months:
                    break
                m += 1
                shift += st["shift_per_year"] / 12
                path.append([max(v + shift, floor) for v in start])
        while m < months:
            m += 1
            path.append([max(v + shift, floor) for v in start])
        want[s["number"]] = path
    got, _ = table(f"{tmp}/out/ny7_shape_interest.csv")
    compare("deterministic rates", got, want, 2e-10)
    eq = cfg["deterministic"]["equity"]
    got, _ = table(f"{tmp}/out/ny7_shape_index.csv")
    compare("deterministic index levels", got, {k: [[(1 + eq["return_per_year"]) ** (t / 12)] for t in range(months + 1)] for k in want}, 1e-9, rel=True)

    # --- forward ------------------------------------------------------------------------
    cfg = yaml.safe_load(open(f"{tmp}/forward.yaml"))
    generate(f"{tmp}/forward.yaml", tmp)
    ts, labels, quoted, typ, comp = curve_of(cfg)
    assert typ == "par" and comp == "semiannual", "the check reads a par, semiannual curve"
    months = cfg["months"]
    last = ts[-1]
    nodes = (last + 5) // 6
    # Bootstrap: semiannual coupon c at each 6-month node, D_k = (1 - c/2 sum D_i) / (1 + c/2).
    spot = [0.0] * (6 * nodes + 1)
    node, acc = [0.0] * (nodes + 1), 0.0
    for k in range(1, nodes + 1):
        c = interp(ts, quoted, 6 * k)
        dk = (1 - c / 2 * acc) / (1 + c / 2)
        acc += dk
        node[k] = dk ** (-12 / (6 * k)) - 1
    for t in range(1, 6):
        c = interp(ts, quoted, t)
        spot[t] = (1 + c / 2) ** 2 - 1
    for k in range(1, nodes + 1):
        spot[6 * k] = node[k]
        if k > 1:
            for t in range(6 * (k - 1) + 1, 6 * k):
                w = (t - 6 * (k - 1)) / 6
                spot[t] = (1 - w) * node[k - 1] + w * node[k]
    horizon = months + (last + 5) // 6 * 6
    D = [1.0] + [(1 + spot[m]) ** (-m / 12) for m in range(1, 6 * nodes + 1)]
    fwd1 = D[-1] / D[-2]  # flat forward beyond the curve
    while len(D) <= horizon:
        D.append(D[-1] * fwd1)

    def par(t, tau):
        disc = lambda m: D[t + m] / D[t]
        if tau < 6:
            c = 2 * (math.sqrt(disc(tau) ** (-12 / tau)) - 1)
        else:
            def cp(n):
                return 2 * (1 - disc(n)) / sum(disc(i) for i in range(6, n + 1, 6))
            lo = tau // 6 * 6
            c = cp(tau) if tau % 6 == 0 else (1 - (tau - lo) / 6) * cp(lo) + (tau - lo) / 6 * cp(lo + 6)
        return c  # semiannual

    base = [[par(t, tau) for tau in ts] for t in range(months + 1)]
    fl = cfg["forward"].get("floor")
    want = {}
    for k, sh in enumerate(cfg["forward"]["shifts"], 1):
        want[k] = [[max(v + sh, fl) if fl is not None else v + sh for v in row] for row in base]
    got, _ = table(f"{tmp}/out/forward_interest.csv")
    compare("forward rates", got, want, 2e-10)
    for j, v in enumerate(quoted):
        if abs(base[0][j] - v) > 1e-10:
            fails.append(f"forward: month 0 {labels[j]} = {base[0][j]}, the starting curve's {v}")

    # --- AIRG ---------------------------------------------------------------------------
    cfg = yaml.safe_load(open(f"{tmp}/airg.yaml"))
    generate(f"{tmp}/airg.yaml", tmp)
    P = yaml.safe_load(open(f"{root}/scenarios/generate/defs/airg_parameters.yaml"))
    I = P["interest"]
    ts, labels, start, _, _ = curve_of(cfg)
    years = [t / 12 for t in ts]
    months = cfg["months"]

    # The NAIC mean reversion point: 0.2 median(600) + 0.3 mean(120) + 0.5 mean(36) of the
    # 20-year yield at the December before the starting year, to the nearest 0.25%.
    hist = list(csv.DictReader(open(f"{tmp}/ust20_history.csv")))
    vy, vm = int(cfg["valuation_date"][:4]), int(cfg["valuation_date"][5:7])
    idx = next(i for i, h in enumerate(hist) if h["date"] == f"{vy - 1:04d}-12")
    ys = [float(h["rate"]) for h in hist[: idx + 1]]
    blend = 0.2 * statistics.median(ys[-600:]) + 0.3 * sum(ys[-120:]) / len(ys[-120:]) + 0.5 * sum(ys[-36:]) / len(ys[-36:])
    mrp = math.floor(blend * 400 + 0.5) / 400
    hdr = open(f"{tmp}/out/airg_interest.yaml").read()
    if f"mean reversion point used: {mrp}" not in hdr:
        fails.append(f"airg: the header does not say the mean reversion point {mrp}")

    def mix(x):
        x = (x + 0x9E3779B97F4A7C15) & M64
        x = ((x ^ (x >> 30)) * 0xBF58476D1CE4E5B9) & M64
        x = ((x ^ (x >> 27)) * 0x94D049BB133111EB) & M64
        return x ^ (x >> 31)

    def stream(seed, k, s):
        return mix(mix(mix(seed) ^ k) ^ s)

    def ppnd16(p):
        """Wichura's AS 241."""
        q = p - 0.5
        if abs(q) <= 0.425:
            r = 0.180625 - q * q
            num = [3.387132872796366608, 133.14166789178437745, 1971.5909503065514427, 13731.693765509461125,
                   45921.953931549871457, 67265.770927008700853, 33430.575583588128105, 2509.0809287301226727]
            den = [1.0, 42.313330701600911252, 687.1870074920579083, 5394.1960214247511077,
                   21213.794301586595867, 39307.89580009271061, 28729.085735721942674, 5226.495278852854561]
            return q * poly(num, r) / poly(den, r)
        r = math.sqrt(-math.log(p if q < 0 else 1 - p))
        if r <= 5:
            r -= 1.6
            num = [1.42343711074968357734, 4.6303378461565452959, 5.7694972214606914055, 3.64784832476320460504,
                   1.27045825245236838258, 0.24178072517745061177, 0.0227238449892691845833, 7.7454501427834140764e-4]
            den = [1.0, 2.05319162663775882187, 1.6763848301838038494, 0.68976733498510000455,
                   0.14810397642748007459, 0.0151986665636164571966, 5.475938084995344946e-4, 1.05075007164441684324e-9]
        else:
            r -= 5
            num = [6.6579046435011037772, 5.4637849111641143699, 1.7848265399172913358, 0.29656057182850489123,
                   0.026532189526576123093, 0.0012426609473880784386, 2.71155556874348757815e-5, 2.01033439929228813265e-7]
            den = [1.0, 0.59983220655588793769, 0.13692988092273580531, 0.0148753612908506148525,
                   7.868691311456132591e-4, 1.8463183175100546818e-5, 1.4215117583164458887e-7, 2.04426310338993978564e-15]
        x = poly(num, r) / poly(den, r)
        return -x if q < 0 else x

    def poly(c, x):
        return sum(ci * x ** i for i, ci in enumerate(c))

    def normal(key, n):
        return ppnd16(((mix(key ^ n) >> 11) + 0.5) / 2 ** 53)

    def chol(c):
        n = len(c)
        L = [[0.0] * n for _ in range(n)]
        for i in range(n):
            for j in range(i + 1):
                s = c[i][j] - sum(L[i][k] * L[j][k] for k in range(j))
                L[i][j] = math.sqrt(s) if i == j else s / L[j][j]
        return L

    CI = chol([[1, I["correl12"], I["correl13"]], [I["correl12"], 1, I["correl23"]], [I["correl13"], I["correl23"], 1]])
    CF = chol(P["fund_correlation"]["matrix"])
    K = I["nelson_siegel_k"]
    floor = I["curve_floor"]

    def ns(short, long):
        c1 = (1 - math.exp(-K)) / K
        c20 = (1 - math.exp(-K * 20)) / (K * 20)
        b1 = (short - long) / (c1 - c20)
        b0 = short - b1 * c1
        return [b0 + b1 * (1 - math.exp(-K * m)) / (K * m) for m in years]

    fit = [s - n for s, n in zip(start, ns(max(start[2], floor), max(start[8], floor)))]
    funds = ["us_equity", "international_equity", "intermediate_risk_equity", "aggressive_equity",
             "money_market", "us_itgovt", "us_ltcorp", "diversified_fixed", "diversified_balanced"]
    EQ = [P["equity_funds"][f] for f in funds[:4]]
    BD = [P["bond_funds"][f] for f in funds[4:7]]
    BL = P["blends"]

    def rate_at(c, y):
        if y <= years[0]:
            return c[0]
        for i in range(1, len(years)):
            if y < years[i]:
                return c[i - 1] + (y - years[i - 1]) / (years[i] - years[i - 1]) * (c[i] - c[i - 1])
        return c[-1]

    want_r, want_l = {}, {}
    for k in range(1, cfg["scenarios"] + 1):
        ki, kf = stream(cfg["seed"], k, 1), stream(cfg["seed"], k, 2)
        curves = [[max(s, floor) for s in start]]
        L, Dl, V = math.log(curves[0][8]), curves[0][8] - curves[0][2], math.log(I["initial_volatility"])
        for t in range(1, months + 1):
            u = [normal(ki, 3 * (t - 1) + j) for j in range(3)]
            z = [sum(CI[i][j] * u[j] for j in range(i + 1)) for i in range(3)]
            V1 = (1 - I["beta3"]) * V + I["beta3"] * math.log(I["tau3"]) + z[2] * I["sigma3"]
            L1 = max(math.log(I["long_rate_floor"]), min(math.log(I["long_rate_cap"]),
                     (1 - I["beta1"]) * L + I["beta1"] * math.log(mrp) + I["psi"] * (I["tau2"] - Dl))) + math.exp(V1) * z[0]
            D1 = (1 - I["beta2"]) * Dl + I["beta2"] * I["tau2"] + I["phi"] * (L - math.log(mrp)) + I["sigma2"] * z[1] * math.exp(L) ** I["theta"]
            long = math.exp(L1)
            short = max(long - D1, I["short_rate_floor"])
            w = (I["initial_fit_months"] - t) / I["initial_fit_months"] if t < I["initial_fit_months"] else 0.0
            curves.append([max(n + w * f, floor) for n, f in zip(ns(max(short, floor), max(long, floor)), fit)])
            L, Dl, V = L1, D1, V1
        want_r[k] = curves
        vol = [e["initial_volatility"] for e in EQ]
        wealth = [1.0] * 9
        levels = [wealth[:]]
        for t in range(1, months + 1):
            u = [normal(kf, 11 * (t - 1) + j) for j in range(11)]
            z = [sum(CF[i][j] * u[j] for j in range(i + 1)) for i in range(11)]
            ret = [0.0] * 9
            for i, e in enumerate(EQ):
                lv = (1 - e["mean_reversion"]) * math.log(vol[i]) + e["mean_reversion"] * math.log(e["target_volatility"])
                v = min(e["max_volatility_before_shock"], math.exp(lv))
                v = max(e["min_volatility"], min(e["max_volatility_after_shock"], math.exp(math.log(v) + z[2 * i] * e["log_volatility_sd"])))
                vol[i] = v
                ret[i] = math.exp((e["a"] + e["b"] * v + e["c"] * v * v) / 12 + z[2 * i + 1] * v / math.sqrt(12)) - 1
            for i, b in enumerate(BD):
                prev, cur = rate_at(curves[t - 1], b["maturity_years"]), rate_at(curves[t], b["maturity_years"])
                ret[4 + i] = b["monthly_factor"] * (prev + b["spread"]) + b["duration"] * (prev - cur) + z[8 + i] * math.sqrt(prev) * b["volatility"]
            ret[7] = BL["diversified_fixed"]["us_itgovt"] * ret[5] + BL["diversified_fixed"]["us_ltcorp"] * ret[6]
            ret[8] = BL["diversified_balanced"]["us_equity"] * ret[0] + BL["diversified_balanced"]["diversified_fixed"] * ret[7]
            wealth = [w * (1 + r) for w, r in zip(wealth, ret)]
            levels.append(wealth[:])
        want_l[k] = levels
    got, _ = table(f"{tmp}/out/airg_interest.csv")
    compare("airg rates", got, want_r, 2e-10)
    got, cols = table(f"{tmp}/out/airg_index.csv")
    assert cols == funds, cols
    compare("airg fund levels", got, want_l, 1e-9, rel=True)
finally:
    shutil.rmtree(tmp)

if fails:
    for f in fails:
        print("FAIL", f)
    sys.exit(1)
print("all generator outputs agree")
