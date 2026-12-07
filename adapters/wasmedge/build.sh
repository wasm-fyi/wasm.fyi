#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin
WASMEDGE_PREFIX="${WASMEDGE_PREFIX:-$HOME/.wasmedge}"
[ -d "$WASMEDGE_PREFIX" ] || WASMEDGE_PREFIX="/opt/homebrew"
[ -d "$WASMEDGE_PREFIX/include/wasmedge" ] || WASMEDGE_PREFIX="/usr/local"
cc -O3 -march=native -I"$WASMEDGE_PREFIX/include" -L"$WASMEDGE_PREFIX/lib" -Wl,-rpath,"$WASMEDGE_PREFIX/lib" \
  adapter.c -lwasmedge -o bin/wasmfyi-wasmedge
