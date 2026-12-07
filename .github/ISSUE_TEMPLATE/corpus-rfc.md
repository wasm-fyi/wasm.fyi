---
name: Corpus RFC
about: Propose a new deterministic, source-built WebAssembly workload or proposal lane
title: "[Corpus RFC] "
labels: corpus-rfc
---

## Workload Summary
- **Proposed ID & Namespace:** e.g. `realworld/sqlite-query` or `apps/quickjs-parse`
- **Category:** e.g. `Database`, `Scripting`, `JSON & serialization`, `Compilers`
- **Scale:** `micro` (<1 ms) | `kernel` (1–100 ms) | `macro` (1–6 s sustained compute)
- **Proposal Lane:** `mvp` (Wasm 1.0 baseline) | `simd128` | `relaxed-simd` | `wide-arithmetic` | `gc` | `memory64` | `other`

## Motivation
What runtime characteristic, compiler optimization, or real-world pattern does this workload expose that existing corpora do not?

## Source & Determinism
- **Upstream repository & pinned commit/tag (or original source):**
- **License:** (must be OSI-approved)
- **Pure compute / imports:** (zero imports for compute workloads, or specify minimal FFI contract)
- **Deterministic oracle checksum:** How is the expected output computed and verified against native C/Rust?
- **Validation command:** Must pass `wasm-tools validate --features=<lane>` (for MVP: `--features=mvp`).

## Expected Runtime Characteristics
- Approximate `.wasm` binary size:
- Approximate native `-O3` runtime (small vs. large input if applicable):
- Peak linear memory usage:
