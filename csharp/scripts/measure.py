#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Measures builds of gasho-hub alike (4rtofl/Gasho.Hub#205): the binary's size, the time from its start until
# /api/health answers (the median of 7 starts), the memory it holds then, and the time of a request to /api/health on a
# connection kept open (the median and 90th percentile of 500). Each starts on a hub.db of its own, on 127.0.0.1, and
# is stopped with SIGTERM, which must end it with 0. What each answers /api/health must be the same. Usage:
#
#   python3 csharp/scripts/measure.py <name>=<binary> ...
#
# The table is printed, and added to the job's summary on GitHub Actions.
import http.client
import json
import os
import shutil
import signal
import socket
import statistics
import subprocess
import sys
import tempfile
import time

STARTS = 7
REQUESTS = 500


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def rss_kb(pid):
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    return int(line.split()[1])
    except FileNotFoundError:
        out = subprocess.run(["ps", "-o", "rss=", "-p", str(pid)], capture_output=True, text=True).stdout.strip()
        return int(out) if out else 0
    return 0


def start(binary, home):
    port = free_port()
    env = dict(os.environ)
    env.update({
        "HOME": home,
        "GASHO_HUB_ENV": "off",
        "GASHO_HUB_HOST": "127.0.0.1",
        "GASHO_HUB_PORT": str(port),
        "GASHO_DB": os.path.join(home, "hub.db"),
        "GASHO_PLUGINS_DIR": os.path.join(home, "plugins"),
        "GASHO_PLUGIN_CACHE": os.path.join(home, "cache"),
    })
    began = time.perf_counter()
    p = subprocess.Popen([binary, "start"], env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    deadline = began + 30
    while True:
        if p.poll() is not None:
            raise SystemExit(f"{binary} ended with {p.returncode}: {p.stdout.read().decode()}")
        try:
            c = http.client.HTTPConnection("127.0.0.1", port, timeout=1)
            c.request("GET", "/api/health")
            r = c.getresponse()
            body = r.read()
            if r.status == 200:
                return p, port, (time.perf_counter() - began) * 1000, body, c
        except OSError:
            pass
        if time.perf_counter() > deadline:
            p.kill()
            raise SystemExit(f"{binary} did not answer /api/health within 30 s")
        time.sleep(0.002)


def stop(p, binary):
    p.send_signal(signal.SIGTERM)
    try:
        code = p.wait(timeout=30)
    except subprocess.TimeoutExpired:
        p.kill()
        raise SystemExit(f"{binary} did not stop within 30 s of SIGTERM")
    log = p.stdout.read().decode()
    if code != 0:
        raise SystemExit(f"{binary} stopped with {code}:\n{log}")
    return log


def measure(name, binary):
    starts, bodies = [], set()
    rss = 0
    latencies = []
    for k in range(STARTS):
        home = tempfile.mkdtemp(prefix="gasho-measure-")
        try:
            p, port, ms, body, c = start(binary, home)
            starts.append(ms)
            bodies.add(body)
            if k == 0:
                time.sleep(0.5)
                rss = rss_kb(p.pid)
                for _ in range(REQUESTS):
                    t = time.perf_counter()
                    c.request("GET", "/api/health")
                    r = c.getresponse()
                    r.read()
                    latencies.append((time.perf_counter() - t) * 1000)
                    if r.status != 200:
                        raise SystemExit(f"{name}: /api/health answered {r.status}")
            c.close()
            stop(p, binary)
        finally:
            shutil.rmtree(home, ignore_errors=True)
    if len(bodies) != 1:
        raise SystemExit(f"{name}: /api/health answered {bodies}")
    latencies.sort()
    return {
        "name": name,
        "size": os.path.getsize(binary),
        "start": statistics.median(starts),
        "rss": rss,
        "p50": statistics.median(latencies),
        "p90": latencies[int(len(latencies) * 0.9)],
        "health": bodies.pop().decode(),
    }


def main():
    rows = [measure(*arg.split("=", 1)) for arg in sys.argv[1:]]
    healths = {r["health"] for r in rows}
    table = ["| build | size | start until /api/health (median of 7) | memory then (RSS) | /api/health p50 | p90 |",
             "|---|---:|---:|---:|---:|---:|"]
    for r in rows:
        table.append(f"| {r['name']} | {r['size'] / 1e6:.1f} MB | {r['start']:.0f} ms | {r['rss'] / 1024:.1f} MB | {r['p50']:.3f} ms | {r['p90']:.3f} ms |")
    text = "\n".join(table) + "\n\n/api/health: " + " / ".join(sorted(healths)) + "\n"
    print(text)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a") as f:
            f.write(text + "\n")
    if len(healths) != 1:
        raise SystemExit("the builds answer /api/health differently")
    health = json.loads(healths.pop())
    if list(health) != ["ok", "version", "protocol", "channel"]:
        raise SystemExit(f"/api/health: {health}")


main()
