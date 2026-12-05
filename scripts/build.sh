#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENGINE_DIR="$ROOT_DIR/engine"
APP_DIR="$ROOT_DIR/app"
RESOURCES_DIR="$APP_DIR/Resources"
ENGINE_BIN="$RESOURCES_DIR/correnteza-engine"

GO_BIN="${GO_BIN:-$(command -v go || echo /opt/homebrew/bin/go)}"
XCODEGEN_BIN="${XCODEGEN_BIN:-$(command -v xcodegen || echo /opt/homebrew/bin/xcodegen)}"

echo "==> Building Go sidecar engine (darwin/arm64)..."
mkdir -p "$RESOURCES_DIR"
(
  cd "$ENGINE_DIR"
  GOOS=darwin GOARCH=arm64 "$GO_BIN" build -o "$ENGINE_BIN" .
)
chmod +x "$ENGINE_BIN"

echo "==> Generating Xcode project via XcodeGen..."
(
  cd "$APP_DIR"
  "$XCODEGEN_BIN" generate
)

echo "==> Building Correnteza.app (Debug, arm64)..."
xcodebuild \
  -project "$APP_DIR/Correnteza.xcodeproj" \
  -scheme Correnteza \
  -configuration Debug \
  -arch arm64 \
  -derivedDataPath "$APP_DIR/.build" \
  build

APP_PATH="$APP_DIR/.build/Build/Products/Debug/Correnteza.app"
echo "==> Build succeeded: $APP_PATH"
