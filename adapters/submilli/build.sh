#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin
cargo build --release
cp target/release/wasmfyi-submilli bin/wasmfyi-submilli
