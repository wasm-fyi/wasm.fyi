#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

CLEVER_VER="${CLEVER_VER:-0.3.2}"
CLEVER_WASM_REPO="${CLEVER_WASM_REPO:-https://github.com/cleverlang/clever-wasm.git}"
CLEVER_WASM_REF="${CLEVER_WASM_REF:-}"

OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS/$ARCH" in
  Darwin/arm64)
    CLEVER_PLAT="darwin-arm64"
    JIT_UNIT="cw_jit"
    JIT_ENTRY="jit_api"
    SUFFIX=""
    ARCH_FLAG="-mcpu=native"
    CC_DEFAULT="clang"
    ;;
  Linux/aarch64|Linux/arm64)
    CLEVER_PLAT="linux-arm64"
    JIT_UNIT="cw_jit"
    JIT_ENTRY="jit_api"
    SUFFIX=""
    ARCH_FLAG="-mcpu=native"
    if command -v clang >/dev/null 2>&1; then
      CC_DEFAULT="clang"
    else
      CC_DEFAULT="cc"
    fi
    ;;
  Linux/x86_64)
    CLEVER_PLAT="linux-x86_64"
    JIT_UNIT="cw_jit_x86_64"
    JIT_ENTRY="jit_x86_64_api"
    SUFFIX="_x86_64"
    ARCH_FLAG="-march=native"
    if command -v clang >/dev/null 2>&1; then
      CC_DEFAULT="clang"
    else
      CC_DEFAULT="cc"
    fi
    ;;
  *)
    echo "cleverwasm adapter requires Darwin/arm64, Linux/arm64, or Linux/x86_64 (got $OS/$ARCH)" >&2
    exit 2
    ;;
esac

CC="${CC:-$CC_DEFAULT}"

# 1. Locate or download CleverLang prebuilt compiler
CACHE_BASE="$HOME/.cache/wasm-fyi/toolchains"
if [ -L "$HOME/.cache/wasm-fyi" ] && [ ! -d "$HOME/.cache/wasm-fyi" ]; then
  CACHE_BASE="$HOME/.local/share/wasm-fyi/toolchains"
fi
TC_DIR="$CACHE_BASE/clever-$CLEVER_VER-$CLEVER_PLAT"
if [ -z "${CLEVER_BIN:-}" ]; then
  if command -v clever >/dev/null 2>&1 && clever --version 2>/dev/null | grep -q "$CLEVER_VER"; then
    CLEVER_BIN="$(command -v clever)"
  else
    CLEVER_BIN="$(find "$TC_DIR" -maxdepth 3 -type f -name clever -perm -111 2>/dev/null | head -n 1 || true)"
    if [ -z "$CLEVER_BIN" ]; then
      mkdir -p "$TC_DIR"
      URL="https://github.com/cleverlang/cleverlang/releases/download/v${CLEVER_VER}/clever-${CLEVER_VER}-${CLEVER_PLAT}.tar.gz"
      echo "Fetching CleverLang $CLEVER_VER ($CLEVER_PLAT)..." >&2
      curl -fsSL "$URL" | tar -xz -C "$TC_DIR"
      CLEVER_BIN="$(find "$TC_DIR" -maxdepth 3 -type f -name clever -perm -111 | head -n 1)"
    fi
  fi
fi

if [ -z "${CLEVER_BIN:-}" ] || [ ! -x "$CLEVER_BIN" ]; then
  echo "ERROR: clever compiler binary not found" >&2
  exit 1
fi

# 2. Fetch clever-wasm sources
SRC=".src/clever-wasm"
if [ ! -d "$SRC/.git" ]; then
  mkdir -p .src
  if [ -n "$CLEVER_WASM_REF" ]; then
    git clone --depth 1 --branch "$CLEVER_WASM_REF" "$CLEVER_WASM_REPO" "$SRC" 2>/dev/null || {
      rm -rf "$SRC"
      git clone "$CLEVER_WASM_REPO" "$SRC"
      git -C "$SRC" checkout "$CLEVER_WASM_REF"
    }
  else
    git clone --depth 1 "$CLEVER_WASM_REPO" "$SRC"
  fi
elif [ -n "$CLEVER_WASM_REF" ]; then
  git -C "$SRC" fetch --depth 1 origin "refs/tags/${CLEVER_WASM_REF}:refs/tags/${CLEVER_WASM_REF}" 2>/dev/null \
    || git -C "$SRC" fetch --depth 1 origin "$CLEVER_WASM_REF" 2>/dev/null || true
  git -C "$SRC" checkout "$CLEVER_WASM_REF"
fi

SHA="$(git -C "$SRC" rev-parse --short HEAD 2>/dev/null || echo unknown)"
TAG="$(git -C "$SRC" describe --tags --exact-match 2>/dev/null || true)"
if [ -n "${CLEVER_WASM_VERSION:-}" ]; then
  VER="$CLEVER_WASM_VERSION"
elif [ -n "$TAG" ]; then
  VER="$TAG"
else
  VER="0.2.0-${SHA}"
fi

# 3. Emit formally verified zero-trap C11 + headers via CleverLang
OUT=".build"
mkdir -p "$OUT" bin
export CLEVER_TV=strict

GEN_WARN=(-Wno-unused-function -Wno-unused-label -Wno-unused-variable -Wno-unused-but-set-variable)
CFLAGS=(-std=c11 -O2 "$ARCH_FLAG" "-I$OUT" "-I$SRC/jit" -ffunction-sections -fdata-sections "-DCW_VERSION=\"$VER\"")

ALIGN=(-falign-functions=64)
if [ "$ARCH" = "x86_64" ]; then
  if "$CC" -dM -E -x c /dev/null | grep -q __clang__; then
    ALIGN+=(-mllvm -align-all-nofallthru-blocks=5)
  else
    ALIGN+=(-falign-jumps=32)
  fi
fi

"$CLEVER_BIN" c "$SRC/src/api.clvr" --require-noabort -o "$OUT/cw_interp.c"
"$CLEVER_BIN" header "$SRC/src/api.clvr" -o "$OUT/cw_interp.h"
"$CLEVER_BIN" c "$SRC/src/${JIT_ENTRY}.clvr" --require-noabort -o "$OUT/${JIT_UNIT}.c"
"$CLEVER_BIN" header "$SRC/src/${JIT_ENTRY}.clvr" -o "$OUT/${JIT_UNIT}.h"

"$CC" "${CFLAGS[@]}" "${ALIGN[@]}" "${GEN_WARN[@]}" -c "$OUT/cw_interp.c" -o "$OUT/cw_interp.o" &
PID_INTERP=$!
"$CC" "${CFLAGS[@]}" "${GEN_WARN[@]}" -c "$OUT/${JIT_UNIT}.c" -o "$OUT/${JIT_UNIT}.o" &
PID_JIT=$!
wait "$PID_INTERP"
wait "$PID_JIT"

"$CC" "${CFLAGS[@]}" -Wall -Wextra -Werror -c "$SRC/jit/jit_host${SUFFIX}.c" -o "$OUT/jit_host.o"
"$CC" "${CFLAGS[@]}" -Wall -Wextra -Werror -c "$SRC/jit/jit_cache${SUFFIX}.c" -o "$OUT/jit_cache.o"
"$CC" "${CFLAGS[@]}" -Wall -Wextra -Werror -c "$SRC/jit/wasi_p1.c" -o "$OUT/wasi_p1.o"
"$CC" "${CFLAGS[@]}" -Wall -Wextra -Werror -c adapter.c -o "$OUT/adapter.o"

if [ "$OS" = "Darwin" ]; then
  LINK=(-Wl,-dead_strip)
else
  LINK=(-Wl,--gc-sections -lm -pthread)
fi

"$CC" "${CFLAGS[@]}" \
  "$OUT/adapter.o" "$OUT/cw_interp.o" "$OUT/${JIT_UNIT}.o" "$OUT/jit_host.o" "$OUT/jit_cache.o" "$OUT/wasi_p1.o" \
  "${LINK[@]}" -o bin/wasmfyi-cleverwasm

echo "$VER" > bin/version.txt
echo "Built cleverwasm adapter ($VER) -> bin/wasmfyi-cleverwasm" >&2
