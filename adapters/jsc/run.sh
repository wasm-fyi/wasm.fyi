#!/usr/bin/env bash
set -euo pipefail
JSC_BIN="${WASMFYI_JSC:-}"
if [ -z "$JSC_BIN" ]; then
  if command -v jsc >/dev/null 2>&1; then
    JSC_BIN="$(command -v jsc)"
  elif [ -x "/System/Library/Frameworks/JavaScriptCore.framework/Versions/A/Helpers/jsc" ]; then
    JSC_BIN="/System/Library/Frameworks/JavaScriptCore.framework/Versions/A/Helpers/jsc"
  else
    echo '{"ok":false,"status":"unsupported","error":"jsc binary not found"}'
    exit 1
  fi
fi
FLAGS=(--useWasmFastMemory=true --useWasmFaultSignalHandler=true --useConcurrentJIT=false --numberOfWasmCompilerThreads=1)
for arg in "$@"; do
  case "$arg" in
    --backend=ipint) FLAGS+=(--useBBQJIT=false --useOMGJIT=false) ;;
    --backend=omg)   FLAGS+=(--useWasmIPInt=false --thresholdForOMGOptimizeAfterWarmUp=0 --useOMGInlining=true) ;;
  esac
done
exec "$JSC_BIN" ${FLAGS[@]+"${FLAGS[@]}"} "$(dirname "$0")/adapter.js" -- "$@"
