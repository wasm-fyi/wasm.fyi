#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

REF="${WASMFYI_LIBWASM_REF:-2026.52.1}"
SRC=".src/ladybird"

if [ ! -d "$SRC/.git" ]; then
  mkdir -p .src
  if ! git clone --filter=blob:none --no-checkout --depth 1 --branch "$REF" \
      https://github.com/LadybirdBrowser/ladybird.git "$SRC" 2>/dev/null; then
    rm -rf "$SRC"
    git clone --filter=blob:none --no-checkout https://github.com/LadybirdBrowser/ladybird.git "$SRC"
  fi
  git -C "$SRC" sparse-checkout init --cone
  git -C "$SRC" sparse-checkout set \
    AK/Rust \
    Libraries/LibWasm \
    Libraries/LibJS/Flap \
    Libraries/LibJS/JIT/Rust \
    Libraries/LibJS/Rust \
    Libraries/LibWeb \
    Meta/Generators \
    Meta/RustBuildSupport \
    Meta/Utils
  git -C "$SRC" checkout "$REF"
  # Also ensure top-level RustDemangle.rs and RustPanic.rs are present
  git -C "$SRC" checkout "$REF" -- RustDemangle.rs RustPanic.rs 2>/dev/null || true
fi

# Strip [lints] workspace = true from sparse-checked crates so Cargo doesn't require the full Ladybird workspace.
python3 - <<'PY'
import glob, os, re
for path in glob.glob(".src/ladybird/**/Cargo.toml", recursive=True):
    txt = open(path).read()
    new = re.sub(r"\[lints\]\s*\nworkspace\s*=\s*true\s*", "", txt)
    if new != txt:
        open(path, "w").write(new)
# Also remove root Cargo.toml inside .src/ladybird so cargo doesn't treat it as a separate workspace
root_toml = ".src/ladybird/Cargo.toml"
if os.path.exists(root_toml):
    os.remove(root_toml)
PY

mkdir -p bin
cargo build --release ${CARGO_BUILD_JOBS:+-j "$CARGO_BUILD_JOBS"}
cp target/release/wasmfyi-libwasm bin/wasmfyi-libwasm
echo "$REF" > bin/version.txt
