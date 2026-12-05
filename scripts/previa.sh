#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO_BIN="${GO_BIN:-$(command -v go || echo /opt/homebrew/bin/go)}"
MODE="${1:-}"
if [[ -n "$MODE" && "$MODE" != "--vazia" ]]; then
  echo "Uso: $0 [--vazia]" >&2
  exit 2
fi

PREVIEW_DIR="$(mktemp -d -t correnteza-previa)"
APP_PID=""
SWARM_PID=""

cleanup() {
  if [[ -n "$APP_PID" ]]; then
    kill "$APP_PID" 2>/dev/null || true
    wait "$APP_PID" 2>/dev/null || true
  fi
  if [[ -n "$SWARM_PID" ]]; then
    kill "$SWARM_PID" 2>/dev/null || true
    wait "$SWARM_PID" 2>/dev/null || true
  fi
  rm -rf "$PREVIEW_DIR"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

"$ROOT_DIR/scripts/build.sh" debug
mkdir "$PREVIEW_DIR/isolado"

if [[ "$MODE" != "--vazia" ]]; then
  "$GO_BIN" -C "$ROOT_DIR/engine" build -o "$PREVIEW_DIR/enxame" ./cmd/previa
  mkfifo "$PREVIEW_DIR/pronto"
  "$PREVIEW_DIR/enxame" -dir "$PREVIEW_DIR/isolado" > "$PREVIEW_DIR/pronto" &
  SWARM_PID=$!
  if ! IFS= read -r ready < "$PREVIEW_DIR/pronto" || [[ "$ready" != "pronto" ]]; then
    echo "Falha ao preparar o enxame local." >&2
    exit 1
  fi
fi

DEBUG_APP="$ROOT_DIR/app/.build/Build/Products/Debug/Correnteza Debug.app"
CORRENTEZA_TEST_DATA_DIR="$PREVIEW_DIR/isolado" "$DEBUG_APP/Contents/MacOS/Correnteza Debug" &
APP_PID=$!
echo "Correnteza Debug aberto (PID $APP_PID). Saia pelo app para encerrar a prévia."
wait "$APP_PID"
APP_PID=""
