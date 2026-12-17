#!/usr/bin/env bash
#
# Respaldo diario de Konto y prueba de restauración (sección 17.3 de la especificación).
#
# Es el mismo script en el VPS (lo corre konto-<entorno>-backup.timer cada día) y en la Mac (con
# la base local de scripts/dev-db.sh). No necesita sudo: se conecta a PostgreSQL con el rol
# dueño de la base, por TCP y con contraseña.
#
# Uso:
#   konto-backup.sh [--env-file ARCHIVO]... backup
#       Respalda la base del entorno (pg_dump en formato custom) y la carpeta
#       KONTO_DATA_DIR/uploads, cifradas con age para las llaves públicas de
#       KONTO_BACKUP_AGE_RECIPIENT. Todo pasa por tuberías hacia age: nada se escribe en disco
#       sin cifrar, ni siquiera de forma temporal. Sin llave pública, el respaldo no corre (no
#       hay modo sin cifrado). Borra los respaldos con más de 30 días, pero solo después de
#       terminar bien uno nuevo: un fallo nunca borra respaldos anteriores. Al terminar bien deja
#       la marca KONTO_DATA_DIR/backup-status.json, que el panel enseña en «Sistema».
#
#   konto-backup.sh [--env-file ARCHIVO]... restore-test --identity LLAVE [--from CARPETA]
#                   [--target-db NOMBRE] [--keep] [--no-owner]
#       Descifra un respaldo (por omisión, el más reciente) con la llave privada de age del
#       archivo LLAVE, lo restaura en una base TEMPORAL y comprueba que quedó completo. La llave
#       privada nunca vive en el servidor: se sube solo para la prueba y se borra al terminar.
#       Nunca restaura sobre la base del entorno: la base destino debe ser otra, y estar vacía o
#       no existir. Al terminar la borra, salvo con --keep. Con --no-owner restaura sin los
#       dueños ni los permisos de los roles del respaldo: sirve para probar en otro clúster
#       donde esos roles no existen, como la base local de la Mac con un respaldo del VPS.
#
#   konto-backup.sh help
#
# Configuración: variables de entorno o archivos indicados con --env-file (mismo formato que
# deploy/config.env.example; las variables de entorno ganan a los archivos, igual que en el
# binario). Lee:
#   KONTO_OWNER_DATABASE_URL   conexión del rol dueño (owner.env). Obligatoria.
#   KONTO_DATA_DIR             carpeta de datos (config.env). Obligatoria para «backup».
#   KONTO_BACKUP_AGE_RECIPIENT llaves públicas de age (age1…) a las que se cifran los
#                              respaldos, separadas por comas o espacios (owner.env).
#                              Obligatoria para «backup». Nunca una llave privada.
#   KONTO_BACKUP_DIR           dónde guardar los respaldos. Por omisión, la carpeta «backups»
#                              junto a KONTO_DATA_DIR (en el VPS: /srv/konto/<entorno>/backups).
#   KONTO_BACKUP_KEEP_DAYS     días de retención. Por omisión, 30: la copia fuera del VPS se
#                              hace a mano y sin fecha fija, y así hay margen para hacerla.
#   KONTO_PG_BIN               carpeta de pg_dump, pg_restore y psql. Por omisión se buscan en
#                              el PATH y, en la Mac, en el postgresql@18 de Homebrew.
#
# Cada respaldo es una carpeta con la fecha en UTC (por ejemplo 20261215T090000Z) con:
#   <base>-<fecha>.dump.age  la base, en formato custom de pg_dump, cifrada con age
#   uploads.tar.age          los archivos subidos (si hay carpeta uploads), cifrados con age
#   MANIFEST                 qué se respaldó: fecha, base, versión del esquema, tablas, tamaños
#                            y las llaves públicas a las que se cifró (no lleva datos)
#   SHA256SUMS               sumas de los archivos anteriores: se comprueban sin la llave
#
# Para restaurar hacen falta dos llaves que no viven en el servidor: la privada de age (abre el
# respaldo) y KONTO_DATA_KEY (sin ella los archivos subidos, los secretos de dos pasos y los
# correos en cola no se pueden leer). Las dos van en el gestor de contraseñas del propietario
# (docs/INSTALACION_VPS.md). Este script no lee ni copia ninguna de las dos.

set -euo pipefail

# Los respaldos tienen datos personales: todo lo que crea este script es solo de su dueño.
umask 077

# Fechas, mensajes de las herramientas y orden de texto siempre iguales, en cualquier máquina.
export LC_ALL=C
export TZ=UTC

SCRIPT_NAME="$(basename "${BASH_SOURCE[0]}")"
DEFAULT_KEEP_DAYS=30
UPLOADS_FILE="uploads.tar.age"
STAMP_PATTERN='^[0-9]{8}T[0-9]{6}Z$'
IDENTIFIER_PATTERN='^[a-z_][a-z0-9_]{0,62}$'

# Estado que comparten las órdenes con sus funciones de limpieza. Se definen desde el
# principio para que una limpieza que corra por un error temprano no encuentre variables sin
# definir (set -u la haría fallar y taparía el error real).
PARTIAL_DIR=""
LOCK_DIR=""
DROP_TARGET=0
TARGET_DB=""
CATALOG_DB=""
STREAM_REPORT_FILE=""
AGE_RECIPIENT_LIST=""

# --- Mensajes ------------------------------------------------------------------------------

# Escribe un mensaje con la hora (UTC). En el VPS lo guarda el journal de systemd.
log() {
    echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) $*"
}

# Escribe un mensaje de error y termina con código 1.
fail() {
    echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) ERROR: $*" >&2
    exit 1
}

# Muestra la ayuda: el primer bloque de comentarios de este archivo, sin la línea del intérprete
# ni la línea en blanco que le sigue.
usage() {
    awk 'NR <= 2 { next } !/^#/ { exit } { sub(/^# ?/, ""); print }' "${BASH_SOURCE[0]}"
}

# --- Configuración -------------------------------------------------------------------------

# Lee un archivo .env con las mismas reglas que el binario (internal/config/envfile.go):
# NOMBRE=valor por línea, comentarios con # o ;, comillas envolventes opcionales. Una
# variable que ya está en el entorno no se pisa. No ejecuta nada del archivo.
load_env_file() {
    local file="$1" line name value number=0
    [[ -f "$file" && -r "$file" ]] || fail "No se puede leer el archivo de configuración $file."
    while IFS= read -r line || [[ -n "$line" ]]; do
        number=$((number + 1))
        # Quita espacios al principio y al final.
        line="${line#"${line%%[![:space:]]*}"}"
        line="${line%"${line##*[![:space:]]}"}"
        [[ -z "$line" || "$line" == \#* || "$line" == \;* ]] && continue
        [[ "$line" == *=* ]] || fail "$file, línea $number: se esperaba NOMBRE=valor."
        name="${line%%=*}"
        name="${name%"${name##*[![:space:]]}"}"
        value="${line#*=}"
        value="${value#"${value%%[![:space:]]*}"}"
        [[ "$name" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || fail "$file, línea $number: nombre de variable no válido."
        if [[ ${#value} -ge 2 ]]; then
            local first="${value:0:1}" last="${value: -1}"
            if [[ ( "$first" == '"' || "$first" == "'" ) && "$first" == "$last" ]]; then
                value="${value:1:${#value}-2}"
            fi
        fi
        # El entorno real gana: solo se define si no venía ya definida.
        if [[ -z "${!name+x}" ]]; then
            export "$name=$value"
        fi
    done <"$file"
}

# Busca pg_dump, pg_restore y psql de PostgreSQL 18 o posterior (pg_dump se niega a
# respaldar un servidor más nuevo que él). Deja la carpeta en PG_BIN, terminada en «/», o vacía
# si se usan los del PATH. Orden: KONTO_PG_BIN, la carpeta de Ubuntu, la de Homebrew y el PATH.
find_postgres_tools() {
    local candidate
    PG_BIN=""
    if [[ -n "${KONTO_PG_BIN:-}" ]]; then
        PG_BIN="${KONTO_PG_BIN%/}/"
    elif [[ -x /usr/lib/postgresql/18/bin/pg_dump ]]; then
        PG_BIN="/usr/lib/postgresql/18/bin/"
    elif command -v brew >/dev/null 2>&1; then
        candidate="$(brew --prefix postgresql@18 2>/dev/null || true)"
        [[ -n "$candidate" && -x "$candidate/bin/pg_dump" ]] && PG_BIN="$candidate/bin/"
    fi
    if [[ -z "$PG_BIN" ]] && ! command -v pg_dump >/dev/null 2>&1; then
        fail "No se encontró pg_dump. En Ubuntu: sudo apt install postgresql-client-18. En la Mac: brew install postgresql@18. O indica su carpeta en KONTO_PG_BIN."
    fi
    local tool
    for tool in pg_dump pg_restore psql; do
        command -v "${PG_BIN}${tool}" >/dev/null 2>&1 || fail "No se encontró ${PG_BIN}${tool}."
    done
    local major
    major="$("${PG_BIN}pg_dump" --version | sed -E 's/[^0-9]*([0-9]+).*/\1/')"
    [[ "$major" =~ ^[0-9]+$ && "$major" -ge 18 ]] \
        || fail "Se necesita pg_dump 18 o posterior y ${PG_BIN}pg_dump es la versión $major. Indica la carpeta correcta en KONTO_PG_BIN."
}

# Separa la contraseña de la cadena de conexión KONTO_OWNER_DATABASE_URL. La contraseña viaja
# en PGPASSWORD (solo la ven el propio usuario y root) y no en la línea de comandos de
# pg_dump, que cualquier usuario de la máquina puede ver con «ps». Deja:
#   DB_URL_PREFIX  postgres://usuario@host:puerto   (sin contraseña ni base)
#   DB_URL_QUERY   ?parámetros                       (o vacío)
#   DB_NAME        nombre de la base del entorno
#   DB_USER        rol dueño
#   PGPASSWORD     contraseña, ya decodificada
parse_owner_url() {
    local url="${KONTO_OWNER_DATABASE_URL:-}"
    [[ -n "$url" ]] || fail "Falta KONTO_OWNER_DATABASE_URL (está en owner.env)."
    [[ "$url" =~ ^postgres(ql)?:// ]] || fail "KONTO_OWNER_DATABASE_URL debe empezar con postgres://."

    local scheme="${url%%://*}" rest="${url#*://}"
    local without_query="${rest%%\?*}"
    DB_URL_QUERY="${rest#"$without_query"}"
    local authority="${without_query%%/*}"
    local path="${without_query#"$authority"}"
    DB_NAME="${path#/}"
    [[ "$authority" == *@* ]] || fail "KONTO_OWNER_DATABASE_URL debe llevar usuario y contraseña."
    local userinfo="${authority%@*}" hostport="${authority##*@}"
    DB_USER="${userinfo%%:*}"
    local password=""
    [[ "$userinfo" == *:* ]] && password="${userinfo#*:}"

    [[ "$DB_NAME" =~ $IDENTIFIER_PATTERN ]] || fail "El nombre de la base en KONTO_OWNER_DATABASE_URL no es válido: «$DB_NAME»."
    [[ -n "$DB_USER" ]] || fail "KONTO_OWNER_DATABASE_URL no indica el usuario."

    # Decodifica %XX (por ejemplo %40 es @). Las contraseñas de la guía son hexadecimales y no
    # lo necesitan, pero una puesta a mano podría traerlo. Se hace con sed y no con la
    # sustitución ${var//...} de bash, porque bash 5.2 cambió cómo trata «\\» y «&» en el
    # reemplazo y el resultado dependería de la versión. Primero se duplican las diagonales
    # invertidas, para que printf '%b' solo interprete los \xHH que se acaban de poner.
    local escaped
    escaped="$(printf '%s' "$password" | sed -e 's/\\/\\\\/g' -e 's/%\([0-9A-Fa-f][0-9A-Fa-f]\)/\\x\1/g')"
    export PGPASSWORD
    PGPASSWORD="$(printf '%b' "$escaped")"
    DB_URL_PREFIX="$scheme://$DB_USER@$hostport"
}

# Arma la cadena de conexión, sin contraseña, a la base indicada.
database_url() {
    echo "$DB_URL_PREFIX/$1$DB_URL_QUERY"
}

# Ejecuta una consulta en la base indicada y devuelve el resultado sin encabezados ni
# alineación. La consulta va por la entrada estándar y no como opción de línea de comandos,
# porque psql solo sustituye sus variables (-v nombre=valor, citadas como :'nombre') en lo que
# lee: así los valores nunca se mezclan con el SQL. Uso: query BASE "SQL" [opciones de psql]...
query() {
    local database="$1" sql="$2"
    shift 2
    "${PG_BIN}psql" --no-psqlrc --no-password --quiet --tuples-only --no-align \
        --set ON_ERROR_STOP=1 --dbname "$(database_url "$database")" "$@" <<<"$sql"
}

# Tamaño de un archivo en bytes, igual en Linux y en la Mac.
file_bytes() {
    wc -c <"$1" | tr -d '[:space:]'
}

# Calcula las sumas SHA-256 (sha256sum en Linux, shasum en la Mac).
sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$@"
    else
        shasum -a 256 "$@"
    fi
}

# Fecha (en formato de carpeta de respaldo) de hace N días, igual en Linux y en la Mac.
stamp_days_ago() {
    local seconds=$(($(date -u +%s) - $1 * 86400))
    if date -u -d "@0" >/dev/null 2>&1; then
        date -u -d "@$seconds" +%Y%m%dT%H%M%SZ
    else
        date -u -r "$seconds" +%Y%m%dT%H%M%SZ
    fi
}

# Elige la carpeta de respaldos: KONTO_BACKUP_DIR o, si no está, «backups» junto a
# KONTO_DATA_DIR. Deja la ruta en BACKUP_DIR.
resolve_backup_dir() {
    if [[ -n "${KONTO_BACKUP_DIR:-}" ]]; then
        BACKUP_DIR="$KONTO_BACKUP_DIR"
    elif [[ -n "${KONTO_DATA_DIR:-}" ]]; then
        BACKUP_DIR="$(dirname "$KONTO_DATA_DIR")/backups"
    else
        fail "Indica KONTO_BACKUP_DIR o KONTO_DATA_DIR para saber dónde están los respaldos."
    fi
    [[ "$BACKUP_DIR" == /* ]] || fail "La carpeta de respaldos debe ser una ruta absoluta: $BACKUP_DIR"
    # La ruta va dentro de la marca JSON: sin comillas ni diagonales invertidas.
    [[ "$BACKUP_DIR" != *[\"\\]* ]] || fail "La carpeta de respaldos no puede llevar comillas ni diagonales invertidas."
}

# --- Cifrado con age -----------------------------------------------------------------------

# Deja, de los mensajes de age, la primera línea de error («age: error: …») sin el prefijo; si
# no hay ninguna, la primera línea. age agrega después consejos que no hacen falta aquí.
first_error_line() {
    local line
    line="$(printf '%s\n' "$1" | sed -n 's/^age: error: //p' | head -n 1)"
    [[ -n "$line" ]] || line="$(printf '%s\n' "$1" | head -n 1)"
    printf '%s' "$line"
}

# Comprueba que esté age, que cifra los respaldos y los descifra al restaurar.
find_age() {
    command -v age >/dev/null 2>&1 \
        || fail "No se encontró age, que cifra los respaldos. En Ubuntu: sudo apt install age. En la Mac: brew install age."
}

# Lee las llaves públicas de KONTO_BACKUP_AGE_RECIPIENT (age1…, separadas por comas o
# espacios). Sin ninguna no hay respaldo: no existe un modo sin cifrado. Deja las opciones de
# age en AGE_RECIPIENT_ARGS (un «-r llave» por cada una) y las llaves, separadas por comas, en
# AGE_RECIPIENT_LIST (van al MANIFEST, para saber qué llave privada abre el respaldo).
load_recipients() {
    local raw="${KONTO_BACKUP_AGE_RECIPIENT:-}" key
    local -a keys
    if [[ -z "$(printf '%s' "$raw" | tr -d ', \t\r\n')" ]]; then
        fail "Falta KONTO_BACKUP_AGE_RECIPIENT: los respaldos siempre se cifran con age y no hay llave pública a la cual cifrarlos. Genera el par de llaves en tu computadora (age-keygen -pq=false), guarda la privada en tu gestor de contraseñas y pon solo la pública (age1…) en owner.env. El respaldo no corrió."
    fi
    find_age
    IFS=$', \t\r\n' read -r -a keys <<<"$raw"
    AGE_RECIPIENT_ARGS=()
    AGE_RECIPIENT_LIST=""
    for key in "${keys[@]}"; do
        [[ -n "$key" ]] || continue
        case "$key" in
            AGE-SECRET-KEY-*)
                fail "KONTO_BACKUP_AGE_RECIPIENT tiene una llave PRIVADA (AGE-SECRET-KEY-…). Ahí va solo la pública (age1…): borra la privada de este servidor y guárdala en tu gestor de contraseñas."
                ;;
            age1*) ;;
            *) fail "KONTO_BACKUP_AGE_RECIPIENT tiene algo que no es una llave pública de age («${key:0:12}…»): cada llave empieza con age1." ;;
        esac
        AGE_RECIPIENT_ARGS+=(-r "$key")
        AGE_RECIPIENT_LIST="${AGE_RECIPIENT_LIST:+$AGE_RECIPIENT_LIST,}$key"
    done
    # Cifra una entrada vacía para probar las llaves antes de empezar: un error de copia, o una
    # llave que el age instalado no conoce, se ve aquí con un mensaje claro y no a la mitad.
    local problem
    if ! problem="$(age "${AGE_RECIPIENT_ARGS[@]}" </dev/null 2>&1 >/dev/null)"; then
        problem="$(first_error_line "$problem")"
        if [[ "$AGE_RECIPIENT_LIST" == *age1pq1* ]]; then
            fail "age no aceptó las llaves de KONTO_BACKUP_AGE_RECIPIENT ($problem). Las llaves age1pq1… (post-cuánticas) necesitan age 1.3 o posterior y Ubuntu 24.04 trae la 1.1: genera el par con «age-keygen -pq=false»."
        fi
        fail "age no aceptó las llaves de KONTO_BACKUP_AGE_RECIPIENT ($problem)."
    fi
}

# Cifra la entrada estándar con age para las llaves públicas y la escribe en DESTINO. Mientras
# pasa, una copia va por una tubería con nombre (FIFO: no guarda nada en disco) a la función
# REVISION, que comprueba lo respaldado sin que exista una copia sin cifrar. REVISION lee su
# entrada estándar y escribe en su salida lo que quiera informar, que queda en
# STREAM_REPORT_FILE; lo que no lea se descarta. Falla si falla el cifrado o la revisión.
# Uso: PRODUCTOR | encrypt_stream DESTINO REVISION
encrypt_stream() {
    local destination="$1" inspector="$2"
    local fifo="$PARTIAL_DIR/.stream" status=0 reader
    rm -f "$fifo" "$STREAM_REPORT_FILE"
    # Esta función corre a la derecha de un «||», donde set -e no aplica: cada fallo se revisa a
    # mano. Sin la FIFO, tee crearía un archivo normal y escribiría ahí el respaldo sin cifrar (por
    # ejemplo, en un disco montado por red que no admite FIFO).
    if ! mkfifo -m 600 "$fifo" || [[ ! -p "$fifo" ]]; then
        echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) ERROR: No se pudo crear la tubería con nombre $fifo: la carpeta de respaldos debe estar en un disco que admita FIFO (no CIFS, sshfs ni exFAT). No se escribió nada sin cifrar." >&2
        return 1
    fi
    (
        if "$inspector" >"$STREAM_REPORT_FILE"; then
            result=0
        else
            result=$?
        fi
        # Lo que la revisión no leyó se descarta, para que tee no se quede sin lector.
        cat >/dev/null
        exit "$result"
    ) <"$fifo" &
    reader=$!
    tee "$fifo" | age "${AGE_RECIPIENT_ARGS[@]}" -o "$destination" || status=$?
    if ! wait "$reader"; then
        [[ "$status" -ne 0 ]] || status=1
    fi
    rm -f "$fifo"
    return "$status"
}

# Revisión del volcado: pg_restore lee su índice, así que el archivo se podrá restaurar.
check_dump() {
    "${PG_BIN}pg_restore" --list >/dev/null
}

# Revisión del paquete de archivos subidos: tar lo lee completo e informa cuántos archivos trae,
# sin contar las carpetas.
count_archive_files() {
    tar -tf - | awk '!/\/$/ { count++ } END { print count + 0 }'
}

# --- Candado -------------------------------------------------------------------------------

# Evita dos respaldos a la vez sobre la misma carpeta (por ejemplo, el temporizador y una
# corrida a mano). En Linux usa flock: el sistema suelta el candado solo cuando el proceso
# termina, aunque sea a la fuerza, así que nunca queda uno viejo. Donde no hay flock (la Mac)
# usa una carpeta con el número de proceso y quita la de una corrida que ya no existe.
acquire_lock() {
    if command -v flock >/dev/null 2>&1; then
        # El descriptor 9 queda abierto hasta que el script termina.
        exec 9>>"$BACKUP_DIR/.flock"
        flock --nonblock 9 || fail "Ya corre otro respaldo sobre $BACKUP_DIR."
        return 0
    fi
    local lock="$BACKUP_DIR/.lock"
    if ! mkdir "$lock" 2>/dev/null; then
        local holder
        holder="$(cat "$lock/pid" 2>/dev/null || true)"
        if [[ -n "$holder" ]] && kill -0 "$holder" 2>/dev/null; then
            fail "Ya corre otro respaldo (proceso $holder)."
        fi
        log "Quedó un candado de una corrida anterior que ya terminó; se quita."
        rm -rf "$lock"
        mkdir "$lock" || fail "No se pudo tomar el candado $lock."
    fi
    # Solo ahora el candado es de esta corrida: hasta aquí, cleanup_backup no lo toca.
    LOCK_DIR="$lock"
    echo "$$" >"$LOCK_DIR/pid"
}

# Suelta el candado y borra el respaldo a medias, si lo hay. Corre siempre al salir; si la
# corrida falló, lo dice en una línea clara para el journal.
cleanup_backup() {
    local status=$?
    if [[ "$status" -ne 0 ]]; then
        echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) ERROR: el respaldo no terminó (código $status). Los respaldos anteriores quedan intactos." >&2
    fi
    if [[ -n "${PARTIAL_DIR:-}" && -d "$PARTIAL_DIR" ]]; then
        rm -rf "$PARTIAL_DIR"
    fi
    if [[ -n "${LOCK_DIR:-}" && -d "$LOCK_DIR" ]]; then
        rm -rf "$LOCK_DIR"
    fi
}

# --- backup --------------------------------------------------------------------------------

# Renombra ORIGEN como DESTINO sin entrar en DESTINO si es una carpeta o un enlace a una:
# mv -T en Linux (GNU) y mv -h en la Mac. Sin eso, «mv archivo enlace-a-carpeta» movería el
# archivo dentro de la carpeta a la que apunta el enlace.
rename_over() {
    if mv --version 2>/dev/null | grep -q GNU; then
        mv -f -T "$1" "$2"
    else
        mv -f -h "$1" "$2"
    fi
}

# Escribe la marca del último respaldo correcto en KONTO_DATA_DIR, para el panel. Esa carpeta es
# del usuario del servicio y este script corre como root, así que nada se abre por un nombre
# que ese usuario pueda adivinar o preparar con un enlace simbólico: el archivo temporal lleva un
# nombre al azar y se crea con noclobber (falla si el nombre ya existe), con permisos 0644 desde
# la máscara (sin chmod, que seguiría un enlace). Después se renombra encima de la marca: el
# cambio de nombre reemplaza la entrada sin seguir enlaces y el panel nunca lee una marca a
# medias. Si algo de esto falla, el respaldo ya quedó guardado: solo se avisa.
write_status_marker() {
    local finished="$1" dump="$2" bytes="$3"
    local marker="$KONTO_DATA_DIR/backup-status.json" temporary
    if ! temporary="$(mktemp -u "$KONTO_DATA_DIR/.backup-status.XXXXXXXXXX")"; then
        log "AVISO: no se pudo preparar la marca del respaldo en $KONTO_DATA_DIR; el panel seguirá mostrando el respaldo anterior."
        return 0
    fi
    if ! (
        set -C
        umask 022
        printf '{\n  "finished_at": "%s",\n  "dump": "%s",\n  "dump_bytes": %s,\n  "encryption": "age"\n}\n' \
            "$finished" "$dump" "$bytes" >"$temporary"
    ); then
        log "AVISO: no se pudo escribir la marca del respaldo en $KONTO_DATA_DIR; el panel seguirá mostrando el respaldo anterior."
        return 0
    fi
    if ! rename_over "$temporary" "$marker"; then
        rm -f "$temporary"
        log "AVISO: no se pudo reemplazar $marker; el panel seguirá mostrando el respaldo anterior."
    fi
}

# Borra los respaldos con más días que la retención. Solo toca carpetas cuyo nombre es una
# fecha de respaldo, y nunca la que se acaba de crear.
prune_old_backups() {
    local keep_days="$1" current="$2"
    local cutoff entry name removed=0
    cutoff="$(stamp_days_ago "$keep_days")"
    for entry in "$BACKUP_DIR"/*/; do
        [[ -d "$entry" ]] || continue
        name="$(basename "$entry")"
        [[ "$name" =~ $STAMP_PATTERN ]] || continue
        [[ "$name" == "$current" ]] && continue
        if [[ "$name" < "$cutoff" ]]; then
            rm -rf "${BACKUP_DIR:?}/$name"
            removed=$((removed + 1))
        fi
    done
    log "Respaldos con más de $keep_days días borrados: $removed."
}

# backup: respalda la base y los archivos subidos, verifica lo respaldado y aplica la retención.
command_backup() {
    [[ $# -eq 0 ]] || fail "backup no recibe opciones. Uso: $SCRIPT_NAME [--env-file ARCHIVO]... backup"
    # Lo primero: sin llave pública de age no hay respaldo.
    load_recipients
    find_postgres_tools
    parse_owner_url
    [[ -n "${KONTO_DATA_DIR:-}" ]] || fail "Falta KONTO_DATA_DIR (está en config.env)."
    [[ -d "$KONTO_DATA_DIR" ]] || fail "No existe la carpeta de datos $KONTO_DATA_DIR."
    resolve_backup_dir

    local keep_days="${KONTO_BACKUP_KEEP_DAYS:-$DEFAULT_KEEP_DAYS}"
    [[ "$keep_days" =~ ^[0-9]+$ && "$keep_days" -ge 1 ]] || fail "KONTO_BACKUP_KEEP_DAYS debe ser un número de días, 1 o más."

    mkdir -p "$BACKUP_DIR"
    trap cleanup_backup EXIT
    acquire_lock

    # Restos de corridas que se cortaron a la mitad (apagón, falta de espacio).
    rm -rf "$BACKUP_DIR"/.partial-*

    local stamp started
    stamp="$(date -u +%Y%m%dT%H%M%SZ)"
    started="$(date -u +%s)"
    [[ ! -e "$BACKUP_DIR/$stamp" ]] || fail "Ya existe un respaldo con la fecha $stamp."
    PARTIAL_DIR="$BACKUP_DIR/.partial-$stamp"
    mkdir "$PARTIAL_DIR"
    STREAM_REPORT_FILE="$PARTIAL_DIR/.report"
    log "Respaldo $stamp de la base $DB_NAME en $BACKUP_DIR, cifrado con age."

    # Lo que debe tener el respaldo, para comprobarlo después al restaurar.
    local schema_version tables
    schema_version="$(query "$DB_NAME" "SELECT coalesce(max(version), 0) FROM schema_migrations")"
    tables="$(query "$DB_NAME" "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'")"

    # La base: formato custom (comprimido, se restaura con pg_restore), por la salida estándar
    # directo a age; pg_restore revisa la copia que pasa por la FIFO. Si alguien tiene una tabla
    # bloqueada por más de un minuto (una migración, por ejemplo), falla en lugar de quedarse
    # esperando.
    local dump_name="$DB_NAME-$stamp.dump.age"
    "${PG_BIN}pg_dump" --no-password --format=custom --lock-wait-timeout=60s \
        --dbname "$(database_url "$DB_NAME")" | encrypt_stream "$PARTIAL_DIR/$dump_name" check_dump \
        || fail "No se pudo volcar, revisar o cifrar la base."
    local dump_bytes
    dump_bytes="$(file_bytes "$PARTIAL_DIR/$dump_name")"
    log "Base respaldada y cifrada: $dump_name ($dump_bytes bytes, esquema versión $schema_version, $tables tablas)."

    # Los archivos subidos ya están cifrados con KONTO_DATA_KEY; el paquete se cifra además con
    # age, para que tampoco se vean sus nombres. Cuántos son sí queda en el MANIFEST, que va en
    # claro (restore-test lo compara), junto con los demás metadatos.
    local uploads_files=0 uploads="no"
    if [[ -d "$KONTO_DATA_DIR/uploads" ]]; then
        tar -C "$KONTO_DATA_DIR" -cf - uploads \
            | encrypt_stream "$PARTIAL_DIR/$UPLOADS_FILE" count_archive_files \
            || fail "No se pudieron empaquetar o cifrar los archivos subidos."
        uploads_files="$(cat "$STREAM_REPORT_FILE")"
        uploads="yes"
        log "Archivos subidos respaldados y cifrados: $uploads_files."
    else
        log "No hay carpeta $KONTO_DATA_DIR/uploads: no hay archivos subidos que respaldar."
    fi

    rm -f "$STREAM_REPORT_FILE"
    cat >"$PARTIAL_DIR/MANIFEST" <<EOF
created_at=$(date -u -d "@$started" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -r "$started" +%Y-%m-%dT%H:%M:%SZ)
database=$DB_NAME
schema_version=$schema_version
tables=$tables
encryption=age
recipients=$AGE_RECIPIENT_LIST
dump_file=$dump_name
dump_bytes=$dump_bytes
uploads=$uploads
uploads_file=$UPLOADS_FILE
uploads_files=$uploads_files
pg_dump=$("${PG_BIN}pg_dump" --version)
EOF
    (
        cd "$PARTIAL_DIR"
        if [[ "$uploads" == "yes" ]]; then
            sha256 "$dump_name" "$UPLOADS_FILE" MANIFEST >SHA256SUMS
        else
            sha256 "$dump_name" MANIFEST >SHA256SUMS
        fi
    )

    # Solo ahora el respaldo cuenta como terminado: el cambio de nombre es atómico.
    mv "$PARTIAL_DIR" "$BACKUP_DIR/$stamp"
    PARTIAL_DIR=""
    local finished
    finished="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    write_status_marker "$finished" "$BACKUP_DIR/$stamp/$dump_name" "$dump_bytes"
    log "Respaldo terminado: $BACKUP_DIR/$stamp"

    # La retención va al final: si algo de lo anterior falló, no se llega aquí y los
    # respaldos anteriores quedan intactos.
    prune_old_backups "$keep_days" "$stamp"
}

# --- restore-test --------------------------------------------------------------------------

# Lee un valor del MANIFEST de un respaldo.
manifest_value() {
    sed -n "s/^$2=//p" "$1/MANIFEST" | head -n 1
}

# Borra la carpeta de trabajo y, salvo con --keep, la base temporal de la prueba. Corre siempre
# al salir de restore-test, también si algo falló (y entonces lo dice). El nombre de la base ya pasó por
# IDENTIFIER_PATTERN, así que se puede escribir entre comillas dobles sin riesgo.
cleanup_restore() {
    local status=$?
    if [[ "$status" -ne 0 ]]; then
        echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) ERROR: la prueba de restauración falló (código $status)." >&2
    fi
    if [[ "${DROP_TARGET:-0}" -eq 1 && -n "$CATALOG_DB" ]]; then
        if query "$CATALOG_DB" "DROP DATABASE IF EXISTS \"$TARGET_DB\"" >/dev/null 2>&1; then
            log "Base temporal $TARGET_DB borrada."
        else
            log "AVISO: no se pudo borrar la base temporal $TARGET_DB; bórrala a mano."
        fi
    fi
}

# Elige la base donde se consulta el catálogo (qué bases existen, de quién son) y donde se
# crea y se borra la base temporal: la del entorno o, si no existe o no se puede abrir (una
# restauración de emergencia, sección 12.4 de docs/INSTALACION_VPS.md), postgres o template1.
# Deja el nombre en CATALOG_DB.
choose_catalog_db() {
    local candidate
    for candidate in "$DB_NAME" postgres template1; do
        if query "$candidate" "SELECT 1" >/dev/null 2>&1; then
            CATALOG_DB="$candidate"
            if [[ "$candidate" != "$DB_NAME" ]]; then
                log "No se pudo abrir la base $DB_NAME; el catálogo se consulta en $candidate."
            fi
            return 0
        fi
    done
    # Repite el primer intento sin ocultar el error, para que se vea el motivo.
    query "$DB_NAME" "SELECT 1" >/dev/null || true
    fail "No se pudo conectar como $DB_USER a $DB_NAME, postgres ni template1. Revisa KONTO_OWNER_DATABASE_URL y que PostgreSQL esté en línea."
}

# restore-test: descifra un respaldo con la llave privada, lo restaura en una base temporal y
# comprueba que quedó completo.
command_restore_test() {
    local from="" keep=0 identity=""
    local -a restore_options=()
    TARGET_DB=""
    while [[ $# -gt 0 ]]; do
        case "$1" in
            --identity)
                [[ $# -ge 2 ]] || fail "--identity necesita el archivo con la llave privada de age."
                identity="$2"
                shift 2
                ;;
            --from)
                [[ $# -ge 2 ]] || fail "--from necesita la carpeta de un respaldo."
                from="$2"
                shift 2
                ;;
            --target-db)
                [[ $# -ge 2 ]] || fail "--target-db necesita el nombre de una base."
                TARGET_DB="$2"
                shift 2
                ;;
            --keep)
                keep=1
                shift
                ;;
            --no-owner)
                # Los dueños y permisos (GRANT) nombran los roles del entorno del respaldo. Las
                # políticas de seguridad por fila no nombran roles, así que se restauran igual.
                restore_options=(--no-owner --no-privileges)
                shift
                ;;
            *) fail "Opción desconocida para restore-test: $1" ;;
        esac
    done

    # La llave privada no vive en el servidor: se pide en cada prueba.
    [[ -n "$identity" ]] || fail "restore-test necesita la llave privada de age: --identity ARCHIVO. No vive en el servidor: súbela solo a memoria (/run/user/<tu número>) para la prueba y bórrala al terminar (docs/INSTALACION_VPS.md)."
    [[ -f "$identity" && -r "$identity" ]] || fail "No se puede leer la llave privada $identity."
    find_age
    find_postgres_tools
    parse_owner_url
    resolve_backup_dir

    # El respaldo: el indicado o el más reciente.
    if [[ -z "$from" ]]; then
        local entry
        for entry in "$BACKUP_DIR"/*/; do
            [[ -d "$entry" && "$(basename "$entry")" =~ $STAMP_PATTERN ]] && from="${entry%/}"
        done
        [[ -n "$from" ]] || fail "No hay respaldos en $BACKUP_DIR."
    fi
    [[ -f "$from/MANIFEST" && -f "$from/SHA256SUMS" ]] || fail "$from no parece un respaldo de Konto (falta MANIFEST o SHA256SUMS)."
    [[ "$(manifest_value "$from" encryption)" == "age" ]] \
        || fail "$from no está cifrado: es de una versión anterior de este script. Haz un respaldo nuevo y prueba con ese."

    # La base destino: nunca la del entorno.
    [[ -n "$TARGET_DB" ]] || TARGET_DB="${DB_NAME}_restore_test"
    [[ "$TARGET_DB" =~ $IDENTIFIER_PATTERN ]] || fail "Nombre de base temporal no válido: «$TARGET_DB». Usa minúsculas, números y guion bajo."
    [[ "$TARGET_DB" != "$DB_NAME" ]] || fail "La base temporal no puede ser la base del entorno ($DB_NAME)."
    case "$TARGET_DB" in
        postgres | template0 | template1) fail "La base temporal no puede ser $TARGET_DB, que es del propio PostgreSQL." ;;
    esac

    trap cleanup_restore EXIT
    log "Prueba de restauración de $from en la base temporal $TARGET_DB"
    choose_catalog_db

    # 1. Los archivos están completos y sin cambios.
    (cd "$from" && sha256 -c SHA256SUMS >/dev/null) || fail "Las sumas SHA-256 de $from no coinciden: el respaldo está dañado."
    log "Sumas SHA-256 correctas."

    local dump_file schema_version tables uploads uploads_file uploads_files
    dump_file="$(manifest_value "$from" dump_file)"
    schema_version="$(manifest_value "$from" schema_version)"
    tables="$(manifest_value "$from" tables)"
    uploads="$(manifest_value "$from" uploads)"
    uploads_file="$(manifest_value "$from" uploads_file)"
    uploads_files="$(manifest_value "$from" uploads_files)"
    [[ -f "$from/$dump_file" ]] || fail "Falta el archivo de la base: $from/$dump_file"

    # La llave abre el respaldo: age descifra la base completa (sin escribirla) y comprueba que
    # no cambió. Se hace antes de crear la base temporal, para fallar pronto con la llave
    # equivocada.
    local problem
    if ! problem="$(age -d -i "$identity" -o /dev/null "$from/$dump_file" 2>&1)"; then
        problem="$(first_error_line "$problem")"
        fail "La llave $identity no abre $from/$dump_file ($problem). Usa la llave privada de alguna de las llaves públicas del MANIFEST."
    fi
    log "La llave privada descifra el respaldo."

    # 2. La base temporal: si no existe, se crea (el rol dueño necesita permiso CREATEDB; si no
    #    lo tiene, como en el VPS, se indica cómo crearla). Si existe, debe estar vacía.
    local exists
    exists="$(query "$CATALOG_DB" "SELECT count(*) FROM pg_database WHERE datname = :'target'" -v target="$TARGET_DB")"
    if [[ "$exists" == "0" ]]; then
        local can_create
        can_create="$(query "$CATALOG_DB" "SELECT rolcreatedb FROM pg_roles WHERE rolname = current_user")"
        if [[ "$can_create" != "t" ]]; then
            fail "No existe la base $TARGET_DB y el rol $DB_USER no puede crear bases. Créala vacía con:
    sudo -u postgres createdb --template=template0 --encoding=UTF8 --owner=$DB_USER $TARGET_DB
y vuelve a correr la prueba. Este script la borra al terminar."
        fi
        query "$CATALOG_DB" "CREATE DATABASE \"$TARGET_DB\" ENCODING 'UTF8' TEMPLATE template0" >/dev/null
        log "Base temporal $TARGET_DB creada."
    else
        # Solo una base del propio rol dueño, y vacía: así nunca se toca la base de otro
        # proyecto del mismo clúster.
        local owner objects
        owner="$(query "$CATALOG_DB" "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = :'target'" -v target="$TARGET_DB")"
        [[ "$owner" == "$DB_USER" ]] || fail "La base $TARGET_DB es de $owner, no de $DB_USER: no se usa para la prueba."
        objects="$(query "$TARGET_DB" "SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public'")"
        [[ "$objects" == "0" ]] || fail "La base $TARGET_DB ya tiene tablas: la prueba solo restaura en una base vacía."
    fi
    [[ "$keep" -eq 1 ]] || DROP_TARGET=1

    # 3. Descifra por una tubería (nada sin cifrar toca el disco) y restaura en una sola
    #    transacción: o queda completa o no queda nada.
    age -d -i "$identity" "$from/$dump_file" \
        | "${PG_BIN}pg_restore" --no-password --exit-on-error --single-transaction \
            ${restore_options[@]+"${restore_options[@]}"} --dbname "$(database_url "$TARGET_DB")" \
        || fail "No se pudo descifrar o restaurar $from/$dump_file en $TARGET_DB."
    log "Base restaurada en $TARGET_DB."

    # 4. La base restaurada tiene la versión de esquema y las tablas que tenía la original.
    local restored_version restored_tables
    restored_version="$(query "$TARGET_DB" "SELECT coalesce(max(version), 0) FROM schema_migrations")"
    restored_tables="$(query "$TARGET_DB" "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'")"
    [[ "$restored_version" == "$schema_version" ]] || fail "Versión de esquema restaurada $restored_version; se esperaba $schema_version."
    [[ "$restored_tables" == "$tables" ]] || fail "Tablas restauradas: $restored_tables; se esperaban $tables."
    log "Esquema versión $restored_version y $restored_tables tablas, como en el original."

    # Filas por tabla, para revisarlas a ojo contra la base del entorno.
    log "Filas por tabla en la base restaurada:"
    query "$TARGET_DB" "
        SELECT
            table_name,
            (xpath('/row/n/text()', query_to_xml(
                format('SELECT count(*) AS n FROM public.%I', table_name), false, true, ''
            )))[1]::text AS row_count
        FROM information_schema.tables
        WHERE table_schema = 'public'
          AND table_type = 'BASE TABLE'
        ORDER BY table_name" --field-separator ' ' | sed 's/^/    /'

    # 5. Los archivos subidos se pueden descifrar y leer completos, y están todos. Se leen por
    #    una tubería, sin extraerlos: age comprueba que ningún pedazo cambió y tar recorre el
    #    paquete entero.
    if [[ "$uploads" == "yes" ]]; then
        local extracted
        extracted="$(age -d -i "$identity" "$from/$uploads_file" | count_archive_files)" \
            || fail "No se pudo descifrar o leer $from/$uploads_file."
        [[ "$extracted" == "$uploads_files" ]] || fail "El paquete de archivos subidos tiene $extracted; se esperaban $uploads_files."
        log "Archivos subidos descifrados y leídos: $extracted, como en el original."
    else
        log "El respaldo no tiene archivos subidos."
    fi

    log "Prueba de restauración correcta."
    if [[ "$keep" -eq 1 ]]; then
        log "La base $TARGET_DB se conserva (--keep). Bórrala al terminar de revisarla."
    fi
}

# --- Entrada -------------------------------------------------------------------------------

# Opciones generales (--env-file), luego la orden y sus opciones.
main() {
    local -a env_files=()
    while [[ $# -gt 0 ]]; do
        case "$1" in
            --env-file)
                [[ $# -ge 2 ]] || fail "--env-file necesita la ruta de un archivo."
                env_files+=("$2")
                shift 2
                ;;
            --env-file=*)
                env_files+=("${1#--env-file=}")
                shift
                ;;
            *) break ;;
        esac
    done
    # Igual que el binario: entre archivos gana el último que define la variable, y el
    # entorno real gana a todos. Por eso se leen del último al primero.
    local index
    for ((index = ${#env_files[@]} - 1; index >= 0; index--)); do
        load_env_file "${env_files[$index]}"
    done

    local command="${1:-}"
    [[ $# -gt 0 ]] && shift
    case "$command" in
        backup) command_backup "$@" ;;
        restore-test) command_restore_test "$@" ;;
        help | -h | --help) usage ;;
        "") usage >&2; exit 2 ;;
        *) fail "Orden desconocida: $command. Usa backup, restore-test o help." ;;
    esac
}

main "$@"
