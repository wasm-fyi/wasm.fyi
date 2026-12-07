#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin .src

OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
if [ "$OS" != "linux" ] || [ "$ARCH" != "x86_64" ]; then
  echo "wizard native adapter requires linux/x86_64 (got $OS/$ARCH)" >&2
  exit 1
fi

if [ ! -d ".src/virgil" ]; then
  git clone --depth 1 https://github.com/titzer/virgil .src/virgil
fi
if [ ! -x ".src/virgil/bin/v3c-x86-64-linux" ]; then
  (cd .src/virgil && PATH="$PWD/bin:$PWD/bin/dev:$PATH" make -j"$(nproc)")
fi

if [ ! -d ".src/wizard-engine" ]; then
  git clone --depth 1 https://github.com/titzer/wizard-engine .src/wizard-engine
fi

VIRGIL_LOC="$(cd .src/virgil && pwd)"
VIRGIL_LIB="$VIRGIL_LOC/lib"
export PATH="$VIRGIL_LOC/bin:$VIRGIL_LOC/bin/dev:$PATH"

WIZ=".src/wizard-engine"
SOURCES="$WIZ/src/engine/*.v3 $WIZ/src/engine/compression/*.v3 $WIZ/src/engine/objmodel/*.v3 $WIZ/src/engine/objmodel/boxed/*.v3 $WIZ/src/engine/objmodel/boxed/jit/*.v3 $WIZ/src/util/*.v3 $VIRGIL_LIB/util/*.v3 $WIZ/src/engine/native/*.v3 $WIZ/src/engine/compiler/*.v3 $WIZ/src/engine/x86-64/*.v3 $VIRGIL_LIB/asm/x86-64/*.v3"

v3c-x86-64-linux -O2 -symbols -heap-size=1700m -stack-size=2m \
  -program-name=wasmfyi-wizard -output=bin/ \
  $SOURCES wasmfyi_wizard.main.v3

cp bin/wasmfyi-wizard bin/wasmfyi-wizard.pregen
./bin/wasmfyi-wizard.pregen --pregen=bin/wasmfyi-wizard > /tmp/wasmfyi-wizard.pregen.out 2>&1
rm -f bin/wasmfyi-wizard.pregen
chmod +x bin/wasmfyi-wizard
