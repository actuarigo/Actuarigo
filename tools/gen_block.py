"""Generate a synthetic preneed in-force block for benchmarking (illustrative only).
Usage: python3 tools/gen_block.py 500000 block500k.csv"""
import random, sys, datetime as dt
n = int(sys.argv[1]); out = sys.argv[2]
random.seed(42)
H = "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,plt_to_age"
modes = [("monthly", 12), ("quarterly", 4), ("annual", 1), ("semiannual", 2)]
with open(out, "w") as f:
    f.write(H + "\n")
    for i in range(n):
        age = random.randint(45, 85)
        issue = dt.date(random.randint(2006, 2025), random.randint(1, 12), 1)
        face = random.choice([3000, 5000, 7500, 10000, 12000, 15000])
        growth = random.choice([0.0, 0.0, 0.02, 0.03])
        if random.random() < 0.35:
            plan, mode, pay, n_pay = "SP", "single", 1, 1
        else:
            pay = random.choice([3, 5, 10]); mode, k = random.choice(modes); plan = f"MP{pay}"; n_pay = pay * k
        prem = round(face * (0.55 + (age - 45) * 0.012) / n_pay * (1.15 if n_pay > 1 else 1), 2)
        rop = random.random() < 0.3; graded = age >= 70 and random.random() < 0.6
        f.write(f"P{i:07d},{plan},{random.choice('MF')},{age},{issue},{face},{growth},1,{mode},{pay},{prem},"
                f"{'Y' if rop else 'N'},{2 if rop else ''},{random.choice(['0.00','0.03']) if rop else ''},"
                f"{'Y' if graded else 'N'},{'0.30|0.70' if graded else ''},,,standard,nonsmoker,test,\n")
