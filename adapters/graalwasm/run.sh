#!/usr/bin/env bash
set -euo pipefail
GRAAL_JAVA="${WASMFYI_GRAALVM_JAVA:-}"
if [ -z "$GRAAL_JAVA" ]; then
  for cand in \
    "$HOME/.local/opt/graalvm"/*/Contents/Home/bin/java \
    "$HOME/.local/opt/graalvm"/*/bin/java \
    /opt/graalvm/*/bin/java; do
    if [ -x "$cand" ]; then
      GRAAL_JAVA="$cand"
      break
    fi
  done
fi
if [ -z "$GRAAL_JAVA" ]; then
  GRAAL_JAVA="java"
fi
exec "$GRAAL_JAVA" -XX:-BackgroundCompilation --enable-native-access=ALL-UNNAMED -cp "bin:lib/*" GraalWasmAdapter "$@"
