# Instalación de Konto en el VPS — pruebas y producción (Ubuntu 24.04)

Guía completa para instalar Konto en el mismo VPS de ADEL POS Cloud, en dos entornos que no comparten nada:

- **Pruebas:** `https://konto-test.sicrat.com`, para probar versiones nuevas y crear los perfiles de tus bancos.
- **Producción:** `https://konto.sicrat.com`, con tus datos reales.

Lo corre el propietario. Claude Code escribió la guía y los archivos de `deploy/`, pero no entra al VPS. Cada paso
trae los comandos para copiar y una **Comprobación**: no pases al siguiente si la comprobación no sale como dice
(ve a [12. Si algo falla](#12-si-algo-falla)).

Sustituye a la guía anterior de solo pruebas (`docs/DEPLOY_TEST_UBUNTU_24_04.md`).

## Contenido

**Parte A — Instalación, en este orden**

1. [Preparación común del VPS](#1-preparación-común-del-vps)
2. [Instalar pruebas](#2-instalar-pruebas)
3. [Instalar producción](#3-instalar-producción)
4. [Comprobar que ADEL POS Cloud sigue igual](#4-comprobar-que-adel-pos-cloud-sigue-igual)
5. [Superadministradores y comprobaciones de funcionamiento](#5-superadministradores-y-comprobaciones-de-funcionamiento)
6. [Primer respaldo y prueba de restauración](#6-primer-respaldo-y-prueba-de-restauración)
7. [Instalar la app en iPhone y Android](#7-instalar-la-app-en-iphone-y-android)

**Parte B — Consulta, para después**

8. [Configurar el correo](#8-configurar-el-correo)
9. [Descargar respaldos a la Mac](#9-descargar-respaldos-a-la-mac)
10. [Actualizar a una versión nueva](#10-actualizar-a-una-versión-nueva)
11. [Crear los perfiles de tus bancos](#11-crear-los-perfiles-de-tus-bancos)
12. [Si algo falla](#12-si-algo-falla)

## Cómo leer esta guía

- Los bloques que dicen **«En la Mac»** se corren en la terminal de la Mac, desde la carpeta del repositorio; los
  que dicen **«En el VPS»**, en una sesión SSH. Cambia `USUARIO@IP_DEL_VPS` por tu usuario y la IP del VPS.
- Pruebas y producción se instalan con los mismos pasos y archivos distintos. La sección 2 explica cada paso; la 3
  repite los comandos con los valores de producción y solo explica lo que cambia.
- Algunos pasos guardan contraseñas en variables de la terminal que se pierden al cerrarla. **Haz 2.2 a 2.5 en la
  misma sesión SSH** (y 3.2 a 3.5 en otra sesión, o en la misma).
- Nada de esta guía toca las bases, servicios, sitios ni certificados de ADEL POS Cloud. El paso 1.3 toma una foto
  de cómo están y el paso 4 comprueba que siguen igual.

**Cómo queda instalado:**

| Qué | Pruebas | Producción |
| --- | --- | --- |
| Dominio | `konto-test.sicrat.com` | `konto.sicrat.com` |
| API (solo la propia máquina) | `127.0.0.1:8720` | `127.0.0.1:8721` |
| Usuario de sistema | `konto-test` | `konto-prod` |
| Carpeta | `/srv/konto/test/` | `/srv/konto/prod/` |
| Base de datos | `konto_test` | `konto_prod` |
| Roles (dueño y aplicación) | `konto_owner_test`, `konto_app_test` | `konto_owner_prod`, `konto_app_prod` |
| Envoltura de la consola | `/usr/local/bin/konto-test` | `/usr/local/bin/konto-prod` |
| Servicios | `konto-test-api`, `konto-test-worker` | `konto-prod-api`, `konto-prod-worker` |
| Mantenimiento y respaldo (hora de Monterrey) | 03:30 y 04:15 | 02:30 y 03:15 |
| Sitio de Nginx | `/etc/nginx/sites-available/konto-test.sicrat.com` | `/etc/nginx/sites-available/konto.sicrat.com` |
| Llave de cifrado (`KONTO_DATA_KEY`) | una propia | otra, distinta |
| Llave pública de los respaldos (`age`) | la misma para los dos | la misma para los dos |

Dentro de la carpeta de cada entorno:

| Carpeta | Qué guarda | Dueño y permisos |
| --- | --- | --- |
| `bin/` | el binario `konto` y el script de respaldo | root, 0755 |
| `shared/` | `config.env` y `owner.env` | root, 0700 la carpeta y 0600 los archivos |
| `data/` | archivos subidos (cifrados) y la marca del último respaldo | el usuario del entorno, 0700 |
| `backups/` | respaldos cifrados con `age` | root, 0700 |

La API y el worker corren como el usuario del entorno y leen solo `config.env`. El mantenimiento y el respaldo
corren como root con casi ninguna capacidad y son los únicos que leen `owner.env` (la conexión del rol dueño de la
base): así el usuario de la API nunca la tiene a la mano (D-053).

---

# Parte A — Instalación

## 1. Preparación común del VPS

### 1.1 Antes de empezar

**Necesitas:**

- Acceso por SSH al VPS con un usuario que pueda usar `sudo`.
- La Mac con el repositorio de Konto en el commit de la etapa 9 (versión 1.0.0), Go, Node.js, el PostgreSQL 18 de
  Homebrew, Poppler (`brew install poppler`) y `age` (`brew install age`).
- Acceso al panel del DNS de `sicrat.com`.
- Un **gestor de contraseñas** (o un lugar seguro **fuera del VPS**) para tres secretos: la llave privada de los
  respaldos y la `KONTO_DATA_KEY` de cada entorno.
- Los dominios de ADEL POS Cloud a la mano, para comprobar que siguen respondiendo igual.
- Unos 3 GB libres en el disco del VPS (el cálculo está en 6.6).

### 1.2 DNS

En el panel del DNS de `sicrat.com`, crea dos registros **A** que apunten a la IP pública del VPS (la misma de ADEL
POS Cloud): `konto-test` y `konto`. Si el VPS tiene IPv6 y ADEL POS Cloud usa registros **AAAA**, crea también uno
para cada nombre.

**Comprobación** (En la Mac; puede tardar unos minutos en propagarse):

```bash
dig +short konto-test.sicrat.com
dig +short konto.sicrat.com
```

Los dos responden la IP del VPS.

### 1.3 Foto de ADEL POS Cloud antes de instalar

Antes de tocar nada, guarda cómo están los sitios, servicios, bases y puertos del VPS. En el paso 4 se compara.
En el VPS:

```bash
mkdir -p -m 700 ~/konto-instalacion
cd ~/konto-instalacion
sudo nginx -T 2>/dev/null | grep -E '^\s*(server_name|listen|ssl_certificate)\s' | sort -u > nginx-antes.txt
ls /etc/nginx/sites-enabled/ > sitios-antes.txt
systemctl list-units --type=service --state=running --no-legend --plain | awk '{print $1}' | sort > servicios-antes.txt
systemctl list-timers --all --no-legend --plain | awk '{print $(NF-1)}' | sort > temporizadores-antes.txt
sudo ss -ltnH | awk '{print $4}' | sort -u > puertos-antes.txt
pg_lsclusters > clusteres-antes.txt
sudo -u postgres psql -Atc "SELECT datname FROM pg_database ORDER BY 1" > bases-antes.txt
sudo -u postgres psql -Atc "SELECT rolname FROM pg_roles ORDER BY 1" > roles-antes.txt
wc -l *.txt
```

Si `psql` dice que no encuentra el servidor, agrega `--port` con el puerto del clúster 18 que muestra
`pg_lsclusters` (por ejemplo `sudo -u postgres psql --port 5432 -Atc …`).

Y en la Mac, la respuesta de cada dominio de ADEL POS Cloud (cambia `DOMINIO_ADEL` por cada uno) y la del
**sitio por omisión** de Nginx, el que contesta cuando se entra por la IP o con un dominio que nadie declara:

```bash
curl -sI https://DOMINIO_ADEL/ | head -1
curl -skI https://IP_DEL_VPS/ | head -1
curl -sI http://IP_DEL_VPS/ | head -1
echo | openssl s_client -connect IP_DEL_VPS:443 2>/dev/null | openssl x509 -noout -subject
```

**Comprobación:** `wc -l` muestra los ocho archivos con líneas (ninguno en 0) y cada dominio de ADEL POS Cloud
responde su código de siempre (por ejemplo `HTTP/2 200` o un `302` a su inicio de sesión). Anota esos códigos y lo
que responde la IP: los dos códigos y el certificado (`subject=…`). Si alguno no responde nada, anótalo así.

### 1.4 Programas del sistema

En el VPS:

```bash
sudo apt update
sudo apt install poppler-utils tesseract-ocr tesseract-ocr-spa age
```

`poppler-utils` trae `pdftotext` y `pdftoppm`; `tesseract-ocr` y `tesseract-ocr-spa` leen estados de cuenta
escaneados. Los usan el worker (las importaciones) y la API (el probador de perfiles, que lee el PDF en su `/tmp`
privado y no lo guarda). `age` cifra los respaldos: sin él, el respaldo no corre. PostgreSQL 18, Nginx y Certbot
ya los instaló ADEL POS Cloud. Revisa todo:

```bash
pdftotext -v 2>&1 | head -1
tesseract --list-langs 2>&1 | grep -x spa
age --version
flock --version
mv --version | head -1
pg_lsclusters
ls /usr/lib/postgresql/18/bin/pg_dump
nginx -v
sudo certbot plugins 2>/dev/null | grep -i nginx
df -h /srv
```

**Comprobación:**

- `pdftotext` dice su versión y `tesseract` lista `spa`.
- `age` dice su versión (Ubuntu 24.04 trae la 1.1.1).
- `flock` dice su versión (es de `util-linux`) y `mv` dice `mv (GNU coreutils) …`: el respaldo usa los dos.
- `pg_lsclusters` muestra un clúster `18` en línea (`online`). **Anota su puerto** (columna `Port`, casi siempre
  5432): en esta guía se llama `PG_PORT`.
- Existe `pg_dump` de la versión 18; Nginx dice su versión y Certbot lista el complemento `nginx` (si falta:
  `sudo apt install certbot python3-certbot-nginx`).
- `df` muestra al menos 3 GB disponibles (columna `Avail`) en el disco de `/srv`.

Los roles de Konto entran a PostgreSQL con contraseña por `127.0.0.1`. Revisa que el clúster lo permita (con
`--port` si en 1.3 lo necesitaste):

```bash
sudo -u postgres psql -Atc "SELECT line_number, type, database, user_name, address, auth_method FROM pg_hba_file_rules ORDER BY line_number"
```

**Comprobación:** hay una línea `…|host|{all}|{all}|127.0.0.1|scram-sha-256` (o `md5` al final), y ninguna antes de
ella con `host` y `127.0.0.1` que diga `reject` o que limite `database` o `user_name` a otros nombres. Es lo que
trae Ubuntu. Si no está así, **detente**: cambiarlo toca la configuración de PostgreSQL de ADEL POS Cloud.

### 1.5 Usuarios de sistema y carpetas

Un usuario y una carpeta por entorno. En el VPS:

```bash
sudo useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin konto-test
sudo useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin konto-prod
sudo install -d -o root -g root -m 0755 /srv/konto
for e in test prod; do
    sudo install -d -o root -g root -m 0755 /srv/konto/$e /srv/konto/$e/bin
    sudo install -d -o root -g root -m 0700 /srv/konto/$e/shared /srv/konto/$e/backups
    sudo install -d -o konto-$e -g konto-$e -m 0700 /srv/konto/$e/data
done
```

**Comprobación:**

```bash
id konto-test; id konto-prod
sudo ls -la /srv/konto/test /srv/konto/prod
```

`id` muestra cada usuario con su grupo del mismo nombre. En cada carpeta: `bin` (root, `drwxr-xr-x`), `shared` y
`backups` (root, `drwx------`) y `data` (`konto-test` o `konto-prod`, `drwx------`).

### 1.6 Llave de los respaldos (en la Mac)

Los respaldos se cifran con `age` para una llave **pública** que vive en el servidor; solo la llave **privada** los
abre, y esa **nunca se guarda en el servidor ni en el disco de la Mac**: vive en tu gestor de contraseñas. Los dos
entornos usan el mismo par. Para que la llave privada no toque el disco de la Mac, se genera en un disco en
memoria que desaparece al expulsarlo.

En la Mac (en otra terminal; la sesión SSH puede seguir abierta):

```bash
DISCO="$(hdiutil attach -nomount ram://8192 | awk '{print $1}')"
diskutil erasevolume HFS+ KontoLlave "$DISCO" >/dev/null
chmod 700 /Volumes/KontoLlave
age-keygen -pq=false -o /Volumes/KontoLlave/konto-respaldo.key
cat /Volumes/KontoLlave/konto-respaldo.key
```

`-pq=false` pide una llave clásica (X25519): el `age` 1.1 de Ubuntu 24.04 no entiende las llaves post-cuánticas
(`age1pq1…`) que `age` 1.3 o posterior genera por omisión. Si tu `age-keygen` no conoce `-pq`, es una versión
anterior: córrelo sin esa opción.

El archivo tiene tres líneas: la fecha, `# public key: age1…` y la llave privada `AGE-SECRET-KEY-1…`. Copia **las
tres líneas** a tu gestor de contraseñas con el nombre «Konto — llave privada de respaldos (age)». Anota aparte la
**llave pública** (`age1…`, lo que sigue a `# public key: `): no es secreta y se usa en 2.3 y 3.3.

**Comprobación de que la llave quedó bien guardada.** Copia desde el gestor de contraseñas las tres líneas (como
si fueras a usarlas) y en la Mac:

```bash
pbpaste | age-keygen -y
age-keygen -y /Volumes/KontoLlave/konto-respaldo.key
pbcopy < /dev/null
diskutil eject KontoLlave
```

Las dos primeras líneas imprimen **la misma** llave pública, que empieza con `age1` y no con `age1pq1`. `pbcopy`
vacía el portapapeles y `diskutil eject` borra el disco en memoria con la llave adentro: desde ahora la única copia
de la llave privada es la del gestor de contraseñas. Cada vez que la necesites (6.3, 9 y 12.4), se vuelve a poner
en un disco en memoria con los mismos dos primeros comandos de arriba y `pbpaste`.

### 1.7 Compilar en la Mac, copiar y verificar el paquete

Averigua la arquitectura del VPS:

```bash
uname -m
```

`x86_64` es `amd64` y `aarch64` es `arm64`. En los comandos de abajo se usa `amd64`; cámbialo si tu VPS es `arm64`.

En la Mac, desde la carpeta del repositorio (`git status` no debe mostrar cambios pendientes y `git log` debe
mostrar el commit de la etapa 9):

```bash
git status
git log -1 --oneline
scripts/build.sh --vps amd64
scp bin/konto-1.0.0-linux-amd64.tar.gz bin/konto-1.0.0-linux-amd64.tar.gz.sha256 USUARIO@IP_DEL_VPS:~/
```

`scripts/build.sh` imprime al final la suma SHA-256 del paquete: **déjala a la vista**. (La etiqueta `v1.0.0` se
crea al final, en 6.7, cuando producción ya está comprobada.)

En el VPS:

```bash
cd ~
sha256sum -c konto-1.0.0-linux-amd64.tar.gz.sha256
cat konto-1.0.0-linux-amd64.tar.gz.sha256
tar -xzf konto-1.0.0-linux-amd64.tar.gz
cd konto-1.0.0-linux-amd64
sha256sum -c SHA256SUMS
ls -R
./konto version
```

**Comprobación:**

- `sha256sum -c` dice `OK` para el paquete y para cada archivo de adentro, y la suma que muestra `cat` es **la
  misma** que imprimió la Mac (el `.sha256` viaja junto con el paquete: solo compararla con la de la Mac prueba
  que nadie lo cambió en el camino).
- `ls -R` muestra `konto` y `konto-backup.sh` (comunes a los dos entornos) y las carpetas `test/` y `prod/`, cada
  una con su envoltura (`konto-test` o `konto-prod`), `config.env.example`, `owner.env.example`, `systemd/` con seis
  unidades y `nginx/` con su sitio.
- `./konto version` dice `konto 1.0.0 (…)` sin `+cambios` (si lo dice, el paquete se compiló con cambios sin confirmar).

Los pasos 2 y 3 se corren desde esta carpeta, `~/konto-1.0.0-linux-amd64`.

## 2. Instalar pruebas

Entorno `konto-test.sicrat.com`. Todos los comandos son En el VPS, dentro de `~/konto-1.0.0-linux-amd64`, salvo los
que dicen «En la Mac».

### 2.1 Instalar los archivos

```bash
cd ~/konto-1.0.0-linux-amd64
sudo install -o root -g root -m 0755 konto konto-backup.sh /srv/konto/test/bin/
sudo install -o root -g root -m 0755 test/konto-test /usr/local/bin/konto-test
sudo install -o root -g root -m 0644 test/systemd/konto-test-* /etc/systemd/system/
sudo install -o root -g root -m 0644 test/nginx/konto-test.sicrat.com.conf /etc/nginx/sites-available/konto-test.sicrat.com
sudo systemctl daemon-reload
```

El sitio de Nginx queda copiado pero **todavía no activo** (se activa en 2.7, ya con certificado).

**Comprobación:**

```bash
konto-test version
sudo systemd-analyze verify /etc/systemd/system/konto-test-*.service /etc/systemd/system/konto-test-*.timer
```

`konto-test version` dice `konto 1.0.0 (…)`. `systemd-analyze verify` no imprime nada, o solo avisos de otras unidades
del sistema que no son de Konto. Si menciona una `konto-test-*`, revisa que copiaste los archivos tal cual.

### 2.2 Secretos de pruebas

Las contraseñas de los dos roles de la base y la llave de cifrado de los datos. Las variables solo viven en esta
sesión SSH y no se escriben en el historial:

```bash
OWNER_PW="$(openssl rand -hex 24)"
APP_PW="$(openssl rand -hex 24)"
DATA_KEY="$(openssl rand -base64 32)"
PG_PORT=5432                 # el puerto que anotaste en 1.4
AGE_RECIPIENT="age1…"        # tu llave PÚBLICA de 1.6; nunca la que empieza con AGE-SECRET-KEY
```

**`KONTO_DATA_KEY`** cifra los archivos subidos, los secretos de la verificación en dos pasos y los correos que
esperan en la cola. **Sin ella esos datos no se pueden leer, ni siquiera restaurando un respaldo**, y no se puede
cambiar sin volver a cifrarlos. Muéstrala:

```bash
echo "$DATA_KEY"
```

Cópiala **ahora** a tu gestor de contraseñas con el nombre «Konto pruebas — KONTO_DATA_KEY». No la guardes en el
repositorio, ni en un correo, ni en otra carpeta del VPS. (Las contraseñas de la base no hace falta guardarlas: si
se pierden, se cambian con `ALTER ROLE`.)

**Comprobación de que quedó bien guardada.** Copia la llave desde el gestor de contraseñas y en la Mac:

```bash
printf '%s' "$(pbpaste)" | shasum -a 256 | cut -c1-16; pbcopy < /dev/null
```

En el VPS:

```bash
printf '%s' "$DATA_KEY" | sha256sum | cut -c1-16
echo "$AGE_RECIPIENT" | grep -cE '^age1[a-z0-9]{58}$'
```

Las dos primeras salidas (Mac y VPS) son iguales: lo guardado es lo mismo que se va a configurar, sin que la llave
aparezca otra vez en pantalla. La última dice `1` (si dice `0`, `AGE_RECIPIENT` está vacía o es una llave
`age1pq1…`: vuelve a 1.6).

### 2.3 Configuración

El contenido viaja por la entrada estándar, así que las contraseñas no aparecen en la lista de procesos. Cada
variable está explicada en `test/config.env.example` y `test/owner.env.example`.

```bash
sudo install -o root -g root -m 0600 /dev/null /srv/konto/test/shared/config.env
sudo tee /srv/konto/test/shared/config.env >/dev/null <<EOF
# Konto, entorno de pruebas. Cada variable está explicada en test/config.env.example del paquete.
KONTO_ENV=test
KONTO_PUBLIC_URL=https://konto-test.sicrat.com
KONTO_LISTEN=127.0.0.1:8720
KONTO_DATABASE_URL=postgres://konto_app_test:${APP_PW}@127.0.0.1:${PG_PORT}/konto_test
KONTO_DATA_DIR=/srv/konto/test/data
KONTO_DATA_KEY=${DATA_KEY}

# Correo: vacío hasta que tengas los datos del proveedor (sección 8 de la guía).
KONTO_SMTP_HOST=
KONTO_SMTP_PORT=
KONTO_SMTP_USER=
KONTO_SMTP_PASSWORD=
KONTO_SMTP_FROM=

# Nginx, en la misma máquina, es el único proxy de confianza.
KONTO_TRUSTED_PROXIES=127.0.0.1

KONTO_PDFTOTEXT=/usr/bin/pdftotext
KONTO_PDFTOPPM=/usr/bin/pdftoppm
KONTO_TESSERACT=/usr/bin/tesseract
EOF

sudo install -o root -g root -m 0600 /dev/null /srv/konto/test/shared/owner.env
sudo tee /srv/konto/test/shared/owner.env >/dev/null <<EOF
# Konto, entorno de pruebas: conexión del rol dueño y llave pública de los respaldos.
# Ver test/owner.env.example del paquete. Retención de los respaldos: 30 días (KONTO_BACKUP_KEEP_DAYS).
KONTO_OWNER_DATABASE_URL=postgres://konto_owner_test:${OWNER_PW}@127.0.0.1:${PG_PORT}/konto_test
KONTO_BACKUP_AGE_RECIPIENT=${AGE_RECIPIENT}
EOF
```

**Comprobación:**

```bash
sudo ls -la /srv/konto/test/shared
sudo grep -c '^KONTO_' /srv/konto/test/shared/config.env /srv/konto/test/shared/owner.env
sudo grep -c '^KONTO_BACKUP_AGE_RECIPIENT=age1' /srv/konto/test/shared/owner.env
sudo grep -c 'AGE-SECRET-KEY' /srv/konto/test/shared/owner.env
```

Los dos archivos son de root con `-rw-------`; `config.env` tiene 15 variables y `owner.env`, 2. El tercer comando
dice `1` y el cuarto `0`: en el servidor solo va la llave pública.

### 2.4 Base de datos y roles

Se crean en el clúster que ya existe, con nombres propios: no se toca ninguna base ni rol de ADEL POS Cloud. Las
tres primeras líneas evitan que PostgreSQL escriba las contraseñas en su registro.

```bash
sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 <<EOF
SET log_statement = 'none';
SET log_min_duration_statement = -1;
SET log_min_error_statement = 'panic';
CREATE ROLE konto_owner_test LOGIN PASSWORD '${OWNER_PW}';
CREATE ROLE konto_app_test LOGIN PASSWORD '${APP_PW}';
CREATE DATABASE konto_test OWNER konto_owner_test ENCODING 'UTF8' TEMPLATE template0;
REVOKE ALL ON DATABASE konto_test FROM PUBLIC;
GRANT CONNECT ON DATABASE konto_test TO konto_app_test;
\connect konto_test
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
EOF
```

`konto_owner_test` es dueño del esquema (lo usan `migrate`, `admin`, `maintenance` y el respaldo); `konto_app_test`
es el de la API y el worker: sin permisos de DDL y sujeto a seguridad por fila. Ninguno es superusuario ni puede
crear bases, y solo ellos dos pueden conectarse a `konto_test`.

**Comprobación:**

```bash
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT rolname, rolsuper, rolcreatedb FROM pg_roles WHERE rolname LIKE 'konto%' ORDER BY 1"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname, pg_get_userbyid(datdba) FROM pg_database WHERE datname LIKE 'konto%'"
```

Salen `konto_app_test|f|f` y `konto_owner_test|f|f`, y `konto_test|konto_owner_test`.

### 2.5 Migrar la base

```bash
sudo konto-test migrate
```

**Comprobación:** dice `Base al día (versión 14). Permisos para el rol konto_app_test.` Si lo corres otra vez, dice
`La base ya estaba al día (versión 14).` Si falla la conexión, revisa `PG_PORT` y los pasos 2.3 y 2.4.

### 2.6 Servicios y temporizadores

```bash
sudo systemctl enable --now konto-test-api.service konto-test-worker.service
sudo systemctl enable --now konto-test-maintenance.timer konto-test-backup.timer
```

**Comprobación:**

```bash
systemctl status konto-test-api.service konto-test-worker.service --no-pager
curl -s http://127.0.0.1:8720/api/v1/health; echo
sudo ss -ltnp | grep 8720
sudo journalctl -u konto-test-worker.service --since '-10 min' -o cat --no-pager | head -20
systemctl list-timers 'konto-test-*' --no-pager
```

- Los dos servicios dicen `active (running)`.
- La salud responde `{"status":"ok","version":"1.0.0"}`.
- `ss` muestra `127.0.0.1:8720` (nunca `0.0.0.0:8720` ni `*:8720`): la API no se ve desde internet.
- El worker avisa, una sola vez, que «no hay servidor de correo configurado»: es lo esperado hasta la sección 8.
  Los correos esperan en la cola sin gastar reintentos.
- Los dos temporizadores aparecen con su siguiente corrida: mantenimiento hacia las 03:30 y respaldo hacia las
  04:15, hora de Monterrey, con hasta 10 minutos al azar (la columna `NEXT` va en la hora del VPS).

Corre el mantenimiento a mano para ver que funciona bajo systemd:

```bash
sudo systemctl start konto-test-maintenance.service
sudo journalctl -u konto-test-maintenance.service --since '-5 min' -o cat --no-pager
```

Termina con «Mantenimiento terminado. Registros borrados:» y la lista de lo que borró (en una instalación nueva,
todo en 0).

### 2.7 Certificado y sitio de Nginx

El certificado se saca **antes** de activar el sitio (el sitio ya apunta a sus archivos). El puerto 80 ya está
abierto por ADEL POS Cloud (revísalo con `sudo ufw status`).

```bash
sudo certbot certonly --nginx -d konto-test.sicrat.com --deploy-hook "systemctl reload nginx"
sudo ls /etc/letsencrypt/live/konto-test.sicrat.com/
```

`--deploy-hook` hace que Nginx cargue el certificado nuevo cada vez que Certbot lo renueve. La lista muestra
`fullchain.pem` y `privkey.pem`.

Antes de activar el sitio, dos cuidados para no cambiar nada de ADEL POS Cloud:

- **IPv6.** Konto escucha en IPv6 solo si ADEL POS Cloud ya lo hace. Si no, sus líneas `listen [::]` lo volverían
  el único sitio del VPS en IPv6, y quien entrara a ADEL POS Cloud por IPv6 recibiría el certificado de Konto.
- **El sitio por omisión.** Las peticiones que no traen un dominio conocido (por ejemplo, por la IP) las contesta
  el sitio que declara `default_server` o, si ninguno lo declara, el primero en orden alfabético. El enlace de
  Konto empieza con `zz-` para quedar siempre al final y no volverse ese sitio.

Cuenta las líneas `[::]` de la foto de 1.3:

```bash
grep -c '\[::\]' ~/konto-instalacion/nginx-antes.txt
```

**Solo si dice `0`**, borra las líneas `listen [::]` del sitio de Konto:

```bash
sudo sed -i '/listen \[::\]/d' /etc/nginx/sites-available/konto-test.sicrat.com
```

Activa el sitio:

```bash
sudo ln -s /etc/nginx/sites-available/konto-test.sicrat.com /etc/nginx/sites-enabled/zz-konto-test.sicrat.com
sudo nginx -t
sudo systemctl reload nginx
```

`nginx -t` dice `syntax is ok` y `test is successful`. Si dice «Address family not supported» por las líneas
`listen [::]`, el VPS no tiene IPv6: bórralas con el `sed` de arriba y repite `nginx -t`. Si dice que una zona
(`limit_req_zone`) ya existe, otro sitio usa ese nombre: detente y revisa cuál. El sitio no activa HTTP/2 por su
cuenta: en el Nginx 1.24 de Ubuntu esa opción vale para todo el puerto 443 y cambiaría también los sitios de ADEL
POS Cloud.

**Comprobación** (En la Mac):

```bash
curl -s https://konto-test.sicrat.com/api/v1/health; echo
curl -sI https://konto-test.sicrat.com/ | grep -iE '^HTTP|strict-transport|content-security|x-frame'
curl -sI http://konto-test.sicrat.com/ | head -1
curl -skI https://IP_DEL_VPS/ | head -1
curl -sI http://IP_DEL_VPS/ | head -1
echo | openssl s_client -connect IP_DEL_VPS:443 2>/dev/null | openssl x509 -noout -subject
```

- La salud responde `{"status":"ok","version":"1.0.0"}`.
- La página responde `HTTP/2 200` o `HTTP/1.1 200` (según lo que ya use el puerto 443 del VPS) con
  `strict-transport-security: max-age=31536000`, `content-security-policy` y `x-frame-options: DENY` (los pone
  Konto).
- Por `http://` responde `301` (redirige a `https://`).
- La IP responde **lo mismo que anotaste en 1.3** (los dos códigos y el `subject=`): el sitio por omisión sigue
  siendo el de antes. Si ahora sale Konto, quita el enlace (`sudo rm /etc/nginx/sites-enabled/zz-konto-test.sicrat.com
  && sudo systemctl reload nginx`) y detente.

Y la renovación del certificado (En el VPS):

```bash
sudo certbot renew --dry-run --cert-name konto-test.sicrat.com
systemctl list-timers --no-pager | grep -i certbot
```

La prueba en seco termina con `Congratulations, all simulated renewals succeeded` y el temporizador de Certbot
aparece en la lista.

### 2.8 Dirección real de quien entra (`X-Forwarded-For`)

Konto limita los intentos de acceso por IP, así que necesita la dirección real de cada persona. Nginx la escribe en
`X-Forwarded-For` y Konto solo le cree a Nginx (`KONTO_TRUSTED_PROXIES=127.0.0.1`). Esta prueba manda una dirección
falsa a propósito: Konto debe ignorarla.

En la Mac:

```bash
curl -s -o /dev/null -D - -H 'X-Forwarded-For: 203.0.113.7' https://konto-test.sicrat.com/api/v1/health \
    | grep -i '^x-request-id'
```

Copia el valor que imprime (por ejemplo `x-request-id: 3f9c…`). En el VPS, cambia `ID_DE_LA_PETICION` por ese
valor:

```bash
ID=ID_DE_LA_PETICION
sudo journalctl -u konto-test-api.service --since '-15 min' -o cat --no-pager | grep "$ID"
sudo grep 'GET /api/v1/health' /var/log/nginx/konto-test.access.log | tail -1
```

**Comprobación:** la línea de Konto trae `"ip":"…"` con **la misma dirección** con la que empieza la línea de Nginx
(la IP pública de tu Mac). Nunca `203.0.113.7` (la falsa) ni `127.0.0.1` (Nginx). Si sale `127.0.0.1`, revisa
`KONTO_TRUSTED_PROXIES` en `config.env`; si sale `203.0.113.7`, revisa que el sitio tenga la línea
`proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`.

### 2.9 Límite de tamaño de las subidas

Nginx deja pasar peticiones de hasta 20 MB (los estados de cuenta y los ZIP de CFDI) y corta las más grandes con un
error que el frontend entiende. Se prueba sin datos, con un archivo de ceros. En la Mac:

```bash
cd "$(mktemp -d)"
dd if=/dev/zero of=19mb.bin bs=1m count=19 2>/dev/null
dd if=/dev/zero of=21mb.bin bs=1m count=21 2>/dev/null
for f in 19mb.bin 21mb.bin; do
    curl -s -o respuesta.txt -w "$f: %{http_code}\n" --data-binary @$f \
        -H 'Content-Type: application/octet-stream' https://konto-test.sicrat.com/api/v1/health
    cat respuesta.txt; echo
done
cd - >/dev/null
```

**Comprobación:**

- `19mb.bin` recibe un `403` con `{"error":{"code":"origin_not_allowed","message":"La petición no viene de Konto."}}`:
  Nginx recibió los 19 MB completos y se los pasó a Konto, que contestó (rechaza un POST que no viene de su propia
  página).
- `21mb.bin` recibe un `413` con `{"error":{"code":"body_too_large","message":"La petición es demasiado grande."}}`:
  lo cortó Nginx.

La prueba con un ZIP de CFDI de verdad, cerca del límite, va en 5.6.

### 2.10 Endurecimiento de los servicios

```bash
for unit in api worker maintenance backup; do
    printf '%-12s' "$unit"; systemd-analyze security konto-test-$unit.service --no-pager | tail -1
done
```

**Comprobación:** la escala de `systemd-analyze` va de 0 (más protegido) a 10: `PERFECT` es 0, `SAFE` menos de
1.0, `OK` de 1.0 a 4.9, `MEDIUM` de 5.0 a 7.4, `EXPOSED` de 7.5 a 8.9, `UNSAFE` de 9.0 a 9.9 y `DANGEROUS` 10. La API
y el worker deben salir en `OK`, `SAFE` o `PERFECT`; el mantenimiento y el respaldo, que corren como root con una o
dos capacidades, en `OK` o `MEDIUM` (o mejor). `EXPOSED` o
peor en cualquiera significa que la unidad no se instaló como dice la guía: compárala con la del paquete
(`diff test/systemd/konto-test-api.service /etc/systemd/system/konto-test-api.service`). Anota los cuatro números:
en 3.10 los de producción deben ser los mismos.

## 3. Instalar producción

Entorno `konto.sicrat.com`. Son los mismos pasos de la sección 2 con los valores de producción; aquí solo se
explica lo que cambia. Lo que **no** se comparte con pruebas: usuario de sistema, carpeta, base, roles,
contraseñas, `KONTO_DATA_KEY`, puerto, sitio, certificado y servicios. Lo único compartido es la llave pública de
los respaldos.

Producción y pruebas salen de las mismas plantillas de `deploy/`, así que tienen el mismo endurecimiento y los
mismos límites de Nginx (D-086). Lo que distingue a producción dentro del propio Konto es mínimo (D-087): las
cookies, HSTS y lo que solo se admite en desarrollo son iguales en los dos entornos, y la app autenticadora muestra
«Konto» en lugar de «Konto (test)».

Todos los comandos son En el VPS, dentro de `~/konto-1.0.0-linux-amd64`, salvo los que dicen «En la Mac».

### 3.1 Instalar los archivos

```bash
cd ~/konto-1.0.0-linux-amd64
sudo install -o root -g root -m 0755 konto konto-backup.sh /srv/konto/prod/bin/
sudo install -o root -g root -m 0755 prod/konto-prod /usr/local/bin/konto-prod
sudo install -o root -g root -m 0644 prod/systemd/konto-prod-* /etc/systemd/system/
sudo install -o root -g root -m 0644 prod/nginx/konto.sicrat.com.conf /etc/nginx/sites-available/konto.sicrat.com
sudo systemctl daemon-reload
```

**Comprobación:**

```bash
konto-prod version
sudo systemd-analyze verify /etc/systemd/system/konto-prod-*.service /etc/systemd/system/konto-prod-*.timer
sudo cmp /srv/konto/test/bin/konto /srv/konto/prod/bin/konto && echo "mismo binario"
```

`konto-prod version` dice `konto 1.0.0 (…)`, `systemd-analyze verify` no menciona ninguna `konto-prod-*` y los dos
entornos tienen el mismo binario.

### 3.2 Secretos de producción

**Secretos nuevos**: estos comandos generan otros valores al azar. Nunca reuses los de pruebas.

```bash
OWNER_PW="$(openssl rand -hex 24)"
APP_PW="$(openssl rand -hex 24)"
DATA_KEY="$(openssl rand -base64 32)"
PG_PORT=5432                 # el mismo clúster de 1.4
AGE_RECIPIENT="age1…"        # la misma llave PÚBLICA de 1.6
echo "$DATA_KEY"
```

Copia la llave a tu gestor de contraseñas con el nombre «Konto producción — KONTO_DATA_KEY». **Es la más
importante de las tres**: sin ella, los archivos subidos y los secretos de dos pasos de producción no se pueden
leer, ni siquiera con un respaldo.

**Comprobación de que quedó bien guardada.** Copia la llave desde el gestor y en la Mac:

```bash
printf '%s' "$(pbpaste)" | shasum -a 256 | cut -c1-16; pbcopy < /dev/null
```

En el VPS:

```bash
printf '%s' "$DATA_KEY" | sha256sum | cut -c1-16
echo "$AGE_RECIPIENT" | grep -cE '^age1[a-z0-9]{58}$'
```

Las dos primeras salidas son iguales entre sí y **distintas** de las que viste en 2.2. La última dice `1`.

### 3.3 Configuración

```bash
sudo install -o root -g root -m 0600 /dev/null /srv/konto/prod/shared/config.env
sudo tee /srv/konto/prod/shared/config.env >/dev/null <<EOF
# Konto, entorno de producción. Cada variable está explicada en prod/config.env.example del paquete.
KONTO_ENV=prod
KONTO_PUBLIC_URL=https://konto.sicrat.com
KONTO_LISTEN=127.0.0.1:8721
KONTO_DATABASE_URL=postgres://konto_app_prod:${APP_PW}@127.0.0.1:${PG_PORT}/konto_prod
KONTO_DATA_DIR=/srv/konto/prod/data
KONTO_DATA_KEY=${DATA_KEY}

# Correo: vacío hasta que tengas los datos del proveedor (sección 8 de la guía).
KONTO_SMTP_HOST=
KONTO_SMTP_PORT=
KONTO_SMTP_USER=
KONTO_SMTP_PASSWORD=
KONTO_SMTP_FROM=

# Nginx, en la misma máquina, es el único proxy de confianza.
KONTO_TRUSTED_PROXIES=127.0.0.1

KONTO_PDFTOTEXT=/usr/bin/pdftotext
KONTO_PDFTOPPM=/usr/bin/pdftoppm
KONTO_TESSERACT=/usr/bin/tesseract
EOF

sudo install -o root -g root -m 0600 /dev/null /srv/konto/prod/shared/owner.env
sudo tee /srv/konto/prod/shared/owner.env >/dev/null <<EOF
# Konto, entorno de producción: conexión del rol dueño y llave pública de los respaldos.
# Ver prod/owner.env.example del paquete. Retención de los respaldos: 30 días (KONTO_BACKUP_KEEP_DAYS).
KONTO_OWNER_DATABASE_URL=postgres://konto_owner_prod:${OWNER_PW}@127.0.0.1:${PG_PORT}/konto_prod
KONTO_BACKUP_AGE_RECIPIENT=${AGE_RECIPIENT}
EOF
```

**Comprobación:**

```bash
sudo ls -la /srv/konto/prod/shared
sudo grep -c '^KONTO_' /srv/konto/prod/shared/config.env /srv/konto/prod/shared/owner.env
sudo grep -c '^KONTO_BACKUP_AGE_RECIPIENT=age1' /srv/konto/prod/shared/owner.env
sudo grep -c 'AGE-SECRET-KEY' /srv/konto/prod/shared/owner.env
sudo grep -h '^KONTO_DATA_KEY=' /srv/konto/test/shared/config.env /srv/konto/prod/shared/config.env | sort -u | wc -l
sudo grep -h '^KONTO_ENV=\|^KONTO_LISTEN=' /srv/konto/prod/shared/config.env
```

Como en 2.3: los dos archivos de root con `-rw-------`, 15 y 2 variables, `1` y `0`. El quinto dice `2`: las dos
llaves de cifrado son distintas (si dice `1`, son la misma: repite 3.2 y 3.3). El último muestra `KONTO_ENV=prod` y
`KONTO_LISTEN=127.0.0.1:8721`.

### 3.4 Base de datos y roles

```bash
sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 <<EOF
SET log_statement = 'none';
SET log_min_duration_statement = -1;
SET log_min_error_statement = 'panic';
CREATE ROLE konto_owner_prod LOGIN PASSWORD '${OWNER_PW}';
CREATE ROLE konto_app_prod LOGIN PASSWORD '${APP_PW}';
CREATE DATABASE konto_prod OWNER konto_owner_prod ENCODING 'UTF8' TEMPLATE template0;
REVOKE ALL ON DATABASE konto_prod FROM PUBLIC;
GRANT CONNECT ON DATABASE konto_prod TO konto_app_prod;
\connect konto_prod
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
EOF
```

**Comprobación:**

```bash
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT rolname, rolsuper, rolcreatedb FROM pg_roles WHERE rolname LIKE 'konto%' ORDER BY 1"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname, pg_get_userbyid(datdba) FROM pg_database WHERE datname LIKE 'konto%' ORDER BY 1"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname, has_database_privilege('konto_app_test', datname, 'CONNECT') FROM pg_database WHERE datname = 'konto_prod'"
```

Salen los cuatro roles, todos con `|f|f`; las bases `konto_prod|konto_owner_prod` y `konto_test|konto_owner_test`;
y `konto_prod|f`: el rol de la aplicación de pruebas no puede ni conectarse a la base de producción.

### 3.5 Migrar la base

```bash
sudo konto-prod migrate
```

**Comprobación:** dice `Base al día (versión 14). Permisos para el rol konto_app_prod.`

### 3.6 Servicios y temporizadores

```bash
sudo systemctl enable --now konto-prod-api.service konto-prod-worker.service
sudo systemctl enable --now konto-prod-maintenance.timer konto-prod-backup.timer
```

**Comprobación:**

```bash
systemctl status konto-prod-api.service konto-prod-worker.service --no-pager
curl -s http://127.0.0.1:8721/api/v1/health; echo
sudo ss -ltnp | grep -E ':872[01]\b'
systemctl list-timers 'konto-*' --no-pager
sudo systemctl start konto-prod-maintenance.service
sudo journalctl -u konto-prod-maintenance.service --since '-5 min' -o cat --no-pager
```

- Los dos servicios dicen `active (running)` y la salud responde `{"status":"ok","version":"1.0.0"}`.
- `ss` muestra `127.0.0.1:8720` (pruebas) y `127.0.0.1:8721` (producción), los dos solo en `127.0.0.1`.
- La lista trae los cuatro temporizadores: los de producción hacia las 02:30 y 03:15 y los de pruebas hacia las
  03:30 y 04:15 (hora de Monterrey), para que los respaldos nunca coincidan.
- El mantenimiento termina con «Mantenimiento terminado. Registros borrados:», todo en 0.

### 3.7 Certificado y sitio de Nginx

```bash
sudo certbot certonly --nginx -d konto.sicrat.com --deploy-hook "systemctl reload nginx"
sudo ls /etc/letsencrypt/live/konto.sicrat.com/
```

**Solo si en 2.7 borraste las líneas `listen [::]`**, bórralas también aquí:

```bash
sudo sed -i '/listen \[::\]/d' /etc/nginx/sites-available/konto.sicrat.com
```

```bash
sudo ln -s /etc/nginx/sites-available/konto.sicrat.com /etc/nginx/sites-enabled/zz-konto.sicrat.com
sudo nginx -t
sudo systemctl reload nginx
sudo certbot renew --dry-run --cert-name konto.sicrat.com
```

**Comprobación:** como en 2.7 (`fullchain.pem` y `privkey.pem`, `nginx -t` correcto, renovación simulada
correcta) y, En la Mac:

```bash
curl -s https://konto.sicrat.com/api/v1/health; echo
curl -sI https://konto.sicrat.com/ | grep -iE '^HTTP|strict-transport|content-security|x-frame'
curl -sI http://konto.sicrat.com/ | head -1
curl -s https://konto-test.sicrat.com/api/v1/health; echo
curl -skI https://IP_DEL_VPS/ | head -1
curl -sI http://IP_DEL_VPS/ | head -1
echo | openssl s_client -connect IP_DEL_VPS:443 2>/dev/null | openssl x509 -noout -subject
```

Producción responde la salud, `200` con `strict-transport-security: max-age=31536000`, `content-security-policy` y
`x-frame-options: DENY`, y `301` por `http://`. Pruebas sigue respondiendo igual, y la IP responde lo mismo que en
1.3.

### 3.8 Dirección real de quien entra

Igual que 2.8, con el dominio, el servicio y el registro de producción. En la Mac:

```bash
curl -s -o /dev/null -D - -H 'X-Forwarded-For: 203.0.113.7' https://konto.sicrat.com/api/v1/health \
    | grep -i '^x-request-id'
```

En el VPS:

```bash
ID=ID_DE_LA_PETICION
sudo journalctl -u konto-prod-api.service --since '-15 min' -o cat --no-pager | grep "$ID"
sudo grep 'GET /api/v1/health' /var/log/nginx/konto-prod.access.log | tail -1
```

**Comprobación:** `"ip"` en la línea de Konto es la misma dirección con la que empieza la de Nginx: nunca
`203.0.113.7` ni `127.0.0.1`.

### 3.9 Límite de tamaño de las subidas

Igual que 2.9, contra producción. En la Mac:

```bash
cd "$(mktemp -d)"
dd if=/dev/zero of=19mb.bin bs=1m count=19 2>/dev/null
dd if=/dev/zero of=21mb.bin bs=1m count=21 2>/dev/null
for f in 19mb.bin 21mb.bin; do
    curl -s -o respuesta.txt -w "$f: %{http_code}\n" --data-binary @$f \
        -H 'Content-Type: application/octet-stream' https://konto.sicrat.com/api/v1/health
    cat respuesta.txt; echo
done
cd - >/dev/null
```

**Comprobación:** `403` con `origin_not_allowed` para 19 MB y `413` con `body_too_large` para 21 MB.

### 3.10 Endurecimiento de los servicios

```bash
for unit in api worker maintenance backup; do
    printf '%-12s' "$unit"; systemd-analyze security konto-prod-$unit.service --no-pager | tail -1
done
```

**Comprobación:** los mismos cuatro números que anotaste en 2.10 (las unidades salen de la misma plantilla).

## 4. Comprobar que ADEL POS Cloud sigue igual

Se repite la foto de 1.3 y se compara. En el VPS:

```bash
cd ~/konto-instalacion
sudo nginx -T 2>/dev/null | grep -E '^\s*(server_name|listen|ssl_certificate)\s' | sort -u > nginx-despues.txt
ls /etc/nginx/sites-enabled/ > sitios-despues.txt
systemctl list-units --type=service --state=running --no-legend --plain | awk '{print $1}' | sort > servicios-despues.txt
systemctl list-timers --all --no-legend --plain | awk '{print $(NF-1)}' | sort > temporizadores-despues.txt
sudo ss -ltnH | awk '{print $4}' | sort -u > puertos-despues.txt
pg_lsclusters > clusteres-despues.txt
sudo -u postgres psql -Atc "SELECT datname FROM pg_database ORDER BY 1" > bases-despues.txt
sudo -u postgres psql -Atc "SELECT rolname FROM pg_roles ORDER BY 1" > roles-despues.txt
for f in nginx sitios servicios temporizadores puertos clusteres bases roles; do
    echo "== $f"; diff "$f-antes.txt" "$f-despues.txt"
done
sudo nginx -t
systemctl --failed --no-pager
```

**Comprobación:**

- En cada `diff` solo hay líneas que empiezan con `>` (agregadas) y todas son de Konto:
  - `nginx`: `server_name` y `ssl_certificate` de `konto-test.sicrat.com` y `konto.sicrat.com` (y, si los sitios
    de ADEL POS Cloud escriben `listen` de otra forma, las líneas `listen 443 ssl;`, `listen 80;` y sus `[::]`);
  - `sitios`: `zz-konto-test.sicrat.com` y `zz-konto.sicrat.com`;
  - `servicios`: `konto-prod-api`, `konto-prod-worker`, `konto-test-api` y `konto-test-worker`;
  - `temporizadores`: los cuatro `konto-*.timer`;
  - `puertos`: `127.0.0.1:8720` y `127.0.0.1:8721`;
  - `clusteres`: nada (el mismo clúster, igual que antes);
  - `bases`: `konto_prod` y `konto_test`; `roles`: los cuatro `konto_*`.
- **Ninguna línea empieza con `<`**: nada de ADEL POS Cloud desapareció ni cambió.
- `nginx -t` es correcto y `systemctl --failed` dice `0 loaded units listed`.

Y en la Mac, la respuesta de cada dominio de ADEL POS Cloud y la del sitio por omisión:

```bash
curl -sI https://DOMINIO_ADEL/ | head -1
curl -skI https://IP_DEL_VPS/ | head -1
curl -sI http://IP_DEL_VPS/ | head -1
echo | openssl s_client -connect IP_DEL_VPS:443 2>/dev/null | openssl x509 -noout -subject
```

Cada uno responde **lo mismo** que anotaste en 1.3, incluida la versión de HTTP (`HTTP/2` o `HTTP/1.1`) y el
`subject=` del certificado de la IP. Entra además a ADEL POS Cloud como lo haces siempre y revisa que funcione. Si
algo cambió, quita Konto de Nginx mientras se revisa (12.2): `sudo rm /etc/nginx/sites-enabled/zz-konto*.sicrat.com
&& sudo systemctl reload nginx` deja a Nginx exactamente como estaba antes de 2.7.

## 5. Superadministradores y comprobaciones de funcionamiento

### 5.1 Superadministrador de pruebas

En el VPS (cambia el correo y el nombre):

```bash
sudo konto-test admin create-superadmin --email TU_CORREO --name "Tu nombre"
```

Imprime el **enlace de invitación** (un solo uso, vence en 48 horas). Ábrelo en el navegador de la Mac, define la
contraseña y activa la verificación en dos pasos desde «Mi cuenta»: sin ella no se puede usar el panel. La app
autenticadora muestra la cuenta como **«Konto (test)»**. Guarda los códigos de recuperación que te muestra.

Sin correo configurado, las invitaciones a otras personas tampoco llegan por correo: en el panel, «Usuarios» → la
persona → «Reenviar invitación» muestra el enlace una sola vez para copiarlo y mandarlo por otro medio (D-049).

**Comprobación:** cierra sesión y vuelve a entrar con contraseña y código. En «Mi cuenta», tu sesión muestra tu IP
pública (la misma de 2.8), no `127.0.0.1`. En el panel, «Sistema» dice versión `1.0.0`, entorno «Pruebas» y última
migración `14`, igual a la esperada. Los avisos de correo («sin servidor de correo») y de respaldo (todavía no hay
ninguno) son esperados por ahora.

### 5.2 Superadministrador de producción

```bash
sudo konto-prod admin create-superadmin --email TU_CORREO --name "Tu nombre"
```

Igual que 5.1, en `https://konto.sicrat.com`. Usa **otra contraseña**: son cuentas distintas, en bases distintas.

**Comprobación:** como en 5.1, con entorno «Producción». En la app autenticadora esta cuenta aparece como
**«Konto»**, sin «(test)»: así distingues las dos (D-087).

### 5.3 Material sintético para las comprobaciones

Lo que sigue (5.4 a 5.7) se hace **solo en pruebas**: carga datos inventados para comprobar en el VPS lo que no se
pudo probar en la Mac. Producción no recibe nada de esto.

En la Mac, desde la carpeta del repositorio:

```bash
go run ./scripts/gen-samples
```

**Comprobación:** escribe en `.local/muestras-instalacion/` (carpeta que no se sube al repositorio) cuatro
archivos y termina con «El estado de cuenta tiene 9 movimientos. El lote trae 200 facturas recibidas por
ROPR800101ZZ9.»:

- `imaginaria-tarjeta-texto.pdf` y `imaginaria-tarjeta-escaneado.pdf`: un estado de cuenta de «Banca Imaginaria»,
  un banco inventado, en versión con texto y en versión escaneada (solo se lee con OCR);
- `perfil-tarjeta-imaginaria.json`: el perfil de lectura de ese banco;
- `cfdi-lote-grande.zip`: 200 facturas inventadas de 19.8 MB, cerca del límite de 20 MB (D-089).

### 5.4 Leer un estado de cuenta en el probador (API: texto y OCR)

En `https://konto-test.sicrat.com`, como superadministrador:

1. **Panel → Catálogo → Agregar banco**: nombre «Banca Imaginaria», nombre corto «Imaginaria».
2. **Panel → Perfiles → Importar un perfil**: elige `perfil-tarjeta-imaginaria.json` y pulsa **Importar**. Se crea
   el perfil «Tarjeta Imaginaria», sin publicar.
3. Abre el perfil. En **Probador**, elige `imaginaria-tarjeta-texto.pdf` y pulsa **Leer el PDF**.
4. Repite el paso 3 con `imaginaria-tarjeta-escaneado.pdf` (tarda unos segundos más: es OCR).
5. Pulsa **Publicar** (nota: «Prueba de instalación»), para que lo usen las importaciones de 5.5.

**Comprobación:** con el PDF de texto, el texto empieza con «Página 1 (texto)»; con el escaneado, con «Página 1
(OCR)». En los dos el resultado dice **Formato reconocido**, «Movimientos leídos» trae 9 y el resumen cuadra. Eso
prueba el `pdftotext`, el `pdftoppm` y el `tesseract` de Ubuntu dentro de la API, con todo su endurecimiento. El
probador no guarda el PDF: `sudo ls /srv/konto/test/data/uploads` dice que la carpeta no existe o la muestra vacía.

### 5.5 Importar un estado de cuenta (worker: texto y OCR)

Las importaciones las lee el worker. Se necesita un cliente con su titular; usa uno de prueba que se queda en
`konto-test`:

1. **Panel → Clientes → Nuevo cliente**: nombre «Prueba de instalación», tu nombre como titular y un correo tuyo
   **distinto** al del superadministrador (por ejemplo, con un alias `+prueba`), zona horaria «America/Monterrey».
   Copia el enlace de invitación que te muestra el panel (o «Reenviar invitación», como en 5.1).
2. Abre el enlace en una **ventana privada** del navegador, define la contraseña y entra. Crea un espacio llamado
   «Prueba».
3. **Tarjetas → agregar una tarjeta** de «Banca Imaginaria», terminación 3307, con corte el día 4 y pago el 24 (lo
   demás, como quieras).
4. **Importaciones → Subir estado de cuenta**: elige la tarjeta y `imaginaria-tarjeta-texto.pdf`. En unos segundos
   la importación queda lista para revisar: ábrela, revisa los 9 movimientos y **confirma la importación**.
5. **Subir estado de cuenta** otra vez, con la misma tarjeta y `imaginaria-tarjeta-escaneado.pdf`. El worker lo
   lee por OCR y la vista previa muestra los 9 movimientos; los que coinciden con la importación anterior salen
   marcados para omitirse. **Descarta** esta importación de todos modos: solo era para probar el OCR.

**Comprobación** (En el VPS):

```bash
sudo journalctl -u konto-test-worker.service --since '-30 min' -o cat --no-pager | grep 'importación'
```

Salen dos líneas «importación leída» con `"movimientos":9`, una con `"metodo":"text"` y otra con `"metodo":"ocr"`, y
ninguna «importación fallida». La tarjeta muestra los 9 movimientos de la primera importación una sola vez.

### 5.6 Subir un ZIP de CFDI de casi 20 MB

En el mismo espacio «Prueba», con el titular:

1. **Configuración del espacio → RFC → Agregar RFC**: `ROPR800101ZZ9` (un RFC inventado: el receptor de las 200
   facturas).
2. **CFDI → Subir CFDI**: elige `cfdi-lote-grande.zip`. La subida de 19.8 MB tarda según tu conexión.

**Comprobación:** el resultado dice **200 nuevos**, todos recibidos, sin errores. En el VPS:

```bash
sudo grep 'POST /api/v1/spaces/[^/ ]*/cfdi HTTP' /var/log/nginx/konto-test.access.log | tail -1
sudo journalctl -u konto-test-api.service --since '-15 min' -o cat --no-pager \
    | grep '"method":"POST"' | grep '/cfdi"' | tail -1
```

Nginx anota el `POST` con código `200` o `201` (no `413`) y Konto la misma petición con su `"status"`. Si sale
`413`, el sitio de Nginx no tiene `client_max_body_size 20m`. Si la subida se corta por tiempo, avisa: el sitio da
60 segundos a Konto para responder.

### 5.7 Mantenimiento: PDF vencidos y archivos huérfanos

Los PDF de los estados de cuenta se borran 30 días después de confirmar la importación (el de una importación
descartada, de inmediato), y el mantenimiento barre los archivos que se quedaron sin registro por una subida que se
cayó (D-080). Para no esperar 30 días, se fuerzan las fechas en la base de pruebas. **Nunca hagas esto en
producción.** En el VPS:

```bash
PG_PORT=5432
sudo -u postgres psql --port "$PG_PORT" -d konto_test -Atc \
    "SELECT kind, count(*) FROM stored_files WHERE deleted_at IS NULL GROUP BY kind ORDER BY kind"
sudo -u postgres psql --port "$PG_PORT" -d konto_test -c \
    "UPDATE stored_files SET delete_after = now() - interval '1 minute' WHERE kind = 'statement_pdf' AND deleted_at IS NULL AND delete_after > now()"
sudo -u konto-test sh -c 'umask 077; cd /srv/konto/test/data/uploads && head -c 4096 /dev/urandom > 0000000000000000000000000000beef.bin && : > .escribiendo-prueba'
sudo touch -d '2 days ago' /srv/konto/test/data/uploads/0000000000000000000000000000beef.bin \
    /srv/konto/test/data/uploads/.escribiendo-prueba
sudo systemctl start konto-test-maintenance.service
sudo journalctl -u konto-test-maintenance.service --since '-5 min' -o cat --no-pager
sudo -u postgres psql --port "$PG_PORT" -d konto_test -Atc \
    "SELECT kind, count(*) FROM stored_files WHERE deleted_at IS NULL GROUP BY kind ORDER BY kind"
sudo ls -A /srv/konto/test/data/uploads | grep -c -E 'beef|escribiendo'
```

El primer conteo dice `cfdi_xml|200` y `statement_pdf|2`; el `UPDATE` dice `UPDATE 1` (el PDF confirmado; el
descartado ya estaba vencido). El archivo `…beef.bin` imita uno cifrado sin registro y `.escribiendo-prueba`, una
escritura que no terminó; los dos con fecha de hace dos días.

**Comprobación:** en la lista del mantenimiento, «archivos subidos vencidos» dice `2`, «archivos sin registro
(huérfanos)» dice `1` y «temporales de escrituras truncas» dice `1`. El segundo conteo dice solo `cfdi_xml|200`: los XML de CFDI no se tocan
(tienen valor fiscal) y los PDF ya no están. El último comando dice `0`. Eso prueba que el mantenimiento, como root
con su única capacidad (`CAP_DAC_OVERRIDE`), borra dentro de la carpeta de `konto-test`.

## 6. Primer respaldo y prueba de restauración

### 6.1 Cómo funcionan los respaldos

El respaldo diario (`konto-<entorno>-backup.timer`) guarda en `/srv/konto/<entorno>/backups/<fecha>/` la base
(`pg_dump` en formato custom, `konto_<entorno>-<fecha>.dump.age`) y los archivos subidos (`uploads.tar.age`), los
dos cifrados con `age` para la llave pública de `owner.env`, además de un `MANIFEST` (solo metadatos) y sus sumas
SHA-256. Todo pasa por tuberías hacia `age`: nada sin cifrar se escribe en disco, ni siquiera de forma temporal.
Sin llave pública, el respaldo no corre.

Conserva **30 días** (D-088): la copia fuera del VPS la haces tú, a mano y cuando decidas (sección 9), y así hay
margen. Un fallo nunca borra respaldos anteriores, y nunca corren dos respaldos a la vez sobre la misma carpeta.
Al terminar bien deja la marca que el panel enseña en «Sistema», que avisa si el último respaldo correcto tiene más
de 26 horas.

Para restaurar hacen falta **dos llaves que no viven en el servidor**: la privada de `age` (abre el respaldo) y la
`KONTO_DATA_KEY` del entorno (sin ella los archivos subidos y los secretos de dos pasos no se leen). Las dos están
en tu gestor de contraseñas desde 1.6, 2.2 y 3.2.

### 6.2 Primer respaldo de pruebas

Bajo systemd, como el diario, con el `age` de Ubuntu. En el VPS:

```bash
sudo systemctl start konto-test-backup.service
sudo journalctl -u konto-test-backup.service -n 20 -o cat --no-pager
sudo ls -la /srv/konto/test/backups/
sudo ls -la /srv/konto/test/data/
sudo sh -c 'head -c 200 /srv/konto/test/backups/*/konto_test-*.dump.age' | head -1
```

**Comprobación:**

- El registro dice «… cifrado con age.», «Base respaldada y cifrada: konto_test-<fecha>.dump.age (… bytes,
  esquema versión 14, … tablas).», «Archivos subidos respaldados y cifrados: 200.», «Respaldo terminado:
  /srv/konto/test/backups/<fecha>» y «Respaldos con más de 30 días borrados: 0.». **Ninguna línea dice «AVISO»**:
  la marca del panel se reemplazó con el `mv -T` de Ubuntu.
- `backups/` tiene la carpeta del respaldo, de root con `drwx------`.
- `data/` tiene `backup-status.json` (un archivo normal, `-rw-r--r--`, de root) y ningún `.backup-status.*`
  suelto.
- El archivo de la base empieza con `age-encryption.org/v1`: sin la llave no se lee.

**El candado (`flock`).** Simula un respaldo en curso tomando el candado a mano, y lanza otro:

```bash
sudo -v
sudo flock /srv/konto/test/backups/.flock sleep 20 &
sleep 2
sudo systemctl start konto-test-backup.service; echo "código: $?"
sudo journalctl -u konto-test-backup.service --since '-1 min' -o cat --no-pager | grep ERROR
wait
sudo systemctl reset-failed konto-test-backup.service
sudo ls /srv/konto/test/backups/
```

`systemctl start` falla (código distinto de 0) y el registro dice «ERROR: Ya corre otro respaldo sobre
/srv/konto/test/backups.» y «… Los respaldos anteriores quedan intactos.». La carpeta sigue con el mismo respaldo
de antes. `reset-failed` limpia el estado fallido que dejó la prueba.

### 6.3 Prueba de restauración de pruebas

Descifra el respaldo más reciente, lo restaura en una base **temporal** y comprueba que quedó completo; nunca toca
`konto_test`. La llave privada se sube **solo a la memoria del VPS** y se borra al terminar.

**En la Mac**, pon la llave en un disco en memoria (como en 1.6): copia las tres líneas desde el gestor de
contraseñas y corre:

```bash
DISCO="$(hdiutil attach -nomount ram://8192 | awk '{print $1}')"
diskutil erasevolume HFS+ KontoLlave "$DISCO" >/dev/null
chmod 700 /Volumes/KontoLlave
(umask 077; pbpaste > /Volumes/KontoLlave/konto-respaldo.key); pbcopy < /dev/null
age-keygen -y /Volumes/KontoLlave/konto-respaldo.key
```

`age-keygen -y` imprime tu llave pública (`age1…`): la llave está completa.

**Con tu sesión SSH del VPS abierta** (en otra terminal), súbela desde la Mac a `/run/user/<tu número>` del VPS:

```bash
ssh USUARIO@IP_DEL_VPS 'umask 077 && cat > "/run/user/$(id -u)/konto-respaldo.key"' \
    < /Volumes/KontoLlave/konto-respaldo.key
```

`/run/user/<tu número>` es memoria (tmpfs), solo tuya (0700), y existe mientras tengas una sesión SSH abierta: al
cerrar la última se borra sola, con la llave adentro. Si el comando dice «No such file or directory», abre la
sesión SSH y repítelo.

En el VPS. El rol dueño no puede crear bases, así que la base temporal la crea `postgres`:

```bash
LLAVE="/run/user/$(id -u)/konto-respaldo.key"
ls -l "$LLAVE"
PG_PORT=5432
sudo -u postgres createdb --port "$PG_PORT" --template=template0 --encoding=UTF8 \
    --owner=konto_owner_test konto_test_restore_test
sudo konto-test restore-test --identity "$LLAVE"
```

`ls -l` muestra la llave con `-rw-------` y tu usuario.

**Comprobación:** la salida dice «Sumas SHA-256 correctas», «La llave privada descifra el respaldo.», «Esquema
versión 14 y N tablas, como en el original», lista las filas por tabla (compáralas a ojo con lo que ves en el
panel: un cliente, dos usuarios más el superadministrador…), «Archivos subidos descifrados y leídos: 200, como en
el original», «Prueba de restauración correcta» y «Base temporal konto_test_restore_test borrada». **No borres
todavía la llave**: se usa en 6.4.

### 6.4 Respaldo y restauración de producción

Igual que 6.2 y 6.3, con producción (la misma llave privada; la sesión SSH sigue abierta):

```bash
sudo systemctl start konto-prod-backup.service
sudo journalctl -u konto-prod-backup.service -n 20 -o cat --no-pager
sudo ls -la /srv/konto/prod/backups/ /srv/konto/prod/data/
sudo -u postgres createdb --port "$PG_PORT" --template=template0 --encoding=UTF8 \
    --owner=konto_owner_prod konto_prod_restore_test
sudo konto-prod restore-test --identity "$LLAVE"
rm -f "$LLAVE"
ls "$LLAVE"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto%' ORDER BY 1"
```

Y en la Mac, borra el disco en memoria con la llave:

```bash
diskutil eject KontoLlave
```

**Comprobación:**

- El respaldo dice «Respaldo terminado: /srv/konto/prod/backups/<fecha>», sin «AVISO». Como producción todavía no
  tiene archivos subidos, dice «No hay carpeta /srv/konto/prod/data/uploads: no hay archivos subidos que
  respaldar.».
- La restauración termina con «Prueba de restauración correcta» y «Base temporal konto_prod_restore_test
  borrada».
- `ls` dice que la llave ya no existe y la lista de bases trae solo `konto_prod` y `konto_test`.
- `diskutil` dice que expulsó «KontoLlave».

Repite esta prueba (6.3 o 6.4) cada mes y después de cada actualización.

### 6.5 «Sistema» en verde en cada entorno

En el panel de cada entorno, pestaña «Sistema», pulsa **Actualizar**.

**Comprobación**, en los dos:

- Versión `1.0.0` y el entorno correcto («Pruebas» o «Producción»); última migración `14`, sin «Migración
  esperada» en rojo.
- Herramientas para leer PDF: `pdftotext`, `pdftoppm` y `tesseract`, las tres «Encontrada» con su versión.
- Importaciones: ninguna atorada ni fallida.
- Disco: la carpeta de datos del entorno con su espacio libre, sin aviso de poco espacio.
- Respaldo: la fecha de 6.2 o 6.4, el archivo de la base con su tamaño y «Cifrado con age», sin avisos.
- Correo: el único aviso que queda es «no hay servidor de correo», esperado hasta que hagas la sección 8.

### 6.6 Espacio en disco

Con datos de prueba de tres años (unos 16,000 movimientos), la base respaldada pesa alrededor de 1 MB (D-088). Lo
que más pesa son los archivos subidos: los PDF de estados de cuenta solo viven 30 días después de confirmarse y los
XML de CFDI se quedan. Con unos 6 estados de cuenta al mes y 100 CFDI al mes, un respaldo pesa unos 15 MB el
primer año y unos 35 MB al tercero; los 30 respaldos, entre 0.5 y 1 GB por entorno. Por eso se piden 3 GB libres
para los dos. El uso real se ve así (En el VPS):

```bash
sudo du -sh /srv/konto/*/backups /srv/konto/*/data
df -h /srv
```

Revísalo cada pocos meses. Si el disco se llena, el panel avisa en «Sistema» con menos del 10 % libre; puedes
bajar `KONTO_BACKUP_KEEP_DAYS` en `owner.env` (sin reiniciar nada) después de descargar los respaldos a la Mac.

### 6.7 Etiqueta de la versión (en la Mac)

Con producción instalada y comprobada, crea la etiqueta `v1.0.0` sobre el commit que instalaste:

```bash
git log -1 --oneline
git tag -a v1.0.0 -m "Konto 1.0.0: pruebas y producción en el VPS"
git push origin v1.0.0
```

## 7. Instalar la app en iPhone y Android

Konto se instala como app desde el navegador, sin tienda. Solo guarda la estructura de la app: **sin conexión
abre, pero no muestra ningún dato** (dice que no se puede conectar). Instala la de **producción**
(`https://konto.sicrat.com`); la de pruebas solo si la necesitas, y entonces cámbiale el nombre a «Konto pruebas»
al agregarla (en iPhone el nombre se edita en el mismo paso).

**iPhone (Safari):**

1. Abre `https://konto.sicrat.com` en **Safari** (en otros navegadores de iPhone la opción puede no estar).
2. Toca el botón **Compartir** (el cuadro con la flecha hacia arriba).
3. Elige **Agregar a inicio** (si no aparece, desliza la lista hacia abajo y toca «Editar acciones»).
4. Deja el nombre «Konto» y toca **Agregar**.

**Android (Chrome):**

1. Abre `https://konto.sicrat.com` en **Chrome**.
2. Toca el menú **⋮** (arriba a la derecha).
3. Elige **Instalar aplicación** (en algunas versiones, «Agregar a pantalla principal») y confirma.

**Comprobación:** el ícono de Konto aparece en la pantalla de inicio y, al abrirlo, se ve sin la barra del
navegador; entras con tu contraseña y tu código de «Konto». Después de una actualización, la app toma la versión
nueva al cerrarla y abrirla otra vez.

Con esto termina la instalación. Lo que sigue es de consulta.

---

# Parte B — Consulta

Las secciones que sirven para los dos entornos empiezan definiendo `E` (y a veces `PUERTO`). Escribe la línea de
pruebas o la de producción según el entorno que vayas a tocar. Los comandos usan `${E:?}`: si se te olvidó definir
`E` (por ejemplo, en una sesión SSH nueva), la terminal se niega a correrlos en lugar de usar una ruta incompleta.

## 8. Configurar el correo

Konto funciona sin correo: los correos esperan en la cola sin gastar reintentos y vencen si pasan su vigencia
(invitación 48 horas, restablecimiento de contraseña 30 minutos, avisos 7 días); los vencidos quedan como fallidos
con «Venció sin enviarse» y una invitación vencida se vuelve a mandar desde el panel. Configurarlo **no necesita
compilar ni reinstalar**: son cinco variables de `config.env` y un reinicio. Hazlo primero en pruebas.

Del proveedor de correo necesitas: servidor SMTP, puerto (587 con STARTTLS o 465 con TLS directo), usuario,
contraseña y una dirección que te deje usar como remitente.

1. **Escribe los datos** en la configuración del entorno (En el VPS):

   ```bash
   E=test                    # producción: E=prod
   sudo nano /srv/konto/${E:?}/shared/config.env
   ```

   Llena las cinco variables (están explicadas en `config.env.example`):

   ```
   KONTO_SMTP_HOST=smtp.tu-proveedor.com
   KONTO_SMTP_PORT=587
   KONTO_SMTP_USER=avisos@tu-dominio.com
   KONTO_SMTP_PASSWORD=la-contraseña-del-buzón
   KONTO_SMTP_FROM=Konto <avisos@tu-dominio.com>
   ```

   En pruebas conviene un remitente que se distinga, por ejemplo `Konto pruebas <avisos@tu-dominio.com>`. La
   contraseña del buzón queda en `config.env`, solo de root. Escríbela tal cual, sin comillas. Si tiene comillas
   (`"` o `'`) o diagonal invertida (`\`), cámbiala en el proveedor por una sin esos caracteres: systemd (que
   arranca el worker) y la consola (`send-test-email`) los leen distinto, y el correo de prueba saldría bien
   aunque el worker no pudiera entrar.

2. **Reinicia el worker y la API** (la API decide al arrancar si «Reenviar invitación» enseña el enlace o lo manda
   por correo):

   ```bash
   sudo systemctl restart konto-${E:?}-worker.service konto-${E:?}-api.service
   ```

3. **Manda un correo de prueba**, directo, sin pasar por la cola:

   ```bash
   sudo konto-${E:?} admin send-test-email --to TU_CORREO
   ```

**Comprobación:** el comando dice «Correo de prueba enviado a TU_CORREO por servidor:puerto.» y el correo llega
(revisa también el correo no deseado); su asunto dice el entorno. `sudo journalctl -u konto-${E:?}-worker.service
-n 10 --no-pager` ya no avisa que falta el servidor de correo. En el panel, «Sistema» muestra el servidor SMTP y
«Correo» ya no tiene el aviso; los pendientes vigentes salen en el siguiente minuto.

Si falla, el comando explica el error. Lo más común: el proveedor del VPS bloquea el puerto (prueba el otro, 587 o
465), usuario o contraseña equivocados, o un remitente que el proveedor no permite.

**SPF, DKIM y DMARC.** Para que los avisos no caigan en correo no deseado, el dominio del remitente debe autorizar
a tu proveedor. Se configuran en el DNS de ese dominio, con los valores que da el proveedor:

- **SPF**: un registro TXT en el dominio que lista quién puede mandar a su nombre, por ejemplo
  `v=spf1 include:_spf.tu-proveedor.com ~all`. Solo puede haber **uno** por dominio: si ya existe, agrega el
  `include:` del proveedor al que ya tienes.
- **DKIM**: uno o varios registros (TXT o CNAME) con la llave pública con la que el proveedor firma los correos.
- **DMARC**: un TXT en `_dmarc.tu-dominio.com`. Empieza con `v=DMARC1; p=none; rua=mailto:TU_CORREO` (solo
  informa) y, cuando los informes salgan bien unas semanas, cambia a `p=quarantine`.

Para comprobarlo, manda el correo de prueba a una cuenta de Gmail y abre «Mostrar original»: SPF, DKIM y DMARC
deben decir `PASS`.

## 9. Descargar respaldos a la Mac

Los respaldos viven en el mismo VPS: si se pierde el VPS, se pierden con él. Descárgalos a la Mac cuando decidas
(el VPS guarda 30 días). Van **cifrados**: sin la llave privada, quien tenga la copia no puede leerlos. Aun así son
datos personales: nunca los pongas en el repositorio ni junto a las llaves.

**1. Empaqueta el respaldo en el VPS.** La carpeta de respaldos es solo de root, así que primero se copia a tu
carpeta. En el VPS:

```bash
E=prod                       # pruebas: E=test
FECHA="$(sudo ls /srv/konto/${E:?}/backups | grep -E '^[0-9]{8}T[0-9]{6}Z$' | tail -1)"
echo "$FECHA"
sudo tar -C /srv/konto/${E:?}/backups -cf ~/konto-${E:?}-${FECHA:?}.tar "$FECHA"
sudo chown "$USER": ~/konto-${E:?}-${FECHA:?}.tar
chmod 600 ~/konto-${E:?}-${FECHA:?}.tar
sha256sum ~/konto-${E:?}-${FECHA:?}.tar
```

`FECHA` es el respaldo más reciente (para otro, escribe su fecha de `sudo ls /srv/konto/${E:?}/backups`). Deja a la
vista la suma que imprime `sha256sum`.

**2. Cópialo a la Mac y comprueba que llegó completo.** En la Mac (cambia `FECHA` por la que salió en el VPS):

```bash
E=prod; FECHA=20261218T091500Z
mkdir -p -m 700 ~/RespaldosKonto/${E:?}
scp USUARIO@IP_DEL_VPS:konto-${E:?}-${FECHA:?}.tar ~/RespaldosKonto/${E:?}/
shasum -a 256 ~/RespaldosKonto/${E:?}/konto-${E:?}-${FECHA:?}.tar
tar -xf ~/RespaldosKonto/${E:?}/konto-${E:?}-${FECHA:?}.tar -C ~/RespaldosKonto/${E:?}
(cd ~/RespaldosKonto/${E:?}/${FECHA:?} && shasum -a 256 -c SHA256SUMS)
```

**Comprobación:** la suma de `shasum` es **la misma** que imprimió el VPS (el archivo llegó completo y sin cambios)
y `shasum -c` dice `OK` para cada archivo del respaldo. Entonces borra la copia del VPS:

```bash
ssh USUARIO@IP_DEL_VPS "rm ~/konto-${E:?}-${FECHA:?}.tar"
```

**3. Prueba que se restaura en la Mac.** Se restaura en una base temporal del clúster local de desarrollo
(`scripts/dev-db.sh`), con la llave privada en un disco en memoria, y se borra al terminar. En la Mac, desde la
carpeta del repositorio, copia las tres líneas de la llave desde el gestor de contraseñas y corre:

```bash
scripts/dev-db.sh start
DISCO="$(hdiutil attach -nomount ram://8192 | awk '{print $1}')"
diskutil erasevolume HFS+ KontoLlave "$DISCO" >/dev/null
chmod 700 /Volumes/KontoLlave
(umask 077; pbpaste > /Volumes/KontoLlave/konto-respaldo.key); pbcopy < /dev/null
deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env restore-test \
    --identity /Volumes/KontoLlave/konto-respaldo.key --from ~/RespaldosKonto/${E:?}/${FECHA:?} --no-owner
diskutil eject KontoLlave
```

`--no-owner` restaura sin los dueños ni los permisos de los roles del VPS (`konto_owner_prod`, `konto_app_prod`),
que en la Mac no existen; las políticas de seguridad por fila sí se restauran.

**Comprobación:** la salida termina con «Prueba de restauración correcta» y «Base temporal
konto_dev_restore_test borrada», con las filas por tabla y los archivos subidos del respaldo. `diskutil` dice que
expulsó «KontoLlave»: la llave no quedó en el disco de la Mac. En la Mac, `age` 1.3 o posterior avisa «the encrypted
file could be decrypted by a future quantum computer» por usar llaves clásicas: es esperado (1.6).

Para leer los archivos subidos (no solo comprobarlos) haría falta además la `KONTO_DATA_KEY` del entorno: eso solo
pasa en una restauración de verdad (12.4).

## 10. Actualizar a una versión nueva

Siempre **primero en pruebas** y, cuando ahí funcione bien (al menos un día de uso), en producción. Antes, lee las
notas de la versión nueva en `CHANGELOG.md` y `AVANCE.md` (migraciones, pasos especiales, si cambió el sitio de
Nginx).

**1. En la Mac:** compila, copia y verifica el paquete nuevo como en 1.7, con la versión nueva en los nombres
(`konto-X.Y.Z-linux-amd64`).

**2. Revisa la cola de correo** del entorno: en el panel, «Correo» → «Pendientes». Con correo configurado y
pendientes, espera a que salgan. Sin correo configurado, los pendientes se quedan en la cola, cifrados con la misma
llave, y siguen esperando después.

**3. Detén Konto y respalda.** En el VPS, dentro de la carpeta del paquete nuevo:

```bash
E=test; PUERTO=8720          # producción: E=prod; PUERTO=8721
cd ~/konto-X.Y.Z-linux-amd64
sudo systemctl stop konto-${E:?}-worker.service konto-${E:?}-api.service
sudo systemctl start konto-${E:?}-backup.service
sudo journalctl -u konto-${E:?}-backup.service --since '-10 min' -o cat --no-pager | grep -E 'ERROR|AVISO|terminado'
```

Konto queda fuera de línea unos minutos. El registro debe decir «Respaldo terminado» sin ningún «ERROR» ni
«AVISO». Si falla, **no sigas**:
arranca de nuevo los servicios (paso 6) y revisa el error.

**4. Instala**, guardando lo anterior por si hay que volver:

```bash
sudo cp -p /srv/konto/${E:?}/bin/konto /srv/konto/${E:?}/bin/konto.anterior
sudo cp -p /srv/konto/${E:?}/bin/konto-backup.sh /srv/konto/${E:?}/bin/konto-backup.sh.anterior
sudo install -o root -g root -m 0755 konto konto-backup.sh /srv/konto/${E:?}/bin/
sudo install -o root -g root -m 0755 ${E:?}/konto-${E:?} /usr/local/bin/konto-${E:?}
sudo install -o root -g root -m 0644 ${E:?}/systemd/konto-${E:?}-* /etc/systemd/system/
sudo systemctl daemon-reload
SITIO="$(basename ${E:?}/nginx/*.conf .conf)"
sudo diff ${E:?}/nginx/${SITIO:?}.conf /etc/nginx/sites-available/${SITIO:?} && echo "El sitio de Nginx no cambió"
```

Si `diff` muestra diferencias (además de las líneas `listen [::]` que hayas borrado en 2.7), el sitio cambió:
instálalo, vuelve a borrar esas líneas si las habías borrado (el `sed` de 2.7), y recárgalo:

```bash
sudo install -o root -g root -m 0644 ${E:?}/nginx/${SITIO:?}.conf /etc/nginx/sites-available/${SITIO:?}
sudo nginx -t && sudo systemctl reload nginx
```

**5. Migra:**

```bash
sudo konto-${E:?} migrate
```

**6. Arranca y comprueba:**

```bash
sudo systemctl start konto-${E:?}-api.service konto-${E:?}-worker.service
konto-${E:?} version
curl -s http://127.0.0.1:${PUERTO:?}/api/v1/health; echo
systemctl status konto-${E:?}-api.service konto-${E:?}-worker.service --no-pager
systemctl list-timers "konto-${E:?}-*" --no-pager
```

**Comprobación:** la versión y la salud dicen la versión nueva, los servicios están `active (running)` y los
temporizadores siguen programados. En el panel, «Sistema» muestra la versión y la migración nuevas, iguales a las
esperadas, sin avisos nuevos. Corre la prueba de restauración (6.3) con el respaldo del paso 3. Si algo sale mal,
ve a 12.3.

Cuando el entorno lleve unos días bien, borra lo anterior:
`sudo rm /srv/konto/${E:?}/bin/konto.anterior /srv/konto/${E:?}/bin/konto-backup.sh.anterior`.

## 11. Crear los perfiles de tus bancos

Konto lee los estados de cuenta en PDF con un **perfil de lectura** por formato de banco. Cómo crearlos, probarlos y
publicarlos está en [`docs/PERFILES_DE_LECTURA.md`](PERFILES_DE_LECTURA.md). Para tus bancos:

1. Hazlo en **`konto-test`**, con tus estados de cuenta reales, **en el probador**: «Panel → Catálogo» para dar de
   alta el banco, «Panel → Perfiles» para crear el perfil y, en su detalle, **Probador** → **Leer el PDF**. El
   probador **no guarda el PDF**: extrae el texto y lo conserva solo en memoria, una hora como máximo. No subas
   estados de cuenta reales a «Importaciones» de pruebas: eso sí los guarda.
2. Cuando el perfil lea bien todos tus estados de cuenta de ese banco (con y sin escaneo, si los tienes), publícalo
   en pruebas y pulsa **Exportar**: baja un JSON con el nombre, el banco, la clase, las notas y las reglas, sin
   ningún dato del estado de cuenta.
3. En **producción**, da de alta el banco en el catálogo con el **mismo nombre corto**, pulsa **Importar** en la
   lista de perfiles y elige el JSON. El perfil llega sin publicar: pruébalo en el probador de producción con un
   estado de cuenta y publícalo.

Los estados de cuenta reales nunca van al repositorio ni se mandan para pedir ayuda. **Copiar el texto**, en el
probador, sí trae los datos del estado de cuenta: la sección 5 de `PERFILES_DE_LECTURA.md` explica cómo
cambiarlos por otros inventados antes de compartirlo.

## 12. Si algo falla

### 12.1 Dónde ver qué pasó

| Qué | Comando (En el VPS) |
| --- | --- |
| Estado de los servicios | `systemctl status 'konto-*' --no-pager` |
| Registro de la API o del worker | `sudo journalctl -u konto-test-api.service -n 50 --no-pager` (o `-worker`, o `konto-prod-…`) |
| Registro del respaldo o del mantenimiento | `sudo journalctl -u konto-prod-backup.service -n 30 -o cat --no-pager` |
| Siguiente corrida de los temporizadores | `systemctl list-timers 'konto-*' --no-pager` |
| Peticiones que llegaron a Nginx | `sudo tail -n 50 /var/log/nginx/konto-prod.access.log` |
| Errores de Nginx | `sudo tail -n 50 /var/log/nginx/konto-prod.error.log` y `sudo nginx -t` |
| Estado general | En el panel, «Sistema» y «Correo» |

Konto explica sus errores en español. Cada petición de la API queda en el registro con su `request_id` (el mismo que
el navegador recibe en el encabezado `X-Request-Id`), su ruta, su código y su duración; nunca con cookies,
contraseñas ni contenido.

### 12.2 Problemas comunes

- **Un servicio no arranca:** su registro dice qué variable falta o qué no pudo abrir. «Failed to set up mount
  namespacing» significa que falta una carpeta de 1.5.
- **La página responde 502:** la API del entorno no está corriendo o no escucha en su puerto
  (`systemctl status konto-prod-api.service`; `sudo ss -ltnp | grep 872`).
- **«Demasiados intentos seguidos»** al iniciar sesión: Nginx frena ráfagas de más de 20 intentos seguidos por IP;
  espera un minuto. Si dice que la cuenta está bloqueada, es el límite de Konto (5 fallos, 15 minutos); el
  superadministrador puede desbloquearla desde el panel.
- **El panel dice que el respaldo está atrasado:** el registro del respaldo explica el error; corrígelo y lánzalo a
  mano (`sudo systemctl start konto-prod-backup.service`).
- **«Ya corre otro respaldo»:** otro respaldo del mismo entorno no ha terminado (el diario, o uno a mano). Espera y
  repite. El candado lo suelta el sistema cuando el proceso termina, aunque sea a la fuerza: nunca queda uno viejo.
- **«Falta KONTO_BACKUP_AGE_RECIPIENT»:** el respaldo no corre sin llave pública. Agrégala a `owner.env` (2.3).
- **«age no aceptó las llaves…» con una llave `age1pq1…`:** es post-cuántica y el `age` de Ubuntu 24.04 no la
  entiende. Genera otro par con `age-keygen -pq=false` (1.6) y cambia la llave pública en los dos `owner.env`. Los
  respaldos anteriores siguen abriéndose con la llave privada anterior: no la borres del gestor hasta que pasen 30
  días.
- **«No such file or directory» al subir la llave a `/run/user/…`:** esa carpeta solo existe mientras tienes una
  sesión SSH abierta en el VPS. Abre la sesión en otra terminal y repite el `ssh … cat >` desde la Mac.
- **«La llave … no abre …» en la prueba de restauración:** la llave privada no corresponde a ninguna de las
  públicas del respaldo (están en su `MANIFEST`, línea `recipients=`). Compara con `age-keygen -y` sobre la llave del
  disco en memoria.
- **El disco se está llenando:** `sudo du -sh /srv/konto/*/backups /srv/konto/*/data` dice qué crece (6.6).
- **Olvidé la contraseña del superadministrador:** «¿Olvidaste tu contraseña?» manda el enlace por correo, así
  que hace falta el correo configurado (sección 8). La consola no restablece contraseñas. Si mientras tanto
  necesitas el panel, crea otro superadministrador con otro correo
  (`sudo konto-prod admin create-superadmin --email OTRO_CORREO --name "Tu nombre"`, como en 5.2).
- **Se perdió el teléfono con la app de dos pasos:** entra con un código de recuperación, o
  `sudo konto-prod admin reset-2fa --email TU_CORREO`.
- **ADEL POS Cloud dejó de responder igual:** quita los sitios de Konto de Nginx mientras se revisa
  (`sudo rm /etc/nginx/sites-enabled/zz-konto*.sicrat.com && sudo nginx -t && sudo systemctl reload nginx`) y compara
  otra vez con 4. Konto no toca nada más que ADEL POS Cloud use.

### 12.3 Volver a la versión anterior

Después de una actualización (sección 10):

- **Si todavía no migraste** (paso 5), o si la migración no cambió la base: vuelve al binario y al script
  anteriores y arranca.

  ```bash
  E=prod                       # o test
  sudo systemctl stop konto-${E:?}-worker.service konto-${E:?}-api.service
  sudo cp -p /srv/konto/${E:?}/bin/konto.anterior /srv/konto/${E:?}/bin/konto
  sudo cp -p /srv/konto/${E:?}/bin/konto-backup.sh.anterior /srv/konto/${E:?}/bin/konto-backup.sh
  sudo systemctl start konto-${E:?}-api.service konto-${E:?}-worker.service
  konto-${E:?} version
  ```

  Las unidades y la envoltura del paquete anterior se reinstalan igual, desde su carpeta (paso 4 de la sección 10).

- **Si ya migraste:** la base tiene el esquema nuevo y el binario anterior no arranca con ella («la base está en
  la versión … y este binario espera la …: la base es más nueva»). El orden importa:
  1. Vuelve primero al binario y al script anteriores (los dos `cp` de arriba, con los servicios detenidos, sin
     arrancarlos), y a la envoltura y las unidades del paquete anterior.
  2. Después restaura el respaldo del paso 3 de la sección 10 con 12.4. Así el `migrate` del paso 7 de 12.4 corre
     con el binario anterior y dice que la base ya estaba al día; con el binario nuevo, la volvería a migrar.

### 12.4 Restaurar un respaldo en el VPS (emergencia)

Solo si se perdió o dañó la base de un entorno. **Sustituye la base** por la del respaldo: se pierde lo que se
capturó después de él. La base dañada no se borra: se aparta con otro nombre, para volver a ella si algo falla.
Necesitas la llave privada de los respaldos y la misma `KONTO_DATA_KEY` de cuando se hizo el respaldo (si
`config.env` sigue intacto, ya la tiene).

Ve bloque por bloque. Cada uno tiene su comprobación: si no sale como dice, **detente** y sigue «Volver atrás», al
final de esta sección.

**1. Sube la llave privada** a la memoria del VPS, con tu sesión SSH abierta en otra terminal: disco en memoria en
la Mac y `ssh … cat >` como en 6.3.

**2. Elige el respaldo** y comprueba que el respaldo y la llave están. En el VPS:

```bash
E=prod                       # o test
PG_PORT=5432
sudo ls /srv/konto/${E:?}/backups
RESPALDO=/srv/konto/${E:?}/backups/20261215T090000Z    # cambia la fecha por la del respaldo a restaurar
LLAVE="/run/user/$(id -u)/konto-respaldo.key"
sudo test -f "$RESPALDO/MANIFEST" && test -f "$LLAVE" && echo "Respaldo y llave listos"
```

**Comprobación:** dice «Respaldo y llave listos».

**3. Detén Konto y prueba el respaldo** en una base temporal (6.3). Funciona aunque la base del entorno ya no
exista: el script consulta entonces la base `postgres`.

```bash
sudo systemctl stop konto-${E:?}-worker.service konto-${E:?}-api.service
sudo -u postgres createdb --port "$PG_PORT" --template=template0 --encoding=UTF8 \
    --owner=konto_owner_${E:?} konto_${E:?}_restore_test
sudo konto-${E:?} restore-test --identity "${LLAVE:?}" --from "${RESPALDO:?}"
```

**Comprobación:** termina con «Prueba de restauración correcta». Hasta aquí la base del entorno no se ha tocado.

**4. Aparta la base dañada** (si existe) **y crea una vacía:**

```bash
APARTADA="konto_${E:?}_danada_$(date -u +%Y%m%d%H%M%S)"
if sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT 1 FROM pg_database WHERE datname = 'konto_${E:?}'" \
    | grep -qx 1; then
    sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 \
        -c "ALTER DATABASE konto_${E:?} RENAME TO $APARTADA"
fi
sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 \
    -c "CREATE DATABASE konto_${E:?} OWNER konto_owner_${E:?} ENCODING 'UTF8' TEMPLATE template0" \
    -c "REVOKE ALL ON DATABASE konto_${E:?} FROM PUBLIC" \
    -c "GRANT CONNECT ON DATABASE konto_${E:?} TO konto_app_${E:?}"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto_${E:?}%'"
```

**Comprobación:** la lista trae `konto_<entorno>` y, si la base dañada existía, `konto_<entorno>_danada_<fecha>`. Si
PostgreSQL dice que la base está en uso, revisa que la API y el worker estén detenidos (paso 3).

**5. Restaura la base.** `age` lee el respaldo con `sudo` y le pasa la base descifrada a `pg_restore` por una
tubería (nada descifrado se escribe en disco), en una sola transacción:

```bash
DUMP="$(sudo find "${RESPALDO:?}" -maxdepth 1 -name "konto_${E:?}-*.dump.age")"
echo "$DUMP"
(
    set -o pipefail
    sudo age -d -i "${LLAVE:?}" "${DUMP:?}" \
        | sudo -u postgres pg_restore --port "$PG_PORT" --exit-on-error --single-transaction --dbname "konto_${E:?}"
) && echo "Base restaurada"
```

**Comprobación:** muestra la ruta del `.dump.age` y dice «Base restaurada».

**6. Restaura los archivos subidos**, si el respaldo los trae. Siguen cifrados con `KONTO_DATA_KEY`, como antes; la
carpeta actual se aparta:

```bash
if sudo test -f "${RESPALDO:?}/uploads.tar.age"; then
    sudo test ! -e /srv/konto/${E:?}/data/uploads \
        || sudo mv /srv/konto/${E:?}/data/uploads "/srv/konto/${E:?}/data/uploads.antes-de-${APARTADA:?}"
    (
        set -o pipefail
        sudo age -d -i "${LLAVE:?}" "${RESPALDO:?}/uploads.tar.age" | sudo tar -C /srv/konto/${E:?}/data -xf -
    ) && sudo chown -R konto-${E:?}:konto-${E:?} /srv/konto/${E:?}/data/uploads && echo "Archivos subidos restaurados"
else
    echo "El respaldo no trae archivos subidos"
fi
```

**Comprobación:** dice «Archivos subidos restaurados» o «El respaldo no trae archivos subidos».

**7. Borra la llave y arranca Konto:**

```bash
rm -f "${LLAVE:?}"
sudo konto-${E:?} migrate
sudo systemctl start konto-${E:?}-api.service konto-${E:?}-worker.service
```

Y en la Mac, `diskutil eject KontoLlave`.

**Comprobación:** `migrate` dice que la base está al día, los servicios arrancan, en el panel ves los datos de la
fecha del respaldo y `ls "$LLAVE"` dice que la llave ya no existe. Cuando confirmes que todo está bien (unos días
después), borra la base y la carpeta apartadas:

```bash
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto_${E:?}_danada_%'"
APARTADA=konto_prod_danada_20261215090000      # cambia por el nombre que salió en la lista
sudo -u postgres dropdb --port "$PG_PORT" "$APARTADA"
sudo rm -rf "/srv/konto/${E:?}/data/uploads.antes-de-$APARTADA"
```

**Volver atrás** si falla el paso 4, 5 o 6. La base nueva se descarta y la apartada recupera su nombre. El bloque
solo borra algo si la base apartada existe: si el paso 4 falló antes de apartarla, o si en ese paso no existía la
base del entorno, no toca nada y lo dice. Si cerraste la sesión SSH, define antes `E`, `PG_PORT`, `LLAVE` y
`APARTADA` (con el nombre `konto_<entorno>_danada_<fecha>` que da la lista del paso 4).

```bash
if [ -n "${APARTADA:-}" ] && sudo -u postgres psql --port "$PG_PORT" \
    -Atc "SELECT 1 FROM pg_database WHERE datname = '$APARTADA'" | grep -qx 1; then
    sudo -u postgres dropdb --port "$PG_PORT" --if-exists konto_${E:?}
    sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 -c "ALTER DATABASE $APARTADA RENAME TO konto_${E:?}"
    echo "La base original volvió a su nombre"
else
    echo "No hay base apartada: no se borró nada"
fi
if [ -n "${APARTADA:-}" ] && sudo test -d "/srv/konto/${E:?}/data/uploads.antes-de-$APARTADA"; then
    sudo rm -rf /srv/konto/${E:?}/data/uploads
    sudo mv "/srv/konto/${E:?}/data/uploads.antes-de-$APARTADA" /srv/konto/${E:?}/data/uploads
fi
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto_${E:?}%'"
rm -f "${LLAVE:?}"
sudo systemctl start konto-${E:?}-api.service konto-${E:?}-worker.service
```

**Comprobación:** dice «La base original volvió a su nombre» y la lista trae `konto_<entorno>` sin ninguna
`…_danada_…`; o dice «No hay base apartada: no se borró nada» y la lista trae la base del entorno como estaba. Si
la lista no trae `konto_<entorno>`, no arranques nada más: revisa el error del paso que falló y repite desde el
paso 4, quizá con otro respaldo.

### 12.5 Pedir ayuda sin exponer secretos

Si traes un problema a una sesión nueva de Claude Code, copia:

- el número de paso de esta guía, el comando que corriste y lo que imprimió;
- `konto-test version` (o `konto-prod`) y `systemctl status 'konto-*' --no-pager`;
- las últimas líneas del registro del servicio que falla (`sudo journalctl -u … -n 50 -o cat --no-pager`);
- si es de Nginx, `sudo nginx -t` y las líneas del sitio de Konto del registro de errores;
- la configuración **sin secretos**, así:

  ```bash
  sudo sed -E 's/^(KONTO_[A-Z_]*(PASSWORD|KEY|DATABASE_URL))=.+/\1=(oculto)/' /srv/konto/prod/shared/config.env
  ```

**Nunca copies:** el contenido completo de `config.env` u `owner.env`, ninguna `KONTO_DATA_KEY`, la llave privada de
`age`, contraseñas, enlaces de invitación o de restablecimiento, códigos de dos pasos o de recuperación, respaldos,
estados de cuenta ni XML de CFDI reales, ni la salida completa de `nginx -T` (trae la configuración de ADEL POS
Cloud). Los registros de Konto no traen secretos, pero sí direcciones IP y correos: revisa antes de pegarlos.
