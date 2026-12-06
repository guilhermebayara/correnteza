#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BUNDLE_ID="${MARE_BUNDLE_ID:-com.mare.app}"
SRC_APP="$ROOT_DIR/app/.build/Build/Products/Release/Mare.app"
DEST_APP="/Applications/Mare.app"
LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

garantir_app_fechado() {
  if [[ -n "$(lsappinfo find "bundleid=$BUNDLE_ID" 2>/dev/null)" ]]; then
    echo "Erro: o Maré ($BUNDLE_ID) está em execução. Saia do app antes de instalar." >&2
    exit 1
  fi
}

garantir_app_fechado

echo "==> Compilando o app de uso..."
"$ROOT_DIR/scripts/build.sh" uso

garantir_app_fechado

echo "==> Copiando para $DEST_APP..."
rm -rf "$DEST_APP"
ditto "$SRC_APP" "$DEST_APP"

if [[ -x "$LSREGISTER" ]]; then
  echo "==> Registrando $DEST_APP no Launch Services..."
  "$LSREGISTER" -f "$DEST_APP"
fi

echo "==> Instalação concluída: $DEST_APP"
