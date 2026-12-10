# Governance, Provenance & Execution Assumptions

## Provenance & Conflict-of-Interest Disclosure

`wasm.fyi` is created and maintained by **Jairus Tanaka (`JairusSW`)**, who is also the author of **[Wago](https://wago.sh)** ([`wago-org/wago`](https://github.com/wago-org/wago)), and is governed under the **`wasm-fyi` GitHub organization** as an open, source-built, reproducible WebAssembly benchmark suite.

We do **not** present `wasm.fyi` as an anonymous "third-party" benchmark. Because the author of `wasm.fyi` also develops a WebAssembly runtime measured on the site, trust must come from **radical transparency, adversarial anti-overfitting checks, and full reproducibility** rather than anonymity.

---

## How We Mitigate Benchmark Bias

To prevent corpus overfitting, benchmark gaming, or inadvertent favoritism toward any runtime (including Wago), `wasm.fyi` applies five concrete mitigations:

1. **Bytecode Diversification (`ocorp`):**
   We run [**`ocorp`**](https://github.com/wasm-fyi/ocorp), a seeded, semantics-preserving, performance-neutral WebAssembly bytecode diversifier built for `wasm.fyi`. `ocorp` shuffles module layout, local indices, control-flow shapes, instruction schedules, data segments, and LEB128 encodings to defeat corpus-specific peephole or template pattern matching without degrading steady-state performance on general optimizing compilers.
2. **Private Blind-Holdout Corpus (`scorp`):**
   Alongside the public 163-workload suite, we validate runtimes against **`scorp`** (secret-corpus), a private blind-holdout set of unseen WebAssembly workloads. `scorp` verifies that compiler and runtime gains generalize to real, unseen programs rather than overfitting to the public corpus.
3. **Single Production-Safe Track:**
   Every runtime runs on a single production-safe track under identical rules — full WebAssembly memory sandboxing, stack overflow guards, strict IEEE-754 floating-point semantics (`-fno-fast-math -ffp-contract=off`), single-threaded compilation, and fresh process launches. Every backend/tier is explicitly labeled with its exact version and flags.
4. **Source-Built Corpora & Bit-for-Bit Oracles:**
   Every public `.wasm` artifact is compiled from deterministic, pinned source in [`corpora/`](corpora/), validated against Wasm 1.0 MVP (`wasm-tools validate --features=mvp`), and checked bit-for-bit against a native C reference oracle on every launch. Failed or unsupported workloads are recorded explicitly — never silently dropped.
5. **Runtime-Owned Adapters & Public Raw Evidence:**
   Every runtime lives in a self-contained directory under [`adapters/<id>/`](adapters/) with its own [`CODEOWNERS`](.github/CODEOWNERS) entry. Maintainers of Wasmtime, Wasmer, WasmEdge, WAMR, Wazero, V8, SpiderMonkey, JavaScriptCore, Chicory, GraalWasm, Zwasm, Wizard, and other runtimes are invited to own and tune their adapter (within production-safe rules) via pull requests. All raw per-launch/per-iteration samples are published in [`wasm-fyi/data`](https://github.com/wasm-fyi/data), and anyone can reproduce the entire suite locally with `wasmfyi run`.

---

## Execution & Safety Assumptions

Every adapter MUST adhere to the following production-safe assumptions:

| Capability / Setting | Policy | Notes & Rationale |
|---|---|---|
| **Guard pages & signal-based bounds checks** | **Allowed (encouraged)** | Standard production-safe technique (4 GiB virtual memory reservation + guard region + signal handler). Must preserve exact Wasm trap semantics. |
| **Disabling bounds checks / unsafe memory** | **Disallowed** | All memory accesses must remain sandboxed; unsafe/unchecked memory flags are forbidden. |
| **Strict IEEE-754 floating-point** | **Required** | `-ffast-math` and FP contraction (`-ffp-contract=fast`) are disallowed (C transpilers must pass `-fno-fast-math -ffp-contract=off`). |
| **Stack overflow guards & trap semantics** | **Required** | Must preserve standard Wasm trapping (div-by-zero, OOB memory, unreachable, stack exhaustion). |
| **Parallel / background function codegen** | **Disabled (`1` compiler thread)** | Compile-time benchmarks measure single-core compiler efficiency, not host core count. Runtimes must disable background/async/parallel compilation threads (e.g., Wago `WithFunctionWorkers(1)`, V8 `--wasm-num-compilation-tasks=1 --no-wasm-async-compilation`, JSC `--useConcurrentJIT=false --numberOfWasmCompilerThreads=1`, SpiderMonkey `--no-threads`, Wasmer `RAYON_NUM_THREADS=1`, Wasmtime without `parallel-compilation`, JVM `-XX:-BackgroundCompilation`). |
| **Optimization tier** | **Production-optimal safe settings** | Each engine/backend uses its highest production-safe optimization tier (e.g., Cranelift `OptLevel::Speed`, `-O3 -fno-fast-math -ffp-contract=off` for AOT C transpilers). Distinct tiers (e.g., Cranelift vs. Winch, TurboFan vs. Liftoff) are labeled separately. |
| **Wasm 1.0 (MVP) baseline corpus** | **Strictly MVP only** | Every baseline `.wasm` must pass `wasm-tools validate --features=mvp`. Zero SIMD, zero WASI, zero post-MVP instructions. |
| **Post-MVP proposals (`simd128`, `gc`, `memory64`, `threads`, etc.)** | **Tracked separately** | Tracked on `/features` with exact required flags; never mixed into the Wasm 1.0 MVP baseline corpus. |
| **WASI / host I/O** | **Disabled in compute corpora** | Pure Wasm modules with zero imports, except the dedicated FFI benchmark (`calls/wasm-to-host`) which imports a single typed identity function `env.host_id(i32) -> i32`. |
| **Pre-compilation / persistent disk code caches** | **Disallowed for JIT compile timing** | Every launch starts a fresh adapter process and compiles from raw `.wasm` bytes. AOT transpilers (`wasm2c`, `w2c2`, `wasm2go`) are tagged `kind: "aot"` and time full transpile + native compilation. |
| **Fuel / epoch interruption metering** | **Off by default** | Default runtime metering configuration. |
| **Deterministic output verification** | **Required on every workload** | Every workload's return value(s) must match the native C reference oracle bit-for-bit; mismatches are recorded as `failed`. |
| **Host isolation & serialization** | **Single active timing batch per host** | Timing runs are serialized per physical machine via a kernel host lock, with OS/CPU profile recorded per report. |

---

## Hardware Profiles

Benchmark results are partitioned by physical host profile rather than collapsed into a single universal score:

- **`darwin-arm64`** — Apple M4 Max (macOS, ARM64)
- **`linux-amd64`** — Bare-metal AMD Ryzen 7 7800X3D (Linux x86-64)
- **`linux-amd64-5950x`** — Bare-metal AMD Ryzen 9 5950X (Linux x86-64)

Additional bare-metal or embedded profiles may be added as dedicated `data/results/<machine-id>/` directories.

---

## Corpus Namespaces

Workloads are organized strictly by provenance and category — never by runtime name:

- `kernels/` — Self-contained domain kernels (image, vision, audio, DB, compilers, crypto, ML, etc.)
- `polybench/` — PolyBench/C numerical & linear-algebra kernels
- `classic/` — Classic library & algorithm workloads (JSON, regex, FFT, compression, hashing)
- `realworld/` — Real-world protocol, finance, DSP, optimization, web, and serialization workloads
- `micro/` — Targeted microbenchmarks (call overhead, recursion, memory, indirect dispatch)
- `calls/` — Host ↔ Wasm FFI boundary benchmarks

To propose a new workload, open a [Corpus RFC](.github/ISSUE_TEMPLATE/corpus-rfc.md).
