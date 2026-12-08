#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin lib
VER="1.7.5"
ASM_VER="9.9.1"
BASE="https://repo1.maven.org/maven2"
JARS=(
  "com/dylibso/chicory/runtime/${VER}/runtime-${VER}.jar"
  "com/dylibso/chicory/wasm/${VER}/wasm-${VER}.jar"
  "com/dylibso/chicory/compiler/${VER}/compiler-${VER}.jar"
  "org/ow2/asm/asm/${ASM_VER}/asm-${ASM_VER}.jar"
  "org/ow2/asm/asm-commons/${ASM_VER}/asm-commons-${ASM_VER}.jar"
  "org/ow2/asm/asm-tree/${ASM_VER}/asm-tree-${ASM_VER}.jar"
  "org/ow2/asm/asm-util/${ASM_VER}/asm-util-${ASM_VER}.jar"
  "org/ow2/asm/asm-analysis/${ASM_VER}/asm-analysis-${ASM_VER}.jar"
)
for j in "${JARS[@]}"; do
  f="lib/$(basename "$j")"
  [ -f "$f" ] || curl -fsSL "${BASE}/${j}" -o "$f"
done
JAVAC="javac"
if [ -x /opt/homebrew/opt/openjdk@25/bin/javac ]; then JAVAC="/opt/homebrew/opt/openjdk@25/bin/javac"; fi
"$JAVAC" -cp "lib/*" -d bin ChicoryAdapter.java
