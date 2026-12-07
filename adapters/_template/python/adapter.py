#!/usr/bin/env python3
"""Minimal zero-dependency Python template for a wasm.fyi NDJSON-over-stdio adapter.

Copy this directory (`wasmfyi adapters init my-runtime --lang python`) and replace
the three placeholder hooks (compile_wasm, instantiate_mod, call_export) with calls
to your runtime.
"""
import json, resource, sys, time

def max_rss_bytes():
    ru = resource.getrusage(resource.RUSAGE_SELF)
    return ru.ru_maxrss if sys.platform == "darwin" else ru.ru_maxrss * 1024

for raw in sys.stdin:
    line = raw.strip()
    if not line:
        continue
    req = json.loads(line)
    op = req.get("op")
    if op == "info":
        res = {
            "ok": True, "id": "my-runtime", "version": "0.1.0",
            "backend": "default", "kind": "interpreter",
            "rss_bytes": max_rss_bytes(),
            "capabilities": ["compile", "instantiate", "call"],
        }
    elif op == "compile":
        with open(req["path"], "rb") as f:
            wasm_bytes = f.read()
        t0 = time.monotonic_ns()
        # TODO: mod = my_runtime.compile(wasm_bytes)
        dt = time.monotonic_ns() - t0
        res = {"ok": True, "module_id": "m1", "time_ns": dt, "rss_bytes": max_rss_bytes()}
    elif op == "instantiate":
        t0 = time.monotonic_ns()
        # TODO: inst = my_runtime.instantiate(mod, imports=req.get("imports"))
        dt = time.monotonic_ns() - t0
        res = {"ok": True, "instance_id": "i1", "time_ns": dt, "rss_bytes": max_rss_bytes()}
    elif op == "call":
        samples = max(1, int(req.get("samples", 1)))
        repeat = max(1, int(req.get("repeat", 1)))
        samples_ns = []
        for _ in range(samples):
            t0 = time.monotonic_ns()
            for _ in range(repeat):
                pass  # TODO: out = inst.call(req["export"], *req.get("args", []))
            samples_ns.append(time.monotonic_ns() - t0)
        res = {
            "ok": True, "first_ns": samples_ns[0], "samples_ns": samples_ns,
            "rss_bytes": max_rss_bytes(), "results": ["0"],
        }
    elif op == "drop":
        res = {"ok": True}
    elif op == "quit":
        print(json.dumps({"ok": True}), flush=True)
        break
    else:
        res = {"ok": False, "status": "failed", "error": f"unknown op: {op}"}
    print(json.dumps(res), flush=True)
