#!/usr/bin/env python3
"""The American English check: no British spellings in the repository's tracked files.

    python3 -I tools/spelling/check.py [--all] [--summary] [PATH ...]

Reads every file git tracks or would track (or the PATHs given), splits its text into words (snake_case and
camelCase split too, so `realisedGains` and `realised_gains` are both seen), and prints each
British form as FILE:LINE: word: the line. File and folder names are checked the same way
(LINE 0). Binary files (a NUL byte in the first 64 KB) have only their names checked.
Exit 1 when any hit is not allowed, 0 otherwise.

The British forms are in words.txt (beside this file): a stem list for -ise/-isation/-yse and an
explicit word list for the rest (-our, doubled l, -re, -ence, -ogue, -mme, and the like).
The allowed hits are in allow.txt, one entry a line, in the public scan's format.
An optional second list in this folder covers files left out of the public copy:

    FILE-GLOB | WORD | LINE-REGEX | REASON

FILE-GLOB is the path (fnmatch: * crosses folders); WORD the British form as found (lower case)
or *; LINE-REGEX a Python regular expression the line must contain, or *; REASON why the hit is
fine (required). Unused entries are listed, not failed.

--all       also print allowed hits.  --summary  print counts per word and per file instead.
"""
import bisect
import fnmatch
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ISE_SUFFIXES = ("e", "es", "ed", "ing", "er", "ers", "able", "ation", "ations", "ational",
                "ationally")
# Not "yses": analyses and paralyses are also the plurals of analysis and paralysis.
YSE_SUFFIXES = ("yse", "ysed", "ysing", "yser", "ysers")


def read_words(path):
    stems, yse, words = set(), set(), set()
    section = None
    with open(path, encoding="utf-8") as f:
        for raw in f:
            line = raw.split("#", 1)[0].strip()
            if raw.startswith("[") and raw.strip().endswith("]"):
                section = raw.strip()[1:-1]
                continue
            if not line:
                continue
            for w in line.split():
                {"ise": stems, "yse": yse, "words": words}[section].add(w.lower())
    return stems, yse, words


PREFIXES = ("un", "re", "de", "non", "pre", "dis", "mis", "over", "under", "sub", "auto")
_forms = None
_seen = {}


def british(token, stems, yse, words):
    """Whether token is a British form: a listed word or stem form, bare or after a prefix."""
    global _forms
    t = token.lower()
    hit = _seen.get(t)
    if hit is not None:
        return hit
    if _forms is None:
        _forms = set(words)
        _forms.update(s + suf for s in stems for suf in ISE_SUFFIXES)
        _forms.update(s + suf for s in yse for suf in YSE_SUFFIXES)
    hit = t in _forms or any(t.startswith(p) and len(t) > len(p) + 3 and t[len(p):] in _forms
                             for p in PREFIXES)
    _seen[t] = hit
    return hit


WORD = re.compile(r"[A-Za-z]+")
PART = re.compile(r"[A-Z]?[a-z]+|[A-Z]+(?![a-z])")


def tokens(text):
    """(offset, word) for each word, camelCase split; a word all lower or all upper stays whole."""
    for m in WORD.finditer(text):
        w = m.group(0)
        start = m.start()
        # A word glued to an escape (\nrealised in a Go or JS string): the escape's letter is not
        # part of the word.
        if start > 0 and text[start - 1] == "\\" and w[0] in "ntr" and len(w) > 1:
            w = w[1:]
            start += 1
            for p in tokens(w):
                yield start + p[0], p[1]
            continue
        if w.islower() or w.isupper() or (w[0].isupper() and w[1:].islower()):
            yield start, w
            continue
        for p in PART.finditer(w):
            yield start + p.start(), p.group(0)


_words_seen = {}


def word_hit(w, stems, yse, words):
    """Whether a raw word (before camelCase splitting) holds a British form, cached."""
    hit = _words_seen.get(w)
    if hit is None:
        hit = any(british(p, stems, yse, words)
                  for v in ((w, w[1:]) if w[0] in "ntr" else (w,))
                  for _, p in tokens(v))
        _words_seen[w] = hit
    return hit


def read_allow(path):
    out = []
    with open(path, encoding="utf-8") as f:
        for n, raw in enumerate(f, 1):
            line = raw.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            parts = [p.strip() for p in line.split(" | ")]
            if len(parts) != 4 or not parts[3]:
                sys.exit(f"spelling: {path}:{n}: an entry is FILE-GLOB | WORD | LINE-REGEX | REASON, with a reason")
            rx = None if parts[2] == "*" else re.compile(parts[2])
            out.append({"file": os.path.basename(path), "n": n, "glob": parts[0],
                        "word": parts[1].lower(), "rx": rx, "used": 0})
    return out


def allowed(allow, rel, word, line):
    for a in allow:
        if a["word"] not in ("*", word):
            continue
        if not fnmatch.fnmatchcase(rel, a["glob"]):
            continue
        if a["rx"] is not None and not a["rx"].search(line):
            continue
        a["used"] += 1
        return True
    return False


def main():
    args = sys.argv[1:]
    show_all = "--all" in args
    summary = "--summary" in args
    paths = [a for a in args if not a.startswith("--")]
    stems, yse, words = read_words(os.path.join(HERE, "words.txt"))
    allow = read_allow(os.path.join(HERE, "allow.txt"))
    try:
        allow.extend(read_allow(os.path.join(HERE, "allow_private.txt")))
    except FileNotFoundError:
        pass  # The public copy does not carry exceptions for files it omits.
    if not paths:
        out = subprocess.run(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"], capture_output=True, check=True).stdout
        paths = [p for p in out.decode("utf-8").split("\0") if p]
    hits = []
    for rel in paths:
        for _, w in tokens(rel):
            if british(w, stems, yse, words):
                hits.append((rel, 0, w.lower(), rel))
        try:
            with open(rel, "rb") as f:
                data = f.read()
        except (FileNotFoundError, IsADirectoryError):
            continue
        if b"\0" in data[:65536]:
            continue
        text = data.decode("utf-8", errors="replace")
        # Fast path: look at each distinct word once; most files have no British form.
        if not any(word_hit(w, stems, yse, words) for w in set(WORD.findall(text))):
            continue
        starts = None
        for off, w in tokens(text):
            if not british(w, stems, yse, words):
                continue
            if starts is None:
                starts = [0] + [m.end() for m in re.finditer("\n", text)]
            n = bisect.bisect_right(starts, off)
            end = text.find("\n", off)
            hits.append((rel, n, w.lower(), text[starts[n - 1]:end if end >= 0 else len(text)]))
    blocked = 0
    per_word, per_file = {}, {}
    for rel, n, w, line in hits:
        ok = allowed(allow, rel, w, line)
        blocked += not ok
        if summary:
            if not ok:
                per_word[w] = per_word.get(w, 0) + 1
                per_file[rel] = per_file.get(rel, 0) + 1
        elif show_all or not ok:
            print(f"{rel}:{n}: {w}{'' if not ok else ' (allowed)'}: {line.strip()[:200]}")
    if summary:
        for w, c in sorted(per_word.items(), key=lambda x: -x[1]):
            print(f"word {c:6d} {w}")
        for r, c in sorted(per_file.items(), key=lambda x: -x[1]):
            print(f"file {c:6d} {r}")
    print(f"spelling: {len(paths)} files, {len(hits)} British forms, {len(hits) - blocked} allowed, {blocked} not allowed")
    for a in allow:
        if not a["used"] and not paths_given(args):
            print(f"spelling: unused allow entry, {a['file']}:{a['n']}: {a['glob']} | {a['word']}")
    sys.exit(1 if blocked else 0)


def paths_given(args):
    return any(not a.startswith("--") for a in args)


if __name__ == "__main__":
    main()
