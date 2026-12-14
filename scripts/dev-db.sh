#!/usr/bin/env bash
#
# Base local de PostgreSQL 18 para desarrollar y probar Konto en la Mac.
#
# Crea un clúster PROPIO en ./.local/pgdata, que escucha solo en 127.0.0.1, puerto 55720.
# No usa ni toca ningún otro clúster de la máquina (AD-EL POS, ADEL POS Cloud, Homebrew):
# todas las órdenes van contra la carpeta ./.local/pgdata de este repositorio (D-001).
#
# No necesita sudo. Usa el PostgreSQL 18 de Homebrew (postgresql@18).
#
# Uso:
#   scripts/dev-db.sh start            crea el clúster si no existe y lo arranca
#   scripts/dev-db.sh stop             lo detiene (los datos se conservan)
#   scripts/dev-db.sh status           dice si está corriendo
#   scripts/dev-db.sh psql [owner|app] abre psql en konto_dev (por omisión, como dueño)
#   scripts/dev-db.sh reset --yes      borra y vuelve a crear, vacía, la base konto_dev
#   scripts/dev-db.sh destroy --yes    detiene el clúster y BORRA la base local completa
#
# Al crear el clúster deja en ./.local/ tres archivos con contraseñas y llaves al azar:
#   dev-db.env   contraseña del superusuario del clúster local
#   config.env   configuración de Konto para desarrollo (conexión del rol de la aplicación)
#   owner.env    conexión del rol dueño (migraciones y administración)
# Ninguno entra al repositorio (.local/ está en .gitignore).
#
# La base de desarrollo es konto_dev, con los roles konto_owner_dev (dueño) y konto_app_dev
# (aplicación). Las pruebas de integración crean y borran sus propias bases temporales
# (konto_t_*) en este mismo clúster, con el rol dueño.

set -euo pipefail

# --- Dónde vive todo -----------------------------------------------------------------------

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOCAL_DIR="$REPO_DIR/.local"
PGDATA_DIR="$LOCAL_DIR/pgdata"
DB_ENV_FILE="$LOCAL_DIR/dev-db.env"
CONFIG_ENV_FILE="$LOCAL_DIR/config.env"
OWNER_ENV_FILE="$LOCAL_DIR/owner.env"
LOG_FILE="$LOCAL_DIR/postgres.log"
MAIL_DIR="$LOCAL_DIR/mail"
DATA_DIR="$LOCAL_DIR/data"

PG_HOST="127.0.0.1"
PG_PORT="55720"
PG_SUPERUSER="postgres"
OWNER_ROLE="konto_owner_dev"
APP_ROLE="konto_app_dev"
DATABASE="konto_dev"

# --- Funciones -----------------------------------------------------------------------------

# Escribe un mensaje de error y termina.
fail() {
    echo "ERROR: $*" >&2
    exit 1
}

# Busca la carpeta bin de PostgreSQL 18 y la deja en PG_BIN. No instala nada: si falta,
# explica cómo instalarlo y termina.
find_postgres() {
    if [[ -n "${KONTO_PG_BIN:-}" ]]; then
        PG_BIN="$KONTO_PG_BIN"
    elif command -v brew >/dev/null 2>&1 && [[ -x "$(brew --prefix postgresql@18 2>/dev/null)/bin/initdb" ]]; then
        PG_BIN="$(brew --prefix postgresql@18)/bin"
    elif command -v pg_config >/dev/null 2>&1; then
        PG_BIN="$(pg_config --bindir)"
    else
        fail "No se encontró PostgreSQL 18. Instálalo (brew install postgresql@18) o indica su carpeta bin en KONTO_PG_BIN."
    fi

    [[ -x "$PG_BIN/initdb" && -x "$PG_BIN/pg_ctl" && -x "$PG_BIN/psql" && -x "$PG_BIN/postgres" ]] \
        || fail "En $PG_BIN no están initdb, pg_ctl, psql y postgres."

    local version
    version="$("$PG_BIN/postgres" --version | sed -E 's/[^0-9]*([0-9]+).*/\1/')"
    [[ "$version" == "18" ]] || fail "Se necesita PostgreSQL 18 y en $PG_BIN hay la versión $version."
}

# Dice si el clúster de este repositorio está corriendo.
is_running() {
    [[ -f "$PGDATA_DIR/PG_VERSION" ]] && "$PG_BIN/pg_ctl" -D "$PGDATA_DIR" status >/dev/null 2>&1
}

# Genera una contraseña al azar, solo con letras y números (sirve dentro de una URL).
random_password() {
    openssl rand -hex 24
}

# Lee un valor de un archivo .env generado por este script.
env_value() {
    local file="$1" name="$2"
    [[ -f "$file" ]] || fail "No existe $file. Corre primero: scripts/dev-db.sh start"
    sed -n "s/^$name=//p" "$file" | head -n 1
}

# Ejecuta SQL como superusuario del clúster local. La contraseña viaja por PGPASSWORD, que
# solo ve este proceso.
super_sql() {
    local database="$1"
    shift
    PGPASSWORD="$SUPER_PASSWORD" "$PG_BIN/psql" --no-psqlrc --quiet --set ON_ERROR_STOP=1 \
        --host "$PG_HOST" --port "$PG_PORT" --username "$PG_SUPERUSER" --dbname "$database" "$@"
}

# Crea la base de desarrollo, vacía, con el rol dueño como propietario.
create_database() {
    super_sql postgres \
        --command "CREATE DATABASE $DATABASE OWNER $OWNER_ROLE ENCODING 'UTF8' TEMPLATE template0"
    # Nadie más que el dueño crea objetos en el esquema public (sección 3.4).
    super_sql "$DATABASE" --command "REVOKE CREATE ON SCHEMA public FROM PUBLIC"
}

# Crea el clúster: initdb, configuración, roles, base y archivos .env. Solo corre la primera vez.
create_cluster() {
    echo "Creando el clúster local en $PGDATA_DIR ..."
    mkdir -p "$LOCAL_DIR"
    chmod 700 "$LOCAL_DIR"

    SUPER_PASSWORD="$(random_password)"
    local owner_password app_password password_file
    owner_password="$(random_password)"
    app_password="$(random_password)"

    # initdb lee la contraseña del superusuario de un archivo, que se borra enseguida.
    password_file="$(mktemp "$LOCAL_DIR/pw.XXXXXX")"
    chmod 600 "$password_file"
    printf '%s\n' "$SUPER_PASSWORD" >"$password_file"
    "$PG_BIN/initdb" --pgdata "$PGDATA_DIR" --username "$PG_SUPERUSER" --pwfile "$password_file" \
        --auth scram-sha-256 --encoding UTF8 --locale C >/dev/null
    rm -f "$password_file"

    # Solo escucha en la propia máquina, en su puerto, y sin sockets de Unix: toda conexión
    # entra por 127.0.0.1 con contraseña.
    cat >>"$PGDATA_DIR/postgresql.conf" <<EOF

# --- Konto: clúster local de desarrollo (scripts/dev-db.sh) ---
listen_addresses = '$PG_HOST'
port = $PG_PORT
unix_socket_directories = ''
password_encryption = 'scram-sha-256'
timezone = 'UTC'
log_timezone = 'UTC'
EOF
    cat >"$PGDATA_DIR/pg_hba.conf" <<EOF
# Konto: clúster local de desarrollo. Solo la propia máquina, con contraseña.
host    all    all    127.0.0.1/32    scram-sha-256
EOF

    "$PG_BIN/pg_ctl" -D "$PGDATA_DIR" -l "$LOG_FILE" -w start >/dev/null

    # Los dos roles: el dueño (migraciones y administración) y el de la aplicación, que no es
    # dueño de nada. El dueño puede crear bases: las pruebas crean las suyas, temporales.
    super_sql postgres --set owner_password="$owner_password" --set app_password="$app_password" <<EOF
CREATE ROLE $OWNER_ROLE LOGIN CREATEDB PASSWORD :'owner_password';
CREATE ROLE $APP_ROLE LOGIN PASSWORD :'app_password';
EOF
    create_database

    write_env_files "$owner_password" "$app_password"
    echo "Clúster creado. Configuración de desarrollo en $CONFIG_ENV_FILE y $OWNER_ENV_FILE"
}

# Escribe los tres archivos .env de desarrollo. Solo los lee el usuario (permisos 0600).
write_env_files() {
    local owner_password="$1" app_password="$2" data_key
    # La llave maestra de cifrado: 32 bytes al azar, en base64 (sección 5.6).
    data_key="$(openssl rand -base64 32)"

    # Si había una configuración anterior (de un clúster que ya no existe), se conserva una
    # copia por si el propietario le había hecho cambios a mano.
    if [[ -f "$CONFIG_ENV_FILE" ]]; then
        mv "$CONFIG_ENV_FILE" "$CONFIG_ENV_FILE.anterior"
        echo "Había un config.env anterior: quedó como $CONFIG_ENV_FILE.anterior"
    fi

    umask 077
    cat >"$DB_ENV_FILE" <<EOF
# Generado por scripts/dev-db.sh. Contraseña del superusuario del clúster local de desarrollo.
# No entra al repositorio.
KONTO_LOCAL_SUPERUSER_PASSWORD=$SUPER_PASSWORD
EOF
    cat >"$CONFIG_ENV_FILE" <<EOF
# Generado por scripts/dev-db.sh. Configuración de Konto para desarrollo en esta Mac.
# No entra al repositorio. Cada variable está documentada en deploy/config.env.example.
KONTO_ENV=dev
KONTO_PUBLIC_URL=http://localhost:8720
KONTO_LISTEN=127.0.0.1:8720
KONTO_DATABASE_URL=postgres://$APP_ROLE:$app_password@$PG_HOST:$PG_PORT/$DATABASE
KONTO_DATA_DIR=$DATA_DIR
KONTO_DATA_KEY=$data_key
# En desarrollo los correos no se envían: se escriben en esta carpeta.
KONTO_MAIL_DIR=$MAIL_DIR
EOF
    cat >"$OWNER_ENV_FILE" <<EOF
# Generado por scripts/dev-db.sh. Conexión del rol dueño de la base local de desarrollo:
# la usan «konto migrate», «konto admin» y «konto maintenance». No entra al repositorio.
KONTO_OWNER_DATABASE_URL=postgres://$OWNER_ROLE:$owner_password@$PG_HOST:$PG_PORT/$DATABASE
EOF
    chmod 600 "$DB_ENV_FILE" "$CONFIG_ENV_FILE" "$OWNER_ENV_FILE"
}

# --- Órdenes -------------------------------------------------------------------------------

# start: arranca el clúster local. La primera vez lo crea, con sus roles, su base y sus .env.
command_start() {
    find_postgres
    if [[ ! -f "$PGDATA_DIR/PG_VERSION" ]]; then
        create_cluster
    elif is_running; then
        echo "La base local ya está corriendo en $PG_HOST:$PG_PORT."
        return
    else
        "$PG_BIN/pg_ctl" -D "$PGDATA_DIR" -l "$LOG_FILE" -w start >/dev/null
    fi
    echo "Base local corriendo en $PG_HOST:$PG_PORT (datos en $PGDATA_DIR)."
}

# stop: detiene el clúster local. Los datos se conservan.
command_stop() {
    find_postgres
    if is_running; then
        "$PG_BIN/pg_ctl" -D "$PGDATA_DIR" -m fast -w stop >/dev/null
        echo "Base local detenida."
    else
        echo "La base local no está corriendo."
    fi
}

# status: dice si el clúster local está corriendo. Sale con 3 si no lo está.
command_status() {
    find_postgres
    if is_running; then
        echo "La base local está corriendo en $PG_HOST:$PG_PORT."
    else
        echo "La base local no está corriendo."
        exit 3
    fi
}

# psql: abre una consola de PostgreSQL en konto_dev, como dueño (por omisión) o como aplicación.
command_psql() {
    find_postgres
    local url
    case "${1:-owner}" in
        owner) url="$(env_value "$OWNER_ENV_FILE" KONTO_OWNER_DATABASE_URL)" ;;
        app) url="$(env_value "$CONFIG_ENV_FILE" KONTO_DATABASE_URL)" ;;
        *) fail "Rol desconocido: $1. Usa owner o app." ;;
    esac
    [[ -n "$url" ]] || fail "No se encontró la cadena de conexión en .local/. Corre: scripts/dev-db.sh start"
    exec "$PG_BIN/psql" "$url"
}

# reset: borra y vuelve a crear la base konto_dev, vacía. Conserva el clúster, los roles y
# las contraseñas. Sirve para probar el flujo «desde cero».
command_reset() {
    [[ "${1:-}" == "--yes" ]] || fail "Esto borra todos los datos de $DATABASE. Para confirmar: scripts/dev-db.sh reset --yes"
    find_postgres
    is_running || fail "La base local no está corriendo. Corre primero: scripts/dev-db.sh start"
    SUPER_PASSWORD="$(env_value "$DB_ENV_FILE" KONTO_LOCAL_SUPERUSER_PASSWORD)"
    [[ -n "$SUPER_PASSWORD" ]] || fail "En $DB_ENV_FILE falta KONTO_LOCAL_SUPERUSER_PASSWORD."
    # WITH (FORCE) cierra las conexiones abiertas (por ejemplo, una API que sigue corriendo).
    super_sql postgres \
        --command "SET client_min_messages = warning" \
        --command "DROP DATABASE IF EXISTS $DATABASE WITH (FORCE)"
    create_database
    echo "Base $DATABASE creada de nuevo, vacía. Falta aplicar las migraciones: bin/konto migrate"
}

# destroy: borra la base local completa y lo que este script generó. Pide confirmación con --yes.
command_destroy() {
    [[ "${1:-}" == "--yes" ]] || fail "Esto borra $PGDATA_DIR y la configuración local. Para confirmar: scripts/dev-db.sh destroy --yes"
    find_postgres
    if is_running; then
        "$PG_BIN/pg_ctl" -D "$PGDATA_DIR" -m fast -w stop >/dev/null
    fi
    # Solo se borran las rutas de este repositorio que el script generó, nunca otras.
    [[ "$PGDATA_DIR" == "$REPO_DIR/.local/pgdata" ]] || fail "Ruta inesperada: $PGDATA_DIR"
    [[ "$MAIL_DIR" == "$REPO_DIR/.local/mail" && "$DATA_DIR" == "$REPO_DIR/.local/data" ]] || fail "Rutas inesperadas en .local/"
    rm -rf "$PGDATA_DIR" "$MAIL_DIR" "$DATA_DIR"
    rm -f "$DB_ENV_FILE" "$CONFIG_ENV_FILE" "$CONFIG_ENV_FILE.anterior" "$OWNER_ENV_FILE" "$LOG_FILE"
    echo "Base local borrada."
}

case "${1:-}" in
    start) command_start ;;
    stop) command_stop ;;
    status) command_status ;;
    psql) command_psql "${2:-owner}" ;;
    reset) command_reset "${2:-}" ;;
    destroy) command_destroy "${2:-}" ;;
    *)
        sed -n '2,27p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
        exit 2
        ;;
esac
