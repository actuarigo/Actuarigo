"""Where a check script's inputs are, and the engine command line it runs on them.

Every check script is run as

    python3 check/<script>.py ROOT [MODEL]

ROOT is the repository root (the engine is built from it, and tables/ is read under it). MODEL is
the folder of input files the script reads in place of a local model: the second argument, else
the ACTUARIGO_CHECK_MODEL environment variable, else ROOT/testdata, the frozen fixtures, which a
clean checkout has. A folder given in its place must be laid out like testdata/ (projection.yaml,
inforce/, reserves/, nonforfeiture/, the liability bases and in-force files beside them).

The engine's own defaults (-projection, -reserves, -nonforfeiture, -financials) name a local
model folder that a clean checkout does not have, so engine() fills in every one a run does not
give from MODEL. ACTUARIGO_BIN, when set, is a built engine binary to run in place of
`go run ./cmd/actuarigo` (tools/run_outputs.sh builds one and passes it)."""
import os
import sys

# The engine flags whose defaults name a local model folder, and the file of MODEL each takes.
DEFAULTS = (("-projection", "projection.yaml"), ("-reserves", "reserves/reserves.yaml"),
            ("-nonforfeiture", "nonforfeiture/preneed_us_snfl.yaml"), ("-financials", "financials.yaml"))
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
