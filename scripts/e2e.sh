#!/usr/bin/env bash
#
# Prueba de punta a punta de Konto: compila el binario único (scripts/build.sh) y recorre con
# él, por HTTP y contra una base temporal vacía del clúster local, los criterios de aceptación:
# migrar, dar de alta al superadministrador, activar la verificación en dos pasos, dar de alta
# un cliente, aceptar la invitación que llega por correo, recordar el dispositivo, bloquear
# una cuenta por intentos fallidos y recuperar una contraseña.
#
# Uso:
#   scripts/e2e.sh                compila el binario y corre la prueba
#   scripts/e2e.sh --skip-build   corre la prueba con el bin/konto que ya exista
#
# La prueba vive en internal/e2e. No toca konto_dev: crea su propia base (konto_t_...) y la
# borra al terminar. Los correos de la corrida se escriben en una carpeta temporal.

set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_DIR"

# Escribe un mensaje de error y termina.
fail() {
    echo "ERROR: $*" >&2
    exit 1
}

SKIP_BUILD=0
for argument in "$@"; do
    case "$argument" in
        --skip-build) SKIP_BUILD=1 ;;
        *) fail "Opción desconocida: $argument. Uso: scripts/e2e.sh [--skip-build]" ;;
    esac
done

if [[ "$SKIP_BUILD" -eq 0 ]]; then
    scripts/build.sh
fi
[[ -x bin/konto ]] || fail "No existe bin/konto. Corre scripts/e2e.sh sin --skip-build."

# La prueba necesita el clúster local; arrancarlo otra vez no hace daño si ya corre.
scripts/dev-db.sh start

echo "Corriendo la prueba de punta a punta ..."
KONTO_REQUIRE_DB=1 KONTO_E2E_BIN="$REPO_DIR/bin/konto" go test -count=1 -v ./internal/e2e/
