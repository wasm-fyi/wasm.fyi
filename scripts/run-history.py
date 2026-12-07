#!/usr/bin/env python3
"""
6-month weekly historical release capture runner (2026-06-07 .. 2026-12-06).

For each tagged runtime, builds each unique weekly release tag once, runs one
lock-coordinated 163-workload capture stamping every weekly Sunday where that
tag was the latest release, and deletes the temporary SDK build tree immediately.
"""
import argparse
import datetime
import json
import os
import platform
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.request

WEEKS = [(datetime.date(2026, 6, 7) + datetime.timedelta(days=7 * i)).isoformat() for i in range(27)]

# Curated 6-month weekly tag schedules (tag -> list of weekly Sundays where it was latest).
# Built from upstream crates.io / GitHub release dates for 2026-06-07 .. 2026-12-06.
HISTORY_PLAN = {
    "wago": [
        ("v0.1.0-beta.8",  ["2026-06-07", "2026-06-14", "2026-06-21"]),
        ("v0.1.0-beta.9",  ["2026-06-28", "2026-07-05", "2026-07-12"]),
        ("v0.1.0-beta.10", ["2026-07-19", "2026-07-26", "2026-08-02"]),
        ("v0.1.0-beta.11", ["2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30"]),
        ("v0.1.0-beta.12", ["2026-09-06", "2026-09-13", "2026-09-20"]),
        ("v0.1.0-beta.13", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("v0.1.0-beta.14", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("v0.1.0-beta.15", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wazero": [
        ("v1.10.1", ["2025-12-07", "2025-12-14"]),
        ("v1.11.0", ["2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20"]),
        ("v1.12.0", ["2026-05-31", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wazy": [
        ("v0.5.0", ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("v0.7.0", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13"]),
        ("v0.8.0", ["2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("v0.8.1", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("v0.8.2", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmtime": [
        ("39.0.1", ["2025-12-07", "2025-12-14", "2025-12-21"]),
        ("40.0.0", ["2025-12-28", "2026-01-04"]),
        ("40.0.1", ["2026-01-11"]),
        ("40.0.2", ["2026-01-18"]),
        ("41.0.0", ["2026-01-25"]),
        ("41.0.1", ["2026-02-01"]),
        ("41.0.3", ["2026-02-08", "2026-02-15", "2026-02-22"]),
        ("42.0.1", ["2026-03-01", "2026-03-08", "2026-03-15"]),
        ("43.0.0", ["2026-03-22", "2026-03-29", "2026-04-05"]),
        ("43.0.1", ["2026-04-12", "2026-04-19"]),
        ("44.0.0", ["2026-04-26"]),
        ("44.0.1", ["2026-05-03", "2026-05-10", "2026-05-17"]),
        ("45.0.0", ["2026-05-24", "2026-05-31"]),
        ("45.0.2", ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("46.0.1", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("47.0.3", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23"]),
        ("48.0.2", ["2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20"]),
        ("49.0.3", ["2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("50.0.1", ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15"]),
        ("51.0.1", ["2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmer": [
        ("6.1.0", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25"]),
        ("7.0.0", ["2026-02-01"]),
        ("7.0.1", ["2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22"]),
        ("7.1.0", ["2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28"]),
        ("7.2.1", ["2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26"]),
        ("7.3.0", ["2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30"]),
        ("7.4.2", ["2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11"]),
        ("7.5.0", ["2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasmi": [
        ("1.0.3", ["2025-12-07"]),
        ("1.0.4", ["2025-12-14"]),
        ("1.0.5", ["2025-12-21"]),
        ("1.0.6", ["2025-12-28", "2026-01-04"]),
        ("1.0.7", ["2026-01-11", "2026-01-18", "2026-01-25"]),
        ("1.0.8", ["2026-02-01", "2026-02-08"]),
        ("1.0.9", ["2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19"]),
        ("1.1.0", ["2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06"]),
        ("2.0.4", ["2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25"]),
        ("2.0.5", ["2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "submilli": [
        ("0.1.4",  ["2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12"]),
        ("0.1.9",  ["2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23"]),
        ("0.1.12", ["2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18"]),
        ("0.2.0",  ["2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wamr": [
        ("2.4.4", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02"]),
        ("2.4.5", ["2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06", "2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04"]),
        ("2.4.6", ["2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
    "wasm3": [
        ("0.5.0", ["2025-12-07", "2025-12-14", "2025-12-21", "2025-12-28", "2026-01-04", "2026-01-11", "2026-01-18", "2026-01-25", "2026-02-01", "2026-02-08", "2026-02-15", "2026-02-22", "2026-03-01", "2026-03-08", "2026-03-15", "2026-03-22", "2026-03-29", "2026-04-05", "2026-04-12", "2026-04-19", "2026-04-26", "2026-05-03", "2026-05-10", "2026-05-17", "2026-05-24", "2026-05-31", "2026-06-07", "2026-06-14", "2026-06-21", "2026-06-28", "2026-07-05", "2026-07-12", "2026-07-19", "2026-07-26", "2026-08-02", "2026-08-09", "2026-08-16", "2026-08-23", "2026-08-30", "2026-09-06"]),
        ("0.9.0", ["2026-09-13", "2026-09-20", "2026-09-27", "2026-10-04", "2026-10-11", "2026-10-18", "2026-10-25", "2026-11-01", "2026-11-08", "2026-11-15", "2026-11-22", "2026-11-29", "2026-12-06"]),
    ],
}

CANONICAL_ID = {
    "wago": "wago-railshot",
    "wazero": "wazero-compiler",
    "wazy": "wazy-compiler",
    "wasmtime": "wasmtime-cranelift",
    "wasmer": "wasmer-cranelift",
    "wasmi": "wasmi-interpreter",
    "submilli": "submilli-interpreter",
    "wamr": "wamr-interpreter",
    "wasm3": "wasm3-interpreter",
}


def run(cmd, cwd=None, env=None, check=True):
    print("  $", " ".join(cmd), flush=True)
    return subprocess.run(cmd, cwd=cwd, env=env, check=check)


def build_tag_adapter(engine, tag, src_adapters_dir, tmp_adapters_dir):
    """Copy adapters/<engine> into tmp_adapters_dir/<engine>, pin to tag, and build."""
    dst = os.path.join(tmp_adapters_dir, engine)
    os.makedirs(tmp_adapters_dir, exist_ok=True)
    # Copy features-catalog.json if present
    cat = os.path.join(src_adapters_dir, "features-catalog.json")
    if os.path.exists(cat):
        shutil.copy2(cat, os.path.join(tmp_adapters_dir, "features-catalog.json"))
    shutil.copytree(
        os.path.join(src_adapters_dir, engine),
        dst,
        ignore=shutil.ignore_patterns("bin", "target", ".src", ".build", "lib"),
    )
    env = os.environ.copy()

    if engine == "wago":
        env["WASMFYI_WAGO_REF"] = tag
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif engine == "wazero":
        gomod = open(os.path.join(dst, "go.mod")).read()
        gomod = re.sub(r"github\.com/tetratelabs/wazero\s+\S+", f"github.com/tetratelabs/wazero {tag}", gomod)
        open(os.path.join(dst, "go.mod"), "w").write(gomod)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif engine == "wazy":
        gomod = open(os.path.join(dst, "go.mod")).read()
        gomod = re.sub(r"github\.com/samyfodil/wazy\s+\S+", f"github.com/samyfodil/wazy {tag}", gomod)
        open(os.path.join(dst, "go.mod"), "w").write(gomod)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif engine in ("wasmtime", "wasmer", "wasmi", "submilli"):
        crate = "submilli-wasm" if engine == "submilli" else engine
        ct = open(os.path.join(dst, "Cargo.toml")).read()
        ct = re.sub(rf'({crate}\s*=\s*\{{[^}}]*version\s*=\s*")[^"]+(")', rf'\g<1>={tag}\g<2>', ct)
        ct = re.sub(rf'({crate}\s*=\s*")[^"]+(")', rf'\g<1>={tag}\g<2>', ct)
        open(os.path.join(dst, "Cargo.toml"), "w").write(ct)
        rs_path = os.path.join(dst, "src", "main.rs")
        rs = open(rs_path).read()
        rs = re.sub(r'("version"\s*:\s*")[^"]+(")', rf'\g<1>{tag}\g<2>', rs)
        open(rs_path, "w").write(rs)
        lockf = os.path.join(dst, "Cargo.lock")
        if os.path.exists(lockf):
            os.remove(lockf)
        if engine == "submilli":
            run(["bash", "build.sh"], cwd=dst, env=env)
        else:
            run(["cargo", "build", "--release"], cwd=dst, env=env)
    elif engine == "wamr":
        bs = open(os.path.join(dst, "build.sh")).read()
        bs = re.sub(r'WAMR_VER="[^"]+"', f'WAMR_VER="{tag}"', bs)
        open(os.path.join(dst, "build.sh"), "w").write(bs)
        ac = open(os.path.join(dst, "adapter.c")).read()
        ac = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', ac)
        open(os.path.join(dst, "adapter.c"), "w").write(ac)
        run(["bash", "build.sh"], cwd=dst, env=env)
    elif engine == "wasm3":
        bs = open(os.path.join(dst, "build.sh")).read()
        bs = bs.replace("0.9.0", tag)
        open(os.path.join(dst, "build.sh"), "w").write(bs)
        ac = open(os.path.join(dst, "adapter.c")).read()
        ac = re.sub(r'\\"version\\":\\"[^\\]+\\"', f'\\"version\\":\\"{tag}\\"', ac)
        open(os.path.join(dst, "adapter.c"), "w").write(ac)
        run(["bash", "build.sh"], cwd=dst, env=env)
    else:
        raise ValueError(f"unsupported history engine: {engine}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--engines", default="wago,wazero,wazy,wasm3,wamr,wasmi,submilli,wasmtime,wasmer")
    ap.add_argument("--data", default="data")
    ap.add_argument("--wasmfyi", default="./bin/wasmfyi")
    ap.add_argument("--adapters", default="adapters")
    ap.add_argument("--corpora", default="corpora")
    ap.add_argument("--machine-id", default="")
    ap.add_argument("--lock-script", default="")
    ap.add_argument("--low-priority", action="store_true", help="Yield to other lock holders/waiters before acquiring lock")
    ap.add_argument("--planned-minutes", type=int, default=10)
    ap.add_argument("--launches", type=int, default=10)
    ap.add_argument("--iters", type=int, default=10)
    args = ap.parse_args()

    sys_name = platform.system().lower()
    arch = platform.machine().lower()
    arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(arch, arch)
    mid = args.machine_id or os.environ.get("WASMFYI_MACHINE_ID") or f"{sys_name}-{arch}"

    env = os.environ.copy()
    if args.machine_id:
        env["WASMFYI_MACHINE_ID"] = args.machine_id

    for eng in [e.strip() for e in args.engines.split(",") if e.strip()]:
        if eng not in HISTORY_PLAN:
            print(f"SKIP unknown history engine: {eng}")
            continue
        cid = CANONICAL_ID[eng]
        for tag, dates in HISTORY_PLAN[eng]:
            missing = [
                d for d in dates
                if not os.path.exists(os.path.join(args.data, "results", mid, "history", d, f"{cid}.json.gz"))
            ]
            if not missing:
                print(f"✓ SKIP {eng}@{tag} ({mid}): all {len(dates)} weekly snapshots already present", flush=True)
                continue

            print(f"\n=== HISTORY BUILD & CAPTURE: {eng}@{tag} ({mid}) -> {len(missing)} week(s) ===", flush=True)
            tmp_dir = tempfile.mkdtemp(prefix=f"wasmfyi-hist-{eng}-{tag}-")
            try:
                tmp_adapters = os.path.join(tmp_dir, "adapters")
                try:
                    build_tag_adapter(eng, tag, args.adapters, tmp_adapters)
                except Exception as e:
                    print(f"WARN: build failed for {eng}@{tag}: {e}", flush=True)
                    continue

                run_cmd = [
                    os.path.abspath(args.wasmfyi), "run",
                    "-e", eng,
                    "--adapters", os.path.abspath(tmp_adapters),
                    "--corpora-dir", os.path.abspath(args.corpora),
                    "--data", os.path.abspath(args.data),
                    "--launches", str(args.launches),
                    "--iters", str(args.iters),
                    "--history-dates", ",".join(missing),
                ]
                if args.lock_script:
                    if args.low_priority:
                        # Yield to any higher-priority project holding or waiting on the lock:
                        # wait until lock is free and stays free for a 15s grace period.
                        free_streak = 0
                        while free_streak < 3:
                            st = subprocess.run(["python3", args.lock_script, "--status"], capture_output=True, text=True)
                            is_free = '"state": "free"' in st.stdout
                            ps = subprocess.run(["pgrep", "-f", "benchmark-lock.py --wait"], capture_output=True, text=True)
                            others_waiting = bool(ps.stdout.strip())
                            if is_free and not others_waiting:
                                free_streak += 1
                            else:
                                free_streak = 0
                                print("  [low-priority] yielding Mac lock to higher-priority work...", flush=True)
                            if free_streak < 3:
                                time.sleep(5)
                    lock_cmd = ["python3", args.lock_script, "--wait"]
                    if sys_name == "darwin":
                        lock_cmd += ["--planned-minutes", str(args.planned_minutes)]
                    lock_cmd += ["--owner", f"wasm.fyi: history {eng}@{tag} ({mid})", "--"] + run_cmd
                    run(lock_cmd, env=env, check=False)
                    if args.low_priority:
                        time.sleep(20)
                else:
                    run(run_cmd, env=env, check=False)
            finally:
                # Immediately delete SDK build tree when done!
                shutil.rmtree(tmp_dir, ignore_errors=True)
                print(f"  cleaned SDK build dir {tmp_dir}", flush=True)


if __name__ == "__main__":
    main()
