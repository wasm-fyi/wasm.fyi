<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/readme-headers/header-01-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset=".github/readme-headers/header-01-light.svg">
    <img src=".github/readme-headers/header-01-light.svg" alt="wasm.fyi" width="100%">
  </picture>
</h1>

<p align="center">
  <a href="https://wasm.fyi">website</a> ·
  <a href="GOVERNANCE.md">governance &amp; assumptions</a> ·
  <a href="engines/PROTOCOL.md">engines &amp; adapters</a> ·
  <a href="https://github.com/wasm-fyi/data">data</a> ·
  <a href="https://github.com/wasm-fyi/wasm.fyi/issues">issues</a> ·
  <a href="https://github.com/sponsors/JairusSW">sponsor</a>
</p>

wasm.fyi compares WebAssembly runtimes across real workloads, feature support,
and release history. It's built for the entire wasm community :)

> [!NOTE]
> Hey there, just a quick disclaimer:
> I'm the author of [wago](https://github.com/wago-org/wago) and also run these benchmarks.
> We're actively democratizing this project across the WebAssembly community — so far, the `wasm-fyi` org includes:
> - [@Robbepop](https://github.com/Robbepop) — author of the `wasmi` interpreter
> - [@Spotandjake](https://github.com/Spotandjake) — maintainer of the Grain language
> - [@JairusSW](https://github.com/JairusSW) — author of the `wago` runtime
>
> Other runtime and language authors are welcome to join this org and help democratize results — please message me or open an issue if you'd be interested!

**If you want to see your own runtime listed here — or want to own your runtime's adapter — please open a PR or issue! [here](https://github.com/wasm-fyi/wasm.fyi/issues)**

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

## Install the CLI

On macOS and Linux:

```sh
curl -fsSL https://wasm.fyi/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://wasm.fyi/install.ps1 | iex
```

Or build and install with Go 1.26 or later:

```sh
go install github.com/wasm-fyi/wasm.fyi/cli/cmd/wasmfyi@latest
```

The installers provide prebuilt binaries for x64 and ARM64. The shell script prints the command to add `~/.wasmfyi/bin` to your `PATH`. PowerShell updates the Windows user `PATH` and the current session. Go installs to `GOBIN` or `$(go env GOPATH)/bin`.

Run `wasmfyi --version` to check your installation. To run workload tests or benchmarks, use the CLI from a wasm.fyi checkout with the selected adapters built.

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

## Check upstream engine releases

Resolve the latest upstream releases for the enabled adapters, or verify one
native backend from its selected release.

```sh
just update-adapters --engine wazero
just verify-release wazero-compiler --lock .wasmfyi/local/engine-releases.json
```

The release lock records the registry revision and upstream selection for each
engine and platform. The verifier builds the selected adapter in a temporary
directory, runs the feature probes, and checks the reported engine version and
probe totals. An incorrect result or probe error makes verification fail.
Rejections remain visible in the report. Tracker uses the same resolver and setup scripts. JavaScriptCore
uses the Safari milestone and stable WebKitGTK release archive mappings.

## Build & verify the corpus

The baseline corpus contains **150 pure Wasm 1.0 (MVP) public workloads** (+ 150 private blind-holdout `scorp` workloads = 300 total, plus separate host-call FFI tests) and **34 single-shot Wasm spec feature conformance tests** (`corpora/features/`). Every `.wasm` binary is mechanically gated by `wasm-tools validate` and verified against reference oracles:

```sh
node corpora/build.mjs
./bin/wasmfyi corpora verify
```

To propose new workloads (including multi-second macro workloads or new
proposal lanes), open a [Corpus RFC](.github/ISSUE_TEMPLATE/corpus-rfc.md).

## Run benchmarks, feature tests & add engines

Every runtime lives in a self-contained directory under `engines/<id>/` (`engine.json`, `features.json`, and `adapter/` communicating via **NDJSON over stdio** — see [`engines/PROTOCOL.md`](engines/PROTOCOL.md)):

```sh
./bin/wasmfyi adapters init my-runtime --lang go   # or --lang node | python
./bin/wasmfyi adapters build my-runtime
./bin/wasmfyi adapters test my-runtime
./bin/wasmfyi test -e v8,wazero -c calls,serialization/json-as-twitter-parse
./bin/wasmfyi features run -e my-runtime
./bin/wasmfyi run -e v8,wazero,wago,wasmtime -c serialization/json-as-twitter-parse
```

`wasmfyi test` runs each selected workload once per engine and checks the returned values against the corpus manifest. Use `--list` to find workload IDs, `--verbose` to show passing workloads, or `--json` for CI. Failed tests exit with status 1. Omitting `-e` opens the engine picker in a terminal, and omitting the workload selection runs the public corpus.

Default runs use 10 fresh launches × 10 iterations, Barrett warmup detection,
Kalibera & Jones hierarchical bootstrap 95% CIs, single-core serial function
codegen, and production-safe sandboxing (guard pages allowed; bounds-check
elimination disallowed). See [GOVERNANCE.md](GOVERNANCE.md) for the complete
assumptions table.

## Holdout confidence score

Every runtime receives a **0–100 holdout confidence score** and tier (`high`,
`moderate`, or `investigate`) measuring how faithfully its performance and
correctness on the 150 public workloads generalize to the 150 unseen private
`scorp` holdout workloads. It combines peer-class holdout scaling (penalizing
engines that are anomalously faster on public than on unseen holdout relative to
same-class peers), public-vs-holdout coverage asymmetry, release-over-release
self-drift, and measurement precision. Individual `scorp` workloads remain
private; see [**CONFIDENCE.md**](CONFIDENCE.md) for the full formula, weights,
and tier gates.

## Delivery & releases

- **Pull requests** run `Verify` (`go test -race`, corpus oracle verification,
  V8 & wazero adapter protocol tests, `pnpm check`, `pnpm build`) and
  `Adapter & Corpus Smoke Check` on modified adapters.
- **Pushes to `main`** automatically deploy an immutable release to
  [**stage.wasm.fyi**](https://stage.wasm.fyi).
- **Published GitHub Releases** automatically deploy an immutable release to
  [**wasm.fyi**](https://wasm.fyi) with automatic health-check rollback.
