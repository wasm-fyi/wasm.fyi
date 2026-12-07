#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin lib
VER="1.7.5"
[ -f "lib/runtime-${VER}.jar" ] || curl -fsSL "https://repo.maven.apache.org/maven2/com/dylibso/chicory/runtime/${VER}/runtime-${VER}.jar" -o "lib/runtime-${VER}.jar"
[ -f "lib/wasm-${VER}.jar" ] || curl -fsSL "https://repo.maven.apache.org/maven2/com/dylibso/chicory/wasm/${VER}/wasm-${VER}.jar" -o "lib/wasm-${VER}.jar"
javac -cp "lib/*" -d bin ChicoryAdapter.java
