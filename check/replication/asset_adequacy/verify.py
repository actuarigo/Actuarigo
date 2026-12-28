"""Independent arithmetic anchors. No frozen result table is read here."""
from math import prod


def annuity(i, n):
    return ((1+i)**n - 1) / i


def checks(tables, equal, project):
    def test(case, field, actual, expected):
        equal(actual, expected, (case, field))

    rows, result = project("match")
    for r in rows:
        for field in ("surplus", "net", "sold", "deposit"):
            test("match", field, r[field], 0)
        test("match", "reserve", r["reserve"], 100 if r["month"] < 12 else 0)
    test("match", "pass", result["annual_pass"], 1)

    for path, i in (("level", .01), ("rise", .015), ("fall", .005)):
        rows, result = project("mismatch", path)
        # Price as par plus PV of excess coupons. Deposit of 1 rolls once.
        price = 1 + (.01-i)*(1-(1+i)**-10)/i
        retained = 100 - (25.01-i)/price
        test(path, "retained", rows[1]["face"], retained)
        test(path, "terminal", result["terminal"], retained*(1+.01*annuity(i, 10))-82.5)

        rows, result = project("imr", path)
        cash = .5*annuity(.01, 11)
        price = 1 + (.01-i)*(1-(1+i)**-12)/i
        sale = 25 - cash*(1+i)
        gain = sale*(1-1/price)
        test(path, "scale", result["scale"], .51)
        test(path, "gain", rows[11]["gain"], gain)
        test(path, "deferred", rows[11]["imr"], 1+gain)
        test(path, "release", rows[17]["imr"], (1+gain)/2)
        retained = 100-sale/price
        end = retained + (.01*retained-.5)*annuity(i, 12) - 79.5
        test(path, "IMR runoff", result["terminal"], end)
    test("fixed", "release", project("imr", "rise", term=6)[0][17]["imr"], .5)
    test("proposal", "positive", project("imr", funding=-1)[1]["opening"], -6)
    test("proposal", "negative", project("negative", funding=-1)[1]["opening"], 8)
    test("negative", "release", project("negative")[0][5]["surplus"], -2)
    for basis, deficit in (("input", 8), ("scaled", 10), ("raw", -12)):
        _, result = project("reserve", basis=basis)
        test(basis, "gpv", result["gpv"], max(deficit/1.01**12, 5/1.01**24))
        test(basis, "market", result["market_gpv"], max(deficit/1.005**12, 5/1.005**24))
    _, result = project("recovery")
    for field, expected in dict(terminal=5, terminal_pass=1, annual_pass=0,
                                gpv=10/1.01**12, monthly_gpv=20/1.01**6).items():
        test("recovery", field, result[field], expected)

    # Absolute yields in bp at 0+ and the fifth, tenth and eleventh anniversaries.
    knots = dict(level=(600,600,600,600), up=(600,850,1100,1100),
                 hill=(600,1100,600,600), jump=(900,900,900,900),
                 down=(600,350,100,100), valley=(600,100,600,600), drop=(300,300,300,300))
    for path, rates in knots.items():
        rows, result = project("ny", path)
        for t, r in enumerate(rows, 1):
            k, j = divmod(t-1, 60)
            bp = rates[k] + (rates[k+1]-rates[k])*(j+1)/60
            test(path, t, r["rate"], bp/10000)
        growth = prod(1+r["rate"]/12 for r in rows)
        test(path, "terminal", result["terminal"], 100*growth-160)
        test(path, "gpv", result["gpv"], max(0, 160/growth-100))
    test("floor", "trough", project("ny", "valley", floor=True)[0][59]["rate"], .03)
    group = next(g for g in tables["groups"] if g["case"] == "ny")
    test("NY7", "indicated", group["indicated"], 160/1.0025**132-100)
    for case, end in (("weak", -5), ("strong", 12*1.2-5), ("combined", 12*1.2-10)):
        result = next(s for s in tables["summary"] if s["case"] == case)
        test(case, "terminal", result["terminal"], end)
        test(case, "gpv", result["gpv"], max(0, -end))
