# Despliegue de Konto en el VPS — entorno de pruebas (Ubuntu 24.04)

Guía para instalar Konto en `https://konto-test.sicrat.com`, en el mismo VPS de ADEL POS Cloud, sin tocar sus
bases, servicios ni sitios. Cada paso trae los comandos para copiar y una **comprobación**: no pases al
siguiente si la comprobación no sale como dice.

Lo corre el propietario. Claude Code escribió la guía y los archivos de `deploy/`, pero no entra al VPS.

## Contenido

1. [Antes de empezar](#1-antes-de-empezar)
2. [DNS](#2-dns)
3. [Programas del sistema](#3-programas-del-sistema)
4. [Usuario de sistema y carpetas](#4-usuario-de-sistema-y-carpetas)
5. [Compilar en la Mac, copiar y verificar](#5-compilar-en-la-mac-copiar-y-verificar)
6. [Instalar los archivos](#6-instalar-los-archivos)
7. [Secretos, configuración y base de datos](#7-secretos-configuración-y-base-de-datos)
8. [Migrar la base](#8-migrar-la-base)
9. [Servicios y temporizadores](#9-servicios-y-temporizadores)
10. [Nginx y certificado](#10-nginx-y-certificado)
11. [Superadministrador](#11-superadministrador)
12. [Verificación final](#12-verificación-final)
13. [Respaldos y prueba de restauración](#13-respaldos-y-prueba-de-restauración)
14. [Instalar la app en el celular (PWA)](#14-instalar-la-app-en-el-celular-pwa)
15. [Configurar el correo después](#15-configurar-el-correo-después)
16. [Actualizar a una versión nueva](#16-actualizar-a-una-versión-nueva)
17. [Restaurar de verdad (emergencia)](#17-restaurar-de-verdad-emergencia)
18. [Problemas comunes](#18-problemas-comunes)

## 1. Antes de empezar

**Necesitas:**

- Acceso por SSH al VPS con un usuario que pueda usar `sudo`.
- La Mac con el repositorio de Konto en la versión a instalar (etiqueta `v0.6.0`), Go y Node.js.
- Acceso al panel del DNS de `sicrat.com`.
- Un gestor de contraseñas (o un lugar seguro **fuera del VPS**) para guardar la llave de cifrado y la llave
  privada de los respaldos.
- `age` en la Mac (`brew install age`), para generar las llaves de los respaldos.

**Cómo queda instalado:**

| Qué | Dónde | Dueño y permisos |
| --- | --- | --- |
| Binario y script de respaldo | `/srv/konto/test/bin/` | root, 0755 |
| Configuración (`config.env`, `owner.env`) | `/srv/konto/test/shared/` | root, 0700 la carpeta y 0600 los archivos |
| Archivos subidos (cifrados) y marca del respaldo | `/srv/konto/test/data/` | `konto-test`, 0700 |
| Respaldos (cifrados con `age`) | `/srv/konto/test/backups/` | root, 0700 |
| Envoltura de la consola | `/usr/local/bin/konto-test` | root, 0755 |
| Servicios y temporizadores | `/etc/systemd/system/konto-test-*` | root, 0644 |
| Sitio de Nginx | `/etc/nginx/sites-available/konto-test.sicrat.com` | root, 0644 |
| Base de datos | `konto_test` en el clúster PostgreSQL 18 existente | roles `konto_owner_test` y `konto_app_test` |

La API escucha solo en `127.0.0.1:8720`; a internet sale únicamente por Nginx. La API y el worker corren como
`konto-test` y nunca ven `owner.env`. El mantenimiento y el respaldo corren como root, sin capacidades o casi,
para que la conexión del rol dueño y los respaldos queden fuera del alcance del usuario de la API (D-053).

**Convenciones:** los bloques que dicen «En la Mac» se corren en la terminal de la Mac, desde la carpeta del
repositorio; los que dicen «En el VPS», en una sesión SSH. Cambia `USUARIO@IP_DEL_VPS` por tu usuario y la IP del
VPS. **Haz los pasos 7 y 8 en la misma sesión SSH**: guardan contraseñas en variables de la terminal que se
pierden al cerrarla.

## 2. DNS

En el panel del DNS de `sicrat.com`, crea un registro **A** con nombre `konto-test` que apunte a la IP pública del
VPS (la misma de ADEL POS Cloud). Si el VPS tiene IPv6 y ADEL POS Cloud usa un registro **AAAA**, crea también uno
para `konto-test`.

**Comprobación** (En la Mac; puede tardar unos minutos en propagarse):

```bash
dig +short konto-test.sicrat.com
```

Debe responder la IP del VPS.

## 3. Programas del sistema

En el VPS:

```bash
sudo apt update
sudo apt install poppler-utils tesseract-ocr tesseract-ocr-spa age
```

`poppler-utils` trae `pdftotext` y `pdftoppm`; `tesseract-ocr` y `tesseract-ocr-spa` leen estados de cuenta
escaneados. Los usan el worker (la cola de importaciones) y la API (el probador de perfiles del panel, que lee el
PDF de prueba en su `/tmp` privado y no lo guarda). `age` cifra los respaldos: sin él, el respaldo no corre.

PostgreSQL 18, Nginx y Certbot ya los instaló ADEL POS Cloud. Revisa que estén:

```bash
pdftotext -v 2>&1 | head -1
tesseract --list-langs 2>&1 | grep -x spa
age --version
pg_lsclusters
ls /usr/lib/postgresql/18/bin/pg_dump
nginx -v
sudo certbot plugins 2>/dev/null | grep -i nginx
```

**Comprobación:** `pdftotext` dice su versión; `tesseract` lista `spa`; `age` dice su versión (Ubuntu 24.04 trae
la 1.1.1); `pg_lsclusters` muestra un clúster `18`
en línea (`online`) — **anota su puerto** (columna `Port`, normalmente 5432); existe `pg_dump` de la versión 18;
Nginx dice su versión, y Certbot lista el complemento `nginx`. Si falta Certbot con Nginx:
`sudo apt install certbot python3-certbot-nginx`.

## 4. Usuario de sistema y carpetas

En el VPS:

```bash
sudo useradd --system --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin konto-test
sudo install -d -o root -g root -m 0755 /srv/konto /srv/konto/test /srv/konto/test/bin
sudo install -d -o root -g root -m 0700 /srv/konto/test/shared /srv/konto/test/backups
sudo install -d -o konto-test -g konto-test -m 0700 /srv/konto/test/data
```

**Comprobación:**

```bash
id konto-test
sudo ls -la /srv/konto/test
```

`id` muestra el usuario y su grupo `konto-test`. La lista muestra `bin` (root, `drwxr-xr-x`), `shared` y
`backups` (root, `drwx------`) y `data` (`konto-test`, `drwx------`).

## 5. Compilar en la Mac, copiar y verificar

Averigua la arquitectura del VPS:

```bash
uname -m
```

`x86_64` es `amd64` y `aarch64` es `arm64`. En los comandos de abajo se usa `amd64`; cámbialo si tu VPS es
`arm64`.

En la Mac, desde la carpeta del repositorio, en la versión a instalar:

```bash
git status                        # sin cambios pendientes
git describe --tags               # debe decir v0.6.0
scripts/build.sh --vps amd64
scp bin/konto-0.6.0-linux-amd64.tar.gz bin/konto-0.6.0-linux-amd64.tar.gz.sha256 USUARIO@IP_DEL_VPS:~/
```

`scripts/build.sh` imprime al final la suma SHA-256 del paquete: **déjala a la vista**.

En el VPS:

```bash
cd ~
sha256sum -c konto-0.6.0-linux-amd64.tar.gz.sha256
cat konto-0.6.0-linux-amd64.tar.gz.sha256
tar -xzf konto-0.6.0-linux-amd64.tar.gz
cd konto-0.6.0-linux-amd64
sha256sum -c SHA256SUMS
```

**Comprobación:** `sha256sum -c` dice `OK` para el paquete y para cada archivo de adentro, y la suma que muestra
`cat` es **la misma** que imprimió la Mac (el archivo `.sha256` viaja junto con el paquete: solo compararla con
la de la Mac prueba que nadie lo cambió en el camino).

## 6. Instalar los archivos

En el VPS, dentro de `~/konto-0.6.0-linux-amd64`:

```bash
sudo install -o root -g root -m 0755 konto konto-backup.sh /srv/konto/test/bin/
sudo install -o root -g root -m 0755 konto-test /usr/local/bin/konto-test
sudo install -o root -g root -m 0644 systemd/konto-test-* /etc/systemd/system/
sudo install -o root -g root -m 0644 nginx/konto-test.sicrat.com.conf /etc/nginx/sites-available/konto-test.sicrat.com
sudo systemctl daemon-reload
```

El sitio de Nginx queda copiado pero **todavía no activo** (se activa en el paso 10, ya con certificado).

**Comprobación:**

```bash
konto-test version
sudo systemd-analyze verify /etc/systemd/system/konto-test-*.service /etc/systemd/system/konto-test-*.timer
```

`konto-test version` dice `0.6.0 (…)`. `systemd-analyze verify` no imprime nada, o solo avisos de otras unidades
del sistema que no son de Konto. Si menciona una de `konto-test-*`, revisa que copiaste los archivos tal cual.

## 7. Secretos, configuración y base de datos

### 7.1 Generar los secretos

En el VPS (las variables solo viven en esta sesión; no se escriben en el historial):

```bash
OWNER_PW="$(openssl rand -hex 24)"
APP_PW="$(openssl rand -hex 24)"
DATA_KEY="$(openssl rand -base64 32)"
PG_PORT=5432      # el puerto que anotaste con pg_lsclusters en el paso 3
```

### 7.2 Llaves que se guardan fuera del VPS

**La llave de cifrado de los datos.** `KONTO_DATA_KEY` cifra los archivos subidos, los secretos de la verificación en dos pasos y los correos que
esperan en la cola. La necesitan la API, `konto worker` y `konto admin reset-2fa`. **Sin ella esos datos no se
pueden leer, ni siquiera restaurando un respaldo**, y no se puede cambiar sin volver a cifrarlos.

```bash
echo "$DATA_KEY"
```

Cópiala **ahora** a tu gestor de contraseñas, con el nombre «Konto pruebas — KONTO_DATA_KEY». No la guardes en el
repositorio, ni en un correo, ni en otra carpeta del VPS. (Las contraseñas de la base no hace falta guardarlas:
si se pierden, se cambian con `ALTER ROLE`.)

**Las llaves de los respaldos.** Los respaldos se cifran con `age` para una llave **pública** que vive en el
servidor; solo la llave **privada** los abre, y esa nunca vive en el servidor. El par se genera **en la Mac**, no
en el VPS.

En la Mac (en otra terminal; la sesión SSH sigue abierta):

```bash
mkdir -p -m 700 ~/LlavesKonto
age-keygen -pq=false -o ~/LlavesKonto/konto-test-respaldo.key
cat ~/LlavesKonto/konto-test-respaldo.key
```

`-pq=false` pide una llave clásica (X25519): el `age` 1.1 de Ubuntu 24.04 no entiende las llaves post-cuánticas
(`age1pq1…`) que `age` 1.3 o posterior genera por omisión. Si tu `age-keygen` dice que no conoce `-pq`, es una
versión anterior: córrelo sin esa opción, que de por sí genera llaves clásicas.

El archivo tiene tres líneas: la fecha, `# public key: age1…` y la llave privada `AGE-SECRET-KEY-1…`. Copia **el
archivo completo** a tu gestor de contraseñas, junto a `KONTO_DATA_KEY`, con el nombre «Konto pruebas — llave
privada de respaldos (age)». Para restaurar hacen falta las dos: sin la llave privada no se abre el respaldo, y
sin `KONTO_DATA_KEY` no se leen los archivos subidos ni los secretos de dos pasos.

El archivo puede quedarse en la Mac (con el disco cifrado por FileVault) para las pruebas de restauración. Si
prefieres borrarlo, lo vuelves a crear desde el gestor cuando haga falta: copia el contenido y corre
`(umask 077; pbpaste > ~/LlavesKonto/konto-test-respaldo.key)`.

En la sesión SSH del VPS, guarda **solo la llave pública** (lo que sigue a `# public key: `):

```bash
AGE_RECIPIENT="age1…"      # pega aquí tu llave pública; nunca la que empieza con AGE-SECRET-KEY
```

Puedes cifrar a más de una llave pública (por ejemplo, una de reserva guardada en otro lugar): sepáralas con comas
y sin espacios. Cualquiera de sus llaves privadas abre el respaldo.

**Comprobación:** en la Mac, `age-keygen -y ~/LlavesKonto/konto-test-respaldo.key` imprime la misma llave pública
que pegaste en `AGE_RECIPIENT`, que empieza con `age1` y **no** con `age1pq1`.

### 7.3 Escribir la configuración

En el VPS. El contenido viaja por la entrada estándar, así que las contraseñas no aparecen en la lista de procesos.
Cada variable está explicada en `config.env.example` y `owner.env.example` (en la carpeta del paquete).

```bash
sudo install -o root -g root -m 0600 /dev/null /srv/konto/test/shared/config.env
sudo tee /srv/konto/test/shared/config.env >/dev/null <<EOF
# Konto, entorno de pruebas. Cada variable está explicada en deploy/config.env.example.
KONTO_ENV=test
KONTO_PUBLIC_URL=https://konto-test.sicrat.com
KONTO_LISTEN=127.0.0.1:8720
KONTO_DATABASE_URL=postgres://konto_app_test:${APP_PW}@127.0.0.1:${PG_PORT}/konto_test
KONTO_DATA_DIR=/srv/konto/test/data
KONTO_DATA_KEY=${DATA_KEY}

# Correo: vacío en el primer despliegue. Ver «Configurar el correo después» en la guía.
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
# Ver deploy/owner.env.example.
KONTO_OWNER_DATABASE_URL=postgres://konto_owner_test:${OWNER_PW}@127.0.0.1:${PG_PORT}/konto_test
KONTO_BACKUP_AGE_RECIPIENT=${AGE_RECIPIENT}
EOF
```

**Comprobación:**

```bash
sudo ls -la /srv/konto/test/shared
sudo grep -c '^KONTO_' /srv/konto/test/shared/config.env /srv/konto/test/shared/owner.env
```

Los dos archivos son de root con `-rw-------`. `config.env` tiene 15 variables y `owner.env`, 2. Además:

```bash
sudo grep -c '^KONTO_BACKUP_AGE_RECIPIENT=age1' /srv/konto/test/shared/owner.env
sudo grep -c 'AGE-SECRET-KEY' /srv/konto/test/shared/owner.env
```

El primero debe decir `1` (si dice `0`, la variable `AGE_RECIPIENT` estaba vacía: vuelve a definirla como en 7.2 y
repite este paso) y el segundo, `0`: en el servidor solo va la llave pública.

### 7.4 Crear la base y sus roles

En el VPS. Se crean en el clúster que ya existe, con nombres propios: no se toca ninguna base ni rol de ADEL POS
Cloud. Las tres primeras líneas evitan que PostgreSQL escriba las contraseñas en su registro.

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

`konto_owner_test` es dueño del esquema (lo usan `migrate`, `admin`, `maintenance` y el respaldo);
`konto_app_test` es el de la API y el worker: sin permisos de DDL y sujeto a seguridad por fila. Ninguno es
superusuario ni puede crear bases. Solo esos dos roles pueden conectarse a `konto_test`.

**Comprobación:**

```bash
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT rolname, rolsuper, rolcreatedb FROM pg_roles WHERE rolname LIKE 'konto%'"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname, pg_get_userbyid(datdba) FROM pg_database WHERE datname LIKE 'konto%'"
```

Deben salir `konto_app_test|f|f` y `konto_owner_test|f|f`, y `konto_test|konto_owner_test`. Las bases de ADEL
POS Cloud siguen como estaban (`sudo -u postgres psql -l`).

## 8. Migrar la base

En el VPS:

```bash
sudo konto-test migrate
```

**Comprobación:** dice `Base al día (versión 8). Permisos para el rol konto_app_test.` Si lo corres otra vez,
dice `La base ya estaba al día (versión 8).` Si falla la conexión, revisa el puerto y que copiaste bien los
pasos 7.3 y 7.4.

## 9. Servicios y temporizadores

En el VPS:

```bash
sudo systemctl enable --now konto-test-api.service konto-test-worker.service
sudo systemctl enable --now konto-test-maintenance.timer konto-test-backup.timer
```

**Comprobación:**

```bash
systemctl status konto-test-api.service konto-test-worker.service --no-pager
curl -s http://127.0.0.1:8720/api/v1/health; echo
sudo ss -ltnp | grep 8720
sudo journalctl -u konto-test-worker.service -n 5 --no-pager
systemctl list-timers 'konto-test-*' --no-pager
```

- Los dos servicios dicen `active (running)`.
- La salud responde `{"status":"ok","version":"0.6.0"}`.
- `ss` muestra `127.0.0.1:8720` (nunca `0.0.0.0:8720`): la API no se ve desde internet.
- El worker avisa, una sola vez, que «no hay servidor de correo configurado»: es lo esperado en el primer
  despliegue. Los correos esperan en la cola sin gastar reintentos.
- Los dos temporizadores aparecen con su siguiente corrida (mantenimiento 03:30 y respaldo 04:15, hora de
  Monterrey, con unos minutos al azar).

Para correr el mantenimiento a mano y ver qué hizo:

```bash
sudo systemctl start konto-test-maintenance.service
sudo journalctl -u konto-test-maintenance.service -n 15 --no-pager
```

Debe terminar con «Mantenimiento terminado. Registros borrados:» y la lista.

## 10. Nginx y certificado

### 10.1 Certificado

El certificado se saca **antes** de activar el sitio (el sitio ya apunta a los archivos del certificado). El
puerto 80 debe estar abierto (ya lo está por ADEL POS Cloud; revísalo con `sudo ufw status`).

```bash
sudo certbot certonly --nginx -d konto-test.sicrat.com --deploy-hook "systemctl reload nginx"
```

`--deploy-hook` hace que Nginx cargue el certificado nuevo cada vez que Certbot lo renueve.

**Comprobación:** `sudo ls /etc/letsencrypt/live/konto-test.sicrat.com/` muestra `fullchain.pem` y `privkey.pem`.

### 10.2 Activar el sitio

```bash
sudo ln -s /etc/nginx/sites-available/konto-test.sicrat.com /etc/nginx/sites-enabled/konto-test.sicrat.com
sudo nginx -t
sudo systemctl reload nginx
```

`nginx -t` debe decir `syntax is ok` y `test is successful`. Si dice «Address family not supported» por las líneas
`listen [::]`, el VPS no tiene IPv6: borra esas dos líneas del sitio y repite `nginx -t`. El sitio no activa
HTTP/2 por su cuenta: en el Nginx 1.24 de Ubuntu esa opción vale para todo el puerto 443 y cambiaría también los
sitios de ADEL POS Cloud.

**Comprobación** (En la Mac):

```bash
curl -s https://konto-test.sicrat.com/api/v1/health; echo
curl -sI https://konto-test.sicrat.com/ | grep -iE '^HTTP|strict-transport|content-security|x-frame'
curl -sI http://konto-test.sicrat.com/ | head -1
```

- La salud responde `{"status":"ok","version":"0.6.0"}`.
- La página responde `HTTP/2 200` o `HTTP/1.1 200` (según lo que ya use el puerto 443 del VPS) con
  `strict-transport-security`, `content-security-policy` y `x-frame-options: DENY` (los pone Konto).
- Por `http://` responde `301` (redirige a `https://`).
- Los sitios de ADEL POS Cloud siguen abriendo igual.

### 10.3 Renovación

```bash
sudo certbot renew --dry-run --cert-name konto-test.sicrat.com
systemctl list-timers --no-pager | grep -i certbot
```

**Comprobación:** la prueba en seco termina con `Congratulations, all simulated renewals succeeded` y el
temporizador de Certbot aparece en la lista.

## 11. Superadministrador

En el VPS (cambia el correo y el nombre):

```bash
sudo konto-test admin create-superadmin --email TU_CORREO --name "Tu nombre"
```

Imprime el **enlace de invitación** (un solo uso, vence en 48 horas). Ábrelo en el navegador, define la
contraseña y después activa la verificación en dos pasos desde «Mi cuenta»: sin ella no se puede usar el panel.
Guarda los códigos de recuperación que te muestra.

Sin SMTP, las invitaciones a otros usuarios tampoco llegan por correo: en el panel, «Usuarios» → el usuario →
«Reenviar invitación» muestra el enlace una sola vez para copiarlo y enviarlo por otro medio (D-049).

## 12. Verificación final

1. **Inicio de sesión:** en `https://konto-test.sicrat.com`, cierra sesión y vuelve a entrar con contraseña y
   código de dos pasos.
2. **Estado del sistema:** en el panel, pestaña «Sistema»:
   - versión `0.6.0` y entorno «Pruebas»;
   - última migración `10`, igual a la que espera el binario;
   - correo «sin servidor de correo», con 0 pendientes;
   - `pdftotext`, `pdftoppm` y `tesseract` con su versión;
   - espacio libre de `/srv/konto/test/data`;
   - respaldo: «Todavía no hay ningún respaldo correcto registrado» hasta el paso 13.
3. **Cola de correo:** pestaña «Correo», con el aviso de que no hay servidor de correo.
4. **Dirección IP real:** en «Mi cuenta» → sesiones, tu sesión muestra tu IP pública aproximada (por ejemplo
   `189.203.45.x`; compárala con la que da `curl -s https://ifconfig.me` en la Mac) y no `127.0.0.x`. Si muestra
   `127.0.0.x`, revisa `KONTO_TRUSTED_PROXIES` y la línea `X-Forwarded-For` del sitio de Nginx.
5. **Endurecimiento de los servicios** (En el VPS):

   ```bash
   for unit in api worker maintenance backup; do
       systemd-analyze security konto-test-$unit.service --no-pager | tail -1
   done
   ```

   La escala de `systemd-analyze` va de 0 (más protegido) a 10: `OK` es menos de 5.0, `MEDIUM` de 5.0 a 7.4,
   `EXPOSED` de 7.5 a 8.9, `UNSAFE` de 9.0 a 9.9 y `DANGEROUS` 10. La API y el worker deben salir en `OK`; el
   mantenimiento y el respaldo, que corren como root, en `OK` o `MEDIUM`. `EXPOSED` o peor en cualquiera significa
   que la unidad no se instaló como dice la guía: compárala con la de `deploy/systemd/`. Anota los cuatro números
   en tus notas de la instalación.

## 13. Respaldos y prueba de restauración

El respaldo diario (`konto-test-backup.timer`) guarda en `/srv/konto/test/backups/<fecha>/` la base (`pg_dump`
en formato custom, `konto_test-<fecha>.dump.age`) y los archivos subidos (`uploads.tar.age`), los dos cifrados con
`age` para la llave pública de `owner.env`, además de un `MANIFEST` (solo metadatos) y sus sumas SHA-256. Todo
pasa por tuberías hacia `age`: nada sin cifrar se escribe en disco, ni siquiera de forma temporal. Sin llave
pública, el respaldo no corre. Conserva 14 días; un fallo nunca borra respaldos anteriores. Al terminar bien deja
la marca que el panel enseña en «Sistema» y avisa si el último respaldo correcto tiene más de 26 horas o no está
cifrado.

### 13.1 Primer respaldo, a mano

```bash
sudo systemctl start konto-test-backup.service
sudo journalctl -u konto-test-backup.service -n 20 --no-pager
sudo ls -la /srv/konto/test/backups/
```

**Comprobación:** el registro dice «… cifrado con age.», «Base respaldada y cifrada: konto_test-<fecha>.dump.age …»
e incluye «Respaldo terminado: /srv/konto/test/backups/<fecha>» seguido de «Respaldos con más de 14 días borrados:
0.». La carpeta tiene la del respaldo, de root con `drwx------`. En el panel, «Sistema» muestra la fecha y el
tamaño del respaldo y dice «Cifrado con age». Para ver que el archivo no se lee sin la llave:

```bash
sudo sh -c 'head -c 200 /srv/konto/test/backups/*/konto_test-*.dump.age' | head -3
```

empieza con `age-encryption.org/v1` y lo demás es ilegible.

### 13.2 Prueba de restauración

Descifra el respaldo más reciente, lo restaura en una base **temporal** y comprueba que quedó completo; nunca toca
`konto_test`. Necesita la llave privada de los respaldos, que **no vive en el servidor**: se sube solo para la
prueba, a la memoria del VPS y no a su disco, y se borra al terminar.

**Con tu sesión SSH del VPS abierta** en otra terminal, sube la llave desde la Mac a `/run/user/<tu número>`:

```bash
ssh USUARIO@IP_DEL_VPS 'umask 077 && cat > "/run/user/$(id -u)/konto-test-respaldo.key"' \
    < ~/LlavesKonto/konto-test-respaldo.key
```

`/run/user/<tu número>` es memoria (tmpfs), solo tuya (0700), y existe mientras tengas una sesión SSH abierta: al
cerrar la última se borra sola, con la llave adentro. Por eso la sesión del VPS debe seguir abierta; si el comando
dice «No such file or directory», abre la sesión y repítelo.

En el VPS. El rol dueño no puede crear bases, así que la base temporal la crea `postgres`:

```bash
LLAVE="/run/user/$(id -u)/konto-test-respaldo.key"
ls -l "$LLAVE"
sudo -u postgres createdb --port "$PG_PORT" --template=template0 --encoding=UTF8 \
    --owner=konto_owner_test konto_test_restore_test
sudo konto-test restore-test --identity "$LLAVE"
rm -f "$LLAVE"
```

`ls -l` muestra la llave con `-rw-------` y tu usuario. (Si cerraste la sesión, `PG_PORT` ya no existe: escribe el
puerto, por ejemplo `--port 5432`.) Borra la llave aunque la prueba falle.

**Comprobación:** la salida dice «Sumas SHA-256 correctas», «La llave privada descifra el respaldo.», «Esquema
versión 8 y N tablas, como en el original», lista las filas por tabla (compáralas a ojo con lo que ves en el
panel), «Archivos subidos descifrados y leídos: N, como en el original», «Prueba de restauración correcta» y
«Base temporal konto_test_restore_test borrada». Después:

```bash
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto%'"
ls "$LLAVE"
```

solo debe salir `konto_test`, y `ls` debe decir que la llave ya no existe.

Repite esta prueba cada mes y después de cada actualización.

### 13.3 Copia fuera del VPS

Los respaldos viven en el mismo VPS: si se pierde el VPS, se pierden con él. Dónde guardar una copia fuera
**está pendiente de tu decisión** (igual que en ADEL POS Cloud). Lo que se decida recibe archivos **ya cifrados**:
sin la llave privada, quien tenga la copia no puede leerla. Mientras tanto, puedes bajar el más reciente a la
Mac. La carpeta es solo de root, así que primero se empaqueta en tu carpeta del VPS:

En el VPS:

```bash
ULTIMO="$(sudo ls /srv/konto/test/backups | grep -E '^[0-9]{8}T[0-9]{6}Z$' | tail -1)"
sudo tar -C /srv/konto/test/backups -cf ~/konto-test-respaldo.tar "$ULTIMO"
sudo chown "$USER": ~/konto-test-respaldo.tar
chmod 600 ~/konto-test-respaldo.tar
```

En la Mac:

```bash
mkdir -p -m 700 ~/RespaldosKonto
scp USUARIO@IP_DEL_VPS:~/konto-test-respaldo.tar ~/RespaldosKonto/
ssh USUARIO@IP_DEL_VPS 'rm ~/konto-test-respaldo.tar'
```

El respaldo va cifrado, pero sigue siendo de datos personales: nunca lo pongas en el repositorio. Para abrirlo
hacen falta la llave privada de `age` y `KONTO_DATA_KEY`, las dos en tu gestor de contraseñas (paso 7.2) y nunca
junto a la copia. Para revisar en la Mac que la copia se abre (sin escribir nada descifrado):

```bash
tar -xf ~/RespaldosKonto/konto-test-respaldo.tar -C ~/RespaldosKonto
age -d -i ~/LlavesKonto/konto-test-respaldo.key ~/RespaldosKonto/<fecha>/konto_test-*.dump.age \
    | pg_restore --list | head -5
```

Debe listar el contenido de la base (`; Archive created at …`). En la Mac, `age` 1.3 o posterior avisa «the
encrypted file could be decrypted by a future quantum computer» al usar llaves clásicas: es esperado (paso 7.2).

## 14. Instalar la app en el celular (PWA)

Konto se instala como app desde el navegador, sin tienda. Solo guarda la estructura de la app: **sin conexión
abre, pero no muestra ningún dato** (dice que no se puede conectar).

**iPhone (Safari):**

1. Abre `https://konto-test.sicrat.com` en **Safari** (en otros navegadores de iPhone la opción puede no estar).
2. Toca el botón **Compartir** (el cuadro con la flecha hacia arriba).
3. Elige **Agregar a inicio** (si no aparece, desliza la lista hacia abajo y toca «Editar acciones»).
4. Deja el nombre «Konto» y toca **Agregar**.

**Android (Chrome):**

1. Abre `https://konto-test.sicrat.com` en **Chrome**.
2. Toca el menú **⋮** (arriba a la derecha).
3. Elige **Instalar aplicación** (en algunas versiones, «Agregar a pantalla principal») y confirma.

**Comprobación:** el ícono de Konto aparece en la pantalla de inicio y, al abrirlo, se ve sin la barra del
navegador. Después de una actualización, la app toma la versión nueva al cerrarla y abrirla otra vez.

## 15. Configurar el correo después

Mientras no hay SMTP, Konto funciona igual: los correos esperan en la cola sin gastar reintentos y vencen si
pasan su vigencia (invitación 48 horas, restablecimiento de contraseña 30 minutos, avisos 7 días). Los vencidos
quedan como fallidos con «Venció sin enviarse»; una invitación vencida se vuelve a mandar desde el panel.

Cuando tengas el buzón del proveedor de correo:

1. Edita la configuración y llena las cinco variables `KONTO_SMTP_*` (el puerto 587 usa STARTTLS y el 465 TLS
   directo; `KONTO_SMTP_FROM` con la forma `Konto <avisos@tu-dominio>`, una dirección que el proveedor te deje
   usar como remitente):

   ```bash
   sudo nano /srv/konto/test/shared/config.env
   ```

2. Reinicia el worker **y la API** (la API decide al arrancar si «Reenviar invitación» enseña el enlace o lo manda
   por correo):

   ```bash
   sudo systemctl restart konto-test-worker.service konto-test-api.service
   ```

3. Manda un correo de prueba (directo, sin pasar por la cola):

   ```bash
   sudo konto-test admin send-test-email --to TU_CORREO
   ```

**Comprobación:** el comando dice «Correo de prueba enviado a TU_CORREO por servidor:puerto.» y el correo llega
(revisa también el correo no deseado). `sudo journalctl -u konto-test-worker.service -n 10 --no-pager` ya no avisa que
falta el servidor de correo. En el panel, «Sistema» muestra el servidor SMTP y «Correo» ya no tiene el aviso; los
pendientes vigentes salen en el siguiente minuto.

Si falla, el comando explica el error. Lo más común: el proveedor del VPS bloquea el puerto (prueba el otro, 587
o 465), usuario o contraseña equivocados, o un remitente que el proveedor no permite. La contraseña del buzón
queda en `config.env`, solo de root.

## 16. Actualizar a una versión nueva

Antes, lee en `AVANCE.md` las notas de la versión nueva (migraciones, pasos especiales).

1. **En la Mac:** compila y copia el paquete, y verifícalo en el VPS como en el paso 5 (con la versión nueva en
   los nombres).

2. **Revisa la cola de correo:** en el panel, «Correo» → «Pendientes».
   - Con SMTP configurado y pendientes: espera a que salgan (unos minutos) antes de seguir.
   - Sin SMTP: los pendientes se quedan en la cola durante la actualización, cifrados con la misma llave, y siguen
     esperando después. Solo si las notas de la versión dicen que una migración cambia la cola, salen como
     fallidos y hay que volver a mandarlos desde el panel.

3. **Detén el worker y la API** (Konto queda fuera de línea unos minutos):

   ```bash
   sudo systemctl stop konto-test-worker.service konto-test-api.service
   ```

4. **Respalda:**

   ```bash
   sudo systemctl start konto-test-backup.service
   sudo journalctl -u konto-test-backup.service -n 5 --no-pager
   ```

   Debe decir «Respaldo terminado». Si falla, **no sigas**: arranca de nuevo los servicios y revisa el error.
   (Al actualizar desde la 0.4.0, primero haz lo de «Actualizar desde la 0.4.0», abajo: este respaldo ya debe
   salir cifrado, con el script nuevo.)

5. **Instala**, guardando el binario anterior por si hay que volver (dentro de la carpeta del paquete nuevo):

   ```bash
   sudo cp -p /srv/konto/test/bin/konto /srv/konto/test/bin/konto.anterior
   sudo install -o root -g root -m 0755 konto konto-backup.sh /srv/konto/test/bin/
   sudo install -o root -g root -m 0755 konto-test /usr/local/bin/konto-test
   sudo install -o root -g root -m 0644 systemd/konto-test-* /etc/systemd/system/
   sudo systemctl daemon-reload
   ```

   Si las notas dicen que cambió el sitio de Nginx, cópialo también y corre `sudo nginx -t` y
   `sudo systemctl reload nginx`.

6. **Migra:**

   ```bash
   sudo konto-test migrate
   ```

7. **Arranca:**

   ```bash
   sudo systemctl start konto-test-api.service konto-test-worker.service
   ```

8. **Comprueba:**

   ```bash
   konto-test version
   curl -s http://127.0.0.1:8720/api/v1/health; echo
   systemctl status konto-test-api.service konto-test-worker.service --no-pager
   ```

   La versión es la nueva; en el panel, «Sistema» muestra la versión y la migración nuevas, iguales a las
   esperadas. Corre la prueba de restauración (13.2) con el respaldo del punto 4.

**Actualizar desde la 0.4.0 (respaldos cifrados).** Una sola vez, antes del punto 4 y dentro de la carpeta del
paquete nuevo:

1. Instala `age` en el VPS (`sudo apt install age`) y genera el par de llaves en la Mac (paso 7.2, «Las llaves
   de los respaldos»).
2. Agrega la llave pública a `owner.env`:

   ```bash
   AGE_RECIPIENT="age1…"      # tu llave pública
   echo "KONTO_BACKUP_AGE_RECIPIENT=${AGE_RECIPIENT}" | sudo tee -a /srv/konto/test/shared/owner.env >/dev/null
   sudo grep -c '^KONTO_BACKUP_AGE_RECIPIENT=age1' /srv/konto/test/shared/owner.env
   ```

   Debe decir `1`.
3. Instala ya el script de respaldo y la envoltura nuevos, para que el respaldo del punto 4 salga cifrado y se
   pueda restaurar con la sección 17 si hiciera falta volver atrás:

   ```bash
   sudo install -o root -g root -m 0755 konto-backup.sh /srv/konto/test/bin/
   sudo install -o root -g root -m 0755 konto-test /usr/local/bin/konto-test
   ```

4. Sigue con el punto 4: el registro debe decir «… cifrado con age.».
5. Cuando la prueba de restauración del punto 8 salga bien, borra los respaldos anteriores, que no están
   cifrados (el script nuevo ya no los abre; si no, se quedan hasta que la retención los borra, 14 días):

   ```bash
   SIN_CIFRAR="$(sudo sh -c 'cd /srv/konto/test/backups && for d in [0-9]*T[0-9]*Z; do
       if [ -d "$d" ] && ! grep -qx encryption=age "$d/MANIFEST" 2>/dev/null; then echo "$d"; fi; done')"
   echo "$SIN_CIFRAR"
   ```

   Revisa que la lista solo traiga fechas de antes de la actualización y bórralos:

   ```bash
   for d in $SIN_CIFRAR; do sudo rm -rf "/srv/konto/test/backups/$d"; done
   ```

   Si guardaste copias de esos respaldos en la Mac (13.3), bórralas también: no están cifradas.

**Si algo sale mal:**

- **Antes de migrar** (punto 6): vuelve al binario anterior y arranca:
  `sudo cp -p /srv/konto/test/bin/konto.anterior /srv/konto/test/bin/konto`.
- **Después de migrar:** la base ya tiene el esquema nuevo y el binario anterior no lo acepta. Restaura el
  respaldo del punto 4 (sección 17) y vuelve al binario anterior.

## 17. Restaurar de verdad (emergencia)

Solo si se perdió o dañó `konto_test`. **Sustituye la base** por la del respaldo: se pierde lo que se capturó
después de él. La base dañada no se borra: se aparta con otro nombre, para volver a ella si algo falla. Necesitas
la llave privada de los respaldos y la misma `KONTO_DATA_KEY` de cuando se hizo el respaldo.

Ve bloque por bloque. Cada uno tiene su comprobación: si no sale como dice, **detente** y sigue «Volver atrás», al
final de la sección.

**1. Sube la llave privada** a la memoria del VPS, con tu sesión SSH del VPS abierta en otra terminal (como en
13.2). En la Mac:

```bash
ssh USUARIO@IP_DEL_VPS 'umask 077 && cat > "/run/user/$(id -u)/konto-test-respaldo.key"' \
    < ~/LlavesKonto/konto-test-respaldo.key
```

**2. Elige el respaldo** y comprueba que el respaldo y la llave están. En el VPS:

```bash
sudo ls /srv/konto/test/backups
RESPALDO=/srv/konto/test/backups/20261215T090000Z    # cambia la fecha por la del respaldo a restaurar
LLAVE="/run/user/$(id -u)/konto-test-respaldo.key"
sudo test -f "$RESPALDO/MANIFEST" && test -f "$LLAVE" && echo "Respaldo y llave listos"
```

**Comprobación:** dice «Respaldo y llave listos».

**3. Detén Konto y prueba el respaldo** en una base temporal (13.2). Funciona aunque `konto_test` ya no exista: el
script consulta entonces la base `postgres`.

```bash
sudo systemctl stop konto-test-worker.service konto-test-api.service
sudo -u postgres createdb --port "$PG_PORT" --template=template0 --encoding=UTF8 \
    --owner=konto_owner_test konto_test_restore_test
sudo konto-test restore-test --identity "$LLAVE" --from "$RESPALDO"
```

**Comprobación:** termina con «Prueba de restauración correcta». Hasta aquí `konto_test` no se ha tocado.

**4. Aparta la base dañada** (si existe) **y crea una vacía:**

```bash
APARTADA="konto_test_danada_$(date -u +%Y%m%d%H%M%S)"
if sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT 1 FROM pg_database WHERE datname = 'konto_test'" \
    | grep -qx 1; then
    sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 \
        -c "ALTER DATABASE konto_test RENAME TO $APARTADA"
fi
sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 \
    -c "CREATE DATABASE konto_test OWNER konto_owner_test ENCODING 'UTF8' TEMPLATE template0" \
    -c "REVOKE ALL ON DATABASE konto_test FROM PUBLIC" \
    -c "GRANT CONNECT ON DATABASE konto_test TO konto_app_test"
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto_test%'"
```

**Comprobación:** la lista trae `konto_test` y, si la base dañada existía, `konto_test_danada_<fecha>`. Si
PostgreSQL dice que la base está en uso, revisa que la API y el worker estén detenidos (paso 3).

**5. Restaura la base.** La carpeta de respaldos es solo de root: `age` la lee con `sudo` y le pasa la base
descifrada a `pg_restore` por una tubería (nada descifrado se escribe en disco), en una sola transacción:

```bash
DUMP="$(sudo find "$RESPALDO" -maxdepth 1 -name 'konto_test-*.dump.age')"
echo "$DUMP"
(
    set -o pipefail
    sudo age -d -i "$LLAVE" "$DUMP" \
        | sudo -u postgres pg_restore --port "$PG_PORT" --exit-on-error --single-transaction --dbname konto_test
) && echo "Base restaurada"
```

**Comprobación:** muestra la ruta del `.dump.age` y dice «Base restaurada».

**6. Restaura los archivos subidos**, si el respaldo los trae. Siguen cifrados con `KONTO_DATA_KEY`, como antes; la
carpeta actual se aparta:

```bash
if sudo test -f "$RESPALDO/uploads.tar.age"; then
    sudo test ! -e /srv/konto/test/data/uploads \
        || sudo mv /srv/konto/test/data/uploads "/srv/konto/test/data/uploads.antes-de-$APARTADA"
    (
        set -o pipefail
        sudo age -d -i "$LLAVE" "$RESPALDO/uploads.tar.age" | sudo tar -C /srv/konto/test/data -xf -
    ) && sudo chown -R konto-test:konto-test /srv/konto/test/data/uploads && echo "Archivos subidos restaurados"
else
    echo "El respaldo no trae archivos subidos"
fi
```

**Comprobación:** dice «Archivos subidos restaurados» o «El respaldo no trae archivos subidos».

**7. Borra la llave y arranca Konto:**

```bash
rm -f "$LLAVE"
sudo konto-test migrate
sudo systemctl start konto-test-api.service konto-test-worker.service
```

**Comprobación:** `konto-test migrate` dice que la base está al día, los servicios arrancan, en el panel ves los
datos de la fecha del respaldo y `ls "$LLAVE"` dice que la llave ya no existe. Cuando confirmes que todo está bien
(unos días después), borra la base apartada y la carpeta de archivos apartada:

```bash
sudo -u postgres psql --port "$PG_PORT" -Atc "SELECT datname FROM pg_database WHERE datname LIKE 'konto_test_danada_%'"
APARTADA=konto_test_danada_20261215090000      # cambia por el nombre que salió en la lista
sudo -u postgres dropdb --port "$PG_PORT" "$APARTADA"
sudo rm -rf "/srv/konto/test/data/uploads.antes-de-$APARTADA"
```

**Volver atrás** si falla el paso 4, 5 o 6. La base nueva se descarta y la apartada recupera su nombre (si en el
paso 4 no existía `konto_test`, no hay base a la cual volver: revisa el error y repite desde el paso 4, quizá con
otro respaldo):

```bash
sudo -u postgres dropdb --port "$PG_PORT" --if-exists konto_test
sudo -u postgres psql --port "$PG_PORT" -v ON_ERROR_STOP=1 -c "ALTER DATABASE $APARTADA RENAME TO konto_test"
if sudo test -d "/srv/konto/test/data/uploads.antes-de-$APARTADA"; then
    sudo rm -rf /srv/konto/test/data/uploads
    sudo mv "/srv/konto/test/data/uploads.antes-de-$APARTADA" /srv/konto/test/data/uploads
fi
rm -f "$LLAVE"
sudo systemctl start konto-test-api.service konto-test-worker.service
```

## 18. Problemas comunes

- **Un servicio no arranca:** `sudo journalctl -u konto-test-api.service -n 50 --no-pager`. Konto explica en español
  qué variable falta o qué no pudo abrir. «Failed to set up mount namespacing» significa que falta una carpeta del
  paso 4.
- **La página responde 502:** la API no está corriendo o no escucha en `127.0.0.1:8720`
  (`systemctl status konto-test-api.service`).
- **«Demasiados intentos seguidos»** al iniciar sesión: Nginx frena ráfagas de más de 20 intentos seguidos por
  IP; espera un minuto. Si dice que la cuenta está bloqueada, es el límite de Konto (5 fallos, 15 minutos); el
  superadministrador puede desbloquearla desde el panel.
- **El panel dice que el respaldo está atrasado:** `sudo journalctl -u konto-test-backup.service -n 30 --no-pager`
  explica el error; corrígelo y lánzalo a mano (13.1).
- **«Falta KONTO_BACKUP_AGE_RECIPIENT»:** el respaldo no corre sin llave pública. Agrégala a `owner.env` (paso
  7.2 y «Actualizar desde la 0.4.0» en la sección 16).
- **«age no aceptó las llaves…» con una llave `age1pq1…`:** es post-cuántica y el `age` de Ubuntu 24.04 no la
  entiende. Genera otro par en la Mac con `age-keygen -pq=false` y cambia la llave pública en `owner.env`.
- **«No such file or directory» al subir la llave a `/run/user/…`:** esa carpeta solo existe mientras tienes
  una sesión SSH abierta en el VPS. Abre la sesión en otra terminal y repite el `ssh … cat >` desde la Mac.
- **«La llave … no abre …» en la prueba de restauración:** la llave privada no corresponde a ninguna de las
  públicas del respaldo (están en su `MANIFEST`, línea `recipients=`). Compara con
  `age-keygen -y ~/LlavesKonto/konto-test-respaldo.key` en la Mac.
- **«… no está cifrado: es de una versión anterior»:** el respaldo es de antes de la 0.5.0. Haz uno nuevo (13.1)
  y prueba con ese.
- **Olvidé la contraseña del superadministrador:** «¿Olvidaste tu contraseña?» manda el enlace por correo (si hay
  SMTP). Sin SMTP, otro superadministrador puede reenviar la invitación; si no hay otro,
  `sudo konto-test admin help` lista lo que se puede hacer por consola.
- **Se perdió el teléfono con la app de dos pasos:** entra con un código de recuperación, o
  `sudo konto-test admin reset-2fa --email TU_CORREO`.
