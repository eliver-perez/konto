#!/usr/bin/env bash
#
# Genera los íconos de la PWA en web/public a partir de los originales de docs/marca (D-054).
# Los resultados se guardan en el repositorio: este script solo se corre otra vez si cambia la
# marca. Necesita ImageMagick (brew install imagemagick); no lo instala.
#
#   icon-192.png, icon-512.png          isotipo sobre fondo transparente (propósito «any»):
#                                       copias de docs/marca.
#   icon-maskable-192.png / -512.png    primer plano de Android sobre blanco #FFFFFF (propósito
#                                       «maskable»): el original ya deja el margen de seguridad
#                                       para que Android lo recorte en círculo o en gota.
#   apple-touch-icon.png                ícono de iOS (opaco, sin redondear) a 180×180, el tamaño
#                                       que usa el iPhone en la pantalla de inicio.
#   favicon.ico, favicon.svg            copias de docs/marca.

set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BRAND="$REPO_DIR/docs/marca"
PUBLIC="$REPO_DIR/web/public"

command -v magick >/dev/null 2>&1 || {
    echo "ERROR: falta ImageMagick (magick). Instálalo con: brew install imagemagick" >&2
    exit 1
}

cp "$BRAND/icon-192.png" "$PUBLIC/icon-192.png"
cp "$BRAND/icon-512.png" "$PUBLIC/icon-512.png"
cp "$BRAND/favicon.ico" "$PUBLIC/favicon.ico"
cp "$BRAND/favicon.svg" "$PUBLIC/favicon.svg"

# -strip quita metadatos (fechas, programa) para que el archivo solo cambie si cambia la imagen.
for size in 192 512; do
    magick "$BRAND/app-icon-android-foreground.png" -background "#FFFFFF" -flatten \
        -alpha off -resize "${size}x${size}" -strip "$PUBLIC/icon-maskable-$size.png"
done
magick "$BRAND/app-icon-ios.png" -resize 180x180 -strip "$PUBLIC/apple-touch-icon.png"

echo "Íconos de la PWA generados en $PUBLIC"
