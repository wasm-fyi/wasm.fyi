#!/usr/bin/env python3
"""
Privacy-preserving scorp aggregator, weighted scorer, deviance tracker, and
confidence calculator for wasm.fyi.

Reads full per-workload scorp results from the private directory
(`../scorp/results/wasmfyi-data` by default), computes aggregate metrics ONLY,
and merges the compact `scorp` summary block into public `data/results/...`.

NEVER writes any individual scorp workload ID, hash, or per-workload timing
into public `data/`.
"""
import argparse
import glob
import gzip
import hashlib
import json
import math
import os
import re
import sys

PUBLIC_WEIGHT = 163
SCORP_WEIGHT = 205
REF_ENGINE = "v8-turbofan"


def sha256_file(path):
    if not path or not os.path.isfile(path):
        return ""
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def read_json(path):
    if path.endswith(".gz"):
        with gzip.open(path, "rt", encoding="utf-8") as f:
            return json.load(f)
    with open(path, "r", encoding="utf-8") as f:
        return json.load(f)


def write_json(path, obj):
    raw = (json.dumps(obj, separators=(",", ":")) + "\n").encode("utf-8")
    if path.endswith(".gz"):
        with gzip.open(path, "wb", compresslevel=9) as f:
            f.write(raw)
    else:
        with open(path, "wb") as f:
            f.write(raw)


def geomean(vals):
    pos = [v for v in vals if v is not None and v > 0 and math.isfinite(v)]
    if not pos:
        return 0.0
    return math.exp(sum(math.log(v) for v in pos) / len(pos))


def cell_median_ms(cell):
    if not isinstance(cell, dict):
        return None
    v = cell.get("med")
    if v is None:
        v = cell.get("median_ns")
    if v is None or v <= 0:
        return None
    return v / 1e6


def cell_rel_ci(cell):
    if not isinstance(cell, dict):
        return None
    med = cell.get("med") or cell.get("median_ns")
    ci = cell.get("ci95")
    if isinstance(ci, list) and len(ci) == 2:
        lo, hi = ci[0], ci[1]
    else:
        lo, hi = cell.get("ci_low_ns"), cell.get("ci_high_ns")
    if not med or med <= 0 or lo is None or hi is None:
        return None
    return max(0.0, (hi - lo) / (2.0 * med))


def report_public_steady_gm(rep):
    vals = []
    for wid, wr in (rep.get("results") or {}).items():
        if wid.startswith("calls/"):
            continue
        if wr.get("status") != "ok":
            continue
        ms = cell_median_ms(wr.get("steady"))
        if ms and ms > 0:
            vals.append(ms)
    return geomean(vals)


def sanitize_error(err_str):
    if not err_str:
        return ""
    # Strip any filesystem paths or .wasm filenames to prevent leaking scorp workload names.
    s = re.sub(r"/[^\s\"':,]+\.wasm", "<scorp.wasm>", str(err_str))
    s = re.sub(r"/tmp/scorp-ephemeral-[^\s\"':,]+", "<scorp>", s)
    s = re.sub(r"/var/folders/[^\s\"':,]+/scorp-ephemeral-[^\s\"':,]+", "<scorp>", s)
    s = re.sub(r"\b(?:as|c|cpp|go|rust|zig|oss-c|oss-libs|oss-rust)/[a-z0-9_-]+\b", "<scorp>", s)
    return s[:200]


def summarize_scorp_report(rep, vault_sha):
    results = rep.get("results") or {}
    passed = failed = unsupported = timeout = 0
    steady_ms = []
    compile_ms = []
    inst_ms = []
    e2e_ms = []
    rel_cis = []
    anon_workloads = {}

    # First pass: collect aggregate stats and status per opaque ID
    raw_entries = []
    for idx, wid in enumerate(sorted(results.keys()), 1):
        wr = results[wid]
        anon_id = f"scorp/{idx:03d}"
        st = wr.get("status", "failed")
        c = cell_median_ms(wr.get("compile"))
        ins = cell_median_ms(wr.get("inst"))
        fi = cell_median_ms(wr.get("first"))
        s = cell_median_ms(wr.get("steady"))
        e = cell_median_ms(wr.get("e2e"))
        raw_entries.append((anon_id, st, bool(wr.get("checksum_ok", False)), wr.get("error")))

        if st == "ok":
            passed += 1
            if s:
                steady_ms.append(s)
            if c:
                compile_ms.append(c)
            if ins:
                inst_ms.append(ins)
            if e:
                e2e_ms.append(e)
            rc = cell_rel_ci(wr.get("steady"))
            if rc is not None:
                rel_cis.append(rc)
        elif st == "unsupported":
            unsupported += 1
        elif st == "timeout":
            timeout += 1
        else:
            failed += 1

    # Second pass: assign uniform total/n timing to passing opaque IDs (no per-workload timing fingerprint)
    n_pass = max(1, passed)
    avg_steady = round(sum(steady_ms) / n_pass, 4) if steady_ms else 0.0
    avg_compile = round(sum(compile_ms) / n_pass, 4) if compile_ms else 0.0
    avg_inst = round(sum(inst_ms) / n_pass, 4) if inst_ms else 0.0
    avg_e2e = round(sum(e2e_ms) / n_pass, 4) if e2e_ms else 0.0

    for anon_id, st, chk, err in raw_entries:
        entry = {
            "status": st,
            "checksum_ok": chk,
        }
        if st == "ok":
            if avg_compile:
                entry["compile_ms"] = avg_compile
            if avg_inst:
                entry["inst_ms"] = avg_inst
            if avg_steady:
                entry["steady_ms"] = avg_steady
            if avg_e2e:
                entry["e2e_ms"] = avg_e2e
        elif err:
            entry["error"] = sanitize_error(err)
        anon_workloads[anon_id] = entry

    count = max(len(results), SCORP_WEIGHT) if results else SCORP_WEIGHT
    pol = rep.get("policy") or {}
    return {
        "corpus_count": len(results) if results else SCORP_WEIGHT,
        "passed": passed,
        "failed": failed,
        "unsupported": unsupported,
        "timeout": timeout,
        "shuffled": False,
        "vault_sha256": vault_sha or rep.get("corpus_sha256", ""),
        "wall_time_s": round(float(rep.get("wall_time_s") or 0.0), 3),
        "launches": int(pol.get("launches") or 0),
        "iterations": int(pol.get("iterations") or 0),
        "steady_geomean_ms": round(geomean(steady_ms), 4),
        "steady_total_ms": round(sum(steady_ms), 3),
        "compile_geomean_ms": round(geomean(compile_ms), 4),
        "inst_geomean_ms": round(geomean(inst_ms), 4),
        "e2e_geomean_ms": round(geomean(e2e_ms), 4),
        "mean_rel_ci": round(sum(rel_cis) / len(rel_cis), 5) if rel_cis else 0.0,
        "workloads": anon_workloads,
        "_weight_n": count,
    }


def weighted_gm(pub_gm, scorp_gm, pub_n=PUBLIC_WEIGHT, scorp_n=SCORP_WEIGHT):
    if pub_gm <= 0 or scorp_gm <= 0:
        return 0.0
    return math.exp(
        (pub_n * math.log(pub_gm) + scorp_n * math.log(scorp_gm)) / (pub_n + scorp_n)
    )


def compute_confidence(dev_ratio, passed, corpus_count, mean_rel_ci, has_complete_base):
    if dev_ratio and dev_ratio > 0:
        s_gen = math.exp(-3.0 * abs(math.log(dev_ratio)))
    else:
        s_gen = 0.0
    denom = max(1, corpus_count)
    s_cov = min(1.0, max(0.0, passed / denom))
    s_prec = max(0.0, min(1.0, 1.0 - (mean_rel_ci / 0.15)))
    s_base = 1.0 if has_complete_base else 0.5
    score = round(100.0 * (0.50 * s_gen + 0.25 * s_cov + 0.15 * s_prec + 0.10 * s_base), 1)
    dev_pct = (dev_ratio - 1.0) * 100.0 if dev_ratio else 0.0
    if score >= 85.0 and dev_pct <= 15.0:
        tier = "high"
    elif score >= 70.0 and dev_pct <= 15.0:
        tier = "moderate"
    else:
        tier = "investigate"
    return score, tier


def load_private_scorp(scorp_data_dir, vault_sha):
    """Returns:
    by_latest[(mid, eid)] = summary
    by_date[(mid, date, eid)] = summary
    by_ver[(mid, eid, ver)] = summary
    """
    by_latest = {}
    by_date = {}
    by_ver = {}
    results_root = os.path.join(scorp_data_dir, "results")
    if not os.path.isdir(results_root):
        return by_latest, by_date, by_ver

    for mid in sorted(os.listdir(results_root)):
        mdir = os.path.join(results_root, mid)
        if not os.path.isdir(mdir):
            continue
        for f in sorted(glob.glob(os.path.join(mdir, "latest", "*.json"))):
            rep = read_json(f)
            eid = (rep.get("engine") or {}).get("id") or os.path.basename(f)[:-5]
            ver = (rep.get("engine") or {}).get("version") or ""
            s = summarize_scorp_report(rep, vault_sha)
            by_latest[(mid, eid)] = s
            if ver:
                by_ver[(mid, eid, ver)] = s
        for f in sorted(glob.glob(os.path.join(mdir, "history", "*", "*.json.gz"))):
            date = os.path.basename(os.path.dirname(f))
            rep = read_json(f)
            eid = (rep.get("engine") or {}).get("id") or os.path.basename(f)[:-8]
            ver = (rep.get("engine") or {}).get("version") or ""
            s = summarize_scorp_report(rep, vault_sha)
            by_date[(mid, date, eid)] = s
            if ver and (mid, eid, ver) not in by_ver:
                by_ver[(mid, eid, ver)] = s
    return by_latest, by_date, by_ver


def audit_no_leakage(data_dir, public_manifest_path):
    pub_manifest = read_json(public_manifest_path)
    allowed_wids = {w["id"] for w in pub_manifest.get("workloads", [])}
    leaks = []
    for pattern in [
        os.path.join(data_dir, "results", "*", "latest", "*.json"),
        os.path.join(data_dir, "results", "*", "history", "*", "*.json.gz"),
    ]:
        for path in glob.glob(pattern):
            rep = read_json(path)
            for wid in (rep.get("results") or {}).keys():
                if wid not in allowed_wids:
                    leaks.append((path, wid))
                    if len(leaks) >= 20:
                        return leaks
            sc_wls = ((rep.get("scorp") or {}).get("workloads") or {})
            for swid in sc_wls.keys():
                if not re.match(r"^scorp/\d{3}$", swid):
                    leaks.append((path, f"scorp.workloads:{swid}"))
                    if len(leaks) >= 20:
                        return leaks
    return leaks


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--data", default="data", help="Public wasm-fyi/data directory")
    ap.add_argument(
        "--scorp-data",
        default="../scorp/results/wasmfyi-data",
        help="Private scorp results directory",
    )
    ap.add_argument(
        "--vault",
        default="../scorp/vault/scorp.tar.gz.enc",
        help="Path to encrypted scorp vault (for vault_sha256 only)",
    )
    ap.add_argument("--public-manifest", default="corpora/manifest.json")
    ap.add_argument("--ref-engine", default=REF_ENGINE)
    ap.add_argument("--audit-only", action="store_true")
    ap.add_argument("--dry-run", action="store_true")
    args = ap.parse_args()

    if args.audit_only:
        leaks = audit_no_leakage(args.data, args.public_manifest)
        if leaks:
            print(f"FAIL: found {len(leaks)} non-public workload IDs in {args.data}:")
            for p, w in leaks:
                print(f"  {p}: {w}")
            sys.exit(1)
        print(f"OK: zero scorp workload leakage in {args.data}")
        return

    vault_sha = sha256_file(args.vault)
    by_latest, by_date, by_ver = load_private_scorp(args.scorp_data, vault_sha)
    print(
        f"Loaded private scorp reports: {len(by_latest)} latest, "
        f"{len(by_date)} dated history, {len(by_ver)} unique (machine,engine,ver)"
    )

    pub_manifest = read_json(args.public_manifest)
    wth_sha = next(
        (w["sha256"] for w in pub_manifest["workloads"] if w["id"] == "calls/wasm-to-host"),
        "",
    )

    results_root = os.path.join(args.data, "results")
    updated_files = 0

    for mid in sorted(os.listdir(results_root)):
        mdir = os.path.join(results_root, mid)
        if not os.path.isdir(mdir):
            continue

        # 1. Discover earliest (t0) public + scorp geomean per engine across history -> latest
        first_baseline = {}  # eid -> (ver, pub_gm, scorp_gm)
        hist_dates = sorted(
            d for d in os.listdir(os.path.join(mdir, "history"))
            if os.path.isdir(os.path.join(mdir, "history", d))
        ) if os.path.isdir(os.path.join(mdir, "history")) else []

        for d in hist_dates:
            for f in sorted(glob.glob(os.path.join(mdir, "history", d, "*.json.gz"))):
                rep = read_json(f)
                eid = (rep.get("engine") or {}).get("id") or os.path.basename(f)[:-8]
                if eid in first_baseline:
                    continue
                ver = (rep.get("engine") or {}).get("version") or ""
                sc = by_date.get((mid, d, eid)) or by_ver.get((mid, eid, ver))
                if not sc or sc["steady_geomean_ms"] <= 0:
                    continue
                pgm = report_public_steady_gm(rep)
                if pgm > 0:
                    first_baseline[eid] = (ver, pgm, sc["steady_geomean_ms"])

        # Fallback to latest if no historical scorp exists yet for an engine
        latest_pub_gm = {}
        latest_scorp_gm = {}
        for f in sorted(glob.glob(os.path.join(mdir, "latest", "*.json"))):
            rep = read_json(f)
            eid = (rep.get("engine") or {}).get("id") or os.path.basename(f)[:-5]
            ver = (rep.get("engine") or {}).get("version") or ""
            pgm = report_public_steady_gm(rep)
            latest_pub_gm[eid] = pgm
            sc = by_latest.get((mid, eid)) or by_ver.get((mid, eid, ver))
            if sc and sc["steady_geomean_ms"] > 0:
                latest_scorp_gm[eid] = sc["steady_geomean_ms"]
                if eid not in first_baseline and pgm > 0:
                    first_baseline[eid] = (ver, pgm, sc["steady_geomean_ms"])

        ref_pub = latest_pub_gm.get(args.ref_engine, 0.0)
        ref_scorp = latest_scorp_gm.get(args.ref_engine, 0.0)

        def enrich(rep, sc_raw, ref_p, ref_s):
            eid = (rep.get("engine") or {}).get("id", "")
            pgm = report_public_steady_gm(rep)
            sgm = sc_raw["steady_geomean_ms"]
            sc = {k: v for k, v in sc_raw.items() if not k.startswith("_")}
            sc["weighted_geomean_ms"] = round(
                weighted_gm(pgm, sgm, PUBLIC_WEIGHT, sc["corpus_count"] or SCORP_WEIGHT),
                4,
            )

            # Longitudinal deviance vs runtime's own earliest captured version (t0)
            dev_for_conf = 1.0
            if eid in first_baseline and pgm > 0 and sgm > 0:
                t0_ver, t0_pub, t0_scorp = first_baseline[eid]
                g_pub = pgm / t0_pub
                g_scorp = sgm / t0_scorp
                d_hist = g_scorp / g_pub if g_pub > 0 else 1.0
                sc["baseline_first_version"] = t0_ver
                sc["public_vs_first_ratio"] = round(g_pub, 4)
                sc["scorp_vs_first_ratio"] = round(g_scorp, 4)
                sc["deviance_ratio"] = round(d_hist, 4)
                sc["deviance_pct"] = round((d_hist - 1.0) * 100.0, 2)
                dev_for_conf = d_hist

            # Cross-runtime deviance vs ref_engine (v8-turbofan)
            if ref_p > 0 and ref_s > 0 and pgm > 0 and sgm > 0:
                r_pub = pgm / ref_p
                r_scorp = sgm / ref_s
                d_ref = r_scorp / r_pub if r_pub > 0 else 1.0
                sc["ref_engine"] = args.ref_engine
                sc["ref_deviance_ratio"] = round(d_ref, 4)
                sc["ref_deviance_pct"] = round((d_ref - 1.0) * 100.0, 2)
                # If this is the only version (d_hist == 1.0), use ref deviance for confidence
                if sc.get("deviance_ratio", 1.0) == 1.0 and eid != args.ref_engine:
                    dev_for_conf = d_ref

            wth = (rep.get("results") or {}).get("calls/wasm-to-host") or {}
            has_base = (wth.get("sha256") == wth_sha) and (pgm > 0)
            conf, tier = compute_confidence(
                dev_for_conf,
                sc["passed"],
                sc["corpus_count"],
                sc["mean_rel_ci"],
                has_base,
            )
            sc["confidence"] = conf
            sc["confidence_tier"] = tier
            return sc

        # 2. Update latest/
        rows = []
        for f in sorted(glob.glob(os.path.join(mdir, "latest", "*.json"))):
            rep = read_json(f)
            eid = (rep.get("engine") or {}).get("id") or os.path.basename(f)[:-5]
            ver = (rep.get("engine") or {}).get("version") or ""
            sc_raw = by_latest.get((mid, eid)) or by_ver.get((mid, eid, ver))
            if not sc_raw:
                continue
            sc = enrich(rep, sc_raw, ref_pub, ref_scorp)
            rep["scorp"] = sc
            if not args.dry_run:
                write_json(f, rep)
            updated_files += 1
            rows.append((eid, ver, sc))

        # 3. Update history/
        for d in hist_dates:
            # Find ref_engine on this date (fallback to latest)
            rp_d, rs_d = ref_pub, ref_scorp
            ref_path = os.path.join(mdir, "history", d, f"{args.ref_engine}.json.gz")
            if os.path.isfile(ref_path):
                rrep = read_json(ref_path)
                rver = (rrep.get("engine") or {}).get("version") or ""
                rsc = by_date.get((mid, d, args.ref_engine)) or by_ver.get((mid, args.ref_engine, rver))
                if rsc and rsc["steady_geomean_ms"] > 0:
                    rp_cand = report_public_steady_gm(rrep)
                    if rp_cand > 0:
                        rp_d, rs_d = rp_cand, rsc["steady_geomean_ms"]

            for f in sorted(glob.glob(os.path.join(mdir, "history", d, "*.json.gz"))):
                rep = read_json(f)
                eid = (rep.get("engine") or {}).get("id") or os.path.basename(f)[:-8]
                ver = (rep.get("engine") or {}).get("version") or ""
                sc_raw = by_date.get((mid, d, eid)) or by_ver.get((mid, eid, ver))
                if not sc_raw:
                    continue
                rep["scorp"] = enrich(rep, sc_raw, rp_d, rs_d)
                if not args.dry_run:
                    write_json(f, rep)
                updated_files += 1

        if rows:
            print(f"\n=== [{mid}] Latest scorp summary ({len(rows)} engines) ===")
            print(
                f"{'Engine':<24} {'Pass':>7} {'Wall(s)':>8} {'ScorpGM':>9} "
                f"{'WtGM':>8} {'HistDev':>8} {'RefDev':>8} {'Conf':>6} {'Tier'}"
            )
            for eid, _, sc in sorted(rows, key=lambda x: -x[2]["confidence"]):
                print(
                    f"{eid:<24} {sc['passed']:>3}/{sc['corpus_count']:<3} "
                    f"{sc['wall_time_s']:>8.1f} {sc['steady_geomean_ms']:>9.2f} "
                    f"{sc['weighted_geomean_ms']:>8.2f} {sc.get('deviance_pct', 0):>+7.1f}% "
                    f"{sc.get('ref_deviance_pct', 0):>+7.1f}% {sc['confidence']:>6.1f} {sc['confidence_tier']}"
                )

    print(f"\nUpdated {updated_files} public report files.")
    leaks = audit_no_leakage(args.data, args.public_manifest)
    if leaks:
        print(f"ERROR: detected {len(leaks)} leaked workload IDs!", file=sys.stderr)
        sys.exit(1)
    print("Audit OK: zero scorp workload leakage in public data/.")


if __name__ == "__main__":
    main()
