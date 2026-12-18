"""Where a check script's inputs are, and the engine command line it runs on them.

Every check script is run as

    python3 check/<script>.py ROOT [MODEL]

ROOT is the repository root (the engine is built from it, and tables/ is read under it). MODEL is
the folder of input files the script reads in place of a local model: the second argument, else
the ACTUARIGO_CHECK_MODEL environment variable, else ROOT/testdata, the frozen fixtures, which a
clean checkout has. A folder given in its place must be laid out like testdata/ (projection.yaml,
inforce/, nonforfeiture/, the liability bases and in-force files beside them).

The engine's own defaults (-projection, -nonforfeiture, -financials) name a local
model folder that a clean checkout does not have, so engine() fills in every one a run does not
give from MODEL. ACTUARIGO_BIN, when set, is a built engine binary to run in place of
`go run ./cmd/actuarigo` (tools/run_outputs.sh builds one and passes it)."""
import os
import sys

# The engine flags whose defaults name a local model folder, and the file of MODEL each takes.
DEFAULTS = (("-projection", "projection.yaml"), ("-nonforfeiture", "nonforfeiture/preneed_us_snfl.yaml"),
            ("-financials", "financials.yaml"))
GO_RUN = ["go", "run", "./cmd/actuarigo"]


def paths(argv=None):
    """(ROOT, MODEL) from the command line, both absolute."""
    argv = sys.argv if argv is None else argv
    root = os.path.abspath(argv[1] if len(argv) > 1 else ".")
    model = argv[2] if len(argv) > 2 else os.environ.get("ACTUARIGO_CHECK_MODEL") or f"{root}/testdata"
    return root, os.path.abspath(model)


def engine(model, cmd):
    """The command line for an engine run: cmd is ["go", "run", "./cmd/actuarigo", *args]. A
    projection run (args start with a flag) gets each of DEFAULTS it does not give, from model; a
    subcommand (generate, upgrade, ...) is run as it is."""
    if list(cmd[:3]) != GO_RUN:
        raise ValueError(f"not an engine command: {cmd[:3]}")
    args = list(cmd[3:])
    binary = os.environ.get("ACTUARIGO_BIN")
    head = [binary] if binary else list(GO_RUN)
    if args and not args[0].startswith("-"):
        return head + args
    given = {a.split("=", 1)[0] for a in args if a.startswith("-")}
    for flag, rel in DEFAULTS:
        if flag not in given:
            args += [flag, f"{model}/{rel}"]
    return head + args


def with_reserve_method(text, method="pv_cash_flows", *extra):
    """The projection YAML text with each line of business that names no reserve method given
    reserve_method: method (and the extra "key: value" reserve keys), as the run-wide reserve file
    (testdata/reserves/reserves.yaml for pv_cash_flows) gave a line before the reserve method became
    a key of the product. Block entries ("- name: ...") and one-line flow entries ("- {name: ...}")."""
    keys = ["reserve_method: " + method, *extra]
    out, in_lines, entry, has, indent = [], False, False, False, ""

    def end():
        nonlocal entry
        if entry and not has:
            out.extend(indent + "  " + k for k in keys)
        entry = False

    for line in text.split("\n"):
        if line and line[0] not in " -#":
            end()
            in_lines = line.startswith("lines_of_business:")
            out.append(line)
            continue
        if not in_lines:
            out.append(line)
            continue
        stripped = line.strip()
        if stripped.startswith("- {name:") and stripped.endswith("}"):
            end()
            if "reserve_method:" not in line:
                i = line.rindex("}")
                line = line[:i] + ", " + ", ".join(keys) + line[i:]
            out.append(line)
            continue
        if stripped.startswith("- name:"):
            end()
            entry, has, indent = True, False, line[:len(line) - len(line.lstrip())]
        elif entry and "reserve_method:" in line:
            has = True
        if entry and not stripped:
            end()
        out.append(line)
    end()
    return "\n".join(out)


def statutory_basis(projection, line):
    """The statutory_basis file of a line of business whose reserve_method is us_stat, as an
    absolute path (it is written relative to the projection file), or None for any other line."""
    if line.get("reserve_method") != "us_stat" or not line.get("statutory_basis"):
        return None
    return os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(projection)), line["statutory_basis"]))


def write_with_reserve_method(path, method="pv_cash_flows", *extra):
    """Rewrites the projection file at path with with_reserve_method and returns path. Only a
    scratch copy the check wrote (under the temporary folder) is rewritten, never a model file."""
    import tempfile
    if not os.path.abspath(path).startswith(os.path.abspath(tempfile.gettempdir()) + os.sep):
        raise ValueError(f"{path}: not a scratch file; give its lines reserve_method in the model")
    with open(path) as f:
        text = f.read()
    with open(path, "w") as f:
        f.write(with_reserve_method(text, method, *extra))
    return path
