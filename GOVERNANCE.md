# Governance, Provenance & Execution Assumptions

## Provenance & Conflict-of-Interest Disclosure

`wasm.fyi` is created and maintained by **Jairus Tanaka (`JairusSW`)**, who is also the author of **[Wago](https://wago.sh)** ([`wago-org/wago`](https://github.com/wago-org/wago)), and is governed under the **`wasm-fyi` GitHub organization** as an open, source-built, reproducible WebAssembly benchmark suite.

We do **not** present `wasm.fyi` as an anonymous "third-party" benchmark. Because the author of `wasm.fyi` also develops a WebAssembly runtime measured on the site, trust must come from **radical transparency, adversarial anti-overfitting checks, and full reproducibility** rather than anonymity.

### Community Governance & Organization Members

We are actively democratizing `wasm.fyi` across runtime and language authors in the WebAssembly ecosystem. Current members of the **`wasm-fyi`** GitHub organization include:

- **[@Robbepop](https://github.com/Robbepop)** — author of the [`wasmi`](https://github.com/wasmi-labs/wasmi) interpreter
- **[@Spotandjake](https://github.com/Spotandjake)** — maintainer of the [Grain](https://github.com/grain-lang/grain) language
- **[@JairusSW](https://github.com/JairusSW)** — author of the [`wago`](https://github.com/wago-org/wago) runtime

Other WebAssembly runtime and language maintainers are welcome to join the org and help steward methodology, corpora, and adapters — open an issue or reach out if you're interested.

---

## How We Mitigate Benchmark Bias

To prevent corpus overfitting, benchmark gaming, or inadvertent favoritism toward any runtime (including Wago), `wasm.fyi` applies five concrete mitigations:

1. **Bytecode Diversification (`ocorp`):**
   We run [**`ocorp`**](https://github.com/wasm-fyi/ocorp), a seeded, semantics-preserving, performance-neutral WebAssembly bytecode diversifier built for `wasm.fyi`. `ocorp` shuffles module layout, local indices, control-flow shapes, instruction schedules, data segments, and LEB128 encodings to defeat corpus-specific peephole or template pattern matching without degrading steady-state performance on general optimizing compilers.
2. **Private Blind-Holdout Corpus (`scorp`) & Confidence Score:**
   Alongside the **150** public pure Wasm 1.0 MVP workloads, we validate runtimes against **`scorp`** (secret-corpus), a private blind-holdout set of **150** unseen WebAssembly workloads (**300 workloads total**). Host ↔ Wasm FFI call latency is tested separately (`calls/host-to-wasm`, `calls/wasm-to-host`) and never included in application corpus counts or geomeans. `scorp` verifies that compiler and runtime gains generalize to real, unseen programs rather than overfitting to the public corpus. Raw `scorp` workloads remain private; public data publishes only aggregate latency, aggregate peak RSS, pass/fail counts, deviance, and a **0–100 holdout confidence score** (`high` / `moderate` / `investigate`) computed from peer-class holdout scaling, public-vs-holdout coverage asymmetry, release-over-release drift, and measurement precision. See [**`CONFIDENCE.md`**](CONFIDENCE.md) for the exact formulas, weights, and tier thresholds.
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

Benchmark results are partitioned by physical host profile (declared in `machines/<tier>/*.json`) rather than collapsed into a single universal score:

- **`official-ryzen-9-5950x`** (`linux-amd64-5950x`) — Bare-metal AMD Ryzen 9 5950X (Linux x86-64, default host)
- **`official-apple-m4-max`** (`darwin-arm64`) — Apple M4 Max (macOS, ARM64)
- **`official-ryzen-7-7800x3d`** (`linux-amd64`) — Bare-metal AMD Ryzen 7 7800X3D (Linux x86-64, retired/offline)

Additional bare-metal or embedded profiles may be added as dedicated `machines/<tier>/<id>.json` declarations and `data/results/<machine-id>/` directories.

---

## Corpus Namespaces & Scopes

The benchmark suite consists of **300** application workloads (**150** public + **150** private holdout), organized strictly by domain category — never by runtime name:

- `audio/`, `compression/`, `crypto/`, `data/`, `graphics/`, `math/`, `physics/`, `scientific/`, `serialization/`, `text/` — **150** standalone pure Wasm 1.0 MVP projects built across Rust, C, C++, Zig, TinyGo, AssemblyScript, and MoonBit
- `scorp/aggregate` — **150** private blind-holdout workloads aggregated into a single holdout entry (bringing **All** corpora to **300** workloads)
- *Separate FFI call tests (not part of corpora):* `calls/host-to-wasm` and `calls/wasm-to-host` measure Host ↔ Wasm call overhead in `ns/op` on the Call Latency tab and are excluded from all corpus counts and application geomeans.

**Public vs. Private Reproducibility:** All 150 public workloads are 100% independently reproducible from source (`corpora/workloads/<id>/justfile` and `wasmfyi run -c public`). Private `scorp` holdout results are reproduced by `wasm-fyi` org members with vault access and validated via public aggregate deviance & confidence metrics.

---

## Coverage & Limitations

| Question | Coverage | Notes |
|---|---|---|
| Which runtime executes pure Wasm 1.0 fastest? | **Measured** | 150 public + 150 private holdout workloads, fresh process launches, exact oracle verification |
| Which runtime compiles / instantiates fastest? | **Measured** | Single-threaded fresh compilation from raw `.wasm` bytes (no persistent code cache) |
| Which runtime consumes the least process memory? | **Measured** | Kernel-reported process-lifetime peak RSS per phase (compile, instantiate, first call, steady) |
| Which runtime has fastest host ↔ Wasm call latency? | **Measured** | Dedicated `calls/host-to-wasm` and `calls/wasm-to-host` benchmarks (`ns/op`) |
| Which runtime has full WebAssembly spec conformance? | **Not established** | `/features` tracks adapter self-declarations + representative probes, not the full official spec test suite |
| Which runtime performs best on real WASI / I/O apps? | **Separate evidence needed** | Compute corpora are pure Wasm 1.0 MVP with zero host I/O |
| Which runtime scales best across concurrent instances? | **Separate evidence needed** | Benchmarks run single-threaded, single-instance per launch |
| Which browser has the fastest Wasm implementation? | **Not measured** | V8, SpiderMonkey, and JSC are measured via standalone shells (`node`, `js`, `jsc`), not full browser builds |

To propose a new workload, open a [Corpus RFC](.github/ISSUE_TEMPLATE/corpus-rfc.md).
