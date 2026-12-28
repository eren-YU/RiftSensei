#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
WEB_DIR="${ROOT_DIR}/web"
BIN_DIR="${ROOT_DIR}/bin"
ICO_OUT="${ROOT_DIR}/packaging/windows/riftsensei.ico"
SYSO_OUT="${ROOT_DIR}/cmd/riftsensei/rsrc_windows_amd64.syso"

require_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "error: required command not found: $1" >&2
    exit 1
  fi
}

require_cmd pnpm
require_cmd go

if [[ ! -d "${WEB_DIR}/node_modules" ]]; then
  echo "error: web/node_modules missing; run 'cd web && pnpm install' first." >&2
  exit 1
fi

echo "==> Generating Windows icon & PE/COFF manifest resource (.syso)"
(
  cd "${ROOT_DIR}" && \
  go run packaging/windows/gen_syso.go -ico "${ICO_OUT}" -out "${SYSO_OUT}"
)

echo "==> Building embedded frontend (web -> internal/webui/dist)"
(cd "${WEB_DIR}" && pnpm build)

echo "==> Building static GitHub Pages demo (web -> dist-pages)"
(cd "${WEB_DIR}" && pnpm build:pages)

MAIN_PKG="./cmd/riftsensei"
mkdir -p "${BIN_DIR}"

build_target() {
  local goos="$1"
  local goarch="$2"
  local output="$3"
  local ldflags="$4"
  echo "==> Building ${output} (GOOS=${goos} GOARCH=${goarch} CGO_ENABLED=0)"
  (
    cd "${ROOT_DIR}" && \
    CGO_ENABLED=0 GOOS="${goos}" GOARCH="${goarch}" \
      go build -trimpath -ldflags="${ldflags}" -o "${BIN_DIR}/${output}" "${MAIN_PKG}"
  )
}

build_target darwin  arm64 "riftsensei-darwin-arm64"      "-s -w"
build_target darwin  amd64 "riftsensei-darwin-amd64"      "-s -w"
build_target linux   amd64 "riftsensei-linux-amd64"       "-s -w"
build_target windows amd64 "riftsensei-windows-amd64.exe" "-s -w -H=windowsgui"

echo "==> Writing SHA256SUMS.txt"
sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$@"
  else
    echo "error: neither sha256sum nor shasum found" >&2
    exit 1
  fi
}

(
  cd "${BIN_DIR}" && \
  sha256_file \
    riftsensei-darwin-arm64 \
    riftsensei-darwin-amd64 \
    riftsensei-linux-amd64 \
    riftsensei-windows-amd64.exe > SHA256SUMS.txt
)

echo "==> Release artifacts"
ls -lh "${BIN_DIR}/"
echo "==> Checksums (bin/SHA256SUMS.txt)"
cat "${BIN_DIR}/SHA256SUMS.txt"
