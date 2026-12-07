#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin
go mod tidy
go build -trimpath -ldflags="-s -w" -o bin/wasmfyi-wazero .
