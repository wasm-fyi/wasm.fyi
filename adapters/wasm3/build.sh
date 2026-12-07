#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin .src
if [ ! -d ".src/wasm3-0.9.0" ]; then
  curl -fsSL https://codeload.github.com/wasm3/wasm3/tar.gz/refs/tags/v0.9.0 | tar -xz -C .src
fi
CC="${CC:-cc}"
"$CC" -O3 -march=native -flto -fomit-frame-pointer -I.src/wasm3-0.9.0/source \
  adapter.c .src/wasm3-0.9.0/source/*.c \
  -lm -o bin/wasmfyi-wasm3
