#!/usr/bin/env bash
set -euo pipefail
mkdir -p bin

TMP_SRC=""
cleanup() {
  go mod edit -dropreplace=github.com/wago-org/wago >/dev/null 2>&1 || true
  if [ -n "$TMP_SRC" ] && [ -d "$TMP_SRC" ]; then
    rm -rf "$TMP_SRC"
  fi
}
trap cleanup EXIT

VERSION_LDFLAG=""
WAGO_REPO="${WASMFYI_WAGO_DIR:-}"
if [ -z "$WAGO_REPO" ] && [ -d "../../../../Wago/wago/.git" ]; then
  WAGO_REPO="../../../../Wago/wago"
fi

if [ -n "${WASMFYI_WAGO_REF:-}" ]; then
  if [ -n "$WAGO_REPO" ] && git -C "$WAGO_REPO" rev-parse --verify "${WASMFYI_WAGO_REF}^{commit}" >/dev/null 2>&1; then
    SHORT_SHA="$(git -C "$WAGO_REPO" rev-parse --short=9 "${WASMFYI_WAGO_REF}^{commit}")"
    TMP_SRC="$(mktemp -d "${TMPDIR:-/tmp}/wasmfyi-wago-src.XXXXXX")"
    git -C "$WAGO_REPO" archive "${WASMFYI_WAGO_REF}^{commit}" | tar -x -C "$TMP_SRC"
    go mod edit -replace "github.com/wago-org/wago=$TMP_SRC"
    VERSION_LDFLAG="-X main.buildVersion=${WASMFYI_WAGO_REF}@${SHORT_SHA}"
  else
    go get "github.com/wago-org/wago@${WASMFYI_WAGO_REF}"
    VERSION_LDFLAG="-X main.buildVersion=${WASMFYI_WAGO_REF}"
  fi
elif [ -n "$WAGO_REPO" ] && [ -f "$WAGO_REPO/go.mod" ]; then
  go mod edit -replace "github.com/wago-org/wago=$WAGO_REPO"
  if git -C "$WAGO_REPO" rev-parse --short=9 HEAD >/dev/null 2>&1; then
    BR="$(git -C "$WAGO_REPO" rev-parse --abbrev-ref HEAD 2>/dev/null || echo HEAD)"
    SHA="$(git -C "$WAGO_REPO" rev-parse --short=9 HEAD)"
    VERSION_LDFLAG="-X main.buildVersion=${BR}@${SHA}"
  fi
fi

go mod tidy
WAGO_BASE_TAGS="wago_runtime_no_plugins,wago_lean"
go build -tags "wago_guardpage,${WAGO_BASE_TAGS}" -trimpath -ldflags="-s -w ${VERSION_LDFLAG}" -o bin/wasmfyi-wago .
if command -v tinygo >/dev/null 2>&1 && [ "${GOOS:-}" = "" ]; then
  TG_GOROOT="$(GOTOOLCHAIN=go1.26.0 go env GOROOT 2>/dev/null || true)"
  TG_EXTLDFLAGS="--icf=all"
  if [ "$(uname -s)" = "Linux" ]; then
    TG_EXTLDFLAGS="--icf=all --gc-sections"
  fi
  TG_FLAGS=(-opt=z -gc=precise -no-debug -panic=trap -ldflags="${VERSION_LDFLAG} -extldflags='${TG_EXTLDFLAGS}'")
  if [ -n "$TG_GOROOT" ]; then
    GOTOOLCHAIN=local GOROOT="$TG_GOROOT" PATH="$TG_GOROOT/bin:$PATH" tinygo build -tags "wago_guardpage,${WAGO_BASE_TAGS}" "${TG_FLAGS[@]}" -o bin/wasmfyi-wago-tinygo . \
      || GOTOOLCHAIN=local GOROOT="$TG_GOROOT" PATH="$TG_GOROOT/bin:$PATH" tinygo build -tags "${WAGO_BASE_TAGS}" "${TG_FLAGS[@]}" -o bin/wasmfyi-wago-tinygo . \
      || echo "WARN: tinygo build failed"
  else
    tinygo build -tags "wago_guardpage,${WAGO_BASE_TAGS}" "${TG_FLAGS[@]}" -o bin/wasmfyi-wago-tinygo . \
      || tinygo build -tags "${WAGO_BASE_TAGS}" "${TG_FLAGS[@]}" -o bin/wasmfyi-wago-tinygo . \
      || echo "WARN: tinygo build failed"
  fi
fi
