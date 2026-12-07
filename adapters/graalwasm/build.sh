#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin lib
VER="25.6.5.1"
BASE="https://repo1.maven.org/maven2"
JARS=(
  "org/graalvm/wasm/wasm-language/${VER}/wasm-language-${VER}.jar"
  "org/graalvm/truffle/truffle-api/${VER}/truffle-api-${VER}.jar"
  "org/graalvm/sdk/collections/${VER}/collections-${VER}.jar"
  "org/graalvm/sdk/jniutils/${VER}/jniutils-${VER}.jar"
  "org/graalvm/sdk/nativeimage/${VER}/nativeimage-${VER}.jar"
  "org/graalvm/sdk/word/${VER}/word-${VER}.jar"
  "org/graalvm/polyglot/polyglot/${VER}/polyglot-${VER}.jar"
  "org/graalvm/truffle/truffle-runtime/${VER}/truffle-runtime-${VER}.jar"
  "org/graalvm/truffle/truffle-compiler/${VER}/truffle-compiler-${VER}.jar"
)
for j in "${JARS[@]}"; do
  f="lib/$(basename "$j")"
  [ -f "$f" ] || curl -fsSL "${BASE}/${j}" -o "$f"
done
JAVAC="javac"
if [ -x /opt/homebrew/opt/openjdk@25/bin/javac ]; then JAVAC="/opt/homebrew/opt/openjdk@25/bin/javac"; fi
"$JAVAC" -cp "lib/*" -d bin GraalWasmAdapter.java
