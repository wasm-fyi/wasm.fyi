# Governance, Provenance & Execution Assumptions

## Provenance & Conflict-of-Interest Disclosure

`wasm.fyi` was **initiated by the author of [Wago](https://github.com/wago-org/wago)** and is now governed under the **`wasm-fyi` GitHub organization** as an open, source-built, reproducible WebAssembly benchmark suite.

We do **not** describe `wasm.fyi` as an anonymous "third-party" benchmark. Instead, we rely on **radical transparency and verifiability**:

- **Source-built corpora:** Every benchmark `.wasm` artifact is compiled from deterministic, pinned source in [`corpora/`](corpora/), validated against its declared WebAssembly standard, and checked bit-for-bit against a native reference oracle.
- **Runtime-owned adapters:** Every runtime lives in a self-contained directory under [`adapters/<id>/`](adapters/) with its own [`CODEOWNERS`](.github/CODEOWNERS) entry. Maintainers of Wasmtime, Wasmer, WasmEdge, WAMR, Wazero, V8, SpiderMonkey, JavaScriptCore, Chicory, GraalWasm, Zwasm, Wizard, and other runtimes are invited to own and maintain their adapter via pull requests.
- **Visible failures & raw evidence:** Failed or unsupported workloads are recorded explicitly—never silently dropped—and raw per-launch/per-iteration timing data is retained for independent statistical verification.
- **Local & CI reproducibility:** Anyone can run the exact same suite locally with `./bin/wasmfyi run` or verify signed CI attestations from bare-metal runners.

---

## Two Strict Benchmark Tracks

To prevent benchmark gaming while still allowing runtimes to showcase alternative tiers and proposals, every adapter configuration belongs to one of two tracks:

1. **`default` (Production-Safe):**
   - Out-of-the-box production-safe engine defaults.
   - Standard WebAssembly sandboxing intact (memory bounds checks, stack overflow guards, deterministic trapping).
   - No unsafe or non-default flags, no experimental proposals enabled for the MVP baseline corpus.
   - Serial single-threaded function compilation (see assumptions below).
2. **`tuned` (Opt-In):**
   - Explicitly tagged non-default backends, compiler tiers, or opt-in proposal builds (e.g., Wasmer Singlepass vs. Cranelift, Wasmtime Winch vs. Cranelift, forced tier-up, or separate ISA lanes like `simd128`, `relaxed-simd`, `wide-arithmetic`, `memory64`).
   - Always labeled with its exact backend/flags and never mixed into the `default` baseline ranking.

---

## Execution & Safety Assumptions

Every adapter on the **`default` (Production-Safe)** track MUST adhere to the following assumptions:

| Capability / Setting | Policy on `default` Track | Notes & Rationale |
|---|---|---|
| **Guard pages & signal-based bounds checks** | **Allowed (encouraged)** | Standard production-safe technique (4 GiB virtual memory reservation + guard region + signal handler). Must preserve exact Wasm trap semantics. |
| **Disabling bounds checks / unsafe memory** | **Disallowed** | All memory accesses must remain sandboxed; unsafe/unchecked memory flags are forbidden on all tracks. |
| **Stack overflow guards & trap semantics** | **Required** | Must preserve standard Wasm trapping (div-by-zero, OOB memory, unreachable, stack exhaustion). |
| **Parallel / background function codegen** | **Disabled (`1` compiler thread)** | Compile-time benchmarks measure single-core compiler efficiency, not host core count. Runtimes must disable background/async/parallel compilation threads (e.g., Wago `WithFunctionWorkers(1)`, V8 `--wasm-num-compilation-tasks=1 --no-wasm-async-compilation`, JSC `--useConcurrentJIT=false --numberOfWasmCompilerThreads=1`, SpiderMonkey `--no-threads`, Wasmer `RAYON_NUM_THREADS=1`, Wasmtime without `parallel-compilation`, JVM `-XX:-BackgroundCompilation`). |
| **Optimization tier** | **Highest production-safe tier** | Production-optimal safe settings (e.g., Cranelift `OptLevel::Speed`, `-O3` for AOT C transpilers, native JIT enabled where it is the default backend). |
| **Wasm 1.0 (MVP) baseline corpus** | **Strictly MVP only** | Every baseline `.wasm` must pass `wasm-tools validate --features=mvp`. Zero SIMD, zero WASI, zero post-MVP instructions. |
| **SIMD (`simd128`) & Relaxed SIMD** | **Not used in MVP baseline** | Only allowed in dedicated, separately labeled ISA/proposal tracks. |
| **Wide arithmetic (`wide-arithmetic`)** | **Not used in MVP baseline** | Only allowed in dedicated, separately labeled proposal tracks. |
| **Memory64 / Multi-memory / GC / Tail-call / Exceptions** | **Not used in MVP baseline** | Only allowed in dedicated proposal tracks; never mixed into MVP comparisons. |
| **WASI / host I/O** | **Disabled in compute corpora** | Pure Wasm modules with zero imports, except the dedicated FFI microbenchmarks (`calls/wasm-to-host`) which import a single `env.host_add(i32, i32) -> i32`. |
| **Pre-compilation / persistent disk code caches** | **Disallowed for JIT compile timing** | Every launch starts a fresh adapter process and compiles from raw `.wasm` bytes. AOT transpilers (`wasm2c`, `w2c2`, `wasm2go`) are tagged `kind: "aot"` and time full transpile + native compilation. |
| **Fuel / epoch interruption metering** | **Off by default** | Default runtime metering configuration (off unless a dedicated metering track is introduced). |
| **Deterministic output verification** | **Required on every workload** | Every workload's return value(s) must match the native C reference oracle bit-for-bit; mismatches are recorded as `failed`. |
| **Host isolation & serialization** | **Single active timing batch per host** | Timing runs are serialized per physical machine (shared host lock, AC power, recorded OS/CPU profile). |

---

## Hardware Profiles

Benchmark results are partitioned by physical host profile rather than collapsed into a single universal score:

- **`darwin/arm64`** — Apple M4 Max (macOS, ARM64)
- **`linux/amd64`** — Bare-metal AMD Ryzen 7 7800X3D (Linux x86-64)

Additional bare-metal or embedded profiles may be added as dedicated `data/results/<os>-<arch>/` directories.

---

## Corpus Namespaces

Workloads are organized strictly by provenance and category—never by runtime name:

- `kernels/` — Self-contained domain kernels (image, vision, audio, DB, compilers, crypto, ML, etc.)
- `polybench/` — PolyBench/C numerical & linear-algebra kernels
- `classic/` — Classic library & algorithm workloads (JSON, regex, FFT, compression, hashing)
- `realworld/` — Real-world protocol, finance, DSP, optimization, web, and serialization workloads
- `micro/` — Targeted microbenchmarks (call overhead, recursion, memory, indirect dispatch)
- `calls/` — Host ↔ Wasm FFI boundary benchmarks

To propose a new workload (including multi-second macro workloads or new proposal lanes), open a [Corpus RFC](.github/ISSUE_TEMPLATE/corpus-rfc.md).
