# wasm.fyi

Statistically rigorous WebAssembly runtime benchmarks, pure Wasm 1.0 corpora, and flag-aware feature support.

> **Governance & Provenance Disclosure:** `wasm.fyi` was initiated by the author of [Wago](https://github.com/wago-org/wago) and is governed under the **`wasm-fyi` GitHub organization** as an open, source-built benchmark suite with runtime-maintained adapters ([`CODEOWNERS`](.github/CODEOWNERS)). See [`GOVERNANCE.md`](GOVERNANCE.md) for our two-track policy (`default` vs. `tuned`), full execution & safety assumptions (guard pages, serial codegen, MVP-only baseline, no disk code caches), and [Corpus RFC template](.github/ISSUE_TEMPLATE/corpus-rfc.md).

## Architecture

- **`adapters/`** — Dead-simple, ultra-low-overhead runtime adapters communicating via **NDJSON over stdio** ([`adapters/PROTOCOL.md`](adapters/PROTOCOL.md)). Timing runs in-process with zero IPC overhead; each adapter self-declares its backends and feature support (including exact opt-in flags!) in `adapter.json`.
- **`corpora/`** — **163 pure Wasm 1.0 (MVP)** workloads (164 KiB total across 33 categories + bidirectional host-call latency benchmarks), mechanically gated by `wasm-tools validate --features=mvp`, buildable from source via `node corpora/build.mjs`, and served directly on-site at `/corpora/wasm/...`.
- **`cli/`** — Single zero-CGO Go binary (`wasmfyi`) modeled on the Wago CLI:
  - **Per-cell statistics**: fresh process launches (`--launches 10`), Barrett et al. detected warmup (`flat`, `warms_up`, `slows_down`, `never_steadies`), median/min/IQR/p95, Kalibera & Jones hierarchical bootstrap 95% CIs, CV with unstable cell flagging, and output checksum verification on every run.
  - **Comparisons**: per-workload ratio 95% CIs, win/loss/tie counts (±2% equivalence band), category-weighted geometric means, and bootstrapped rank intervals (`rank 2–4`).
  - **Phases & resources**: compile, compile µs/KB, instantiate, first call, steady execution, measured cold end-to-end, empty-runtime baseline RSS, per-phase peak RSS deltas, reserved virtual memory, bidirectional host-call latency, and optional Linux `perf stat` hardware counters (instructions, IPC, branch/L1i/iTLB misses).
  - **Live API + real-time baked cache server**: `wasmfyi serve` loads compact JSON from `data/` (`git@github.com:wasm-fyi/data.git`, shallow `--depth=1` clone), computes all aggregations live, bakes/caches `/api/v1/*` and `/llms.txt` in real time, and serves the static frontend.
- **`src/`** — Clean SvelteKit 5 static frontend preserving the dark/light IBM Plex data-dense visual design (`/benchmarks`, `/features`, `/corpora`, `/adapters`, `/compare`, `/history`, `/bench/[id]`).

## Quickstart

```sh
# 1. Build CLI + frontend
just build

# 2. Shallow-sync latest compact JSON data (or run your own benchmarks!)
wasmfyi sync --data data --repo git@github.com:wasm-fyi/data.git

# 3. Run benchmarks locally
wasmfyi run -e v8,wazero,wago,wasmtime -c kernels/image-blur

# 4. Serve live site + API locally at http://127.0.0.1:8788
wasmfyi serve -p 8788
```

## Add Your Own Runtime Adapter

```sh
wasmfyi adapters init my-runtime --lang go   # or --lang node | python
wasmfyi adapters build my-runtime
wasmfyi adapters test my-runtime
wasmfyi run -e my-runtime -c kernels/image-blur
```

See [`adapters/PROTOCOL.md`](adapters/PROTOCOL.md) for the 1-page NDJSON-over-stdio specification.

## Machine-Readable API

All endpoints return CORS-enabled JSON (cached & baked in real time from `wasm-fyi/data`):

- `/api/v1/index.json` — discovery index & revision
- `/api/v1/engines.json` — all adapters, backends, and flags
- `/api/v1/features.json` — self-declared feature matrix with exact flags
- `/api/v1/corpora.json` & `/corpora/manifest.json` — pure Wasm 1.0 corpora & `.wasm` binaries
- `/api/v1/summary/{machine}.json?metric=steady&baseline=v8-default` — rankings, CIs, rank intervals, W/L/T
- `/api/v1/results/{machine}/{engine}.json` — compact per-engine report
- `/api/v1/raw/{machine}/{engine}.json` — downloadable raw per-launch samples
- `/llms.txt` & `/llms-full.txt` — LLM-ready summaries
