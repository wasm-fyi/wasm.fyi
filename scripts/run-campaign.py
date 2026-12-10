#!/usr/bin/env python3
"""
Single-unlock per-machine campaign runner for wasm.fyi:
  1. Runs unshuffled scorp (205 workloads) on all latest/ engines missing it.
  2. Runs scripts/run-history.py --mode calls+scorp for all historical (engine, tag)
     pairs missing the new calls/wasm-to-host or missing scorp.

Designed to be launched ONCE per machine inside:
  node <scorp>/scripts/vault.mjs run -- python3 scripts/run-campaign.py --scorp-dir '{SCORP_DIR}' ...

Acquires and releases the host benchmark lock around every single engine/tag batch
so holds stay short (<= 30 min target) and other repos can interleave cleanly.
"""
import argparse
import json
import os
import platform
import subprocess
import sys
import time

TIER1_JIT_AOT = [
    "v8-turbofan", "v8-default", "v8-liftoff",
    "jsc-omg", "jsc-default",
    "spidermonkey-ion", "spidermonkey-default",
    "wasmtime-cranelift", "wasmtime-winch",
    "wasmer-cranelift", "wasmer-singlepass",
    "wago-railshot", "wago-tinygo",
    "wazero-compiler", "wazy-compiler",
    "wavm-llvm-jit", "graalwasm-truffle-jit",
    "chicory-compiler", "endive-jit", "libwasm-jit", "zwasm-jit",
    "wizard-spc",
    "wasm2c-cc", "w2c2-cc", "wasm2go-go",
]

TIER2_INTERP = [
    "wasm3-interpreter", "wamr-interpreter", "wasmi-interpreter",
    "wasmedge-interpreter", "submilli-interpreter", "chasm-interpreter",
    "chicory-interpreter", "endive-interpreter", "libwasm-interpreter",
    "zwasm-interpreter", "wizard-fast-int",
]

HISTORY_ORDER = [
    # Wave 3A: Core JITs & Compilers
    "v8", "wago", "wago-tinygo", "wasmtime", "wasmtime-winch",
    "wasmer", "wasmer-singlepass", "wazero", "wazy",
    "jsc", "spidermonkey", "wizard", "wavm",
    # Wave 3B: AOTs & Secondary JITs
    "wasm2c", "w2c2", "wasm2go", "zwasm", "chicory-compiler", "endive", "libwasm",
    # Wave 3C: Interpreters
    "wasmi", "wamr", "wasm3", "wasmedge", "submilli", "chasm", "chicory",
    # Wave 3D: GraalWasm (run last after pushing non-Graal results to staging)
    "graalwasm",
]


def run_locked(cmd, env, lock_script, sys_name, planned_minutes, owner):
    if lock_script and os.path.exists(lock_script):
        lcmd = ["python3", lock_script, "--wait"]
        if sys_name == "darwin":
            lcmd += ["--planned-minutes", str(planned_minutes)]
        lcmd += ["--owner", owner, "--"] + cmd
        print("  $", " ".join(lcmd), flush=True)
        res = subprocess.run(lcmd, env=env)
        if sys_name == "linux":
            time.sleep(10)
        return res.returncode
    print("  $", " ".join(cmd), flush=True)
    return subprocess.run(cmd, env=env).returncode


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--scorp-dir", required=True)
    ap.add_argument("--scorp-data", required=True)
    ap.add_argument("--data", default="data")
    ap.add_argument("--wasmfyi", default="./bin/wasmfyi")
    ap.add_argument("--adapters", default="adapters")
    ap.add_argument("--corpora", default="corpora")
    ap.add_argument("--machine-id", default="")
    ap.add_argument("--lock-script", default="")
    ap.add_argument("--pin-cpu", type=int, default=0)
    ap.add_argument("--no-perf", action="store_true")
    ap.add_argument("--skip-latest", action="store_true")
    ap.add_argument("--skip-history", action="store_true")
    args = ap.parse_args()

    sys_name = platform.system().lower()
    arch = platform.machine().lower()
    arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(arch, arch)
    mid = args.machine_id or os.environ.get("WASMFYI_MACHINE_ID") or f"{sys_name}-{arch}"

    env = os.environ.copy()
    env["WASMFYI_MACHINE_ID"] = mid
    os.makedirs(args.scorp_data, exist_ok=True)

    # Discover current calls/wasm-to-host SHA-256
    wth_sha = ""
    manifest_path = os.path.join(args.corpora, "manifest.json")
    if os.path.exists(manifest_path):
        m = json.load(open(manifest_path))
        for w in m.get("workloads", []):
            if w.get("id") == "calls/wasm-to-host":
                wth_sha = w.get("sha256", "")
                break

    # Discover which latest engines exist on this machine in data/results/<mid>/latest/
    latest_dir = os.path.join(args.data, "results", mid, "latest")
    existing_latest = set()
    if os.path.isdir(latest_dir):
        for fn in os.listdir(latest_dir):
            if fn.endswith(".json"):
                existing_latest.add(fn[:-5])

    if not args.skip_latest:
        print(f"\n================ PHASE 1+2: LATEST CALLS/WASM-TO-HOST + SCORP ({mid}) ================", flush=True)
        ordered = [(e, False) for e in TIER1_JIT_AOT] + [(e, True) for e in TIER2_INTERP]
        for eid, is_interp in ordered:
            if existing_latest and eid not in existing_latest:
                continue
            if eid.startswith("wizard-") and (sys_name != "linux" or arch != "amd64"):
                continue

            # 1) Latest calls/wasm-to-host --merge (if outdated)
            latest_json = os.path.join(latest_dir, f"{eid}.json")
            need_wth = False
            if wth_sha and os.path.exists(latest_json):
                try:
                    d = json.load(open(latest_json))
                    wr = (d.get("results") or {}).get("calls/wasm-to-host") or {}
                    need_wth = wr.get("sha256") != wth_sha
                except Exception:
                    need_wth = True

            # Pre-build adapter outside the timing lock if needed
            need_scorp = not os.path.exists(os.path.join(args.scorp_data, "results", mid, "latest", f"{eid}.json"))
            if not need_wth and not need_scorp:
                print(f"✓ SKIP latest {eid} ({mid}): calls/wasm-to-host and scorp already up to date", flush=True)
                continue

            adapter_name = eid.split("-")[0]
            if adapter_name in ("wago", "wasmtime", "wasmer", "chicory", "endive", "libwasm", "zwasm", "wizard", "v8", "jsc", "spidermonkey", "graalwasm", "wazero", "wazy", "wavm", "wasm2c", "w2c2", "wasm2go", "wasm3", "wamr", "wasmi", "wasmedge", "submilli", "chasm"):
                print(f"\n--- pre-building adapter {adapter_name} for {eid} ({mid}) ---", flush=True)
                subprocess.run(
                    [os.path.abspath(args.wasmfyi), "adapters", "build", adapter_name, "--adapters", os.path.abspath(args.adapters)],
                    env=env,
                    check=False,
                )

            if need_wth:
                print(f"--- latest calls/wasm-to-host: {eid} ({mid}) ---", flush=True)
                wcmd = [
                    os.path.abspath(args.wasmfyi), "run",
                    "-e", eid,
                    "-c", "calls/wasm-to-host",
                    "--merge",
                    "--adapters", os.path.abspath(args.adapters),
                    "--corpora-dir", os.path.abspath(args.corpora),
                    "--data", os.path.abspath(args.data),
                    "--launches", "10",
                    "--iters", "10",
                    "--pin-cpu", str(args.pin_cpu),
                ]
                if args.no_perf:
                    wcmd.append("--perf=false")
                rc = run_locked(
                    wcmd, env, args.lock_script, sys_name,
                    planned_minutes=5,
                    owner=f"wasm.fyi: latest calls/wasm-to-host {eid} ({mid})",
                )
                if rc != 0:
                    print(f"WARN: latest calls/wasm-to-host {eid} exited {rc}; continuing", flush=True)

            if need_scorp:
                print(f"--- latest scorp: {eid} ({mid}) ---", flush=True)
                cmd = [
                    os.path.abspath(args.wasmfyi), "run",
                    "-e", eid,
                    "--adapters", os.path.abspath(args.adapters),
                    "--corpora-dir", os.path.abspath(args.scorp_dir),
                    "--data", os.path.abspath(args.scorp_data),
                    "--launches", "1",
                    "--max-launches", "1",
                    "--target-err", "0.05",
                    "--iters", "2" if is_interp else "5",
                    "--timeout", "60s" if is_interp else "90s",
                    "--pin-cpu", str(args.pin_cpu),
                ]
                if args.no_perf:
                    cmd.append("--perf=false")
                rc = run_locked(
                    cmd, env, args.lock_script, sys_name,
                    planned_minutes=20 if is_interp else 15,
                    owner=f"wasm.fyi: latest scorp {eid} ({mid})",
                )
                if rc != 0:
                    print(f"WARN: latest scorp {eid} exited {rc}; continuing", flush=True)

    if not args.skip_history:
        print(f"\n================ PHASE 3: HISTORICAL CALLS + SCORP ({mid}) ================", flush=True)
        hcmd = [
            sys.executable, os.path.abspath("scripts/run-history.py"),
            "--engines", ",".join(HISTORY_ORDER),
            "--mode", "calls+scorp",
            "--data", os.path.abspath(args.data),
            "--scorp-dir", os.path.abspath(args.scorp_dir),
            "--scorp-data", os.path.abspath(args.scorp_data),
            "--wasmfyi", os.path.abspath(args.wasmfyi),
            "--adapters", os.path.abspath(args.adapters),
            "--corpora", os.path.abspath(args.corpora),
            "--machine-id", mid,
            "--pin-cpu", str(args.pin_cpu),
        ]
        if args.lock_script:
            hcmd += ["--lock-script", args.lock_script]
        if args.no_perf:
            hcmd.append("--no-perf")
        print("  $", " ".join(hcmd), flush=True)
        subprocess.run(hcmd, env=env, check=False)

    print(f"\n================ CAMPAIGN COMPLETE ({mid}) ================", flush=True)


if __name__ == "__main__":
    main()
