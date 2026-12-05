#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENGINE_DIR="$ROOT_DIR/engine"
APP_DIR="$ROOT_DIR/app"
RESOURCES_DIR="$APP_DIR/Resources"
ENGINE_BIN="$RESOURCES_DIR/correnteza-engine"

GO_BIN="${GO_BIN:-$(command -v go || echo /opt/homebrew/bin/go)}"
XCODEGEN_BIN="${XCODEGEN_BIN:-$(command -v xcodegen || echo /opt/homebrew/bin/xcodegen)}"

TMP_TEST_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_TEST_DIR"
}
trap cleanup EXIT

GO_LOG="$TMP_TEST_DIR/go-test.log"
XCODE_LOG="$TMP_TEST_DIR/xcode-test.log"

echo "==> Compilando motor em Go para o bundle Debug..."
mkdir -p "$RESOURCES_DIR"
(
  cd "$ENGINE_DIR"
  GOOS=darwin GOARCH=arm64 "$GO_BIN" build -o "$ENGINE_BIN" .
)
chmod +x "$ENGINE_BIN"

echo "==> Rodando testes do motor em Go (-race)..."
if ! "$GO_BIN" -C "$ENGINE_DIR" test -race -v ./... >"$GO_LOG" 2>&1; then
  cat "$GO_LOG"
  echo "==> FALHA nos testes em Go." >&2
  exit 1
fi
GO_PASS_COUNT="$(grep -c '^--- PASS:' "$GO_LOG" || true)"
echo "==> Motor em Go: $GO_PASS_COUNT testes passaram."
grep -E '^(ok|\?)\s+' "$GO_LOG" || true

echo "==> Gerando projeto Xcode via XcodeGen..."
(
  cd "$APP_DIR"
  "$XCODEGEN_BIN" generate >/dev/null
)

echo "==> Rodando testes do app (CorrentezaTests)..."
mkdir -p "$TMP_TEST_DIR/app-data"
if ! CORRENTEZA_TEST_DATA_DIR="$TMP_TEST_DIR/app-data" xcodebuild \
  -project "$APP_DIR/Correnteza.xcodeproj" \
  -scheme Correnteza \
  -configuration Debug \
  -arch arm64 \
  -derivedDataPath "$APP_DIR/.build" \
  -only-testing:CorrentezaTests \
  test >"$XCODE_LOG" 2>&1; then
  cat "$XCODE_LOG"
  echo "==> FALHA nos testes do app." >&2
  exit 1
fi

APP_PASS_LINES="$(grep -E "Test Case '.*' passed|Executed [0-9]+ tests?" "$XCODE_LOG" || true)"
APP_PASS_COUNT="$(grep -c "Test Case '.*' passed" "$XCODE_LOG" || true)"
echo "==> App SwiftUI (CorrentezaTests): $APP_PASS_COUNT casos passaram."
echo "$APP_PASS_LINES" | tail -n 5
echo "==> Tudo verde (Go: $GO_PASS_COUNT, App: $APP_PASS_COUNT)."
