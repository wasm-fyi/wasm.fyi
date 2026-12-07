#!/usr/bin/env bash
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
for arg in "$@"; do
  if [ "$arg" = "--backend=tinygo" ]; then
    exec "$DIR/bin/wasmfyi-wago-tinygo" "$@"
  fi
done
exec "$DIR/bin/wasmfyi-wago" "$@"
