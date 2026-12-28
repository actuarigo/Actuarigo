"""Lists the third-party packages the check scripts import that check/requirements.txt does not
declare, and the declared packages no check script imports.

    python3 -I tools/check_requirements.py [ROOT]
    python3 -I tools/check_requirements.py --installed [ROOT]   # are they importable here?

Reads check/*.py and check/_lib/*.py (what tools/run_outputs.sh runs) with the ast module, so
code held in strings is not taken for an import. A module is third-party when it is neither in
the standard library (sys.stdlib_module_names) nor a file or folder of check/ or check/_lib/.
Prints one line per problem and exits 1 when there is any."""
import ast
import sys
from pathlib import Path

# Requirement names whose import name differs (lowercase requirement -> import name).
IMPORT_NAME = {"pyyaml": "yaml"}


def declared(path):
    names = {}
    for line in path.read_text().splitlines():
        line = line.split("#", 1)[0].strip()
        if line:
            name = line.split(";")[0]
            for sep in "<>=!~[ ":
                name = name.split(sep)[0]
            names[IMPORT_NAME.get(name.lower(), name.lower())] = line
    return names


def imported(check):
    scripts = sorted(check.glob("*.py")) + sorted((check / "_lib").glob("*.py"))
    local = {p.stem for d in (check, check / "_lib") for p in d.iterdir() if p.suffix == ".py"}
    local |= {p.name for d in (check, check / "_lib") for p in d.iterdir() if p.is_dir()}
    found = {}
    for script in scripts:
        for node in ast.walk(ast.parse(script.read_text(), str(script))):
            if isinstance(node, ast.Import):
                modules = [alias.name for alias in node.names]
            elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
                modules = [node.module]
            else:
                continue
            for module in modules:
                top = module.split(".")[0]
                if top not in sys.stdlib_module_names and top not in local:
                    found.setdefault(top, set()).add(script.relative_to(check.parent).as_posix())
    return found


def uninstalled(root):
    """The declared requirements this Python cannot import (the line as declared, for the message)."""
    import importlib.util
    want = declared(Path(root) / "check/requirements.txt")
    return [line for name, line in sorted(want.items()) if importlib.util.find_spec(name) is None]


def main():
    args = sys.argv[1:]
    if args[:1] == ["--installed"]:
        missing = uninstalled(Path(args[1] if len(args) > 1 else ".").resolve())
        for line in missing:
            print(f"{line}: in check/requirements.txt, not installed for {sys.executable}")
        return 1 if missing else 0
    root = Path(args[0] if args else ".").resolve()
    want = declared(root / "check/requirements.txt")
    have = imported(root / "check")
    problems = [f"{name}: imported by {', '.join(sorted(have[name]))}, not in check/requirements.txt"
                for name in sorted(set(have) - set(want))]
    problems += [f"{want[name]}: in check/requirements.txt, imported by no check script"
                 for name in sorted(set(want) - set(have))]
    for line in problems:
        print(line)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
