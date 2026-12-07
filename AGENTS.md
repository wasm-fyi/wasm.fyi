# wasm.fyi Agent Instructions

## Shared Benchmark Lock (`~/LOCK.md`)

**All timing-sensitive benchmarks and measurements MUST coordinate via `~/LOCK.md` and `~/benchmark-lock.py`.**

1. **Read `~/LOCK.md` before running any timing benchmark** to check current coordination notes and power/host policies.
2. **Non-timing work may run in parallel** without the lock (builds, compilation, correctness tests, linting, corpus generation, unit tests).
3. **Only one timing-sensitive workload may run at a time per physical host.**
   - Check lock status first:
     ```sh
     python3 ~/benchmark-lock.py --status
     ```
   - Wrap every timing batch on this Mac with:
     ```sh
     python3 ~/benchmark-lock.py --wait --planned-minutes 10 --owner "wasm.fyi: <purpose>" -- <command>
     ```
   - Wrap every timing batch on Hub (`hub@hub`) with Hub's lock (check `/home/hub/LOCK.md` for status and leave a 10-second handoff window between batches):
     ```sh
     ssh hub@hub 'python3 /home/hub/benchmark-lock.py --wait --owner "wasm.fyi: <purpose>" -- <command>'
     ```
4. **Fairness & hold limits**:
   - Keep each hold short (target ≤ 30 minutes; prefer releasing between individual engine batches so waiting agents on other repos can interleave).
   - Never delete the kernel lock file, overwrite `~/.benchmark-lock-owner.json`, or cancel another agent's in-flight work.
   - If a batch overruns its planned duration, let it finish rather than cancelling and restarting.
   - Check power state (`pmset -g batt`) and concurrent CPU load before qualifying timing evidence.

## Project Constraints

- **UI**: Do not modify `src/`, `package.json`, `svelte.config.js`, or `vite.config.ts` without explicit user permission.
- **Terminology**: Use `adapters/` (never `plugins/`).
- **Corpora**: Strictly pure Wasm 1.0 (MVP) only — zero SIMD, zero WASI, zero `wago/` prefixes. Every `.wasm` must pass `wasm-tools validate --features=mvp` and match its reference oracle.
- **Adapter settings**: Always use production-optimal safe flags (guard pages / signal-based bounds checks, highest safe optimization tier, never disabling memory safety).
- **External writes**: Do not push to `git@github.com:wasm-fyi/data.git` or deploy to `root@remote` without explicit user approval.
