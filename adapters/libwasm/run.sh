#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

if [ -f bin/version.txt ] && [ -z "${WASMFYI_LIBWASM_VERSION:-}" ]; then
  export WASMFYI_LIBWASM_VERSION="$(cat bin/version.txt)"
fi

for arg in "$@"; do
  case "$arg" in
    --backend=jit)
      export LIBWASM_JIT="on,threads=1"
      ;;
    --backend=interpreter)
      export LIBWASM_JIT="off"
      ;;
  esac
done

exec ./bin/wasmfyi-libwasm "$@"
