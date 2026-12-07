<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/readme-headers/header-01-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset=".github/readme-headers/header-01-light.svg">
    <img src=".github/readme-headers/header-01-light.svg" alt="wasm.fyi" width="100%">
  </picture>
</h1>

<p align="center">
  <a href="https://wasm.fyi">website</a> ·
  <a href="GOVERNANCE.md">governance &amp; assumptions</a> ·
  <a href="adapters/PROTOCOL.md">adapters</a> ·
  <a href="https://github.com/wasm-fyi/data">data</a> ·
  <a href="https://github.com/wasm-fyi/wasm.fyi/issues">issues</a> ·
  <a href="https://github.com/sponsors/JairusSW">sponsor</a>
</p>

wasm.fyi compares WebAssembly runtimes across real workloads, feature support,
and release history. It's built for the entire wasm community :)

> [!NOTE]
> **Governance & provenance:** wasm.fyi was initiated by the author of
> [Wago](https://github.com/wago-org/wago) and is governed under the
> **`wasm-fyi`** GitHub organization as an open, source-built benchmark suite
> with runtime-maintained adapters ([`CODEOWNERS`](.github/CODEOWNERS)).
> Missing, unsupported, failed, and unmeasured results stay visible. See
> [GOVERNANCE.md](GOVERNANCE.md) for our two-track policy (`default` vs.
> `tuned`) and full execution & safety assumptions.

**If you want to see your own runtime listed here — or want to own your runtime's adapter — please open a PR or issue!**

I'd also appreciate help with funding (i'm just a college student). If you would be willing to [sponsor](https://github.com/sponsors/JairusSW) me, i'd be in your debt!

## Why wasm.fyi?

- **Workload-specific comparisons.** Compare compile, instantiate, first call,
  steady execution, host-call latency, and peak RSS for the programs you care about.
- **Inspectable results.** Measurements retain artifact hashes, runtime
  versions, host profiles (`darwin/arm64` and `linux/amd64`), and raw per-launch
  samples in [`wasm-fyi/data`](https://github.com/wasm-fyi/data).
- **Feature coverage.** Explore SIMD, GC, memory64, threads, WASI, and other
  WebAssembly proposals with explicit support states and opt-in flags.
- **Release history.** Follow changes over time using the exact versions and
  configurations recorded with each capture.
- **Build every corpus from source.** Modify the kernels, PolyBench, classic,
  or real-world sources in `corpora/`, rebuild their `.wasm` files, and verify
  deterministic native C oracles before collecting timings.

## Explore the results

[**Visit wasm.fyi →**](https://wasm.fyi) · [**Staging →**](https://stage.wasm.fyi)

Start with Benchmarks to compare workloads, Features to inspect support, or
History to follow runtime changes. Open any result to inspect its raw samples
and statistics. Filters are stored in the URL, so you can share the exact
comparison you're looking at.

## Run locally

Requires Go, Node.js, and pnpm (`pnpm@11.15.1`).

```sh
git clone https://github.com/wasm-fyi/wasm.fyi.git
cd wasm.fyi
just build
wasmfyi sync --data data --repo https://github.com/wasm-fyi/data.git
wasmfyi serve -p 8788
```

Open `http://127.0.0.1:8788`. The single zero-CGO `wasmfyi` binary serves both
the live API (`/api/v1/*`, `/llms.txt`, `/corpora/manifest.json`) and the
static SvelteKit 5 frontend (`build/`), caching and re-baking aggregates from
compact JSON in `data/` (`wasm-fyi/data`).

## Build & verify the corpus

The baseline corpus contains **163 pure Wasm 1.0 (MVP) workloads across 33
categories** (kernels, PolyBench/C, classic libraries, real-world workloads,
microbenchmarks, and bidirectional host-call latency). Every `.wasm` binary is
mechanically gated by `wasm-tools validate --features=mvp` and checked
bit-for-bit against its native C reference oracle:

```sh
node corpora/build.mjs
./bin/wasmfyi corpora verify
```

To propose new workloads (including multi-second macro workloads or new
proposal lanes), open a [Corpus RFC](.github/ISSUE_TEMPLATE/corpus-rfc.md).

## Run benchmarks & add adapters

Every runtime lives in a self-contained directory under `adapters/<id>/`
communicating via **NDJSON over stdio** ([`adapters/PROTOCOL.md`](adapters/PROTOCOL.md)):

```sh
./bin/wasmfyi adapters init my-runtime --lang go   # or --lang node | python
./bin/wasmfyi adapters build my-runtime
./bin/wasmfyi adapters test my-runtime
./bin/wasmfyi run -e v8,wazero,wago,wasmtime -c kernels/image-blur
```

Default runs use 10 fresh launches × 10 iterations, Barrett warmup detection,
Kalibera & Jones hierarchical bootstrap 95% CIs, single-core serial function
codegen, and production-safe sandboxing (guard pages allowed; bounds-check
elimination disallowed). See [GOVERNANCE.md](GOVERNANCE.md) for the complete
assumptions table.

## Delivery & releases

- **Pull requests** run `Verify` (`go test -race`, corpus oracle verification,
  V8 & wazero adapter protocol tests, `pnpm check`, `pnpm build`) and
  `Adapter & Corpus Smoke Check` on modified adapters.
- **Pushes to `main`** automatically deploy an immutable release to
  [**stage.wasm.fyi**](https://stage.wasm.fyi).
- **Published GitHub Releases** automatically deploy an immutable release to
  [**wasm.fyi**](https://wasm.fyi) with automatic health-check rollback.
