# Konto — Decisiones

Aquí se registran las desviaciones y los detalles que la especificación deja abiertos, con su motivo.
Cada decisión tiene número (D-001 en adelante), la etapa en la que se tomó y no se reescribe: si cambia,
se agrega una nueva que la sustituye.

---

## Etapa 1

### D-001 — La base local vive en un clúster propio del repositorio

`scripts/dev-db.sh` crea un clúster de PostgreSQL 18 en `.local/pgdata`, que escucha solo en
`127.0.0.1:55720`, con los binarios de Homebrew (`postgresql@18`). No usa el clúster por omisión de Homebrew
ni ningún otro de la Mac.

Motivo: es la misma convención de ADEL POS Cloud (su clúster vive en `.local/pgdata`, puerto 55710), no necesita
`sudo` ni servicios del sistema, y garantiza que Konto no toca las bases de AD-EL POS ni de ADEL POS Cloud.
«Destruir la base» borra solo esa carpeta.

### D-002 — El módulo de Go se llama `github.com/eliver-perez/konto`

Es la ruta del repositorio remoto (`origin`). Sigue la forma del módulo de ADEL POS Cloud.

### D-003 — Configuración: `--env-file`, lectura automática solo en desarrollo y `KONTO_MAIL_DIR`

- El binario lee variables de entorno y, además, los archivos indicados con `--env-file` (repetible). El
  entorno real gana a los archivos; entre archivos gana el último. El formato es el de `EnvironmentFile` de
  systemd, para que el mismo `config.env` sirva al servicio y a los comandos a mano.
- Si no se indica `--env-file` ni está definida `KONTO_ENV`, se leen solos `.local/config.env` y (solo en
  `migrate`, `admin` y `maintenance`) `.local/owner.env`. Esa lectura automática exige `KONTO_ENV=dev`.
- Variable nueva, no listada en la sección 17.1: `KONTO_MAIL_DIR`. Solo se admite en `dev`: los correos se
  escriben en esa carpeta en lugar de enviarse.

Motivo: en la Mac `bin/konto migrate` funciona sin opciones, y en el VPS nada se lee de forma implícita.

### D-004 — El rol de la aplicación sale del usuario de `KONTO_DATABASE_URL`; marcador `{{app_role}}`

Las migraciones escriben `{{app_role}}` donde va el nombre del rol de la aplicación y `konto migrate` lo
sustituye por el usuario de `KONTO_DATABASE_URL` (validado contra `^[a-z_][a-z0-9_]{0,62}$`). Por eso
`konto migrate` necesita los dos archivos: `config.env` y `owner.env`.

Motivo: el nombre del rol cambia por entorno (`konto_app_dev`, `_test`, `_prod`). Misma convención de ADEL POS Cloud.

### D-005 — Alcance de plataforma: `konto.is_superadmin = 'on'` también para los procesos del sistema

`db.PlatformScope()` fija `konto.is_superadmin = 'on'` sin cliente. Lo usan (a) las peticiones del
superadministrador en `/admin` y (b) los procesos del propio sistema que no conocen todavía al cliente o
atienden a todos: inicio de sesión, resolución de la sesión, Mi cuenta y la cola de correo.

- Las peticiones normales de un usuario (aunque sea superadministrador) usan el alcance de su cliente.
- Las tablas financieras no tendrán excepción de plataforma, así que este alcance nunca las verá.

Motivo: el acceso ocurre antes de saber de qué cliente es el usuario, y el superadministrador sin cliente no
tiene `client_id` que fijar. Se evaluó usar funciones `SECURITY DEFINER` y se descartó: no añaden protección
(el rol de la aplicación puede fijar la variable) y complican las migraciones.

### D-006 — Las tablas de acceso de cada usuario no llevan `client_id`

`sessions`, `trusted_devices`, `known_devices`, `user_recovery_codes` y `auth_tokens` siguen las columnas de
la sección 7.1 (sin `client_id`). Su política de seguridad por fila es «la fila se ve si se ve a su usuario»
(`EXISTS (SELECT 1 FROM users ...)`), y `users` aplica su propia política por cliente.

Motivo: el resultado es el mismo aislamiento por cliente, sin una columna duplicada que podría desalinearse
(por ejemplo, cuando el superadministrador pasa a ser titular de su propio cliente).

### D-007 — Ajustes al modelo de la sección 7.1

- `users.totp_pending_enc`: secreto TOTP en proceso de activación, para poder cambiar de aplicación
  autenticadora sin dejar al usuario sin acceso si abandona el proceso.
- `users.totp_last_step`: último intervalo TOTP aceptado; un código no se acepta dos veces (RFC 6238, 5.2).
- `sessions.pending_2fa`: sesión entre la contraseña correcta y el código de dos pasos.
- Tabla `known_devices`: navegadores desde los que el usuario ya entró, para el aviso de «dispositivo nuevo»
  (sección 5.5). No da acceso; es independiente de `trusted_devices`.
- `login_attempts`: columnas `kind`, `email`, `user_id`, `ip`, `success`, `created_at`.
- Índice único sobre `lower(clients.name)`: no se admiten dos clientes con el mismo nombre.
- `updated_at` solo en `clients`, `users` y `email_outbox`. Las tablas de bitácora y de credenciales llevan
  las fechas que lista la sección 7.1 (`created_at`, `last_seen_at`, `expires_at`, etc.).
- Los hash de tokens se guardan como `bytea` (SHA-256).

### D-008 — Protecciones adicionales en la base

- El rol de la aplicación no tiene permiso para escribir `users.is_superadmin` (permisos por columna): los
  superadministradores solo se crean por consola, con el rol dueño.
- Un disparador impide mover a un usuario de un cliente a otro. Solo se permite asignar cliente a quien no
  tenía (el superadministrador que pasa a ser titular de su propio cliente, sección 6.1).
- Bitácora: el alcance de plataforma solo lee y escribe registros con `space_id` nulo. Todo lo financiero
  pertenecerá a un espacio, así que el superadministrador no puede leer la bitácora financiera (sección 14).
- `konto api` y `konto worker` se niegan a arrancar si el rol conectado es superusuario, tiene `BYPASSRLS` o
  es dueño de las tablas, o si la versión del esquema no es la que el binario espera.

### D-009 — Paquetes añadidos a la estructura de la sección 4

`internal/cli` (subcomandos, para poder probarlos; `cmd/konto` solo conecta con el sistema operativo),
`internal/testdb` (bases temporales para pruebas), `internal/version` e `internal/seal` (cifrado con la
llave maestra, compartido por el acceso y, más adelante, por los archivos subidos).

### D-010 — Las pruebas de integración crean bases temporales

Cada prueba crea su base `konto_t_<fecha>_<azar>` en el clúster local, le aplica las migraciones y la borra al
terminar. Nunca tocan `konto_dev`. Las bases abandonadas por una corrida interrumpida se borran solas después
de una hora.

Motivo: `go test ./...` corre los paquetes en paralelo; con una sola base compartida se estorbarían.

### D-011 — Dependencias de Go

- `github.com/jackc/pgx/v5`: controlador de PostgreSQL (lo pide la sección 4).
- `golang.org/x/crypto`: Argon2id. La biblioteca estándar de Go 1.27 no lo trae.
- `rsc.io/qr`: código QR de la verificación en dos pasos, generado en el servidor. No tiene dependencias.

Lo demás del acceso es biblioteca estándar y código propio: TOTP (RFC 6238), sesiones, CSRF, plantillas de
correo, cliente SMTP y migraciones.

Motivo: el QR se arma en el servidor para que el secreto no pase por una biblioteca de JavaScript ni haga
falta relajar la `Content-Security-Policy`.

### D-012 — Contraseñas

- Argon2id con 64 MiB, 3 pasadas y 4 hilos (segunda opción del RFC 9106), sal de 16 bytes y hash de 32. Los
  parámetros viajan en el propio hash; uno calculado con parámetros anteriores se recalcula al iniciar sesión.
- Como mucho 4 cálculos a la vez (cada uno usa 64 MiB) y contraseñas de hasta 200 caracteres.
- La lista de 10,000 contraseñas comunes es `Pwdb_top-10000.txt` de SecLists (licencia MIT), incrustada en el
  binario. Se compara sin distinguir mayúsculas. Origen y licencia: `internal/auth/data/LEEME.md`.
- La contraseña se verifica fuera de las transacciones de la base, para no retener una conexión mientras
  Argon2id trabaja. El resultado se aplica después con la fila del usuario bloqueada.

### D-013 — Intentos fallidos, bloqueo y correos que no existen

- El bloqueo es por 5 fallos seguidos, de contraseña o de código, con un solo contador. Vuelve a cero al
  completar un inicio de sesión (o al restablecer la contraseña).
- Un bloqueo provocado desde fuera no cierra las sesiones ya abiertas del usuario (quien adivina mal no debe
  poder sacarlo de su sesión); sí cierra los accesos a medias. Los fallos al confirmar la contraseña o el
  código dentro de una sesión (Mi cuenta) cuentan igual y, al quinto, cierran todas las sesiones.
- El límite por dirección IP (20 cada 15 minutos) cuenta todos los intentos de contraseña, de código y de
  solicitud de restablecimiento, hayan acertado o no.
- Un correo sin cuenta responde igual que uno con cuenta: «credenciales incorrectas» y, al quinto fallo,
  «cuenta bloqueada» por 15 minutos (bloqueo simulado con la tabla `login_attempts`). Tampoco se revela si una
  cuenta está desactivada o su cliente suspendido, salvo a quien trae la contraseña correcta.
- «¿Olvidaste tu contraseña?» responde siempre lo mismo y manda como mucho 3 correos por cuenta cada 15 minutos.
- Lo escrito en el campo del correo solo se anota si tiene forma de correo: una contraseña escrita ahí por
  error no queda en la bitácora. Por ahora solo se admiten correos en ASCII.

### D-014 — Sesiones, dispositivos y enlaces

- Entre la contraseña y el código hay una sesión intermedia (`pending_2fa`) de 10 minutos que solo sirve para
  mandar el código. Al aceptarlo se cierra y se crea una sesión nueva, con otro token.
- Un código TOTP aceptado no se acepta otra vez (`users.totp_last_step`). Se tolera un periodo de 30 segundos
  de desfase del reloj en cada sentido.
- Códigos de recuperación de 16 caracteres (`xxxx-xxxx-xxxx-xxxx`) con un alfabeto sin caracteres confusos.
- Activar la verificación en dos pasos pide la contraseña actual; desactivarla o generar códigos nuevos pide
  contraseña y código. Quien está obligado a tenerla no puede desactivarla. Cambiar de teléfono no deja sin
  acceso: el secreto anterior vale hasta que se confirma el nuevo.
- Cookie `konto_device`: identifica el navegador solo para el aviso de «inicio de sesión desde un dispositivo
  nuevo» (tabla `known_devices`). No da ningún acceso.
- Los enlaces de invitación y de restablecimiento llevan el token en el fragmento de la dirección
  (`/invitacion#token=…`), que el navegador no manda al servidor: no queda en los registros de Nginx. Reenviar
  un enlace anula el anterior.
- Aceptar una invitación deja la sesión iniciada. Restablecer la contraseña no: el enlace del correo no
  sustituye al segundo factor.
- Cada secreto TOTP se cifra ligado a su usuario (dato autenticado `user:<id>`): copiado a otra fila no abre.

### D-015 — Reglas del panel y de la consola

- El propietario de Konto es superadministrador y titular de su propio cliente con el mismo usuario (sección
  6.1): al dar de alta un cliente con el correo de un superadministrador que todavía no pertenece a ninguno, ese
  usuario pasa a ser el titular, sin invitación. Cualquier otro correo ya registrado se rechaza.
- Un superadministrador no puede desactivarse ni quitarse la verificación en dos pasos desde el panel. Si pierde
  su teléfono y sus códigos, el camino es `konto admin reset-2fa --email`, que exige acceso al servidor (se
  agregó este subcomando; no estaba en el prompt de la etapa).
- «Cerrar sesiones» de un usuario también olvida sus dispositivos recordados: se usa cuando se sospecha que
  alguien más entró a su cuenta, y el siguiente acceso debe pedir otra vez el código.
- Suspender un cliente cierra las sesiones de sus usuarios, pero no las de un superadministrador que pertenezca
  a ese cliente: sigue entrando para poder reactivarlo.
- Los nombres de cliente no se repiten (sin distinguir mayúsculas) y son la llave de orden de la lista.
- `konto maintenance` (se agregó para la limpieza diaria) borra con el rol dueño: sesiones y enlaces cerrados o
  vencidos hace más de 7 días, dispositivos recordados vencidos, navegadores conocidos sin uso en 180 días,
  intentos de acceso de más de 30 días y correos ya enviados o fallidos de más de 30 días. La bitácora no se toca.

### D-016 — API HTTP

- Además del token CSRF de la sección 5.2, toda petición que modifica datos debe venir del propio Konto: se
  compara el encabezado `Origin` con `KONTO_PUBLIC_URL` (en desarrollo se acepta también cualquier servidor
  `http://localhost` o `http://127.0.0.1`, por Vite). Sin `Origin` solo pasa si el navegador declara
  `Sec-Fetch-Site: same-origin`. Es la única defensa de las rutas que todavía no tienen sesión (inicio de
  sesión, invitación, restablecimiento). Consecuencia: `curl` necesita `-H 'Origin: <KONTO_PUBLIC_URL>'`.
- Fuera de desarrollo las cookies se llaman `__Host-konto_session`, `__Host-konto_trusted` y
  `__Host-konto_device` (la sección 5.2 las nombra sin prefijo). Con ese prefijo el navegador solo acepta la
  cookie si la pone el mismo dominio por HTTPS y sin atributo `Domain`: otro sitio de `sicrat.com` no puede
  plantarle a Konto una sesión ajena. En desarrollo no se puede usar porque exige HTTPS.
- La cookie de sesión dura lo que la sesión (30 días; 10 minutos la intermedia) y la de navegador conocido 400
  días. Entrar de nuevo desde un navegador que ya tenía sesión cierra la anterior.
- Tres guardias de ruta: `pending` (solo la sesión intermedia), `account` (sesión completa, para Mi cuenta) y
  `admin` (superadministrador con 2FA activo). `account` deja pasar a quien está obligado a activar 2FA y aún
  no lo hace, porque ahí se activa. Las rutas de la aplicación de las siguientes etapas necesitan una guardia
  propia que responda `two_factor_setup_required` mientras `Identity.MustEnableTwoFactor()`.
- El cuerpo de las peticiones es JSON estricto (`application/json`, sin campos desconocidos, máximo 64 KiB).
- Una ruta de la API que no existe, o que existe con otro método, responde 404 `not_found` en JSON.
- Códigos de error (`error.code`): `validation_failed`, `invalid_json`, `body_too_large`,
  `unsupported_media_type`, `not_found`, `not_authenticated`, `forbidden`, `csrf_failed`, `origin_not_allowed`,
  `invalid_credentials`, `too_many_attempts`, `account_locked` (con `retry_after`), `account_disabled`,
  `client_suspended`, `invalid_code`, `invalid_link`, `wrong_password`, `two_factor_setup_required`,
  `two_factor_state`, `two_factor_mandatory`, `conflict`, `own_account`, `invalid_cursor`, `unavailable` e
  `internal_error` (con `request_id`, que también va en el encabezado `X-Request-Id` y en el registro).
- Los filtros de fecha de la bitácora (`from`, `to`) son instantes RFC 3339, no días: el frontend calcula dónde
  empieza y termina cada día en la zona horaria de quien consulta. La fecha de cada registro la pone la base.
- La dirección IP del cliente se toma de `X-Forwarded-For` solo si la conexión viene de `KONTO_TRUSTED_PROXIES`,
  leyendo de derecha a izquierda hasta la primera dirección que no es de un proxy de confianza.
- El registro del servidor anota método, ruta, estado, duración y dirección; nunca parámetros, encabezados ni
  cuerpos. Los archivos del frontend solo se anotan en nivel de depuración.

### D-017 — Encabezados de seguridad y frontend incrustado

- Política de contenido: `default-src 'self'` con `script-src`, `style-src`, `font-src`, `connect-src` y
  `manifest-src` en `'self'`, `img-src 'self' data:` (el QR de 2FA llega como `data:`), `object-src 'none'`,
  `base-uri 'self'`, `form-action 'self'` y `frame-ancestors 'none'`. Sin estilos ni scripts en línea: el
  frontend no puede usar el atributo `style` ni etiquetas `<script>` con código.
- Además de los de la sección 5.5: `X-Frame-Options: DENY`, `Cross-Origin-Opener-Policy` y
  `Cross-Origin-Resource-Policy` en `same-origin`. `Strict-Transport-Security: max-age=31536000` solo fuera de
  desarrollo y sin `includeSubDomains`: Konto no decide por otros sitios del mismo dominio.
- `web/embed.go` (paquete `web`) incrusta `web/dist` con el patrón `all:dist*`; `web/dist-LEEME.txt` existe
  para que el patrón siempre encuentre algo y `go build` funcione sin compilar el frontend. La estructura de la
  sección 4 no decía dónde va la incrustación: tiene que estar en la carpeta `web/` porque `go:embed` no sale
  de la carpeta de su paquete.
- `internal/webui` sirve el frontend desde memoria: `/assets/` con caché de un año (nombres con huella), lo
  demás con `no-cache` y `ETag`; las rutas sin extensión reciben `index.html` y un archivo que no existe es
  404. Sin frontend compilado muestra la página «frontend no compilado» con estado 503.

### D-018 — Tema: colores con contraste AA, rojo de alertas e importes con la fuente del sistema

Todo vive en `web/src/styles/theme.css`. Entre paréntesis, el contraste de cada par (WCAG; AA pide 4.5:1 en
texto y 3:1 en bordes de controles).

- Rojo de alertas y negativos (la sección 15.1 pide definirlo): `#C62828` en modo claro (5.62 sobre blanco,
  5.28 sobre el fondo, 4.85 sobre su fondo suave `#FDEAEA`; el texto blanco sobre él, 5.62) y `#FF8A80` en modo
  oscuro (6.94 sobre `#10233B`, 5.85 sobre la superficie `#17304F`, 5.49 sobre su fondo suave `#4A2A36`; el
  texto oscuro sobre él, 6.94).
- El verde de marca `#10D99A` no se lee sobre blanco (1.84), así que en modo claro el texto «positivo» usa
  `#067A55` (5.35 sobre blanco, 4.77 sobre `#DCF8EE`). El azul de marca `#06469E` no se lee sobre el fondo
  oscuro (1.79): en modo oscuro el color principal es el verde de marca con texto oscuro encima (8.61) y los
  enlaces usan `#8DBBFF` (8.06 sobre el fondo, 6.80 sobre la superficie).
- Fondos: en claro, `#F4F8FF` con superficies blancas y `#E5F0FF` como superficie alterna; en oscuro,
  `#10233B` con superficies `#17304F` y `#1E3B60`. Texto secundario: `#4A5D78` (6.71 sobre blanco, 5.83 sobre
  `#E5F0FF`) y `#A9BDD8` (8.27 sobre el fondo oscuro, 5.92 sobre la superficie alterna). Avisos: `#7A4F00`
  sobre `#FFF3D1` (6.45) y `#FFD27A` sobre `#45391F` (7.94).
- Borde de campos y botones secundarios: `#6C8AB4` en claro (3.54 sobre blanco, 3.32 sobre el fondo) y
  `#5B7BA8` en oscuro (3.08 sobre la superficie).
- Importes: Nunito Sans no trae cifras tabulares (sus funciones OpenType son `calt`, `ccmp`, `dnom`, `frac`,
  `liga`, `locl` y `numr`; no está `tnum`). Como indica la sección 15.1, la clase `.amount` usa la fuente del
  sistema con `font-variant-numeric: tabular-nums`; el resto de la interfaz usa Nunito Sans.
- La fuente sale del paquete `@fontsource-variable/nunito-sans`, pero `web/src/styles/fonts.css` declara a mano
  solo los juegos latino y latino extendido (cubren el español); así no se publican los de cirílico y
  vietnamita. Es variable: un archivo trae todos los pesos.
- Modo claro y oscuro: manda la preferencia del sistema; el selector de Mi cuenta (Sistema, Claro, Oscuro) se
  guarda en `localStorage` con la llave `konto.theme` y se aplica con el atributo `data-theme` de `<html>`. Lo pone `web/public/theme-init.js` antes de dibujar la página (es un archivo aparte porque la
  política de contenido de D-017 no admite scripts en línea) y lo cambia `web/src/lib/theme.ts`. Por eso los
  colores del modo oscuro están dos veces en `theme.css`.
- Los archivos de marca que usa el frontend son copias de `docs/marca/`, porque Vite solo sirve lo que está
  dentro de `web/`: en `web/public/` van `favicon.ico`, `favicon.svg`, `icon-192.png`, `icon-512.png` y
  `apple-touch-icon.png` (copia de `app-icon-ios.png`); en `web/src/assets/marca/`, los logotipos e isotipos
  claro y oscuro en SVG. Si la marca cambia hay que volver a copiarlos.

### D-019 — Dependencias del frontend

- De ejecución, solo cuatro: `react`, `react-dom`, `react-router` (rutas) y
  `@fontsource-variable/nunito-sans` (los archivos de la fuente).
- De desarrollo: `vite` y `@vitejs/plugin-react` (compilar), `typescript`, `vitest` con `jsdom` y
  `@testing-library/react` (pruebas), `eslint` con `typescript-eslint` y `eslint-plugin-react-hooks`, y
  `prettier`.
- TypeScript se queda en la serie 6.0 (`~6.0.3`) aunque ya existe la 7: `typescript-eslint` 8 solo admite
  versiones menores a 6.1.
- A propósito no hay biblioteca de componentes, de iconos (los pocos que se usan están dibujados en
  `web/src/components/icons.tsx`), de estado, de formularios, de fechas ni de peticiones; tampoco `jest-dom` ni
  `user-event` en las pruebas. Motivo: menos código de terceros que revisar y actualizar en una aplicación que
  maneja datos financieros, y un frontend pequeño (unos 100 kB comprimido).
- `web/scripts/postinstall.mjs` deja un `go.mod` dentro de `web/node_modules`, para que `go build`, `go vet` y
  `go test` con `./...` no entren a esa carpeta (algunos paquetes de npm traen archivos `.go`).
- `package-lock.json` se sube al repositorio y `scripts/build.sh` instala con `npm ci`.

### D-020 — Formato de dinero y fechas hecho a mano; fechas de acceso en la zona del navegador

- `web/src/lib/format.ts` arma los importes a mano («$1,234.56»; «US$45.00» cuando la moneda no es la del
  espacio) y `web/src/lib/dates.ts` escribe a mano los meses («09 dic 2026»). No se usa `Intl.NumberFormat` ni
  los nombres de mes de `Intl`: dependen de los datos regionales de cada navegador y el resultado cambia entre
  ellos (por ejemplo, «USD 45.00»). `Intl.DateTimeFormat` se usa solo para convertir un instante a una zona
  horaria.
- Los días («2026-12-09») nunca se convierten de zona. Los instantes de Mi cuenta y del panel (sesiones,
  dispositivos, bitácora de plataforma) se muestran en la zona horaria del navegador: describen accesos de
  personas y todavía no hay un espacio cuya zona aplique. Las vistas financieras de las siguientes etapas deben
  usar la zona del espacio (sección 3.5); `formatDateTime` ya recibe la zona.
- Los filtros de fecha de la bitácora se calculan en la zona del navegador: «desde» es el inicio de ese día y
  «hasta» es el inicio del día siguiente, porque el servidor excluye el límite superior (D-016).

### D-021 — El token de los enlaces de correo se quita de la dirección

Al abrir `/invitacion#token=…` o `/restablecer#token=…`, el frontend lee el token, lo guarda solo en memoria y
sustituye la entrada del historial por la misma dirección sin el fragmento (`web/src/hooks/useLinkToken.ts`).
Si la página se recarga, pide abrir de nuevo el enlace del correo.

Motivo: el token equivale a una contraseña de un solo uso; así no queda a la vista en la barra de direcciones,
en el historial ni en una captura de pantalla. El fragmento tampoco viaja al servidor ni en `Referer`.

### D-022 — Guardias, formularios y pantallas del frontend

- Direcciones en español: `/entrar`, `/entrar/verificacion`, `/recuperar`, `/restablecer`, `/invitacion`,
  `/cuenta`, `/admin/clientes`, `/admin/clientes/:id`, `/admin/usuarios`, `/admin/bitacora`, y las secciones que
  todavía muestran «Próximamente»: `/movimientos`, `/capturar` y `/tarjetas`.
- Las guardias del frontend (`web/src/routes/`) solo deciden qué pantalla mostrar; quien autoriza es el servidor
  (D-016). Quien está obligado a activar la verificación en dos pasos ve esa pantalla en lugar de cualquier
  otra, sin dirección propia. A quien no es superadministrador, `/admin` le muestra «Página no encontrada» y no
  se pide nada al servidor.
- Los formularios llevan `noValidate` y revisan solo lo evidente (campos vacíos, contraseñas que no coinciden,
  longitud mínima); las reglas completas las aplica el servidor y sus mensajes por campo se muestran en cada
  campo.
- Cuando el servidor responde que la sesión ya no existe, la aplicación vuelve al inicio de sesión con el
  aviso «Tu sesión terminó. Inicia sesión de nuevo.» y, al entrar, regresa a la pantalla en la que estaba.
  Después de «Cerrar sesión», de «Entrar con otra cuenta» o de un cierre que ya se le explicó (cuenta bloqueada,
  cambio de contraseña) no se recuerda la pantalla: quien entre después puede ser otra persona y empieza en el
  inicio.
- Al cambiar de pantalla la página regresa arriba (las pantallas cambian sin recargar); con atrás y adelante
  el navegador conserva la posición.
- Una tabla sin filas muestra solo el texto que lo explica, sin encabezados, para que se lea completo en un
  celular.
- Los diálogos usan el elemento nativo `<dialog>`: el navegador encierra el foco, cierra con Escape y devuelve
  el foco al botón que lo abrió, sin biblioteca.
- En el alta y la edición de clientes se ofrecen las zonas horarias de México (`web/src/lib/timezones.ts`); el
  servidor acepta cualquier zona conocida y, si un cliente tiene otra, el formulario la conserva.

### D-023 — La PWA queda para la etapa 4

La sección 15.2 pide una PWA instalable, pero el prompt de la etapa 1 la deja fuera y el de la etapa 4 la
incluye (manifiesto, íconos y service worker). En esta etapa solo quedan el favicon, el ícono para iOS y el
color de tema en `web/index.html`; la política de contenido ya permite el manifiesto (`manifest-src 'self'`).

### D-024 — Prueba de punta a punta: con el binario compilado y por HTTP

- La prueba de la sección 18 es `internal/e2e` (en Go) y se corre con `scripts/e2e.sh`, que antes compila el
  binario con `scripts/build.sh`. No llama al código de Go: arranca `bin/konto` (`migrate`,
  `admin create-superadmin`, `api` y `worker`) contra una base temporal vacía y recorre por HTTP los criterios
  de aceptación de la etapa. Cada etapa le agrega sus pasos.
- Está en Go y no en `bash` con `curl` porque necesita cookies, JSON y códigos de la app autenticadora; para
  estos usa `auth.CodeForSecret`, la misma función de las pruebas de integración.
- El binario corre con un entorno propio (no hereda las variables ni lee `.local/`), en un puerto libre y con
  los correos en una carpeta temporal: no toca `konto_dev` ni choca con una API de desarrollo abierta.
  `testdb.NewEmpty` crea la base sin migraciones, para que las aplique el propio binario.
- Sin la variable `KONTO_E2E_BIN` la prueba se omite: `go test ./...` no exige tener el binario compilado.
- No maneja un navegador. Las pantallas se prueban con Vitest (jsdom) y no se agregó una herramienta de
  navegador automatizado: descarga navegadores completos y por ahora no lo justifica. En esta etapa las
  pantallas se revisaron una vez a mano con Chrome (el resultado está en `AVANCE.md`).

### D-025 — Los límites de acceso se cumplen también con peticiones simultáneas

Salió de la revisión de seguridad independiente del final de la etapa: dos límites se podían rebasar lanzando
muchas peticiones a la vez, porque cada una revisaba el límite antes de que las demás anotaran su intento.

- **Límite por dirección IP.** Cada intento se aparta en `login_attempts` antes de verificar la contraseña (fila
  sin correo ni resultado) y se completa al terminar. Revisar el límite y apartar el lugar ocurre con un candado
  consultivo de PostgreSQL por dirección: de 50 peticiones simultáneas pasan exactamente 20. Para completar la
  fila, el rol de la aplicación recibe `UPDATE` solo sobre las columnas `email`, `user_id` y `success` (se editó
  la migración 0001, que todavía no se aplica en ningún servidor; ver la nota de `konto_dev` en `AVANCE.md`).
- **IPv6.** El límite por dirección se cuenta por red `/64`: cambiar de dirección dentro de la misma red no lo
  evita. En IPv4 sigue siendo por dirección exacta.
- **Correos de restablecimiento.** El máximo de 3 por cuenta cada 15 minutos se revisa con un candado por correo.
- **Confirmar la contraseña dentro de una sesión** (cambiar contraseña, dos pasos, códigos de recuperación).
  Verificar la contraseña ya no basta: en la misma transacción en la que se aplica el cambio, con la fila del
  usuario bloqueada, se comprueba que la cuenta no quedó bloqueada, que la sesión sigue abierta y que la
  contraseña sigue siendo la verificada. Con 20 intentos simultáneos equivocados se cuentan 5, hay un solo
  bloqueo y un solo correo; antes se probaban los 20.
- **Orden de los candados:** dirección IP, correo y fila del usuario, siempre en ese orden.
- **Fila de Argon2id.** Además del máximo de 4 cálculos a la vez (D-012), la fila de espera tiene tope: 64 en
  espera y 10 segundos como máximo. Lo que no cabe se rechaza con 503 `unavailable` y `Retry-After: 5`, en lugar
  de dejar peticiones detenidas sin fin. Una contraseña de más de 200 caracteres se rechaza sin calcular nada.

### D-026 — Reglas de acceso que cambiaron con la revisión de seguridad

Sustituye lo que dicen sobre estos puntos D-008, D-013, D-014 y D-015.

- **Activar o cambiar la verificación en dos pasos cierra las demás sesiones del usuario.** Ninguna presentó el
  segundo factor. La sesión desde la que se activa sigue abierta.
- **Cambiar de app autenticadora pide un código vigente**, de la app actual o de recuperación, además de la
  contraseña (antes bastaba la contraseña). La API ya lo exige en `POST /account/2fa/setup`; la pantalla para
  cambiar de app con los dos pasos activos todavía no existe (hoy se desactiva y se vuelve a activar).
- **Una activación a medias se descarta al cambiar o restablecer la contraseña.**
- **Gastar un código de recuperación dentro de Mi cuenta queda en la bitácora** (`auth.recovery_code_used` con
  `context: account`), sin correo: la operación que lo pidió manda su propio aviso al aplicarse.
- **Restablecer la contraseña solo quita el bloqueo si la cuenta no tiene dos pasos.** Con dos pasos, el
  contador y el bloqueo se conservan: el enlace del correo no sirve para seguir probando códigos. (D-013 decía
  que el contador volvía a cero al restablecer.)
- **Un bloqueo provocado desde fuera no saca al usuario de su sesión, tampoco en Mi cuenta.** Mientras dura, los
  cambios delicados se rechazan con `account_locked`, pero las cookies se conservan. El error trae
  `session_closed: true` solo cuando el servidor cerró la sesión (cinco fallos dentro de la sesión, o el acceso a
  medias), y solo entonces el frontend manda al inicio de sesión.
- **Los enlaces de restablecimiento pendientes se anulan** al cambiar la contraseña y con «Cerrar sesiones» del
  panel.
- **Suspender un cliente olvida los dispositivos recordados de sus usuarios** (no los de un superadministrador).
- **Un correo que agotó sus reintentos pierde su cuerpo**, igual que uno enviado: puede traer un enlace de acceso.
- **Arranque:** `konto api` y `konto worker` también rechazan un rol que sea miembro del rol dueño, porque
  PostgreSQL lo exime de la seguridad por fila. Una prueba comprueba que todas las tablas la tienen activa, con
  `schema_migrations` como única excepción.

### D-027 — Riesgos aceptados y notas de la revisión de seguridad

La revisión no encontró forma de saltarse la contraseña, los dos pasos ni el aislamiento entre clientes. Lo que
sigue se deja como está, a sabiendas.

Aceptado en esta etapa:

- **El contador de fallos es de «seguidos»:** vuelve a cero cuando el usuario entra. Quien tenga una sesión
  robada puede probar hasta 4 contraseñas por cada inicio de sesión de la víctima sin provocar el bloqueo. Un
  contador por sesión lo cerraría; no se justifica todavía.
- **Enumeración residual de correos.** El bloqueo simulado de un correo sin cuenta no es idéntico al real: no
  vuelve a cero (nadie inicia sesión con él), solo repasa los últimos 500 intentos y 30 días, y «olvidé mi
  contraseña» hace más trabajo cuando la cuenta existe (diferencia de tiempo no medida). Distinguirlos exige
  muchos intentos espaciados y el límite por dirección lo frena.
- **Los intentos con correos que no existen quedan en la bitácora** (con forma de correo, D-013): sirven para
  ver un ataque, a cambio de que un extraño pueda llenarla, dentro del límite por dirección.
- **Confirmar bien la contraseña dentro de una sesión no tiene límite propio:** cada confirmación cuesta un
  cálculo de Argon2id y exige la sesión y la contraseña correctas.
- **El secreto de una activación de dos pasos a medias no vence solo:** se descarta al confirmarla, al
  iniciar otra o al cambiar la contraseña. Para dejarlo ahí hacen falta la contraseña y, si hay dos pasos, un
  código.
- **El cuerpo de un correo pendiente está en claro en `email_outbox`** hasta que sale o falla (unas 22 horas de
  reintentos como mucho). Cifrarlo con `seal` es un endurecimiento posible.

Notas para las etapas siguientes:

- **Etapa 2.** La seguridad por fila aísla por cliente, no por usuario: el código con alcance de cliente podría
  leer o modificar las credenciales de otro usuario del mismo cliente. La autorización por usuario tiene que
  estar en la aplicación, o hay que restringir esas columnas en la base. Además, todavía no hay ruta que
  escriba `clients.require_2fa` ni existe la guardia de las rutas de la aplicación que anuncia D-016.
- **Etapa 4 (despliegue).** Nginx debe escribir él mismo el encabezado
  (`proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`) y `KONTO_TRUSTED_PROXIES` debe listar solo
  al proxy. Konto toma la dirección de más a la derecha, que es la que agrega Nginx. Sin esa línea, Nginx
  reenvía tal cual el encabezado que mande el navegador: cualquiera podría falsificar su dirección y evitar el
  límite por IP, y quien no lo mande compartiría la dirección del proxy. Los tamaños reales de las ráfagas
  dependen también de los límites que se pongan en Nginx.

### D-028 — Dos correcciones que salieron de repetir las comprobaciones finales

Al correr varias veces seguidas toda la batería apareció una prueba que fallaba de vez en cuando y bases
temporales que no se borraban. Ninguna de las dos cosas era solo de las pruebas.

- **`konto worker` termina el correo que está mandando antes de salir.** Si la señal de terminar (un reinicio
  del servicio, por ejemplo) llegaba entre el envío y la anotación de «enviado», el correo seguía pendiente y
  salía duplicado al vencer su apartado de 5 minutos. Ahora el envío en curso y su anotación no se cancelan con
  la señal (tienen sus propios tiempos límite: 75 segundos el envío por SMTP y 15 la anotación), y los correos
  del lote que todavía no empezaban vuelven a la cola de inmediato, sin contarles el intento.
- **El borrado de las bases temporales de prueba se reintenta** (`internal/testdb`). El rol dueño no puede cerrar
  las conexiones del rol de la aplicación; si el servidor todavía no las daba por terminadas, `DROP DATABASE`
  fallaba y la base se quedaba hasta la limpieza de la siguiente corrida. Ahora reintenta unos 10 segundos y, si
  no puede, la prueba falla en lugar de callarlo.
