# wasm.fyi Adapter Protocol (v1)

An **adapter** connects any WebAssembly runtime, compiler, interpreter, or AOT transpiler to `wasmfyi`.

The protocol is **newline-delimited JSON (NDJSON) over `stdin`/`stdout`**:
- Zero network ports, zero heavy RPC frameworks, zero runtime bloat.
- Implementable in **~60 lines** of C, Rust, Go, JavaScript, Python, Java, Zig, or any language with stdin/stdout.
- **Zero IPC overhead during timing**: timing happens *inside* the adapter around the exact engine call (`compile`, `instantiate`, `first_call`, `steady` loop), never including JSON parsing or process I/O.
- **Ultra-low RSS**: `wasmfyi` measures kernel peak RSS via `wait4` (`rusage.Maxrss`) on isolated phase runs *and* accepts optional adapter-reported `rss_bytes` (`getrusage(RUSAGE_SELF)`).

---

## Directory Layout

Every adapter lives in `adapters/<id>/`:

```text
adapters/<id>/
├── adapter.json       # Self-declared metadata, backends, build/run commands, & feature support
├── build.sh           # Optional build script (invoked by `wasmfyi adapters build <id>`)
└── ...                # Adapter source code (main.go, src/main.rs, adapter.mjs, adapter.c, etc.)
```

---

## `adapter.json` Manifest

```json
{
  "schema": 1,
  "id": "wasmtime",
  "name": "Wasmtime",
  "language": "Rust",
  "license": "Apache-2.0 WITH LLVM-exception",
  "repository": "https://github.com/bytecodealliance/wasmtime",
  "website": "https://wasmtime.dev",
  "color": "oklch(0.72 0.13 255)",
  "platforms": ["darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"],
  "backends": [
    {
      "id": "cranelift",
      "name": "Cranelift",
      "kind": "jit",
      "default": true,
      "args": ["--backend=cranelift"],
      "description": "Optimizing Cranelift JIT compiler (default)"
    },
    {
      "id": "winch",
      "name": "Winch",
      "kind": "baseline-jit",
      "args": ["--backend=winch"],
      "description": "Single-pass baseline compiler for fast startup"
    }
  ],
  "build": ["cargo", "build", "--release", "--offline"],
  "run": ["./target/release/wasmfyi-wasmtime"],
  "features": {
    "mvp": { "status": "default" },
    "simd": { "status": "default" },
    "gc": { "status": "flag", "flag": "-W gc=y", "note": "Enabled via Config::wasm_gc(true)" },
    "threads": { "status": "flag", "flag": "-W threads=y" },
    "wasi-p1": { "status": "default" },
    "wasi-p2": { "status": "default" },
    "component-model": { "status": "default" }
  }
}
```

### Feature Support States

Each entry in `features` explicitly documents whether a feature is on by default or gated behind a flag:

| Status | Meaning |
| --- | --- |
| `default` | Enabled out-of-the-box with default runtime configuration |
| `flag` | Supported behind an explicit CLI/API flag (include `"flag": "..."`!) |
| `partial` | Partial or experimental support (include `"note": "..."`) |
| `unsupported` | Not implemented |
| `na` | Not applicable to this runtime (e.g., JS-specific proposals on standalone runtimes) |

---

## Wire Protocol (NDJSON over stdio)

`wasmfyi` writes one JSON object per line to `stdin`. The adapter responds with one JSON object per line on `stdout`. All logs/warnings MUST go to `stderr`.

### 1. `info` — Runtime & Backend Identity

Request:
```json
{"op":"info"}
```
Response:
```json
{"ok":true,"id":"wasmtime","version":"46.0.1","backend":"cranelift","kind":"jit","capabilities":["compile","instantiate","call","host_call"]}
```

### 2. `compile` — Compile a `.wasm` file

The adapter MUST read the file from disk **before** starting the compile timer, time only decoding + validation + compilation (or AOT transpilation + native build), and return elapsed nanoseconds.

Request:
```json
{"op":"compile","path":"/abs/path/to/module.wasm"}
```
Response:
```json
{"ok":true,"module_id":"m1","time_ns":142310,"rss_bytes":14680064}
```

### 3. `instantiate` — Instantiate a Compiled Module

Request:
```json
{"op":"instantiate","module_id":"m1","imports":"none"}
```
- `imports` is either `"none"` or `"host_bench"` (registers `env.host_add(i32, i32) -> i32` returning `a + b`).

Response:
```json
{"ok":true,"instance_id":"i1","time_ns":18420,"rss_bytes":15204352}
```

### 4. `call` — Execute Exported Function (First Call + Steady Execution / Call Latency)

Request:
```json
{"op":"call","instance_id":"i1","export":"benchmark","args":[192],"samples":15,"warmup":0,"repeat":1}
```
- `args`: array of integers (i32/i64).
- `samples`: number of timed invocations to collect in-process (default `1`).
  - The **first** invocation (when `warmup == 0`) is recorded as `first_ns`.
  - All `samples` timings (including the first, or after `warmup`) are returned in `samples_ns`.
- `repeat`: inner loop repeat count per sample (default `1`). Used for sub-microsecond call latency (`calls/host-to-wasm`): the adapter invokes the export `repeat` times inside one timed sample and returns total elapsed `ns` (the harness divides by `repeat`).
- `results`: array of unsigned 64-bit string or integer return values from the final call for exact oracle verification.

Response:
```json
{"ok":true,"first_ns":512400,"samples_ns":[512400,489100,487900],"rss_bytes":15728640,"results":["3893430917"]}
```

### 5. `drop` / `quit`

Request:
```json
{"op":"drop","instance_id":"i1"}
{"op":"quit"}
```
Response:
```json
{"ok":true}
```
Exiting cleanly on `stdin` EOF is also required.

### Errors

Any failed operation returns:
```json
{"ok":false,"status":"failed|unsupported|timeout","error":"human-readable reason"}
```

---

## Testing Your Adapter

```sh
wasmfyi adapters build my-runtime
wasmfyi adapters test my-runtime
wasmfyi run -e my-runtime -c kernels/image-blur
```
