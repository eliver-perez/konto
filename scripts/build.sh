#!/usr/bin/env bash
#
# Compila Konto: primero el frontend (web/dist) y después el binario único bin/konto, que lo
# lleva incrustado. El resultado es un solo archivo que sirve la API y el frontend.
#
# Uso:
#   scripts/build.sh                    compila el frontend y el binario bin/konto, para esta Mac
#   scripts/build.sh --skip-web         compila solo el binario, con el web/dist que ya exista
#   scripts/build.sh --vps amd64|arm64  compila el frontend y el paquete para el VPS (Linux):
#                                       bin/konto-<versión>-linux-<arq>.tar.gz y su .sha256
#
# La arquitectura del VPS se ve con «uname -m»: x86_64 es amd64 y aarch64 es arm64. El paquete
# lleva el binario y todo lo que instala la guía docs/DEPLOY_TEST_UBUNTU_24_04.md: el script de
# respaldo, la envoltura konto-test, las unidades de systemd, el sitio de Nginx y los ejemplos
# de configuración, con un SHA256SUMS adentro. Nunca lleva configuración real ni secretos.

set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_DIR"

# Escribe un mensaje de error y termina.
fail() {
    echo "ERROR: $*" >&2
    exit 1
}

SKIP_WEB=0
VPS_ARCH=""
while [[ $# -gt 0 ]]; do
    case "$1" in
        --skip-web)
            SKIP_WEB=1
            shift
            ;;
        --vps)
            [[ $# -ge 2 ]] || fail "--vps necesita la arquitectura: amd64 o arm64."
            VPS_ARCH="$2"
            shift 2
            ;;
        *) fail "Opción desconocida: $1. Uso: scripts/build.sh [--skip-web] [--vps amd64|arm64]" ;;
    esac
done
if [[ -n "$VPS_ARCH" && "$VPS_ARCH" != "amd64" && "$VPS_ARCH" != "arm64" ]]; then
    fail "Arquitectura desconocida: $VPS_ARCH. En el VPS, «uname -m»: x86_64 es amd64 y aarch64 es arm64."
fi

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

LDFLAGS="-s -w -X github.com/eliver-perez/konto/internal/version.Commit=$COMMIT"
mkdir -p bin

if [[ -z "$VPS_ARCH" ]]; then
    echo "Compilando el binario ..."
    CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o bin/konto ./cmd/konto
    echo "Listo: bin/konto ($(bin/konto version))"
    exit 0
fi

# --- Paquete para el VPS -------------------------------------------------------------------

VERSION="$(sed -n 's/^const Number = "\(.*\)"$/\1/p' internal/version/version.go)"
[[ -n "$VERSION" ]] || fail "No se pudo leer la versión de internal/version/version.go."
NAME="konto-$VERSION-linux-$VPS_ARCH"
STAGE="bin/$NAME"

echo "Compilando el binario para linux/$VPS_ARCH ..."
rm -rf "$STAGE" "bin/$NAME.tar.gz" "bin/$NAME.tar.gz.sha256"
mkdir -p "$STAGE/systemd" "$STAGE/nginx"
CGO_ENABLED=0 GOOS=linux GOARCH="$VPS_ARCH" go build -trimpath -ldflags "$LDFLAGS" -o "$STAGE/konto" ./cmd/konto

cp deploy/konto-backup.sh deploy/konto-test deploy/config.env.example deploy/owner.env.example "$STAGE/"
cp deploy/systemd/*.service deploy/systemd/*.timer "$STAGE/systemd/"
cp deploy/nginx/*.conf "$STAGE/nginx/"
chmod 755 "$STAGE/konto" "$STAGE/konto-backup.sh" "$STAGE/konto-test"
chmod 644 "$STAGE"/*.example "$STAGE"/systemd/* "$STAGE"/nginx/*

# Sumas de cada archivo (se comprueban en el VPS con «sha256sum -c SHA256SUMS»).
(
    cd "$STAGE"
    find . -type f ! -name SHA256SUMS | sed 's#^\./##' | sort | xargs shasum -a 256 >SHA256SUMS
)

# Sin metadatos de la Mac (atributos extendidos, archivos ._) y con dueño root, para que tar
# no se queje al desempacar en Linux.
COPYFILE_DISABLE=1 tar --no-xattrs --no-mac-metadata --uid 0 --gid 0 \
    -C bin -czf "bin/$NAME.tar.gz" "$NAME"
(cd bin && shasum -a 256 "$NAME.tar.gz" >"$NAME.tar.gz.sha256")
rm -rf "$STAGE"

echo "Listo: bin/$NAME.tar.gz"
echo "Suma SHA-256 (compárala en el VPS con sha256sum -c):"
cat "bin/$NAME.tar.gz.sha256"
