"""The starter's run settings, read the way the engine reads its projection file.

These calculations have not been vetted. Do not rely on them for valuation reporting.

Since #517 a projection's dates (valuation_date, horizon_years, time_step,
cash_flow_timing) are its own: the starter keeps them in
projections/all_blocks.projection.yaml, which extends ../projection.yaml. The
rebuild harnesses read the model-level keys (lines, structure, scenarios) and
the dates from one merged mapping. Paths in the merged mapping stay relative to
the model's config folder: the projection file adds only the dates.
"""
from pathlib import Path

import yaml

RUN = "projections/all_blocks.projection.yaml"


def merge(base, child):
    """`extends`: a mapping merges key by key; any other value replaces."""
    out = dict(base)
    for key, value in child.items():
        out[key] = merge(out[key], value) if isinstance(value, dict) and isinstance(out.get(key), dict) else value
    return out


def load(path):
    path = Path(path)
    child = yaml.safe_load(path.read_text(encoding="utf-8")) or {}
    parent = child.pop("extends", None)
    return merge(load(path.parent / parent), child) if parent else child


def settings(config):
    """The starter's all-blocks projection, merged over the model's projection.yaml."""
    return load(Path(config) / RUN)
