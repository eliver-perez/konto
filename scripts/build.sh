#!/usr/bin/env bash
#
# Compila Konto: primero el frontend (web/dist) y después el binario único bin/konto, que lo
# lleva incrustado. El resultado es un solo archivo que sirve la API y el frontend.
#
# Uso:
#   scripts/build.sh              compila el frontend y el binario
#   scripts/build.sh --skip-web   compila solo el binario, con el web/dist que ya exista
#
# El binario queda en bin/konto, para esta Mac. La compilación para el VPS (linux) llega con la
# guía de despliegue de la etapa 4.

set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_DIR"

# Escribe un mensaje de error y termina.
fail() {
    echo "ERROR: $*" >&2
    exit 1
}

SKIP_WEB=0
for argument in "$@"; do
    case "$argument" in
        --skip-web) SKIP_WEB=1 ;;
        *) fail "Opción desconocida: $argument. Uso: scripts/build.sh [--skip-web]" ;;
    esac
done

command -v go >/dev/null 2>&1 || fail "No se encontró Go. Instálalo desde https://go.dev/dl/"

# --- Frontend ------------------------------------------------------------------------------

if [[ "$SKIP_WEB" -eq 0 ]]; then
    command -v npm >/dev/null 2>&1 || fail "No se encontró npm. Instala Node.js LTS (brew install node)."
    echo "Compilando el frontend ..."
    (
        cd web
        # Las dependencias se instalan si faltan o si package-lock.json cambió desde la última vez.
        if [[ ! -d node_modules || package-lock.json -nt node_modules/.package-lock.json ]]; then
            npm ci
        fi
        npm run build
    )
fi

# --- Binario -------------------------------------------------------------------------------

# El commit entra al binario para saber qué se instaló. Si hay cambios sin confirmar se marca.
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo "sin-commit")"
if [[ -n "$(git status --porcelain 2>/dev/null)" ]]; then
    COMMIT="$COMMIT+cambios"
fi

echo "Compilando el binario ..."
mkdir -p bin
CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/eliver-perez/konto/internal/version.Commit=$COMMIT" \
    -o bin/konto ./cmd/konto

echo "Listo: bin/konto ($(bin/konto version))"
