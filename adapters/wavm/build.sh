#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin
WAVM_INC="${WAVM_INCLUDE:-}"
if [ -z "$WAVM_INC" ]; then
  for d in "$HOME/.cache/wasm-fyi/toolchains/wavm-include" "$HOME/.local/opt/wavm-rel/include" /opt/homebrew/include /usr/local/include; do
    if [ -d "$d/WAVM/wavm-c" ]; then WAVM_INC="$d"; break; fi
  done
fi
WAVM_LIB="${WAVM_LIB:-}"
if [ -z "$WAVM_LIB" ]; then
  for d in /opt/homebrew/lib "$HOME/.local/opt/wavm-rel/lib" /usr/local/lib; do
    if [ -f "$d/libWAVM.dylib" ] || [ -f "$d/libWAVM.so" ]; then WAVM_LIB="$d"; break; fi
  done
fi
cc -O3 -I"$WAVM_INC" adapter.c -L"$WAVM_LIB" -Wl,-rpath,"$WAVM_LIB" -lWAVM -o bin/wasmfyi-wavm
