#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin .src
WAMR_VER="2.4.6"
if [ ! -d ".src/wasm-micro-runtime-WAMR-${WAMR_VER}" ]; then
  curl -fsSL "https://codeload.github.com/bytecodealliance/wasm-micro-runtime/tar.gz/refs/tags/WAMR-${WAMR_VER}" | tar -xz -C .src
fi
SRC=".src/wasm-micro-runtime-WAMR-${WAMR_VER}"
FAST_JIT=0
# Fast JIT disables WAMR Fast Interpreter in CMake, so keep FAST_JIT=0 for the interpreter build.
rm -rf .build
cmake -S "$SRC/product-mini/platforms/$(uname -s | tr '[:upper:]' '[:lower:]')" -B .build \
  -DCMAKE_BUILD_TYPE=Release \
  -DWAMR_BUILD_INTERP=1 -DWAMR_BUILD_FAST_INTERP=1 -DWAMR_BUILD_FAST_JIT="$FAST_JIT" -DWAMR_BUILD_AOT=1 \
  -DWAMR_BUILD_SIMD=0 -DWAMR_DISABLE_HW_BOUND_CHECK=0 -DWAMR_BUILD_LIBC_BUILTIN=0 -DWAMR_BUILD_LIBC_WASI=0
cmake --build .build --target vmlib -j
EXTRA_LIBS=""
if [ "$FAST_JIT" = "1" ]; then EXTRA_LIBS="-lstdc++"; fi
cc -O3 -march=native -flto -I"$SRC/core/iwasm/include" adapter.c .build/libiwasm.a $EXTRA_LIBS -lm -lpthread -o bin/wasmfyi-wamr
