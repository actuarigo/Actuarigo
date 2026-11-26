#!/usr/bin/env python3
"""Run one command and record what it cost (BM, tools/perf/starter).

    measure.py LABEL OUT.jsonl -- COMMAND [ARGS...]

Appends one JSON line to OUT.jsonl: the label, the command, its exit code, wall
seconds, CPU seconds (user + system, the process and its children), the ratio
CPU / wall (cores really used), peak resident memory (bytes), and the bytes the
process passed to write() (wchar, from /proc/PID/io, read every 50 ms; the last
reading before it exits). The command's own output goes to OUT.jsonl's folder
as LABEL.log. Linux only (/proc).
"""
import json, os, resource, subprocess, sys, time

def main():
    label, out = sys.argv[1], sys.argv[2]
    if sys.argv[3] != "--":
        sys.exit("usage: measure.py LABEL OUT.jsonl -- COMMAND ...")
    cmd = sys.argv[4:]
    logdir = os.path.dirname(os.path.abspath(out))
    log = open(os.path.join(logdir, label.replace("/", "_") + ".log"), "w")
    t0 = time.monotonic()
    p = subprocess.Popen(cmd, stdout=log, stderr=subprocess.STDOUT)
    wchar = 0
    io = f"/proc/{p.pid}/io"
    while True:
        try:
            with open(io) as f:
                for line in f:
                    if line.startswith("wchar:"):
                        wchar = max(wchar, int(line.split()[1]))
        except OSError:
            pass
        pid, status, ru = os.wait4(p.pid, os.WNOHANG)
        if pid != 0:
            break
        time.sleep(0.05)
    wall = time.monotonic() - t0
    cpu = ru.ru_utime + ru.ru_stime
    rec = {
        "label": label, "cmd": " ".join(cmd), "exit": os.waitstatus_to_exitcode(status),
        "wall_s": round(wall, 3), "cpu_s": round(cpu, 3), "user_s": round(ru.ru_utime, 3),
        "sys_s": round(ru.ru_stime, 3), "cores_used": round(cpu / wall, 2) if wall > 0 else 0,
        "peak_rss_bytes": ru.ru_maxrss * 1024, "write_bytes": wchar,
    }
    with open(out, "a") as f:
        f.write(json.dumps(rec) + "\n")
    print(json.dumps(rec))
    sys.exit(0)

main()
