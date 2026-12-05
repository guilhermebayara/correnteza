#!/usr/bin/env bash
set -euo pipefail

MODE="${1:-debug}"
case "$MODE" in
  debug)
    CONFIG="Debug"
    APP_NAME="Correnteza Debug.app"
    ;;
  uso)
    CONFIG="Release"
    APP_NAME="Correnteza.app"
    ;;
  *)
    echo "Uso: $0 [debug|uso]" >&2
    exit 2
    ;;
esac

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENGINE_DIR="$ROOT_DIR/engine"
APP_DIR="$ROOT_DIR/app"
RESOURCES_DIR="$APP_DIR/Resources"
ENGINE_BIN="$RESOURCES_DIR/correnteza-engine"

GO_BIN="${GO_BIN:-$(command -v go || echo /opt/homebrew/bin/go)}"
XCODEGEN_BIN="${XCODEGEN_BIN:-$(command -v xcodegen || echo /opt/homebrew/bin/xcodegen)}"

echo "==> Compilando motor em Go (darwin/arm64)..."
mkdir -p "$RESOURCES_DIR"
(
  cd "$ENGINE_DIR"
  GOOS=darwin GOARCH=arm64 "$GO_BIN" build -o "$ENGINE_BIN" .
)
chmod +x "$ENGINE_BIN"

echo "==> Gerando projeto Xcode via XcodeGen..."
(
  cd "$APP_DIR"
  "$XCODEGEN_BIN" generate
)

echo "==> Compilando $APP_NAME ($CONFIG, arm64)..."
xcodebuild \
  -project "$APP_DIR/Correnteza.xcodeproj" \
  -scheme Correnteza \
  -configuration "$CONFIG" \
  -arch arm64 \
  -derivedDataPath "$APP_DIR/.build" \
  build

APP_PATH="$APP_DIR/.build/Build/Products/$CONFIG/$APP_NAME"
if [[ "$MODE" == "uso" ]]; then
  LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
  if [[ -x "$LSREGISTER" ]]; then
    "$LSREGISTER" -u "$APP_PATH" >/dev/null 2>&1 || true
  fi
fi
echo "==> Build concluido: $APP_PATH"
