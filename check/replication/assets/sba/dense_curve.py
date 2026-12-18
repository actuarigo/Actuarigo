import csv
import importlib.util
from pathlib import Path
import sys

builder, market_path = map(Path, sys.argv[1:])
spec = importlib.util.spec_from_file_location('sba_baseline', builder)
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
curve = m.Curve(next(x for x in m.config(market_path)['curves'] if x['name'] == 'rf'))
dir = market_path.parent / 'scenarios'
dir.mkdir(exist_ok=True)
tenors = range(1, 361)
(dir / 'dense.yaml').write_text('name: Dense SBA comparator\nfile: {path: dense.csv}\nscenario: {column: scenario}\ntime: {column: time}\nrates: {type: spot, compounding: annual}\ntenors:\n'+''.join(f'  - {{tenor: {t}m, column: {t}m}}\n' for t in tenors))
with (dir/'dense.csv').open('w', newline='') as f:
    w = csv.writer(f, lineterminator='\n')
    w.writerow(['scenario', 'time', *(f'{t}m' for t in tenors)])
    for s in m.SCENARIOS:
        for mo in range(541):
            w.writerow([s, mo, *(f'{curve.spot(s,mo,t):.10f}' for t in tenors)])
with market_path.open('a') as f:
    f.write('\nshock_sets:\n  bma_sba: {file: scenarios/dense.yaml}\n')
