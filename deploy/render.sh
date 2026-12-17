#!/usr/bin/env bash
#
# Llena las plantillas de deploy/ con los valores de un entorno del VPS (pruebas o producción)
# y escribe los archivos listos para instalar.
#
# Uso:
#   deploy/render.sh test|prod CARPETA
#
# Escribe en CARPETA (la crea si no existe; debe estar vacía):
#   konto-<entorno>                       envoltura para /usr/local/bin
#   config.env.example, owner.env.example ejemplos de configuración con los valores del entorno
#                                         (solo faltan los CAMBIAR: contraseñas y llaves)
#   systemd/konto-<entorno>-*             servicios y temporizadores para /etc/systemd/system
#   nginx/<dominio>.conf                  sitio para /etc/nginx/sites-available
#
# Pruebas y producción salen de las mismas plantillas: así no se duplica nada y los dos entornos
# tienen siempre el mismo endurecimiento y los mismos límites. Lo único que cambia es la tabla
# de valores de abajo (D-086). scripts/build.sh --vps lo usa para armar el paquete con los dos.
#
# Marcas que se reemplazan en las plantillas:
#   @ENV@             test o prod (usuario konto-@ENV@, carpeta /srv/konto/@ENV@, base konto_@ENV@)
#   @ENV_LABEL@       pruebas o producción (para comentarios y descripciones)
#   @DOMAIN@          dominio público del entorno
#   @PORT@            puerto local de la API (127.0.0.1:@PORT@)
#   @MAINTENANCE_AT@  hora del mantenimiento diario (hora de Monterrey)
#   @BACKUP_AT@       hora del respaldo diario (hora de Monterrey)

set -euo pipefail

# Los acentos de «producción» pasan tal cual, byte por byte.
export LC_ALL=C

DEPLOY_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Escribe un mensaje de error y termina.
fail() {
    echo "render.sh: $*" >&2
    exit 1
}

[[ $# -eq 2 ]] || fail "uso: deploy/render.sh test|prod CARPETA"
ENVIRONMENT="$1"
OUT_DIR="$2"

# Valores de cada entorno (sección 3.3 de la especificación). El mantenimiento y el respaldo
# de producción van una hora antes que los de pruebas, para que nunca corran a la vez.
case "$ENVIRONMENT" in
    test)
        ENV_LABEL="pruebas"
        DOMAIN="konto-test.sicrat.com"
        PORT="8720"
        MAINTENANCE_AT="03:30:00"
        BACKUP_AT="04:15:00"
        ;;
    prod)
        ENV_LABEL="producción"
        DOMAIN="konto.sicrat.com"
        PORT="8721"
        MAINTENANCE_AT="02:30:00"
        BACKUP_AT="03:15:00"
        ;;
    *) fail "entorno desconocido: «$ENVIRONMENT». Usa test o prod." ;;
esac

if [[ -e "$OUT_DIR" ]]; then
    [[ -d "$OUT_DIR" ]] || fail "$OUT_DIR existe y no es una carpeta."
    [[ -z "$(ls -A "$OUT_DIR")" ]] || fail "$OUT_DIR no está vacía."
fi
mkdir -p "$OUT_DIR/systemd" "$OUT_DIR/nginx"

# Llena una plantilla y la escribe con sus permisos. Falla si quedó alguna marca sin valor.
render() {
    local template="$1" target="$2" mode="$3"
    sed \
        -e "s|@ENV_LABEL@|$ENV_LABEL|g" \
        -e "s|@ENV@|$ENVIRONMENT|g" \
        -e "s|@DOMAIN@|$DOMAIN|g" \
        -e "s|@PORT@|$PORT|g" \
        -e "s|@MAINTENANCE_AT@|$MAINTENANCE_AT|g" \
        -e "s|@BACKUP_AT@|$BACKUP_AT|g" \
        "$DEPLOY_DIR/$template" >"$OUT_DIR/$target"
    if grep -n -E '@[A-Z_]+@' "$OUT_DIR/$target" >&2; then
        fail "$template tiene marcas sin valor (arriba)."
    fi
    chmod "$mode" "$OUT_DIR/$target"
}

render konto-ENV "konto-$ENVIRONMENT" 755
render config.env.example config.env.example 644
render owner.env.example owner.env.example 644
for unit in api.service worker.service maintenance.service maintenance.timer backup.service backup.timer; do
    render "systemd/konto-ENV-$unit" "systemd/konto-$ENVIRONMENT-$unit" 644
done
render nginx/konto-ENV.conf "nginx/$DOMAIN.conf" 644
