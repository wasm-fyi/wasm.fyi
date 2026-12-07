set positional-arguments := true
set shell := ["bash", "-euo", "pipefail", "-c"]

default:
    @just --list

# Build the Go wasmfyi CLI + server binary
cli:
    mkdir -p bin
    cd cli && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../bin/wasmfyi ./cmd/wasmfyi

# Build the static SvelteKit frontend
frontend:
    pnpm build

# Build CLI and frontend
build: cli frontend

# Serve live API + real-time baked static cache at http://127.0.0.1:8788
serve port="8788": build
    ./bin/wasmfyi serve -p {{port}}

# Run Vite dev server (hot-reloading frontend proxied to wasmfyi serve on :8788)
dev:
    pnpm dev

# Shallow-sync latest compact JSON benchmark data from wasm-fyi/data
sync: cli
    ./bin/wasmfyi sync --data data --repo git@github.com:wasm-fyi/data.git

# Rebuild and MVP-validate all 111 pure Wasm 1.0 corpora from source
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
