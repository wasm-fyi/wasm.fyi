#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin
ZWASM_SRC="${ZWASM_SRC:-$HOME/.cache/wasm-fyi/toolchains/zwasm}"
cc -O3 -march=native -I"$ZWASM_SRC/zig-out/include" adapter.c "$ZWASM_SRC/zig-out/lib/libzwasm.a" -lm -lpthread -o bin/wasmfyi-zwasm
