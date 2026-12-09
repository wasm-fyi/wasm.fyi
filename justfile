set positional-arguments := true
set shell := ["bash", "-euo", "pipefail", "-c"]

default:
    @just --list

# Build the Go wasmfyi CLI + server binary
cli:
    mkdir -p bin
    cd cli && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../bin/wasmfyi ./cmd/wasmfyi

# Build the prerender-baked static frontend via wasmfyi serve
frontend port="8799": cli
    #!/usr/bin/env bash
    set -euo pipefail
    ./bin/wasmfyi serve -p {{port}} --refresh 0 >/tmp/wasmfyi-bake.log 2>&1 &
    PID=$!
    trap 'kill "$PID" 2>/dev/null || true' EXIT
    for _ in $(seq 1 60); do
        if curl -sf "http://127.0.0.1:{{port}}/healthz" | grep -q '"ready":true'; then break; fi
        sleep 0.5
    done
    WASMFYI_PRERENDER_API_ORIGIN="http://127.0.0.1:{{port}}" pnpm build

# Build CLI and baked static frontend
build: cli frontend

# Serve live API + baked static frontend at http://127.0.0.1:8788
serve port="8788": build
    ./bin/wasmfyi serve -p {{port}}

# Run wasmfyi server in dev mode (watches src/ & static/, rebuilds baked output)
dev port="8788": cli
    ./bin/wasmfyi serve --dev -p {{port}}

# Shallow-sync latest compact JSON benchmark data from wasm-fyi/data
sync: cli
    ./bin/wasmfyi sync --data data --repo git@github.com:wasm-fyi/data.git

# Rebuild and MVP-validate all 163 pure Wasm 1.0 corpora from source
corpora:
    node corpora/build.mjs --rebuild-c

# Run Go unit tests, corpus verification, and Svelte type-check
test: cli
    cd cli && go test -v ./...
    node corpora/build.mjs --verify-only
    ./bin/wasmfyi corpora verify
    pnpm check

# Install wasmfyi locally into ~/.wasmfyi/bin
install: cli
    mkdir -p "$HOME/.wasmfyi/bin"
    cp bin/wasmfyi "$HOME/.wasmfyi/bin/wasmfyi"
    @echo "Installed ~/.wasmfyi/bin/wasmfyi"

# Run benchmark capture: just run <public|private|all> [--runtime/--runtimes a,b] [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--backfill 1d|1w|1m]
run *args: cli
    node scripts/run-capture.mjs "$@"

# Shortcut: run only private scorp holdout (same flags as `just run private ...`)
scorp *args: cli
    node scripts/run-capture.mjs private "$@"

# Unlock a waiting scorp run from another terminal (hidden prompt, piped stdin, or optional key arg)
scorp-unlock key="" scorp_dir="../scorp":
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -n "{{key}}" ]; then
        node "{{scorp_dir}}/scripts/vault.mjs" unlock "{{key}}"
    else
        node "{{scorp_dir}}/scripts/vault.mjs" unlock
    fi
