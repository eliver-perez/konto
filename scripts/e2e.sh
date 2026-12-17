#!/usr/bin/env bash
#
# Pruebas de punta a punta de Konto: compila el binario único (scripts/build.sh) y recorre con
# él, por HTTP y contra bases temporales vacías del clúster local, los criterios de aceptación
# de cada etapa:
#
#   Etapa 1: migrar, dar de alta al superadministrador, activar la verificación en dos pasos,
#            dar de alta un cliente, aceptar la invitación que llega por correo, recordar el
#            dispositivo, bloquear una cuenta por intentos fallidos y recuperar una contraseña.
#   Etapa 2: crear espacios, invitar usuarios hasta el límite, asignar roles por espacio,
#            revocar un acceso, exigir la verificación en dos pasos, cambiar de app
#            autenticadora, y revisar la cola de correo cifrada y la bitácora del espacio.
#   Etapa 3: cuentas, tarjetas, movimientos, transferencias, ingresos y verificación de saldo.
#   Etapa 4: arrancar sin servidor de correo (los correos esperan en la cola, el panel muestra
#            la cola, el estado del sistema y el enlace de invitación) y enviarlos al reiniciar el
#            worker con un SMTP de prueba; respaldo diario y prueba de restauración con
#            deploy/konto-backup.sh.
#   Etapa 5: periodos de tarjeta, compra a meses sin intereses, pago en dos partes y aviso de
#            pago por correo (una sola vez por umbral, según «Mis avisos»); el respaldo sale
#            cifrado con age (llaves de prueba en una carpeta temporal) y la prueba de
#            restauración lo abre con la llave privada.
#   Etapa 6: el superadministrador crea y publica el perfil de un banco desde el probador; la
#            titular sube un estado de cuenta sintético, el worker lo lee con ese perfil y avisa
#            por correo, se confirma la vista previa, el periodo de la tarjeta toma el resumen con
#            origen «estado de cuenta», lo que no tiene categoría queda «Por identificar» y el
#            mismo archivo ya no se puede subir otra vez. Necesita Poppler y Tesseract.
#   Etapa 7: la página de acceso solo pide el paquete inicial (las secciones bajan aparte); la
#            titular agrega su RFC, sube un ZIP con CFDI emitidos, recibidos, uno ajeno y una
#            copia (cada archivo con su resultado), los totales del mes cuadran con los XML, una
#            factura PUE se liga con su depósito y una PPD queda pendiente hasta su complemento.
#   Etapa 8: un depósito se reparte entre tres facturas, una factura se salda en tres
#            parcialidades y una en pesos con un pago en dólares; tres cargos mensuales se
#            detectan como recurrente nuevo (sale en «Fugas del mes» y en un aviso por correo) y un
#            tope al 85 % manda un solo aviso en el mes, aunque el worker se reinicie.
#
# Uso:
#   scripts/e2e.sh                compila el binario y corre las pruebas
#   scripts/e2e.sh --skip-build   corre las pruebas con el bin/konto que ya exista
#
# Las pruebas viven en internal/e2e. No tocan konto_dev: cada una crea su propia base
# (konto_t_...) y la borra al terminar. Los correos de la corrida se escriben en una carpeta
# temporal.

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

# El respaldo cifra con age: la prueba genera sus propias llaves con age-keygen.
for tool in age age-keygen; do
    command -v "$tool" >/dev/null 2>&1 \
        || fail "No se encontró $tool, que necesita la prueba del respaldo. En la Mac: brew install age."
done

# La prueba necesita el clúster local; arrancarlo otra vez no hace daño si ya corre.
scripts/dev-db.sh start

echo "Corriendo las pruebas de punta a punta ..."
KONTO_REQUIRE_DB=1 KONTO_E2E_BIN="$REPO_DIR/bin/konto" go test -count=1 -v ./internal/e2e/
