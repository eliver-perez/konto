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

---

## Etapa 2

### D-029 — Alcance de usuario: las credenciales de cada quien, protegidas también en la base

Cierra la nota de la etapa 2 de D-027. Sustituye, en lo que toca a las peticiones con sesión, lo que dicen
D-005 («las peticiones normales usan el alcance de su cliente», «Mi cuenta» en alcance de plataforma) y D-006
(«`users` aplica su propia política por cliente»). Migración `0002_alcance_de_usuario.sql`.

- **Tercer valor del alcance: `konto.user_id`.** `db.UserScope(cliente, usuario)` sustituye a `ClientScope`; toda
  transacción fija los tres valores. El alcance de plataforma no cambia.
- **`users`: cada quien su fila.** La política por cliente se cambió por «la fila propia, y solo si el cliente
  del alcance es el del usuario» (lectura y modificación; sin inserción). Las tablas de acceso no se tocaron:
  su regla «se ve si se ve a su usuario» las deja aisladas por usuario. Un alcance armado con un cliente que no
  es el del usuario no ve nada.
- **Un disparador (`users_guard_identity`)** impide que, con alcance de usuario, alguien cambie en su fila el
  cliente, el correo, el nombre, el estado o la marca de titular: las políticas no pueden comparar el valor
  anterior con el nuevo. Se usa `row_security_active` para dejar pasar al rol dueño y a las funciones del titular.
- **Los demás usuarios del cliente se ven por dos vistas sin columnas del acceso** (`security_barrier`):
  `client_directory` (nombre, correo, estado y marca de titular, para cualquier usuario activo del cliente) y
  `client_users` (además dos pasos activos y vencimiento de la invitación, solo para el titular).
- **Lo que la sección 6.3 permite al titular va en funciones `SECURITY DEFINER`** que comprueban que quien llama
  es el titular activo del cliente del alcance: `konto_owner_invite_user` (respeta `max_extra_users` con la fila
  del cliente bloqueada), `konto_owner_issue_invitation` (solo para cuentas en estado «invitado»: el titular
  nunca puede poner un enlace a una cuenta activa), `konto_owner_revoke_access`, `konto_owner_restore_access` y
  `konto_owner_set_require_2fa`. Ninguna devuelve ni recibe credenciales de una cuenta activa. Fijan
  `search_path`, no son ejecutables por `PUBLIC`, y una prueba revisa las dos cosas sobre todo el esquema.
  Responden con códigos propios: `KT001` (límite de usuarios), `KT002` (el usuario no es del cliente) y `KT003`
  (su estado no admite la operación); a quien no es el titular, `42501`.
- **Se agregó «restaurar el acceso»**, que el prompt no pide: el correo es único en toda la plataforma, así que
  sin ella una revocación por error solo la podría deshacer el superadministrador. Cuenta para el límite.
- **Ni el titular ni un superadministrador pueden ser revocados por el titular.** A un superadministrador que sea
  usuario de un cliente se le quitan sus roles en los espacios; su cuenta es de la plataforma.
- **Mi cuenta pasó al alcance del usuario** (`Identity.Scope()`); el inicio de sesión, la resolución de la cookie,
  la invitación y el restablecimiento siguen en alcance de plataforma, porque ocurren antes de saber quién es.
  Con alcance de usuario se pueden insertar (no leer ni modificar) intentos de acceso propios, correos en la
  cola y registros de bitácora propios. `recordAttempt` genera su identificador en Go (`db.NewID`), porque
  `RETURNING` exige permiso de lectura.
- **La bitácora ya no se lee «por cliente».** Los registros sin espacio son la bitácora de plataforma (sección
  14); los de un espacio los lee su Titular (D-031).

Motivo de usar ahora funciones `SECURITY DEFINER`, que D-005 descartó para el alcance de plataforma: aquí sí
añaden protección. Con alcance de usuario el rol de la aplicación no alcanza las filas de otros usuarios por
ningún camino; las funciones son la única puerta y solo hacen lo que la sección 6.3 permite. Las alternativas se
descartaron así: políticas para el titular sobre sesiones y enlaces ajenos exigen permiso de lectura (y con él
se leerían `csrf_token` y los hash); permisos por columna no distinguen alcances, porque el rol es el mismo;
mover los secretos a otra tabla obligaba a reescribir el acceso ya revisado y perdía restricciones de `users`.

Límites, a sabiendas:

- La base no autentica al usuario final: confía en el alcance que fija la aplicación. El rol de la aplicación
  puede seguir eligiendo el alcance de plataforma (D-005) o el de otro usuario. Lo protegido es todo lo que
  corre con el alcance de un usuario: un filtro olvidado o un identificador ajeno en una ruta ya no cruzan de
  una cuenta a otra. Cerrar también ese hueco pediría que el alcance de plataforma exigiera un secreto que el
  código inyectado no conozca; no se hizo.
- Con alcance de usuario cada quien puede cambiar sus propias credenciales con una consulta directa (por
  ejemplo, quitarse su propio bloqueo): es su cuenta y la sesión ya está abierta.
- El titular sabe si un correo ya tiene cuenta en Konto, porque la invitación se rechaza. No hay otra forma de
  decirle por qué no puede invitarlo; el intento no consume lugar y queda dentro de una sesión identificada.
- Las vistas dan el correo de los usuarios del cliente a cualquier usuario activo de ese cliente. La API solo
  lo muestra al titular del cliente y a los Titulares de espacio.

### D-030 — La cola de correo guarda cifrados el asunto y los cuerpos

Cierra el riesgo de D-027 sobre los correos en cola (paso 11 del prompt). Migración
`0003_cola_de_correo_cifrada.sql`.

- **Tres columnas cifradas en lugar de las de texto:** `subject_enc`, `body_html_enc` y `body_text_enc`
  (`bytea`). Se cifran con `internal/seal` (AES-256-GCM), con una llave derivada de la maestra para el propósito
  `outbox` (un dato de la cola no abre con la llave de los secretos de dos pasos, ni al revés) y con el dato
  autenticado `outbox:<id>:<campo>`: un valor copiado a otra fila, o un cuerpo puesto en el lugar del asunto,
  no abre. Se prefirieron tres columnas a un solo bloque para que el esquema siga diciendo qué hay en la fila.
- **El identificador de la fila se genera en Go** (`db.NewID`) antes de insertar, porque el cifrado va ligado a
  él.
- **`notify.Queue`** es quien cifra y descifra. Se crea con la llave maestra y se pasa de forma explícita a
  `auth`, `platform`, la consola y el worker; ya no existe la función suelta `notify.Enqueue`.
- **El worker descifra justo antes de enviar** y no guarda el texto en claro. Un correo que no descifra (por
  ejemplo, si el worker arrancó con otra `KONTO_DATA_KEY`) se trata como un envío fallido: conserva sus
  reintentos (unas 22 horas), para dar tiempo a corregir la llave.
- **Al enviarse o quedar como fallido se borran el asunto y los cuerpos** (quedan nulos). En la etapa 1 el
  asunto se conservaba; ya no, porque no hace falta y así la fila terminada no guarda nada del correo.
- **Lo que sigue en claro:** destinatario, tipo, estado, intentos, fechas y el texto del error del servidor de
  correo. Es lo que el worker necesita y lo que podrá mostrar el panel sin descifrar nada. Los archivos que el
  modo de desarrollo escribe en `.local/mail/` siguen en claro, como pide el prompt.
- **Los correos pendientes al migrar quedan como fallidos**, con el motivo anotado: la migración es SQL y no
  tiene la llave maestra. Quien esperaba uno pide otro (reenviar la invitación, «olvidé mi contraseña»).
  Conviene migrar con la cola vacía. Una prueba aplica la migración sobre una cola con correos de la etapa 1.
- **`konto worker` y `konto admin reset-2fa` ahora exigen `KONTO_DATA_KEY`.** Ya la tenían a la mano: el worker
  lee `config.env` y los comandos de `konto admin` se corren con los dos archivos de configuración.
- **`db.Migrate` se apoya en `migrateUpTo`**, que puede detenerse en una versión. El programa siempre migra
  completo; el límite solo lo usan las pruebas de las migraciones que transforman datos.

No se construyó la vista de la cola en el panel: la frase del prompt «el panel muestra el estado de la cola sin
descifrar cuerpos» se tomó como una condición del diseño (le bastan las columnas en claro), porque «Estado del
sistema» (sección 16) no es parte de esta etapa. Queda como pregunta para el propietario.

Límites, a sabiendas: el cifrado protege la cola frente a quien lea la base, un respaldo o una réplica sin tener
la llave maestra; quien tenga las dos cosas lo lee todo. Si se cambia `KONTO_DATA_KEY`, los correos pendientes
ya no se pueden enviar. El destinatario y el tipo dejan ver a quién se le mandó qué clase de correo.

### D-031 — Espacios, miembros y personas: las reglas y dónde viven

Migración `0004_espacios_y_personas.sql`. Detalles que la especificación deja abiertos (secciones 6 y 7.2).

- **Una sola definición del rol efectivo: `konto_space_role(espacio)`**, en la base. Da `owner`, `editor`,
  `viewer` o nada para el usuario del alcance. La usan todas las políticas de las tablas de un espacio y el
  servicio de autorización de la aplicación (`internal/spaces`), que no vuelve a calcular el rol por su cuenta.
  Exige que el usuario y su cliente estén activos y que el espacio sea de ese cliente.
- **El titular del cliente es Titular de todos sus espacios sin fila en `space_members`.** Así no hay nada que
  mantener sincronizado ni forma de quitarle el rol.
- **Solo el titular del cliente da o quita el rol Titular.** La tabla 6.2 dice que el Titular administra
  «miembros y roles», y la nota que «el titular del cliente puede dar el rol Titular»: se tomó la lectura
  estrecha. Un Titular de espacio administra a Editores y Lectores; las filas con rol Titular (antes o después
  del cambio) solo las toca el titular del cliente. Queda en las políticas de `space_members`.
- **Crear, renombrar y archivar espacios es del titular del cliente** (configuración del cliente, sección
  15.3); la zona horaria es del Titular del espacio (configuración del espacio). Un disparador reserva el
  nombre y el archivado al titular del cliente.
- **Un espacio archivado deja de existir para sus miembros**: solo el titular del cliente conserva su rol, lo
  ve en la configuración del cliente y puede restaurarlo. No se borra nada. Su nombre se puede volver a usar.
- **Sin excepción de plataforma**: el superadministrador no ve espacios, miembros ni personas de ningún cliente.
- **Llaves foráneas compuestas con `client_id`**: un miembro, una persona, el último espacio de un usuario y un
  registro de bitácora siempre son del mismo cliente que su espacio, aunque el código se equivoque.
- **Permisos por columna**: nadie mueve un espacio de cliente, ni un miembro o una persona de espacio. Nada de
  esto se borra (salvo quitar a un miembro). La moneda base y el umbral de gasto hormiga quedan con su valor
  por omisión, sin pantalla: son de las etapas de movimientos y de análisis.
- **`created_by` y `updated_by` los fija la base** con el usuario del alcance (`set_row_actor`), no la aplicación.
- **Personas**: `color` guarda la clave de un color de la paleta de la interfaz, no un valor CSS, porque la
  política de seguridad de contenido no admite estilos en línea (D-017). Dos personas en uso de un espacio no
  llevan el mismo nombre. Un usuario tiene, cuando mucho, una persona por espacio.
- **Persona ligada**: al crear un espacio se crea la persona de su titular, y al agregar a un miembro, la suya,
  salvo que ya tenga una (si estaba archivada, se restaura) o que se indique ligar una persona existente sin
  usuario. Quitar a un miembro no toca su persona: sus movimientos se conservan con su nombre.
- **Revocar el acceso conserva los roles**: un usuario desactivado no tiene rol efectivo en ningún espacio; si
  se le restaura el acceso, vuelve a tener los que tenía.
- **Último espacio usado**: columna `users.last_space_id`, que cada usuario escribe en su propia fila.
- **Bitácora**: `audit_log.space_id` ya apunta a `spaces`. Quien tiene rol en un espacio deja registros a su
  nombre; los lee el Titular. Lo que el titular hace sobre su cliente y no es de un espacio (invitar, revocar,
  exigir dos pasos) queda sin espacio, es decir, en la bitácora de plataforma (sección 14).
- **Al crear un espacio la aplicación genera el identificador y no usa `RETURNING`**: la política de lectura
  pregunta el rol con `konto_space_role`, que no ve la fila que la misma sentencia está insertando.

Nota para la etapa 3: las políticas llaman a `konto_space_role` por fila. Con las tablas de esta etapa no
pesa; para movimientos conviene medirlo y, si hace falta, comparar contra el conjunto de espacios del usuario
calculado una vez por consulta.

### D-032 — Una sola tabla de rutas y una sola guardia; los dos pasos obligatorios, en tres capas

Cierra D-016 (la revisión de dos pasos se repetía ruta por ruta) y completa D-031 con lo que no es de la base.

- **Tabla única de rutas** (`internal/httpapi/routes.go`). Cada ruta declara su tipo de acceso (pública,
  segundo paso del acceso, Mi cuenta, panel o aplicación) y una sola función, `guard`, revisa en orden la
  sesión y el token CSRF, el superadministrador del panel y la verificación en dos pasos. No hay otra forma de
  registrar una ruta de la API, y `checkRoutes` detiene el arranque si la tabla está mal formada. Las rutas del
  panel tienen además su propio tipo de manejador (D-035).
- **La revisión de dos pasos está escrita como excepción, no como lista**: toda ruta con sesión completa la
  lleva, salvo Mi cuenta, que es donde se activa. El tipo «aplicación» es el valor cero del tipo de acceso, así
  que una ruta que no declare nada queda protegida.
- **La prueba que lo confirma** (`routes_test.go`) no lleva su propia lista: recorre las rutas registradas y
  las llama con un usuario obligado a activar los dos pasos. Además agrega una ruta de sondeo que no declara
  nada y cuyo manejador no revisa nada (`export_test.go`): la guardia sola la protege.
- **Segunda capa, en los servicios**: `spaces.InSpace`, `spaces.inApplication` y `platform.inOwnClient`
  repiten la revisión, para que un servicio no dependa de quién lo llame.
- **Tercera capa, en la base**: `konto_space_role` no le da rol a quien debe activar los dos pasos y no lo ha
  hecho. Aunque una ruta y un servicio fallaran, las tablas de un espacio no le devuelven nada. Protege contra
  una revisión olvidada en el código, no contra una consulta escrita a mano con el rol de la aplicación: esa
  consulta podría marcar activos los dos pasos de su propia fila (límite de D-029, detallado en D-035). Cubre
  las tablas de los espacios; las funciones del titular no la repiten (D-035).
- **`require_2fa` alcanza al titular que lo activa.** Si todavía no tiene los dos pasos, queda obligado igual
  que los demás, sin periodo de gracia; la pantalla se lo advierte antes de confirmar. Así nadie puede exigir a
  su equipo lo que él no cumple, y la regla no tiene excepciones que probar.
- **El servicio de autorización es una función** (`spaces.InSpace`): busca el espacio con el rol efectivo que
  calcula la base, lo compara contra la tabla 6.2 (`roles.go`, un mapa de acción a roles) y abre la
  transacción con el alcance del usuario. Sin rol, de otro cliente o inexistente responde lo mismo: no
  encontrado. Con rol insuficiente, prohibido. En un espacio archivado no se escribe (`space_archived`).
- **Los cambios a miembros y personas bloquean la fila del espacio** (`FOR NO KEY UPDATE`) hasta terminar: dos
  cambios simultáneos corren uno tras otro. Es el mismo candado que toma un cambio a sus columnas, no estorba
  a las lecturas y la base solo se lo concede al Titular.
- **Reglas de miembros que faltaban**: al titular del cliente no se le cambia ni se le quita el rol; a un
  usuario con el acceso revocado no se le da rol hasta restaurarlo; el rol por omisión al agregar es Lector.
- **Reglas de personas que faltaban**: una persona archivada no se edita (se restaura primero); restaurar una
  cuyo nombre ya usa otra responde conflicto en lugar de renombrarla; solo se liga a un usuario que tiene rol
  en el espacio; si al agregar a un miembro su nombre ya lo lleva otra persona, la suya se crea con un número
  («Luis (2)»); el color automático es el menos usado del espacio.
- **La bitácora guarda el momento real de cada registro** (`clock_timestamp()`), no el del inicio de la
  transacción: una operación que deja varios registros los muestra en el orden en que ocurrieron.
- **Lo que el titular hace con su cliente usa funciones de la base** (`konto_owner_*`, D-029), y el límite de
  usuarios adicionales se cuenta ahí, con la fila del cliente bloqueada: dos invitaciones simultáneas no lo
  rebasan. El mensaje del rechazo dice el límite y las dos salidas (revocar a alguien o pedir más).
- **Revocar no es desactivar**: el titular «revoca el acceso» (acción `user.access_revoked`); el
  superadministrador «desactiva» (`user.disabled`). El efecto en la cuenta es el mismo, pero la bitácora
  distingue quién lo hizo y la pantalla del titular no ofrece nada sobre cuentas que administra Konto. Desde la
  revisión independiente la base también lo distingue (`users.revoked_by_owner`): el titular solo restaura lo
  que él revocó (D-035).

### D-033 — Frontend de la etapa 2: espacio abierto, guardias y bitácora

- **El espacio abierto vive en un contexto, no en la dirección** (`web/src/spaces/`). El servidor recuerda el
  último usado (`users.last_space_id`), así que otro dispositivo abre el mismo, y las direcciones son iguales
  para todos (`/espacio`, `/bitacora`): un enlace compartido no lleva a alguien a un espacio que no tiene. Al
  cambiar de espacio, las pantallas de configuración se montan de nuevo (llave = espacio).
- **Dónde va el selector**: en el teléfono, en la barra superior, como pide la sección 15.3. En escritorio no
  hay barra superior (la sección 15.2 pide barra lateral y así quedó en la etapa 1), de modo que va arriba de
  la barra lateral, siempre a la vista. Con un solo espacio muestra su nombre sin lista; sin espacios, nada.
- **Direcciones nuevas**: `/cliente` (configuración del cliente), `/espacio/miembros`, `/espacio/personas`,
  `/espacio/general` y `/bitacora`. Las guardias `ClientOwnerOnly` y `SpaceOwnerOnly` muestran «Página no
  encontrada» a quien no le toca, igual que el servidor responde 404: no se anuncia lo que no se puede abrir.
- **`onApiFailure` sustituye a `onUnauthorized`** (`lib/api.ts`): avisa de toda petición que el servidor
  rechaza. Con él, la sesión se vuelve a leer ante `not_authenticated` o `two_factor_setup_required` (el
  titular pudo exigir los dos pasos mientras la pantalla estaba abierta) y la lista de espacios ante
  `space_archived`, `not_found` o `forbidden` de una ruta de espacio (alguien archivó el espacio o cambió el
  rol). Ninguna pantalla tiene que manejar esos casos por su cuenta.
- **Fechas de la bitácora del espacio en la zona del espacio** (D-020), y también los días de sus filtros
  (`startOfDayInZone`): «del 1 al 9» son los días de ese espacio, no los del navegador.
- **Un solo componente para el antes y el después** (`components/AuditChanges.tsx`), que usan la bitácora de
  plataforma y la del espacio. Muestra roles, colores y zonas horarias con su nombre, y el usuario ligado por
  su nombre y no por su identificador.
- **Colores de las personas**: diez claves con un solo valor para los dos temas (variables `--person-*`).
  Contraste del punto de color contra las superficies donde aparece: de 3.1 a 4.3 sobre las del tema claro y
  la tarjeta del oscuro; sobre el fondo de selección del tema oscuro baja a 2.7, por eso la opción elegida se
  marca con borde y no con otro fondo. El color nunca es el único dato: siempre va con el nombre.
- **El botón de invitar no se apaga al llegar al límite**: el límite lo decide el servidor (el administrador
  pudo ampliarlo), y su explicación se muestra en el mismo diálogo. El contador avisa «límite alcanzado».
- **Cambiar de app autenticadora** es un diálogo de tres pasos en Mi cuenta: confirmar con contraseña y
  código, escanear y confirmar el código nuevo, y guardar los códigos de recuperación nuevos (D-026).
- **Pruebas**: la API simulada contesta por omisión `GET /spaces` con un usuario sin espacios, para que las
  pruebas de pantallas que no tratan de espacios no tengan que declararlo.

### D-034 — Prueba de punta a punta por etapa y revisión en navegador

Amplía D-024.

- **Cada etapa tiene su prueba, con su propia instalación** (`internal/e2e`): `TestAcceptance` (etapa 1) y
  `TestSpacesAcceptance` (etapa 2) comparten solo la preparación (`deployment_test.go`). Se pueden correr por
  separado y una falla en una no arrastra a la otra.
- **La prueba consulta la base directamente en dos casos**, porque son criterios de aceptación que la API no
  puede enseñar: que el correo en cola no se pueda leer (arranca el worker después de revisar la fila
  pendiente, y comprueba que al enviarse deja de guardarse el contenido) y que, con el rol de la aplicación y
  el alcance de un usuario, las credenciales de otro no se lean ni se cambien, ni siquiera desde el titular.
- **Revisión en navegador**: las pantallas nuevas se revisaron con Chrome sin interfaz contra una instalación
  temporal (tema claro y oscuro, escritorio y teléfono, sin errores de consola ni de la política de
  contenido). Se hizo con un guion desechable que no forma parte del repositorio; una prueba automática de
  interfaz en navegador sigue fuera del alcance (necesitaría instalar un controlador de navegador).

### D-035 — Lo que cambió con la revisión independiente de la etapa 2, y los riesgos que se aceptan

Al cerrar la etapa revisaron el código dos agentes de solo lectura, por separado: uno la seguridad por fila y
las funciones de la base, otro la autorización de la API (guardia, servicios y rutas). Cada hallazgo se verificó
contra el código antes de cambiar nada. Todo lo de la base cambió en las migraciones 0002 y 0004, que no están
publicadas ni aplicadas fuera de las bases de prueba.

**Cambios**

- **El titular podía restaurar a quien había desactivado el superadministrador** (alcanzable por la API: los
  dos dejaban `status = 'disabled'`). Columna nueva `users.revoked_by_owner`: la pone
  `konto_owner_revoke_access`, la quita restaurar, y la quitan también desactivar y reactivar en el panel.
  `konto_owner_restore_access` rechaza sin ella (código `KT004`), el usuario no la cambia en su fila
  (`users_guard_identity`) y solo puede estar en un usuario desactivado. Los usuarios que ya existían quedan
  sin la marca, que es lo correcto: hasta la versión 0.1.0 solo el panel desactivaba. En la configuración del
  cliente esa cuenta aparece como «Desactivado por Konto», sin acciones. En el panel aparece «Revocado por su
  titular», y el superadministrador puede desactivarla para que la decisión pase a la plataforma; la bitácora
  anota el cambio de la marca.
- **Reactivar en el panel no contaba el límite de usuarios adicionales.** Ahora lo cuenta igual que restaurar,
  con la fila del cliente bloqueada antes que la del usuario (el mismo orden que las funciones del titular,
  para que una reactivación y una invitación simultáneas se ordenen en lugar de bloquearse entre sí).
- **Disparadores sin `search_path`.** `users_guard_identity` y `spaces_guard_client_owner_fields` corrían con
  el de la sesión que los dispara; con un tipo temporal llamado `regclass`, `row_security_active` podía
  responder falso y dejar pasar un cambio de identidad. Ahora fijan `pg_catalog, public, pg_temp`, igual que
  `set_row_actor`; los dos de la migración 0001 (`set_updated_at` y `users_keep_client`) se ajustan con
  `ALTER FUNCTION` en la 0002. La prueba `TestFunctionsFixTheirSearchPath` exige lo mismo a toda función nueva.
  No se le quitó al rol de la aplicación el permiso `TEMPORARY`: con el `search_path` fijo ya no hace falta, y
  sería un cambio en la creación de la base del VPS.
- **Bitácora**: el rol de la aplicación inserta por columnas, sin `id` ni `created_at`; los pone la base.
- **Funciones del titular**: `konto_owner_issue_invitation` excluye a los superadministradores, como ya lo
  hacían revocar y restaurar; `konto_owner_revoke_access` rechaza una hora nula, con la que las sesiones se
  contaban como cerradas sin cerrarse.
- **Rutas del panel con su propio tipo de manejador** (`panelHandler`), que recibe al superadministrador
  (`platform.Actor`) ya comprobado por la guardia. Antes la única barrera de un manejador del panel era
  declararlo con `admin()`; ahora no compila declarado con `app()`, y `checkRoutes` exige que las rutas del
  panel sean exactamente las de `/api/v1/admin/`.
- **Cursor de la bitácora**: un identificador de 36 caracteres que no era UUID llegaba a la consulta y
  respondía 500; ahora `invalid_cursor`.
- **Revocarse a sí mismo** con el identificador en mayúsculas lo rechazaba la base con otro mensaje; ahora se
  compara sin distinguir mayúsculas.

**Riesgos que se aceptan**

- **Consultas escritas a mano con el rol de la aplicación** (límite ya aceptado en D-029). Con el alcance de un
  usuario, quien pueda escribir SQL con ese rol podría: anotar intentos de acceso con la dirección IP o el
  correo de otro, o con fecha futura (bloquear una IP o suprimir los correos de restablecimiento de alguien);
  marcar activos los dos pasos de su propia fila y pasar la tercera capa de D-032; usar las funciones del
  titular sin los dos pasos o con el cliente suspendido (`konto_is_client_owner` no lo revisa a propósito: el
  titular que exige los dos pasos sin tenerlos todavía lee su cliente en la misma transacción); y escribir a su
  nombre registros de bitácora con acción e IP libres. Quien tiene ese acceso ya puede tomar el alcance de
  plataforma con `set_config` y verlo todo. Estas protecciones existen contra un filtro olvidado o un
  identificador ajeno en una ruta, y contra eso funcionan. Se revisa si algún día la aplicación ejecuta SQL que
  no escribió ella.
- **Invitar y revocar en ciclo.** Cada invitación manda un correo y aparta la dirección (`users_email_unique`);
  no hay tope para invitar ni para reenviar, y una invitación nunca aceptada no libera el correo. El mensaje
  «Ya existe una cuenta de Konto con ese correo» dice si un correo tiene cuenta (D-029). Solo lo puede hacer un
  titular, queda en la bitácora de plataforma con su nombre y el superadministrador puede desactivarlo. Queda
  como duda para el propietario: un tope diario y liberar el correo de las invitaciones nunca aceptadas.
- **Una ruta registrada directamente en el enrutador** (`server.go`) no pasaría por la guardia ni por las
  pruebas, que recorren la tabla. `handler()` solo registra la tabla y la respuesta de ruta inexistente, y su
  comentario lo dice; se cuida en la revisión de cada cambio.
- **Activar los dos pasos sin contraseña** con un secreto pendiente que no caduca: ya aceptado en D-027.

### D-036 — Ajustes del titular en la etapa 3: dos pasos, límite visible, cancelar invitaciones y tope diario

Pasos 1 a 3 del prompt de la etapa 3. Migración `0005_ajustes_del_titular.sql`; las funciones de la 0002 se
reemplazan con `CREATE OR REPLACE` (conservan firma y permisos). Sustituye lo que decían D-032 («`require_2fa`
alcanza al titular que lo activa, sin periodo de gracia»), D-033 («el botón de invitar no se apaga al llegar al
límite») y el riesgo «invitar y revocar en ciclo» de D-035.

- **Exigir dos pasos solo con los dos pasos propios.** `konto_owner_set_require_2fa` rechaza con `KT005` pasar
  de «opcional» a «obligatoria» si el titular no tiene `totp_enabled`; el servicio lo revisa antes con la
  identidad de la petición y responde 409 con el camino («actívala en Mi cuenta»). Quitarla siempre se puede.
  Si después el superadministrador le restablece los dos pasos al titular, la exigencia lo alcanza como a los
  demás: es el único caso que queda de «titular obligado», y lo resuelve la pantalla de activar los dos pasos.
- **Límite visible.** La configuración del cliente dice «N de M usuarios» junto al botón; cuentan los
  adicionales activos y las invitaciones pendientes (todo lo que no está desactivado, como hasta ahora). En el
  límite el botón se desactiva, con la cuenta como descripción accesible. El servidor sigue rechazando.
- **Cancelar una invitación borra la cuenta invitada** (`konto_owner_cancel_invitation`). Es la única forma de
  que el correo quede libre sin cambiar `users_email_unique` ni las búsquedas por correo del acceso. Solo
  aplica a cuentas `invited` sin contraseña, que nunca entraron. Sus roles se quitan, sus personas se
  conservan sin usuario (pudieron recibir movimientos) y sus sesiones, enlaces e intentos se borran en cascada.
  Los registros de bitácora a su nombre (un intento de acceso con su correo y una contraseña cualquiera deja
  uno) se conservan con `user_id` nulo: siguen ligados por `entity_id`, y sin eso cualquiera podría impedir la
  cancelación con un intento de acceso. El registro `user.invitation_cancelled` guarda correo y nombre. La
  bitácora del espacio no anota el rol quitado ni la persona desligada: el invitado nunca tuvo acceso.
- **En la pantalla, a un invitado se le reenvía o se le cancela la invitación; revocar es para quien ya entró.**
  El servidor sigue aceptando revocar a un invitado (la API no cambia), pero cancelar es lo que libera el
  correo. El diálogo de cancelar cierra con «Conservarla», no con «Cancelar» (`ConfirmDialog.dismissLabel`).
- **Tope de 10 envíos al día por cliente**, contando invitar, reenviar y restaurar a quien nunca aceptó (las
  tres pasan por `konto_owner_issue_invitation`). El día es el del cliente (`clients.timezone`) con la hora que
  pasa la aplicación, y la fila del cliente se bloquea antes que la del usuario: dos envíos simultáneos no lo
  rebasan (prueba con dos usuarios distintos). Los envíos se anotan en `invitation_sends` (solo cliente y hora:
  cancelar no devuelve el envío al tope). El rol de la aplicación no tiene permisos sobre esa tabla y su única
  política no deja pasar filas. Al rebasarlo responde 429 `daily_limit` con `retry_after` y el mensaje dice la
  hora en que se libera (la medianoche siguiente del cliente, con el formato de los correos). Los envíos del
  superadministrador desde el panel no cuentan: no pasan por las funciones del titular.

### D-037 — Cuentas, categorías y movimientos en la base: tablas, reglas y seguridad por fila

Migración `0006_cuentas_y_movimientos.sql` (pasos 4 y 5 del prompt de la etapa 3). Ajustes a los nombres de la
sección 7 de la especificación:

- **Políticas con el conjunto de espacios calculado una vez por consulta.** `konto_spaces_with_role(roles…)`
  devuelve los espacios donde el usuario tiene alguno de los roles, según `konto_space_role` (sigue siendo la
  única definición del rol). Las políticas de las tablas nuevas la usan como `space_id = ANY ((SELECT
  konto_spaces_with_role(…))::uuid[])`: la base la evalúa una vez (InitPlan) y usa los índices por espacio.
  Medición con 20 000 movimientos en un espacio (alcance de un Editor, mejor de 5): contar todo el espacio,
  2.7 ms contra 253 ms con `konto_space_role` por fila; un mes, 0.44 ms contra 26 ms; una página de 50,
  0.24 ms contra 0.78 ms. Las tablas de la etapa 2 se quedan como están (son chicas). La conversión a `uuid[]`
  es necesaria: sin ella `ANY ((SELECT …))` se lee como subconsulta.
- **Todo lo de un espacio lleva `client_id` y `space_id`** (también categorías, fuentes, reglas y tipos de
  cambio, que en la especificación solo traen `space_id`) y llaves foráneas compuestas: la cuenta, la
  categoría, la persona, la fuente de ingreso y la transferencia de un movimiento son de su espacio, y su
  plástico es de su cuenta.
- **La categoría de un movimiento es del tipo correcto por llave foránea**: `transactions.category_kind` es una
  columna calculada del tipo (gasto, devolución y ajuste → categoría de gasto; ingreso → de ingreso) que forma
  parte de la llave hacia `categories (id, space_id, kind)`. Las transferencias no llevan categoría.
- **Transferencias sin `from_transaction_id` ni `to_transaction_id`**: cada pata apunta a la transferencia
  (`transfer_id`) y la pata que sale y la que entra se distinguen por `direction` (índice único por
  transferencia y dirección). Evita llaves circulares. Un disparador diferido (al confirmar) exige dos patas,
  una que sale y otra que entra, en cuentas distintas, con el tipo de su clase (`card_payment` en pagos de
  tarjeta, `transfer` en las demás) y vivas o borradas juntas. `transfer_id` y `source` no cambian después del
  alta (no se conceden).
- **«Otro» banco no es una fila del catálogo**: la cuenta deja `bank_id` vacío y escribe `bank_other_name`. Así no
  hay una fila especial que desactivar por error.
- **Monedas**: los importes siempre van en centésimas de la unidad; `decimals` (0 o 2) solo dice cuántos
  decimales se muestran. Se agregaron `active` y `sort_order` a monedas para el panel. `spaces.base_currency`
  apunta al catálogo.
- **Cuentas y categorías se archivan, no se borran** (`archived_at`); la especificación menciona además
  `deleted_at`, pero borrar una cuenta o una categoría con movimientos no tiene sentido y una sin movimientos
  se archiva igual. Solo los movimientos llevan `deleted_at`. La clase y la moneda de una cuenta no cambian
  después del alta. Los plásticos son solo de tarjetas (llave hacia `accounts (id, kind)`), con a lo más un
  titular en uso por tarjeta.
- **Categorías en dos niveles**, la madre del mismo tipo (llave compuesta) y un disparador que impide un tercer
  nivel. Las de sistema no se archivan, no tienen madre y su clave no se concede a la aplicación.
- **Fuentes de ingreso con categoría y cuenta propuestas** (`category_id`, `account_id`), para que capturar un
  ingreso sea elegir la fuente y el importe (sección 8.2).
- **Permisos**: la configuración del espacio (cuentas, plásticos, categorías, fuentes, reglas, tipos de cambio)
  la cambia el Titular; los movimientos y transferencias los capturan Titular y Editor, y el Editor solo cambia
  los que él capturó; no hay borrado físico de movimientos. Las verificaciones de saldo las hacen también los
  Editores, porque su ajuste es un movimiento capturado; no se cambian después. Las reglas y los tipos de
  cambio sí se borran (son configuración). El contador de aplicaciones de una regla lo suma
  `konto_count_rule_hit`, que puede llamar quien captura en el espacio (el Editor no puede cambiar la regla).
- **Datos iniciales en la base** (`konto_seed_space`): una sola lista de categorías (sección 7.10, con color e
  ícono por grupo) y la cuenta Efectivo en la moneda base, con saldo cero desde el día de hoy del espacio. La
  llama un disparador al crear un espacio y la misma migración para los que ya existían; no hace nada si el
  espacio ya tiene categorías, y la aplicación no la puede ejecutar. Las categorías nacen a nombre de quien
  crea el espacio; la bitácora del espacio no las anota una por una.
- **Las columnas de periodos, MSI, importaciones, CFDI y recurrentes** (`card_period_id`, `installment_*`,
  `statement_*`, `cfdi_document_id`, `recurring_series_id`) llegan con sus etapas, junto con sus tablas.

### D-038 — Catálogo en el panel y configuración financiera del espacio por la API

Pasos 6 y 7 del prompt de la etapa 3 (`internal/platform/catalog.go` e `internal/ledger`).

- **El catálogo vive en el servicio de plataforma**, no en un paquete aparte: usa el alcance de plataforma, el
  autor (`platform.Actor`) y los errores de validación de ese paquete. El panel lo cambia en
  `/api/v1/admin/catalog…` y la aplicación lo lee en `GET /api/v1/catalog`, que trae también lo inactivo marcado
  (una cuenta que ya usa un banco o una moneda desactivados tiene que poder mostrarlos; los formularios solo
  ofrecen lo activo). Bancos y monedas no se borran: se desactivan. El código de una moneda no cambia. Sus
  cambios van a la bitácora de plataforma en la categoría nueva «catalog»; la moneda no tiene identificador
  UUID, así que su código va en el después del registro.
- **Paquete `internal/ledger` para lo financiero**, que entra a cada espacio por `spaces.InSpace` (no exporta
  nada nuevo de `internal/spaces`). La configuración (cuentas, plásticos, categorías) exige
  `ActionConfigure`; las consultas, `ActionView`.
- **Edición completa (`PUT`) en cuentas, plásticos y categorías**: tienen varios campos que se pueden vaciar
  (banco, últimos dígitos, persona dueña, ícono, madre), y con `PATCH` no se distingue «vaciar» de «no tocar».
  El formulario manda todo; la bitácora guarda solo lo que cambió.
- **Plásticos con rutas propias** bajo su tarjeta; el alta de la tarjeta acepta además sus plásticos iniciales.
  Titular o adicional no cambia después; con el titular archivado se puede dar de alta otro.
- **Lo que ya se usa se conserva**: un banco o una moneda desactivados, o una persona o categoría madre
  archivadas, se aceptan si la cuenta o categoría ya los tenía; para lo nuevo se rechazan.
- **Categorías**: una madre con subcategorías en uso no se archiva (primero se archivan o se mueven las hijas) y
  una hija no se restaura con la madre archivada. Una categoría con subcategorías no baja de nivel. Las de
  sistema se pueden renombrar, pero no se archivan ni bajan de nivel. Una nueva va al final de sus hermanas
  (las de sistema siguen al final, desde 900).
- **Colores e íconos son claves**: la paleta es la de las personas (D-017) y los íconos de categoría son una
  lista fija (`ledger.CategoryIcons`) que la interfaz traduce a su dibujo.
- **Fecha del saldo inicial**: no futura ni anterior a 1990; vacía usa hoy en la zona del espacio.

### D-039 — Movimientos: captura, edición, historia y tipos de cambio

Pasos 8 y 10 del prompt de la etapa 3 (`internal/ledger/transactions.go` y `exchange_rates.go`).

- **La historia de un movimiento la ven todos los miembros.** La bitácora de un espacio la lee solo su Titular
  (0004); para el detalle con historial, la migración 0006 agrega la política `audit_log_ledger_history_read`,
  que deja leer a cualquier miembro los registros de movimientos y transferencias de su espacio. La historia
  no muestra la dirección IP.
- **Valores por omisión en el alta**: la persona es la del plástico o la de quien captura (en gastos y
  devoluciones); un gasto o una devolución sin categoría queda en «Sin categoría» (también al editar), y un
  ingreso puede quedar sin categoría o tomar la de su fuente. Lo capturado a mano queda confirmado.
- **Fechas**: un movimiento no puede ser anterior a la fecha del saldo inicial de su cuenta (el saldo se cuenta
  desde ahí) ni estar más de 366 días adelante; por eso la fecha del saldo inicial no puede moverse después del
  primer movimiento vivo. La cuenta Efectivo nace con la fecha de hoy: para capturar algo anterior se cambia esa
  fecha.
- **Otra moneda**: el tipo de cambio guardado es importe en la cuenta ÷ importe original, con seis decimales,
  y se rechaza si no cabe en la columna (menos de 0.000001 o más de 99,999,999).
- **Edición completa (`PUT`)** como en cuentas y categorías (D-038). Las patas de una transferencia se editan
  desde la transferencia y un ajuste de saldo no se edita (se borra y se verifica de nuevo). Borrar es lógico
  (`DELETE` pone `deleted_at`) y se puede restaurar; borrar o restaurar una pata mueve las dos.
- **El Editor solo toca lo suyo**: se lee el movimiento, se compara `created_by` con quien llama y solo entonces
  se bloquea la fila (la base no deja bloquear lo que el usuario no puede cambiar). La lista marca `can_edit`.
- **Lista**: de lo más reciente a lo más antiguo y, en el mismo día, lo último capturado primero; paginación por
  cursor (fecha, alta, id). La búsqueda mira la descripción y las notas, el comercio normalizado (así
  «gasolinera» encuentra «GASOLINERA») y, si el texto es un importe («$245.50»), el importe. Filtrar por una
  categoría incluye sus subcategorías; el tipo «transfer» incluye los pagos de tarjeta.
- **Tipos de cambio manuales**: uno por moneda y día (registrar otro el mismo día lo reemplaza), nunca de la
  moneda base ni con fecha futura. Los registra el Titular y los ve cualquier miembro.

### D-040 — Transferencias: la clase sale de las cuentas

Paso 9 del prompt de la etapa 3 (`internal/ledger/transfers.go`).

- **La clase no se elige**: hacia una tarjeta de crédito es pago de tarjeta (patas `card_payment`); hacia una
  cuenta de efectivo desde otra que no lo es, retiro de efectivo; lo demás, transferencia (patas `transfer`).
  `transfers.kind` no se concede para cambiar, así que editar una transferencia no puede cambiar su clase: si
  las cuentas nuevas darían otra, se pide borrarla y capturarla de nuevo.
- **Entre monedas distintas** se captura lo que salió y lo que entró; cada pata guarda el importe de la otra como
  su importe original, con el tipo de cambio que resulta.
- Las dos patas comparten fecha, descripción y notas; no llevan categoría, persona ni marca de negocio. Se editan,
  borran y restauran juntas (por la transferencia o desde cualquiera de sus patas), y el Editor solo las suyas.
- La comisión del cajero es un gasto aparte en «Intereses y comisiones» (sección 9.4); el abono a tarjeta sin
  cuenta de origen llega con los periodos de tarjeta (etapa 5).

### D-041 — Reglas de categorización y «¿aplicar a futuros?»

Paso 12 del prompt de la etapa 3 (`internal/ledger/rules.go`).

- **Cómo comparan**: «contiene» y «empieza con» comparan el texto de la regla normalizado como `merchant_key`
  contra el comercio normalizado del movimiento, por palabras completas («OXXO» no coincide con «OXXOGAS»); la
  expresión regular se compara con la descripción original sin distinguir mayúsculas (RE2 de Go, sin riesgo de
  expresiones que tarden de más). Un texto que solo trae folios o números se rechaza: no queda nada que comparar.
- **Cuándo aplican**: solo en el alta y solo si no se eligió categoría ni fuente de ingreso (la fuente elegida
  trae su categoría y su marca de negocio, y le gana a la regla; ver D-042). Gana la primera regla por prioridad cuya
  categoría está en uso y es del tipo del movimiento (gasto o devolución → categoría de gasto; ingreso → de
  ingreso). La regla propone también persona y negocio, pero lo elegido y la persona del plástico ganan. Si
  ninguna regla coincide, las palabras clave de intereses y comisiones (lista fija en el código) proponen la
  categoría de sistema y, al final, en un gasto o devolución, «Sin categoría». La regla que
  aplicó queda en la bitácora del alta (`rule_id`) y suma a su contador con `konto_count_rule_hit`.
- **Orden**: prioridad de menor a mayor; las nuevas van al final (máxima + 10). Subir o bajar una regla renumera
  la lista de 10 en 10 para que un empate no deje el cambio sin efecto.
- **Prueba de una regla**: revisa los 500 movimientos más recientes (gasto, ingreso o devolución, no borrados) y
  devuelve hasta 50 coincidencias. Es parte de la configuración: solo el Titular.
- **«¿aplicar a futuros?»**: no es un campo de la edición del movimiento sino una acción aparte
  (`POST /rules/learn` con el movimiento) que la pantalla ofrece al Titular cuando cambia la categoría de un
  movimiento con comercio reconocible. Crea una regla `learned` «contiene» con el `merchant_key`, antes que todas
  las demás (son correcciones puntuales); si ya hay una aprendida para ese comercio, solo le cambia la categoría.
- Borrar una regla es físico (la tabla no tiene archivo) y no cambia los movimientos que ya categorizó.

### D-042 — Fuentes de ingreso y esperado contra recibido

Paso 13 del prompt de la etapa 3 (`internal/ledger/income.go`, `money.go`).

- **Día esperado según la frecuencia**: semanal, día de la semana (1 = lunes … 7 = domingo); quincenal, día del
  primer pago del mes (1 a 15); mensual, día del mes (1 a 31); irregular, sin día. La columna es la misma
  (`expected_day`, 1 a 31) y solo informa: lo esperado del mes no depende del día salvo en las semanales.
- **Esperado del mes**: mensual, un pago; quincenal, dos; semanal, uno por cada vez que su día de la semana cae en
  el mes (sin día, la parte proporcional: importe × días del mes ÷ 7). Las irregulares, las que no tienen importe
  y las archivadas no tienen esperado. El importe esperado se entiende en la moneda base del espacio.
- **Recibido del mes**: ingresos no borrados con fecha en el mes, por fuente; los que no tienen fuente se suman
  aparte. Una fuente archivada sigue en la vista si recibió algo ese mes.
- **Moneda base** (sección 8.3, para esta vista y los reportes que siguen): el importe de la cuenta si está en la
  moneda base; el importe original si la operación fue en la moneda base; si no, el de la cuenta por el tipo de
  cambio manual más reciente hasta la fecha del movimiento (o, si no hay ninguno antes, el primero después). Sin
  ningún tipo de cambio, el movimiento queda fuera de la suma y la vista dice cuántos quedaron sin convertir.
- **Captura de un ingreso con fuente** (sección 8.2): si no llega cuenta, se usa la de la fuente (si ella y la
  cuenta están en uso); la categoría y la marca de negocio salen de la fuente y le ganan a las reglas. Una fuente
  no admite una tarjeta de crédito como cuenta ni una categoría de gasto.
- Las fuentes se archivan, no se borran (como cuentas y categorías); restaurar choca si el nombre ya está en uso.

### D-043 — Saldos, verificación de saldo, tablero provisional y captura rápida

Pasos 14 a 16 del prompt de la etapa 3 (`internal/ledger/balances.go`, `dashboard.go`, `quick.go`).

- **Saldo calculado** al final de un día: saldo inicial + entradas − salidas no borradas desde `opening_date`; en
  tarjeta, los cargos suman a la deuda y los pagos y devoluciones la restan. Las cuentas que devuelve la API
  traen el saldo a hoy (`balance_cents`): los movimientos con fecha futura no cuentan todavía. Se calcula al
  pedirlo (con el índice por cuenta y fecha); no se guarda.
- **Verificación**: `GET /accounts/{id}/balance?date=` da el saldo de un día para mostrar la diferencia antes de
  registrar nada; `POST /accounts/{id}/balance-checks` guarda el registro (saldo real, calculado y diferencia) y,
  con `adjust`, crea el ajuste. La fecha va del inicio de la cuenta a hoy y la cuenta debe estar en uso. La hacen
  Titular y Editor (los que capturan), como permite la migración 0006.
- **Ajuste**: tipo y origen `adjustment`, categoría de sistema «Sin registrar», sin persona, en la fecha de la
  verificación, por el valor absoluto de la diferencia. En una cuenta, una diferencia positiva entra y una
  negativa sale; en una tarjeta (saldo = deuda), al revés. No se edita; se borra como cualquier movimiento, y la
  verificación queda como registro.
- **Tablero provisional** (mes en la moneda base, con la regla de D-042): ingresos; gastos menos devoluciones;
  diferencia; gasto neto por categoría principal (las subcategorías suman en su madre), de mayor a menor. Las
  transferencias y los pagos de tarjeta no cuentan (sección 8.1). Los ajustes van aparte (`unrecorded_cents`):
  son la fuga de la sección 12.4, no un gasto. Incluye los movimientos del mes con fecha futura.
- **Captura rápida**: `GET /categories/quick` da 8 categorías de gasto en uso y que no son de sistema: las que más
  usó quien llama en los últimos 180 días (en empate, la de uso más reciente), luego las más usadas del espacio y
  al final las del orden de la configuración. Una categoría con subcategorías en uso entra solo si ya se usó.

### D-044 — Pantallas de finanzas: listas, filtros y formularios

Parte C del prompt de la etapa 3 (`web/src/pages/accounts`, `movements`, `space`, `admin/CatalogPage.tsx`).

- **Lista responsiva**: `DataList` decide por el ancho (`useNarrowScreen`, menos de 640 px) entre tabla y
  tarjetas. Cada columna dice con `card` dónde va en la tarjeta; los movimientos dibujan la suya
  (`MovementCard`) y la tarjeta entera es el enlace al detalle, sin botones dentro.
- **Filtros de movimientos en la dirección** (`?account_id=…&status=…`): «Ver movimientos» del detalle de una
  cuenta llega ya filtrado, y Atrás o un enlace copiado conservan lo filtrado. En escritorio los campos están en
  línea y cada cambio vuelve a pedir la lista; en el celular van en un panel que junta los cambios y los aplica
  al confirmar, y encima de la lista queda el resumen de filtros activos, cada uno quitable. El filtro de origen
  solo ofrece los que existen en esta etapa (captura, captura rápida y verificación de saldo).
- **Pantallas de finanzas con espacio abierto**: la guardia `SpaceRequired` muestra el aviso de «sin espacios»
  en lugar de la pantalla; cambiar de espacio la reinicia (sin filtros ni diálogos del anterior).
- **Captura completa**: arranca en el efectivo (o en la cuenta del filtro) con la fecha de hoy del espacio. En
  el alta, la categoría, la persona y la marca de negocio pueden quedar en «Automática» para que propongan las
  reglas, la fuente o el plástico (D-041, D-042); elegir una fuente llena su cuenta y su categoría a la vista.
  La edición manda todos los datos (D-038). La moneda de la operación se elige aparte; si es otra, se escriben
  los dos importes y se muestra el tipo de cambio que resulta.
- **«¿Aplicar a futuros?»** se ofrece al Titular al corregir la categoría de cualquier movimiento con comercio
  reconocido, no solo de los importados (la importación llega en la etapa 6), y nunca hacia una categoría de
  sistema.
- **Transferencias**: una sola captura con «Sale de» y «Entra a»; la clase (transferencia, pago de tarjeta o
  retiro) se anuncia según las cuentas, igual que la decide el servidor (D-040). Desde el detalle de una pata se
  edita la transferencia completa.
- **Configuración del espacio**: categorías, reglas y tipos de cambio son pestañas de `/espacio`. El ícono de una
  categoría no se edita en esta etapa (no hay juego de íconos); la edición conserva el que tenga. Las reglas se
  ordenan con «Subir» y «Bajar» y se prueban desde su diálogo antes de guardarlas.
- **Tarjetas** usa la misma pantalla que las cuentas, filtrada, con la deuda en lugar del saldo; los periodos y los
  MSI llegan en la etapa 5.
- **Captura rápida** (`/capturar`): arriba «Gasto | Ingreso»; el gasto pide importe, una de las 8 categorías como
  botón (tocarla otra vez la quita), la cuenta (el efectivo) y la descripción opcional; el ingreso, importe,
  fuente (la primera en uso), cuenta (la de la fuente) y fecha. Tras guardar se limpia y muestra un enlace al
  movimiento. `/capturar?modo=ingreso` abre el ingreso. Ya no queda ninguna pantalla «Próximamente»: se retiró.
  En el celular el botón de guardar se queda pegado sobre la barra de abajo, al alcance del pulgar.
- **Ingresos** (`/ingresos`): mes con flechas (hasta 12 meses adelante, para ver lo esperado), indicadores de
  esperado, recibido y sin fuente, y una fila por fuente con su estado en texto (completo, parcial, pendiente).
  Las fuentes archivadas se restauran desde su propia tarjeta.
- **Tablero provisional** en el inicio: fila de indicadores y gasto por categoría como barras horizontales de un
  solo tono, de mayor a menor, con nombre, importe y porcentaje escritos (se lee sin las barras) y el detalle en
  el `title`. El tono es `--color-chart-bar` (#2f6fc4 claro, #5b9cf0 oscuro), validado contra la superficie de
  cada modo; en alto contraste la barra usa el color del texto. No se avanza más allá del mes en curso. Una
  categoría que no llega al 1 % se marca «<1%».
- **Revisión en Chrome** (390 × 844 y 1280 × 900, claro y oscuro): los datos de un movimiento o una cuenta usan
  la clase `.facts` (pares envueltos, dos columnas en el celular), distinta de `.details` de la etapa 2; las
  tarjetas dejan menos margen interior en el celular; la pestaña elegida se centra cuando las pestañas se
  desplazan de lado; el detalle de una transferencia omite categoría, persona, negocio y comercio, y la
  bitácora nombra en español sus campos («Sale de», «Entra a», «Clase»). El tipo de cambio se muestra sin ceros
  de sobra (17.25).

### D-045 — Revisión independiente de la etapa 3

Paso 19 del prompt. Dos agentes de solo lectura revisaron por separado:

- el servidor: migraciones `0005` y `0006`, `internal/ledger`, y los manejadores y rutas de finanzas;
- las pantallas de finanzas.

Cada hallazgo se comprobó aquí, contra el código, antes de tocar nada.

Servidor:

- **Restaurar un movimiento no revisaba el inicio de su cuenta.** Mientras estaba borrado, el Titular podía
  mover la fecha de inicio después de él, porque `checkFirstMovement` solo mira los movimientos vivos. Al
  restaurarlo, el movimiento no contaba en el saldo pero sí en el tablero. En una transferencia, solo descuadraba
  una pata. Corregido: restaurar responde 409 con la cuenta y su fecha de inicio, también si es una pata de
  transferencia. Prueba: `TestRestoreRespectsTheOpeningDate`.
- **Dos verificaciones de saldo simultáneas creaban dos ajustes.** Pasa con un doble clic o un reintento.
  Corregido: un candado consultivo por cuenta (clase 8723) que dura hasta el final de la transacción. La segunda
  verificación calcula el saldo con el ajuste de la primera. Es un candado consultivo porque la seguridad por
  fila no deja que el Editor bloquee la fila de la cuenta. `TestConcurrentBalanceChecksAdjustOnce` comprueba el
  resultado, pero no reproduce la carrera de forma fiable: sin el candado también pasó en 5 corridas.
- **Aceptado: capturar mientras el Titular mueve el inicio de la cuenta.**
  - Si las dos cosas ocurren en el mismo instante, un movimiento puede quedar antes del inicio nuevo.
  - No se pierde nada: el movimiento se ve, y al editarlo se pide corregir la fecha.
  - Cerrarlo exige bloquear la cuenta en cada captura, y el Editor no puede bloquearla.
  - Se revisa con los periodos de tarjeta (etapa 5).

Pantallas:

- **Cambiar de espacio conservaba los filtros de la dirección.** Los filtros de cuenta, categoría o persona son
  del espacio anterior, y la lista quedaba vacía sin forma de limpiarla. Corregido: el selector quita la búsqueda
  de la dirección, y desde un detalle lleva a su lista.
- **«245,50» se guardaba como $24,550.00.** Corregido: `parseAmount` trata la coma como separador de miles si
  separa grupos de tres cifras, y como decimal si va sola con uno o dos decimales. Cualquier otra coma se
  rechaza.
- **Una fuente de ingreso con su cuenta archivada** dejaba en el formulario una cuenta que no se podía guardar.
  Corregido: solo se pone la cuenta de la fuente si sigue en uso.
- **Si fallaba la carga de cuentas, categorías y personas, no había aviso**, y los botones no hacían nada.
  Corregido: se muestra el error con «Reintentar» en movimientos, el detalle, la cuenta e ingresos.
- **«← Movimientos» perdía los filtros.** Corregido: el enlace de la lista al detalle lleva la búsqueda.
- **Un día esperado mal escrito («1o») se mandaba vacío.** Corregido: ahora marca el error en el campo.
- **La historia escribía el importe original con «$» aunque fuera en dólares.** Corregido: el importe original
  se escribe en su moneda («US$»).
- **En una tarjeta, una diferencia en contra salía en verde.** En una tarjeta, una diferencia positiva es deuda
  sin registrar. Corregido: se pinta en rojo (`Money inverted`).

Lo que ambos revisores dieron por correcto:

- Las cuentas cuadran: el saldo de débito, efectivo y tarjeta; el tablero sin transferencias, con las
  devoluciones restando de su categoría; y el tipo de cambio más cercano anterior.
- Las dos patas de una transferencia se cambian, se borran y se restauran juntas.
- Los permisos se cumplen: el Editor solo cambia lo suyo y el Lector no escribe nada. La configuración es del
  Titular, tanto en el servidor como en las políticas de la base.
- Cada consulta se limita a su espacio, y no hay SQL armado con texto.
- La edición conserva persona, negocio, plástico, moneda y fuente.

## Etapa 4

### D-046 — Fuente propuesta en la captura rápida de ingreso

Paso 1 del prompt de la etapa 4. Ruta nueva `GET /api/v1/spaces/{id}/income-sources/suggested` (la piden quienes
capturan), con `source_id` (o nulo) y `reason` (`expected`, `last_used` o `none`). Lógica en
`internal/ledger/quick.go`.

- **Por fecha:** compiten las fuentes en uso con frecuencia y día esperado que no tengan ningún ingreso vivo en el
  mes, en la zona del espacio. Cada una tiene sus fechas esperadas del mes: la del día (el último del mes si es más
  corto) si es mensual; ese día y quince después si es quincenal; cada vez que cae su día si es semanal. Gana la de
  fecha más cercana a hoy, antes o después; en empate, la que ya debió llegar y luego la de nombre menor. Solo cuenta
  el mes en curso: el día 30, una fuente del día 1 está a 29 días, no a 2.
- **Se tomó la regla al pie de la letra:** una fuente quincenal o semanal deja de competir por fecha en cuanto recibe
  un ingreso en el mes. Para los pagos siguientes la cubre la segunda regla, porque casi siempre es la última que se
  usó.
- **Última usada:** la fuente en uso del ingreso vivo más reciente (por fecha de captura) que capturó quien llama.
  Un ingreso borrado no cuenta como uso y una fuente archivada no se propone.
- **Pantalla:** la captura rápida arranca con la fuente propuesta y su cuenta; al guardar un ingreso vuelve a pedir
  la propuesta y, si cambia, el formulario empieza con la nueva.

### D-047 — La carrera de la doble verificación de saldo, reproducida

Paso 2 del prompt de la etapa 4. `TestConcurrentBalanceChecksAdjustOnce` ya no depende de la suerte: la prueba
retiene la fila de la cuenta con `FOR UPDATE` desde la conexión del dueño. Cada verificación calcula el saldo y se
detiene al insertar su ajuste, porque la llave foránea del movimiento lee esa fila. La prueba espera a ver dos
conexiones detenidas en un candado (`pg_locks` de su propia base) y entonces suelta la fila.

- **Sin el candado consultivo (quitado a mano):** falló 3 de 3 corridas, con dos ajustes, el efectivo en 280 000
  en lugar de 290 000 y «Sin registrar» en 20 000.
- **Con el candado:** pasa siempre; la segunda verificación espera en él y calcula con el ajuste de la primera.
- La protección de D-045 es real. Lo que fallaba era la prueba: las dos peticiones casi nunca coincidían entre el
  cálculo y la inserción.

### D-048 — Correo sin servidor SMTP y vigencia de los correos en cola

Paso 3 del prompt de la etapa 4.

- **Sin servidor de correo el worker arranca igual.** `RequireWorker` ya no exige `KONTO_SMTP_HOST`.
  `Config.MailDelivery()` dice cómo se entrega: `smtp`, `folder` (`KONTO_MAIL_DIR`, solo en desarrollo) o `none`.
  Con `none`, `konto worker` abre la base (comprueba el rol y el esquema, para que systemd marque el error si algo
  está mal), escribe una sola vez en el registro que no hay servidor de correo y espera la señal sin tocar la cola:
  los correos quedan pendientes, sin gastar intentos ni marcarse como fallidos. Al definir `KONTO_SMTP_*` y
  reiniciar, salen los que siguen vigentes. La API también lee `KONTO_SMTP_*` (para el enlace del panel y el
  estado del sistema), así que la guía pide reiniciar los dos servicios.
- **Vigencia de un correo en la cola**, contada desde que se encola (`notify.Validity`): una invitación, 48 horas, y
  un restablecimiento de contraseña, 30 minutos, lo mismo que sus enlaces (una prueba de `auth` lo amarra), porque
  mandarlo después solo entregaría un enlace vencido. Los avisos sin enlace (seguridad y los de etapas siguientes),
  7 días.
- **Al vencer** (`notify.Expire`): un pendiente pasa a fallido con el error «Venció sin enviarse.» (y el último
  error, si lo hubo), y se borra el contenido cifrado. Lo hacen el worker antes de cada pasada y
  `konto maintenance` a diario, para que la cola no guarde contenido vencido mientras no hay servidor. No hace falta
  migración: la vigencia sale del tipo y de `created_at`.
- **Cambio a D-030: un fallido conserva su contenido cifrado mientras está vigente**, para que el panel pueda
  reintentarlo (paso 6). Antes se borraba al fallar. Como mucho son 7 días; al vencer lo borra `Expire`.
- Los reintentos siguen como en la etapa 1 (1, 5 y 15 minutos; 1, 3, 6 y 12 horas: unas 22 horas), no como dice la
  sección 13.2.

### D-049 — Enlace de invitación en el panel sin servidor de correo

Paso 4 del prompt de la etapa 4.

- **`platform.Service.WithoutMailServer()`** lo llama `konto api` cuando `MailDelivery()` es `none`. Desde entonces,
  «Reenviar invitación» del panel (`POST /api/v1/admin/users/{id}/resend-invitation`, ahora con manejador propio)
  no encola el correo: la respuesta trae, además del usuario, `invitation_link`. Es la única vez que se ve, porque
  la base solo guarda la huella del token; la respuesta lleva `Cache-Control: no-store` y el registro del servidor
  no anota cuerpos. Con servidor de correo, la respuesta es la de siempre.
- **No se encola también el correo** cuando se muestra el enlace: el superadministrador ya lo entrega a mano, y si
  saliera días después, cuando se configure el SMTP, llegaría con un enlace usado.
- **Al reenviar desde el panel se anulan las invitaciones que seguían en la cola** para ese correo
  (`notify.CancelPending`, error «Anulado: se generó otro enlace de invitación.»), con o sin servidor: llevaban el
  enlace anterior, que ya no sirve. Sirve sobre todo para la invitación de la alta del cliente, que espera en la
  cola. El reenvío del titular no las anula, porque con su alcance la seguridad por fila no le deja modificar la
  cola; al configurar el SMTP saldrían las dos, y la vieja con un enlace que ya no sirve. Se acepta: el titular no
  reenvía mientras no hay SMTP salvo por error.
- **Bitácora:** acción nueva `user.invitation_link_shown` («Enlace de invitación mostrado en el panel») en lugar de
  `user.invitation_resent`, con la fecha de vencimiento del enlace.
- **El titular no tiene esta opción:** su reenvío (`/api/v1/client/users/{id}/resend-invitation`) encola como
  siempre y la invitación espera al SMTP.
- **Pantalla:** el diálogo del usuario explica que, sin servidor de correo, el enlace se mostrará una sola vez; al
  terminar muestra el enlace con «Copiar enlace» (`InvitationLinkNotice`). La alta de un cliente no muestra
  enlace: el prompt lo pide en «Reenviar invitación», y el aviso del panel sin SMTP (paso 6) lo explica.

### D-050 — `konto admin send-test-email` y SMTP local sin cifrar en desarrollo

Paso 5 del prompt de la etapa 4.

- **`konto admin send-test-email --to CORREO`** manda el correo de prueba (`notify.TestEmail`, con la plantilla de
  la marca, el entorno y la hora) directo por el SMTP de `config.env`, sin pasar por la cola ni abrir la base: así
  el resultado es inmediato y, si el servidor lo rechaza, la consola muestra su error. Sin `KONTO_SMTP_HOST` explica
  qué variables llenar y que después hay que reiniciar la API y el worker. No queda en la bitácora: no cambia nada.
- **SMTP sin cifrar solo en desarrollo y con un servidor de la propia máquina** (`SMTP.LocalPlaintext`, para
  `localhost`, `127.0.0.1` o `::1` con `KONTO_ENV=dev`). Konto sigue exigiendo TLS en test y prod. Hacía falta para
  probar con un servidor SMTP local (Mailpit, o el servidor de prueba `notifytest.StartSMTP`) desde el binario
  compilado: la prueba de la consola y la de punta a punta (paso 15). Si el servidor local ofrece STARTTLS, se usa.
- **`notifytest.StartSMTP`**: servidor SMTP mínimo, sin cifrar y en 127.0.0.1, que guarda lo que recibe. Lo usan
  las pruebas de otros paquetes; las de `notify` conservan su servidor propio con TLS.

### D-051 — Cola de correo y estado del sistema en el panel

Pasos 6 y 7 del prompt de la etapa 4. Rutas nuevas del panel: `GET /api/v1/admin/outbox?status=`,
`POST /api/v1/admin/outbox/{id}/retry` y `GET /api/v1/admin/system`. Pestañas «Correo» (`/admin/correo`) y
«Sistema» (`/admin/sistema`).

- **Cola** (`notify.ListOutbox`, `CountOutbox`, `RetryFailed`; `platform.Outbox` y `RetryMail`): por estado, hasta
  100 correos (la cola se limpia a los 30 días) y los totales de cada estado. Solo columnas en claro: destinatario,
  tipo, estado, intentos, error, fechas y la vigencia. El asunto y los cuerpos nunca salen de la base ni se
  descifran (una prueba revisa la respuesta cruda). La respuesta trae `delivery` para el aviso sin SMTP.
- **«Reintentar»** solo para un fallido vigente que conserva su contenido (D-048): vuelve a pendiente con los
  intentos en cero y queda en la bitácora (`mail.retried`, categoría nueva «Correo», con destinatario y tipo). Uno
  vencido o anulado responde 409.
- **Estado del sistema** (paquete nuevo `internal/system`, opción `System` de la API): versión del binario, entorno,
  última migración aplicada (de `schema_migrations`) y la que espera el binario, entrega del correo (servidor y
  puerto, nunca el usuario ni la contraseña) con pendientes, fallidos y el pendiente más antiguo; `pdftotext`,
  `pdftoppm` y `tesseract` (ruta configurada o el `PATH`, versión de la primera línea que escriben, sin shell y con
  5 segundos como máximo); espacio libre y total de `KONTO_DATA_DIR` (`statfs`); y el último respaldo correcto.
- **Marca del respaldo:** el script de respaldo escribe `KONTO_DATA_DIR/backup-status.json` al terminar bien
  (`finished_at`, `dump`, `dump_bytes`). Va en la carpeta de datos porque es la que el servicio puede leer con su
  endurecimiento. Konto solo la lee. Si tiene más de 26 horas, el panel avisa que el respaldo está atrasado.
- **Avisos en pantalla:** sin servidor de correo, la cola y el estado explican que los correos esperan, cuánto
  valen y que el enlace de invitación se copia desde «Reenviar invitación»; con menos del 10 % de disco libre o sin
  respaldo, el estado lo dice.
- La cola de importaciones de la sección 16 va con la importación (etapa 6).

### D-052 — Respaldo diario y prueba de restauración con un solo script

Paso 11 del prompt de la etapa 4 y sección 17.3. `deploy/konto-backup.sh` con dos órdenes: `backup` (la corre
el temporizador del VPS) y `restore-test`. Es el mismo archivo en la Mac y en el VPS, y lo prueba
`internal/e2e/backup_acceptance_test.go` con la base temporal de la prueba de punta a punta.

- **Configuración** igual que el binario: variables de entorno o `--env-file` (mismas reglas de lectura; el
  entorno gana). Usa `KONTO_OWNER_DATABASE_URL` y `KONTO_DATA_DIR`. Variables nuevas, opcionales y solo del
  script: `KONTO_BACKUP_DIR` (por omisión `backups` junto a `KONTO_DATA_DIR`: `/srv/konto/test/backups`),
  `KONTO_BACKUP_KEEP_DAYS` (14) y `KONTO_PG_BIN` (por omisión `/usr/lib/postgresql/18/bin`, Homebrew o el
  `PATH`; exige `pg_dump` 18 o posterior).
- **Rol dueño** para `pg_dump`: es dueño de todas las tablas y no está sujeto a la seguridad por fila (no se usa
  `FORCE ROW LEVEL SECURITY`). La contraseña va en `PGPASSWORD` y no en la línea de comandos, que se ve con `ps`.
- **Cada respaldo** es una carpeta con la fecha UTC: `<base>-<fecha>.dump` (formato custom, comprobado con
  `pg_restore --list`), `uploads.tar` (si existe `KONTO_DATA_DIR/uploads`; ya va cifrado), `MANIFEST` (versión de
  esquema, número de tablas, tamaños) y `SHA256SUMS`. Se arma en `.partial-<fecha>` y se renombra al terminar;
  un candado evita dos corridas a la vez (`flock` en Linux; en la Mac, que no lo tiene, una carpeta con el número
  de proceso). Permisos solo del dueño (umask 077).
- **Retención** de 14 días por el nombre de la carpeta, solo después de un respaldo correcto y nunca sobre el
  recién hecho ni sobre carpetas con otro nombre: un fallo no borra nada.
- **Marca** `backup-status.json` (D-051) con permisos 0644, porque la escribe otro usuario y la API la lee. La
  carpeta de datos es del usuario del servicio y el script corre como root: el temporal lleva nombre al azar, se
  crea sin pisar nada que exista y se renombra encima de la marca sin seguir enlaces (D-057).
- **`restore-test`** restaura el más reciente (o `--from`) en una base temporal (por omisión
  `<base>_restore_test`) en una sola transacción, comprueba sumas SHA-256, versión de esquema, número de tablas y
  archivos subidos, lista las filas por tabla y borra la base al terminar (salvo `--keep`). Nunca usa la base del
  entorno, y una base que ya existe solo se acepta si es del rol dueño y está vacía. Si no existe y el rol no
  tiene `CREATEDB` (el caso del VPS, donde no se le da), indica el `createdb` que corre el propietario con el
  usuario `postgres`. El catálogo se consulta en la base del entorno o, si ya no existe (emergencia), en
  `postgres` o `template1`.
- La copia fuera del VPS sigue pendiente del propietario (sección 17.3); la guía lo dice junto con el respaldo de
  `KONTO_DATA_KEY`.

### D-053 — Archivos de despliegue: usuarios, permisos, endurecimiento y Nginx

Pasos 8 y 12 del prompt de la etapa 4. No se encontraron los archivos de despliegue de ADEL POS Cloud en la Mac
(su carpeta solo tiene documentos), así que la envoltura y las unidades siguen la sección 17.2 de la
especificación.

- **Quién corre qué.** La API y el worker corren como `konto-test` (sin shell ni home) y solo reciben
  `config.env`. El mantenimiento y el respaldo necesitan `owner.env` y corren como root endurecido, no como
  `konto-test`: un proceso del mismo usuario que la API pondría la conexión del dueño al alcance de la API (podría
  leer su entorno en `/proc`), y los respaldos quedan en una carpeta `root:root 0700` que la API no puede leer ni
  borrar. El mantenimiento corre sin ninguna capacidad; el respaldo conserva solo `CAP_DAC_READ_SEARCH` (leer la
  carpeta de datos) y `CAP_DAC_OVERRIDE` (escribir la marca en ella), y no recibe `config.env` (no necesita
  `KONTO_DATA_KEY`). Si el mantenimiento llega a borrar archivos (PDF a los 30 días, etapa 6), se le dará
  entonces la capacidad y la carpeta de datos.
- **Permisos de la configuración.** `config.env` y `owner.env` son `root:root 0600`: systemd los lee como root
  antes de arrancar cada servicio y la envoltura se usa con `sudo`. Sustituye el «solo root y el grupo del
  servicio» de la sección 17.2: el grupo no necesita leerlos.
- **Endurecimiento** común: `ProtectSystem=strict` con escritura solo donde hace falta, `PrivateTmp`,
  `PrivateDevices`, `ProtectProc=invisible`, `NoNewPrivileges`, sin capacidades, filtro `@system-service` sin
  `@privileged` (con `EPERM` en lugar de matar el proceso), `MemoryDenyWriteExecute` y familias de direcciones
  limitadas. La API, el mantenimiento y el respaldo solo pueden hablar con la propia máquina
  (`IPAddressAllow=localhost`); el worker sale a internet por el SMTP. La API y el worker además con
  `PrivateUsers`. No se usa `ProcSubset=pid` porque `tesseract` puede leer `/proc` para contar procesadores.
- **Temporizadores** en hora de Monterrey: mantenimiento a las 03:30 y respaldo a las 04:15, con hasta 10 minutos
  al azar y `Persistent=true`.
- **Envoltura `/usr/local/bin/konto-test`**: corre el binario con `config.env` y `owner.env`; exige `sudo` salvo
  para `version` y `help`, rechaza `api` y `worker` (son servicios) y pasa `backup` y `restore-test` al script de
  respaldo.
- **Nginx**: sitio propio con zonas `konto_test_*`. Límite de 10 peticiones por minuto por IP con ráfagas de 20 en
  las seis rutas de acceso (`login`, `login/2fa`, `password/forgot`, `password/reset`, `link/check`,
  `invitation/accept`): más holgado que el de Konto (20 intentos por IP cada 15 minutos y bloqueo de la cuenta a
  los 5 fallos), para que una persona siempre reciba el mensaje de Konto y Nginx solo corte ráfagas. Las
  respuestas 429 y 413 de Nginx usan el formato de error de Konto. Los encabezados de seguridad los pone Konto
  y no se repiten. Solo se comprimen los archivos de `/assets/`, no las respuestas de la API (BREACH): el sitio
  apaga `gzip`, que el `nginx.conf` de Ubuntu enciende para todos. Sin `http2` en `listen`: en Nginx 1.24 vale
  para todo el puerto 443 y cambiaría los sitios de ADEL POS Cloud. El certificado se saca antes con
  `certbot certonly --nginx` y un `--deploy-hook` que recarga Nginx.
- Probado en la Mac: el sitio de Nginx con `nginx -t` y en marcha contra un servidor de eco (límite, 429, 413,
  redirección y `X-Forwarded-For`); las unidades de systemd no se pueden verificar sin Linux: la guía pide
  `systemd-analyze verify` y `systemd-analyze security` en el VPS.

### D-054 — PWA: manifiesto, íconos y service worker solo con la estructura

Paso 13 del prompt de la etapa 4 y sección 15.2.

- **Manifiesto** `web/public/manifest.webmanifest`: `standalone`, inicio y alcance `/`, `es-MX`, fondo y color de
  tema `#ffffff` (los mismos de la etiqueta `theme-color` del tema claro, para que no cambie de color al cargar;
  el tema oscuro lo siguen ajustando las etiquetas de `index.html`). La CSP ya lo permite (`manifest-src 'self'`,
  D-017) y el service worker entra por `script-src 'self'`: no cambia la política.
- **Íconos** generados con `scripts/pwa-icons.sh` (ImageMagick) desde `docs/marca/` y guardados en el
  repositorio: el isotipo de 192 y 512 (propósito `any`), el primer plano de Android sobre blanco `#FFFFFF` como
  `maskable` (192 y 512; el original ya trae el margen de seguridad) y el ícono de iOS a 180×180 como
  `apple-touch-icon` (antes era la copia de 1024). Etiquetas de iOS en `index.html` para abrirla como app.
- **Service worker sin dependencias nuevas.** Plantilla `web/serviceWorker/sw.js`; el complemento de Vite
  `web/build/serviceWorker.ts` escribe `dist/sw.js` con la lista de archivos de la compilación (index.html, JS,
  CSS, fuentes, imágenes y los de `public/`) y una versión calculada de esa lista y del contenido de lo que no
  lleva huella en el nombre. Instala la lista en `konto-shell-<versión>`, borra los cachés anteriores al
  activarse, abre las páginas siempre desde la red (sin conexión, `index.html` guardado, que muestra «No se pudo
  conectar») y sirve del caché solo los archivos de la lista. Nunca atiende `/api/`, otros métodos ni otros
  dominios, y no guarda ninguna respuesta en tiempo de ejecución: no hay datos que guardar. Se registra solo en la
  compilación de producción (`src/lib/serviceWorker.ts`). Se descartó `vite-plugin-pwa` por no sumar una
  dependencia para algo de 100 líneas.
- Pruebas en `web/build/serviceWorker.test.ts`: la lista y la versión, y el service worker compilado corrido en un
  contexto aislado con caché y red de mentira (instalación, activación, que nunca toca la API, páginas sin
  conexión y archivos desde el caché).

### D-055 — Paquete para el VPS y guía de despliegue

Pasos 9 y 10 del prompt de la etapa 4. Guía en `docs/DEPLOY_TEST_UBUNTU_24_04.md`.

- **`scripts/build.sh --vps amd64|arm64`** arma `bin/konto-<versión>-linux-<arq>.tar.gz` y su `.sha256`: el
  binario (`CGO_ENABLED=0`, `-trimpath`), el script de respaldo, la envoltura, las unidades, el sitio de Nginx,
  los dos ejemplos y un `SHA256SUMS` interno. Sin metadatos de la Mac y con dueño root. La guía compara la suma
  impresa en la Mac con la del VPS (el `.sha256` viaja con el paquete y por sí solo no prueba nada).
- **Secretos sin pasar por la línea de comandos:** la guía los genera en variables de la sesión y escribe
  `config.env`, `owner.env` y el SQL de los roles por la entrada estándar (`sudo tee`, `psql <<EOF`), con
  `log_statement`, `log_min_duration_statement` y `log_min_error_statement` apagados en esa sesión para que
  PostgreSQL no registre las contraseñas. La llave se copia al gestor de contraseñas en ese momento.
- **Base:** además de lo de la sección 17.2, `REVOKE ALL ON DATABASE konto_test FROM PUBLIC` y `CONNECT` solo
  para el rol de la aplicación (el dueño la tiene por serlo): los roles de ADEL POS Cloud no pueden conectarse.
- **Actualización:** se detienen el worker y la API (unos minutos fuera de línea), se respalda, se guarda el
  binario anterior, se migra y se arranca. La API se detiene porque un binario viejo no acepta el esquema nuevo.
- **Restauración de emergencia:** como `postgres`, sobre una base nueva y vacía, en una sola transacción, después
  de probar el respaldo con `restore-test --from`. El respaldo se lee con `sudo` y se pasa por la entrada
  estándar (comprobado en la Mac).

### D-056 — Revisión para exponer Konto en internet

Paso 14 del prompt de la etapa 4. Se revisó el código y se probó en la Mac el binario en modo `test` detrás del
sitio de Nginx de `deploy/` (certificado de prueba y la base local).

Confirmado sin cambios:

- **Encabezados** de Konto en todas las respuestas: CSP sin nada en línea ni de otros dominios, `nosniff`,
  `Referrer-Policy`, `Permissions-Policy`, `X-Frame-Options: DENY`, COOP, CORP y HSTS de un año fuera de
  desarrollo. Nginx no los repite y no dice su versión (`server_tokens off`).
- **Cookies** `__Host-konto_session`, `__Host-konto_trusted` y `__Host-konto_device`: `Secure`, `HttpOnly`,
  `SameSite=Lax`, `Path=/` y sin dominio fuera de desarrollo (cubierto por las pruebas de `httpapi`).
- **IP real:** `X-Forwarded-For` lo escribe Nginx y Konto lo lee de derecha a izquierda solo si la conexión viene
  de un proxy de confianza.
- **Tamaños y tiempos:** 64 KB por petición JSON en Konto y 20 MB en Nginx (respuesta 413 con el formato de
  Konto); `ReadHeaderTimeout` 10 s, `ReadTimeout` 30 s, `WriteTimeout` 60 s y encabezados de hasta 64 KB. Nginx
  recibe el cuerpo completo antes de pasarlo, así que una subida lenta no ocupa a Konto.
- **Errores:** solo salen los mensajes fijos de errores conocidos; lo demás es un 500 genérico con el
  identificador de la petición y el detalle en el registro. Los pánicos se recuperan igual. La API responde
  siempre `Cache-Control: no-store` y el service worker no la toca (D-054).
- **Origen:** las peticiones que modifican datos sin el `Origin` de `KONTO_PUBLIC_URL` se rechazan.

Cambio:

- **Aviso por proxy sin declarar** (`Config.ProxyWithoutTrust`): fuera de desarrollo, si la API escucha en una
  dirección local y `KONTO_TRUSTED_PROXIES` está vacío, avisa al arrancar. Sin esa variable, detrás de Nginx
  todos los usuarios tendrían la IP del proxy y compartirían el límite de intentos por IP: un solo atacante
  bloquearía el acceso de todos.

Aceptado:

- `/api/v1/health` dice la versión. El código es público y la guía la usa para comprobar las instalaciones.

### D-057 — Revisión independiente de los archivos de despliegue y la guía

Paso 16 del prompt de la etapa 4. Un agente revisó, sin ver mis conclusiones, `deploy/`, `scripts/build.sh` y la
guía. Cada hallazgo se comprobó contra el código antes de corregirlo.

Corregido:

- **Marca del respaldo escrita como root en una carpeta ajena (importante).** El temporal tenía un nombre fijo
  (`.backup-status.json.tmp`) dentro de la carpeta de datos, que es de `konto-test`, y después se le aplicaba
  `chmod`. Quien controlara ese usuario podía dejar ahí un enlace simbólico y hacer que root escribiera o cambiara
  permisos de cualquier archivo; con `sudo konto-test backup`, sin el aislamiento de systemd, en todo el sistema.
  Ahora el temporal lleva un nombre al azar y se crea con `noclobber`, con 0644 desde la máscara, y se renombra con
  `mv -T` (GNU) o `mv -h` (Mac) para no entrar en una carpeta si la marca apunta a una. Si falla, el respaldo ya
  quedó y solo se avisa. La prueba de aceptación prepara los dos enlaces y comprueba que no se escribió a través
  de ellos.
- **Restauración de emergencia sin la base del entorno (importante).** `restore-test` consultaba el catálogo en
  `konto_test`, que en una emergencia puede no existir. Ahora usa `postgres` o `template1` si no puede abrirla
  (cubierto por la prueba de aceptación), y la guía usa `dropdb --if-exists`.
- **Candado con `flock`** en Linux (el de carpeta podía dejar entrar a dos corridas que encontraran a la vez un
  candado viejo); la carpeta queda solo para la Mac.
- **Variables de limpieza definidas desde el inicio** del script, y decodificación de `%XX` de la contraseña con
  `sed`, porque bash 5.2 cambió el reemplazo de `${var//...}`.
- **Nginx:** `gzip off` en el sitio, `text/javascript` en los tipos comprimidos de `/assets/` y sin `http2` en
  `listen` (D-053).
- **Guía:** `sudo` en `certbot plugins` y `journalctl`; `createdb --template=template0 --encoding=UTF8`; la escala
  real de `systemd-analyze security`, y el texto exacto del registro del respaldo.
- Además, `backupEntries` de la prueba ignora los archivos ocultos: en Linux el archivo de `flock` se queda en la
  carpeta de respaldos.

Confirmado sin cambios: las directivas de systemd, la semántica de las ubicaciones de Nginx, los arreglos vacíos
con bash 3.2, `PGPASSWORD`, la retención, que la restauración nunca toca la base real y que las salidas que cita
la guía coinciden con el código. Sin probar: `flock`, `mv -T` y las unidades en Linux (no hay Linux en la Mac);
los cubre la verificación de la guía en el VPS.

## Etapa 5

### D-058 — El inicio de una cuenta y la captura de sus movimientos, uno tras otro

Paso 2 del prompt de la etapa 5. Cierra el riesgo que D-045 había aceptado: si el Titular movía la fecha de inicio de
una cuenta mientras alguien capturaba en ella, el movimiento podía quedar antes del inicio nuevo.

- **Dónde estaba el hueco.** La edición de la cuenta ya la bloqueaba (`FOR UPDATE`) y revisaba el primer movimiento.
  Pero la captura revisaba su fecha contra el inicio anterior, sin bloqueo; al insertar, la llave foránea esperaba a
  que la edición terminara y después insertaba de todos modos. El Editor no podía bloquear la fila desde la
  aplicación porque la seguridad por fila solo deja bloquear lo que uno puede cambiar.
- **Corrección en la base** (migración `0007`), con dos disparadores que corren como el dueño:
  - `transactions_check_opening_date` (después de insertar o de cambiar cuenta, fecha o borrado de un movimiento,
    fila por fila al final de la sentencia): bloquea la fila de la cuenta con `FOR SHARE` hasta el final de la
    transacción y rechaza un movimiento vivo antes del inicio con `KT007`. `FOR SHARE` espera a una edición de la
    cuenta en curso y lee el inicio que dejó; las capturas no se estorban entre sí. Los movimientos borrados no se
    revisan. Es `AFTER` y no `BEFORE` para correr solo si la fila ya pasó la seguridad por fila, sus `CHECK` y sus
    llaves foráneas: un intento sin permiso recibe el rechazo de permisos, nunca el nombre de una cuenta. Además
    busca la cuenta por cuenta y espacio.
  - Las pruebas de `internal/db` insertaban movimientos de fecha fija en el efectivo sembrado, que empieza hoy; su
    preparación ahora adelanta ese inicio.
  - `accounts_check_opening_date` (antes de cambiar `opening_date`): rechaza un inicio posterior a un movimiento
    vivo con `KT008`. La aplicación ya lo revisaba; queda también en la base.
- **Se eligió un disparador y no un candado consultivo** como el de D-045 porque cubre todo lo que escribe
  movimientos, también lo que llega en etapas siguientes (mensualidades de MSI, importación), sin depender de que
  cada camino lo tome.
- **Mensajes.** `openingDateError` (en `internal/ledger/accounts.go`) traduce `KT007` a un error de validación en
  la fecha (`date`, o `check_date` en la verificación de saldo) y, al restaurar, a un conflicto; y `KT008` a un error
  en `opening_date`. El texto viene de la base y es el mismo que da la aplicación cuando no hay carrera.
  `db.ErrorMessage` se agregó para leerlo.
- **Pruebas.** `TestOpeningDateAndCaptureAreSerialized` retiene la fila de la cuenta desde la conexión del dueño y
  pone en fila, en los dos órdenes, la edición del Titular y la captura del Editor. Sin la migración `0007` la
  captura se guardó antes del inicio nuevo (comprobado); con ella se rechaza en la fecha, y en el otro orden el
  cambio de inicio se rechaza. Pasó 5 de 5 corridas. `TestDatabaseKeepsMovementsAfterOpening` comprueba `KT007` y
  `KT008` directamente en la base, y que un movimiento borrado no estorba al cambio de inicio pero no se restaura
  antes de él.

### D-059 — Revisión visual de «Correo» y «Sistema»

Paso 1 del prompt de la etapa 5. Igual que en D-034: Chrome sin ventana manejado por su protocolo de depuración desde
un guion de Node, con una prueba temporal de `internal/e2e` que armó cada estado sobre una instalación con base
temporal. Ninguno de los dos archivos quedó en el repositorio.

- **Una sola regla `.segmented`.** Había dos en `components.css`; la de la captura rápida (rejilla de dos columnas)
  pisaba la del tema. Ahora la base es una rejilla con una columna por botón (`grid-auto-flow: column`), con
  `segmented--inline` (solo tan ancho como sus opciones: el tema) y `segmented--compact` (letra chica y columnas del
  ancho de su texto: la cola de correo). Los botones siguen siendo `segmented__option` (tema) y `segmented__button`.
- **`DateTimeText`** (componente nuevo): fecha y hora en dos piezas que no se parten, separadas por un espacio
  donde la tabla puede cortar. Lo usa la tabla de la cola; sirve para cualquier tabla con varias fechas.
- **`table__email`**: un correo como dato principal se parte donde haga falta, con un ancho mínimo de 10rem.

### D-060 — Tarjetas: periodos, pagos, meses sin intereses y avisos (modelo)

Pasos 6 a 13 del prompt de la etapa 5 y sección 9. Migración `0008`.

**Periodos (`card_periods`).**

- Fechas: el corte de un mes es su día de corte o, si el mes es más corto, su último día; el periodo empieza el día
  después del corte anterior. El límite de pago es el corte más `payment_due_days`, o el primer día
  `payment_due_day` (o el último del mes, si es más corto) posterior al corte.
- Se guardan: un periodo nace sin datos y se completan sus datos después. Los genera una función de la base,
  `konto_ensure_card_periods(cuenta, hasta)`, que corre como el dueño y la puede llamar cualquier miembro del
  espacio: así también un Lector que abre la tarjeta ve sus periodos al día, y el worker los genera al revisar los
  avisos. Genera desde el periodo que contiene el inicio de la cuenta hasta el que contiene la fecha pedida, y los
  que pidan las mensualidades de MSI. Un candado consultivo por cuenta evita que dos llamadas creen el mismo.
- **Recálculo** (`konto_recalculate_card_periods(cuenta, hoy)`; «hoy» lo manda la aplicación con su reloj, en la
  zona del espacio, como en el resto del servicio): al cambiar el día de corte o la regla del límite, los periodos
  cuyo corte no ha pasado (corte ≥ hoy, en la zona del espacio) se recalculan en su lugar, conservando su
  identificador, para que las mensualidades que apuntan a ellos sigan ahí; sus mensualidades cambian de fecha con
  ellos. El primer periodo recalculado empieza al día siguiente del último corte pasado y termina en el primer día
  de corte nuevo que no sea anterior a hoy (un periodo de transición más largo, como hacen los bancos). Los
  periodos pasados no cambian.
- `source` queda nulo mientras no se capturan datos; `manual` al capturarlos. `statement_import_id` llega con las
  importaciones (etapa 6), porque su tabla todavía no existe.
- Los datos del periodo (saldo al corte, mínimo, pago para no generar intereses, intereses, comisiones, notas) los
  capturan el Titular y el Editor, como un estado de cuenta capturado a mano, y solo en periodos ya cortados.

**Pagos.**

- Un pago es una transferencia hacia la tarjeta (`card_payment`, de la etapa 3) o, nuevo, un **abono sin cuenta de
  origen**: un movimiento `card_payment` que entra a la tarjeta sin transferencia, para lo que se pagó desde algo
  que no se controla en Konto. La restricción `transactions_transfer_by_type` se reemplaza para permitirlo solo
  así (entrando). No cuenta como ingreso ni como gasto en ningún reporte, igual que las transferencias.
- Un pago pertenece al periodo cuyo límite de pago es el siguiente a su fecha (sección 9.2): se calcula al leer, no
  se guarda, así que un recálculo de periodos no deja pagos mal asociados.
- **Lo pagado para el estado** cuenta solo los pagos después del corte y hasta el límite. Un pago entre el límite
  anterior y el corte ya bajó el saldo al corte (y por eso el pago para no generar intereses del estado de cuenta);
  contarlo otra vez daría «pagado» a un periodo que no lo está. Se muestra con el periodo, marcado «antes del
  corte».

**Estado calculado** (no se guarda): `open` (en curso: hoy ≤ corte), `pending` (cortado, hoy ≤ límite y lo pagado
es menor que la meta), `paid` (lo pagado ≥ la meta: «Pagado sin intereses»), `partial` (pasó el límite, lo pagado
está entre el mínimo y la meta) y `overdue` (pasó el límite y lo pagado es menor que el mínimo; sin mínimo
capturado, si no se pagó nada). La **meta** es el pago para no generar intereses capturado; si falta, el saldo al
corte capturado; si falta también, una estimación con lo capturado en Konto (la deuda al corte menos las
mensualidades de MSI todavía no cargadas), marcada como estimada. Una meta de cero o menos es `paid`.

**MSI (`installment_plans`).**

- La compra es un gasto normal (`expense`) en la tarjeta, ligado al plan (`installment_plan_id`, sin
  `installment_number`): cuenta completa en su categoría y su mes, y suma completa a la deuda de la tarjeta, como
  el banco que aparta todo el crédito. Así el crédito disponible es el límite menos la deuda.
- Las mensualidades son movimientos de un **tipo nuevo, `installment`**, con `installment_plan_id`,
  `installment_number` y el periodo en que se cargan (`card_period_id`), fechados en el corte de ese periodo. **No
  cuentan como gasto ni mueven el saldo**: el saldo de la tarjeta ya incluye la compra completa. Son el calendario
  de cargos que se ve en cada periodo, la base de la vista de compromisos y lo que las importaciones (etapa 6)
  relacionarán con las líneas «3/12». Un tipo propio, y no `expense` con `source = installment`, para que ningún
  reporte que filtra por tipos las cuente por descuido; el saldo las excluye por tipo, la lista de movimientos no
  las muestra y no se editan sueltas.
- Los datos de la compra (descripción, fecha, persona, categoría) viven en su movimiento, no se repiten en el plan;
  el plan guarda total, meses, mensualidad y el periodo de la primera mensualidad. Mientras tenga plan, la compra
  no cambia de importe, fecha, moneda ni cuenta (sí de categoría, persona, descripción y notas).
- Todas las mensualidades se generan al dar de alta el plan. La primera va en el periodo elegido (por omisión, el
  que contiene la fecha de compra); las demás, en los periodos siguientes. La mensualidad es el total entre los
  meses, redondeada a centavos hacia abajo; la última absorbe la diferencia.
- Estado: `cancelled_at` en lugar de una columna `status`. El estado se calcula: cancelado, terminado (la última
  mensualidad ya se cargó) o activo. Esa es la terminación automática.
- Cancelar borra (borrado lógico) las mensualidades que aún no se cargan; la compra se queda porque el gasto
  ocurrió (una devolución se captura como devolución). Borrar un plan capturado por error borra también la compra.
  Un plan borrado no se restaura (se captura de nuevo), y la compra y sus mensualidades no se borran ni restauran
  sueltas desde la lista de movimientos: se borran desde el plan.
- El periodo de la primera mensualidad se elige como desplazamiento (`first_statement_offset`): 0 es el corte que
  contiene la compra y 1 o 2 los siguientes, para los bancos que empiezan a cobrar en el corte siguiente. Una
  mensualidad está «cargada» cuando su corte es hoy o antes.

**Avisos de límite de pago.**

- `notification_prefs` (usuario, espacio, tipo): sin fila, el aviso está activo con los días por omisión (5 y 1).
  Los de seguridad no están en la tabla: no se pueden desactivar.
- El worker revisa cada hora. Con el alcance de plataforma solo obtiene, de una función de la base, la lista de
  destinatarios posibles (Titulares y Editores activos de espacios en uso, de clientes activos, con el aviso
  activo). Para cada uno entra con **el alcance de ese usuario** y calcula los periodos con el mismo código que la
  pantalla: el worker solo ve lo que el destinatario puede ver.
- Un periodo cortado que no está pagado manda aviso cuando le quedan a lo más N días (N de la configuración, en la
  zona del espacio). Si el worker no corrió el día exacto, avisa al día siguiente; si dos umbrales quedan atrás a la
  vez, manda uno solo. `card_due_alerts_sent` (periodo, usuario, umbral) con llave única evita repetir.
- Vigencia del aviso en la cola: 2 días (después ya no sirve). El correo dice tarjeta, últimos cuatro dígitos,
  fecha límite, monto que falta (o «revisa el estado de cuenta» si la meta es estimada) y un enlace a la tarjeta.

### D-061 — Respaldos cifrados con age

Paso C del prompt de la etapa 5 (se agrega a D-052). Lo prueba `internal/e2e/backup_acceptance_test.go` con
llaves de prueba que genera en una carpeta temporal.

- **Sin texto en claro en disco.** `pg_dump` y `tar` escriben por una tubería directo a `age`. Para comprobar lo
  respaldado sin guardarlo, `tee` manda una copia por una FIFO (en la carpeta `.partial-<fecha>`, con permisos
  0600) a `pg_restore --list` o a `tar -t`, que la leen completa y se borran al terminar. Si falla cualquier
  pieza de la tubería, el respaldo falla. Si no se puede crear la FIFO (un disco montado por red o exFAT), el
  respaldo se detiene antes de escribir: `tee` habría creado un archivo normal con el volcado en claro. En la
  carpeta del respaldo solo quedan `<base>-<fecha>.dump.age`, `uploads.tar.age`, `MANIFEST` y `SHA256SUMS`. El
  `MANIFEST` va en claro, pero solo lleva metadatos: fecha, versión de esquema, número de tablas, tamaños, cuántos
  archivos subidos hay (lo compara `restore-test`) y las llaves públicas a las que se cifró.
- **Llave pública obligatoria.** Va en `KONTO_BACKUP_AGE_RECIPIENT`, dentro de `owner.env`. Puede haber varias,
  separadas por comas o espacios, y cualquiera de sus llaves privadas abre el respaldo. Si falta, el script
  falla antes de crear nada: no hay modo sin cifrado. Si recibe una llave privada (`AGE-SECRET-KEY-…`) o algo
  que no empieza con `age1`, la rechaza sin repetirla en el mensaje. Antes de respaldar prueba las llaves con
  `age`.
- **Llaves X25519** (`age-keygen -pq=false`). Ubuntu 24.04 trae age 1.1.1, que no entiende las llaves
  post-cuánticas (`age1pq1…`) que age 1.3 o posterior genera por omisión. Si se usa una de esas, el script da una
  pista concreta. En la Mac, age 1.3 o posterior escribe en el registro «age: warning: … future quantum
  computer». Es esperado y no es un error; en el VPS no sale.
- **`restore-test` exige `--identity ARCHIVO`.** La llave privada no vive en el servidor: la guía la sube solo
  para la prueba o la emergencia a `/run/user/<uid>`, que es memoria (tmpfs) y se borra sola al cerrar la última
  sesión SSH, y la borra al terminar. En un disco virtual, `shred` no garantiza el borrado. Antes de crear la base temporal, el script descifra la base
  completa hacia `/dev/null`; así una llave equivocada falla pronto con un mensaje de una línea. Restaura con
  `age -d | pg_restore`. Los archivos subidos los descifra y recorre con `tar -t` por una tubería, sin
  extraerlos: age comprueba la integridad de cada pedazo.
- **Los respaldos anteriores, sin cifrar, ya no los restaura el script.** Si el `MANIFEST` no dice
  `encryption=age`, pide hacer un respaldo nuevo. Siguen ahí hasta que la retención los borra.
- **Marca y panel.** `backup-status.json` agrega `"encryption": "age"`. El estado del sistema lo expone como
  `backup.encrypted`. La tarjeta «Respaldo» de «Sistema» dice «Cifrado con age», o avisa si el último respaldo
  no está cifrado.
- **Restauración de emergencia** (guía, sección 17): va paso por paso, con una comprobación en cada uno. La base
  dañada se renombra (`konto_test_danada_<fecha>`) en lugar de borrarse, así que se puede volver atrás si falla
  la restauración. Al actualizar desde la 0.4.0, el script nuevo se instala antes del respaldo previo a migrar,
  para que ese respaldo ya salga cifrado.
- La unidad de systemd solo cambia su comentario: crear la FIFO no necesita ninguna capacidad y `age` está en
  `/usr/bin`.
- `.gitignore` excluye `*.key` y `*.age`: ninguna llave ni respaldo de age entra al repositorio por descuido. Las
  llaves de la prueba viven en `t.TempDir()`.

## Etapa 6

### D-062 — Origen y estimación del pago mínimo y del pago para no generar intereses

Paso 1 del prompt de la etapa 6. Migración `0009`, `internal/ledger/estimates.go` y `completePeriod` en
`internal/ledger/cards.go`.

- **Origen por monto.** `card_periods` guarda `minimum_payment_source` y `no_interest_payment_source`:
  `estimated`, `manual` o `statement`. Un monto estimado no se guarda (queda nulo) porque cambia con cada
  movimiento: Konto lo calcula al leer el periodo y la API siempre devuelve un valor con su origen. La base exige
  que el monto sea nulo si y solo si el origen es `estimated`. Los montos capturados en la etapa 5 tomaron el
  origen del periodo (`manual`).
- **Un monto confirmado nunca vuelve a estimado.** Lo impide un disparador (`KT010`) además de la aplicación.
  Borrarlo desde el formulario se rechaza con «Ya está confirmado: escribe el monto correcto». Al corregirlo pasa a
  `manual`; si llega el mismo monto (por ejemplo, al cambiar solo las notas), conserva su origen. La importación
  lo pasa a `statement` (paso L).
- **Pago para no generar intereses estimado:** el saldo al corte capturado, si lo hay; si no, la deuda al corte
  calculada con Konto menos las mensualidades de MSI que todavía no se cargan (como en D-060). Se redondea hacia
  arriba al peso; un saldo a favor da cero.
- **Pago mínimo estimado:** la regla de Banco de México para tarjetas: el mayor entre (a) el 1.5 % del saldo
  revolvente (el pago para no generar intereses menos intereses, comisiones y mensualidades de MSI del corte) más
  los intereses, comisiones y mensualidades, y (b) el 1.25 % del límite de crédito, si se capturó. El 1.5 % se
  redondea hacia arriba al centavo y el resultado, al peso. Nunca pasa del pago para no generar intereses. Los
  intereses y comisiones no capturados cuentan como cero. Cada banco puede cobrar algo más; por eso es una
  estimación y se pide confirmarla.
- **El estado del periodo usa el mínimo estimado.** Después del límite, un pago menor al mínimo estimado es
  «Vencido». Como la estimación se redondea hacia arriba, ante la duda el periodo se ve peor, no mejor.
- **Pantallas.** El componente `PaymentAmount` dibuja el monto estimado en cursiva, con subrayado punteado y la
  etiqueta «Estimado» (tono de advertencia), en la tarjeta (pago del corte), el historial de periodos, la lista
  de tarjetas y el tablero de Inicio («Pagos de tarjeta»). El formulario del periodo no copia la estimación en
  el campo: la ofrece como ayuda («Konto lo estima en …»).
- **Aviso de límite de pago.** Lleva los dos montos y marca cada uno con «(estimado)» si lo es; un párrafo pide
  confirmarlos con el estado de cuenta.

### D-063 — El superadministrador sin cliente ve solo el panel

Paso 2 del prompt de la etapa 6. Responde la duda «qué ve el superadministrador sin cliente» de la etapa 5.

- `isPanelOnly` (`web/src/navigation.ts`): es superadministrador y la sesión no trae cliente. Un
  superadministrador que pertenece a un cliente (por ejemplo, porque es su titular) ve todo, como antes.
- La guardia `ClientRequired` envuelve Inicio, las pantallas de finanzas y la configuración del espacio y del
  cliente: a quien solo tiene el panel lo manda a `/admin`. Mi cuenta y «Más» quedan para todos (contraseña,
  2FA, sesiones y cerrar sesión).
- La barra lateral y la barra superior no muestran el selector de espacio ni las secciones de finanzas, y el
  logotipo lleva al panel. La navegación inferior del celular queda en Panel, Mi cuenta y Más.
- Es una comodidad de la interfaz: el servidor ya no da datos de ningún espacio a quien no pertenece a un cliente.

### D-064 — El mantenimiento y el respaldo corren como root con restricciones (aceptado)

Paso 3 del prompt de la etapa 6. Decisión del propietario, para no volver a preguntarla: se acepta lo que
describe D-053 desde la etapa 4. `konto-maintenance` y `konto-backup` corren como root endurecido por systemd
porque necesitan `owner.env` (la contraseña del dueño de la base) y escribir en carpetas que la API no puede
leer. La API y el worker siguen como `konto-test` sin `owner.env`.

### D-065 — Una sola llave de age para los respaldos, por ahora

Paso 3 del prompt de la etapa 6. Decisión del propietario: por ahora no se usa una segunda llave (de reserva)
para los respaldos. `deploy/konto-backup.sh` sigue aceptando varias en `KONTO_BACKUP_AGE_RECIPIENT` (D-061), así
que agregar una después solo cambia `owner.env`. Mientras tanto, perder la única llave privada deja sin abrir
todos los respaldos: la guía pide guardarla en el gestor de contraseñas (paso 7.2), fuera del VPS.

### D-066 — Importación de estados de cuenta: modelo de datos

Paso 4 del prompt de la etapa 6. Migración `0010`; pruebas en `internal/db/imports_test.go`.

- **Perfiles con versiones en dos tablas.** `statement_profiles` es el perfil (banco, tipo, activo, notas, el
  borrador `draft_rules` y `published_version`, la vigente; 0 si nunca se publicó) y
  `statement_profile_versions` guarda cada versión publicada, que no se cambia ni se borra (el rol de la
  aplicación solo tiene `SELECT` e `INSERT`). Una importación guarda `profile_id` y `profile_version`. Así se
  cumple «editar un perfil publicado crea una versión nueva» sin copiar el banco y el nombre en cada versión. Un
  disparador diferido revisa que la versión vigente exista.
- **El perfil genérico** es la única fila con `is_generic` (índice único), sin banco ni tipo, y viene publicado en
  la migración. Los demás perfiles exigen banco y tipo (`credit_card` o `debit`).
- **Archivos y espacio.** `stored_files` lleva `space_id` además de `client_id` (la especificación solo pide el
  cliente) para que la seguridad por fila sea la de los movimientos: lo ven los miembros del espacio y lo
  capturan el Titular y el Editor. El nombre en disco es al azar (`[0-9a-f]{32}.bin`), sin nada del usuario;
  `deleted_at` anota cuándo lo borró el mantenimiento.
- **Un PDF una vez por espacio.** Índice único parcial `(space_id, file_sha256)` para las importaciones en cola, en
  proceso, en revisión o confirmadas. Una descartada o fallida no cuenta: el archivo se puede volver a subir.
- **Línea ligada al movimiento.** `transactions` agrega `statement_import_id` y `statement_line_hash` (los dos o
  ninguno) con un índice único por cuenta entre los movimientos vivos: una importación con periodos encimados
  reconoce las líneas que ya entraron y dos confirmaciones al mismo tiempo no duplican. Unir una línea a un
  movimiento capturado antes (decisión «unir») lo hace `konto_link_statement_line` como dueño, porque el Editor
  solo cambia sus propios movimientos (D-034) y aquí no se edita el movimiento, solo se anota de dónde viene
  (`KT011` si ya no se puede). `card_periods.statement_import_id` dice de qué importación tomó sus datos.
- **Líneas.** `statement_import_lines` guarda lo leído y la propuesta: `kind` (`movement`, `payment`,
  `installment`), mensualidad `n/m`, plástico, confianza, categoría y persona propuestas, el movimiento que podría
  ser (`match_transaction_id` con `match_reason`: `duplicate`, `captured`, `payment`, `installment`), la decisión
  y, al confirmar, `transaction_id`.
- **Cola.** El worker la atiende con alcance de plataforma y solo ve identificadores:
  `konto_claim_statement_import()` aparta la siguiente (`SKIP LOCKED`) y devuelve quién la subió, para procesarla
  con su alcance; `konto_fail_statement_import()` la termina con un mensaje fijo, sin datos del estado de cuenta,
  aunque quien la subió haya perdido su rol; `konto_requeue_stale_statement_imports()` regresa a la cola las que
  se quedaron en proceso y da por fallidas las que ya agotaron sus intentos. El panel lee
  `konto_statement_import_queue()` y `konto_statement_import_counts()`: cliente, estado, intentos, fechas y error.
- **Borrado de PDF.** `delete_after`: 30 días después de confirmar o de fallar; al descartar, de inmediato (lo
  borra el siguiente mantenimiento).

### D-067 — Archivos cifrados y su borrado

Paso 5 del prompt de la etapa 6. `internal/files` y `konto maintenance`.

- **Formato.** Cada archivo se cifra completo con `seal` (propósito `files`, AES-256-GCM) y se liga a su nombre en
  disco: un archivo copiado encima de otro no descifra. El nombre es al azar (`<32 hex>.bin`) y la ruta nunca
  lleva nada del usuario. La escritura es atómica (temporal en la misma carpeta, `fsync` y `rename`), con
  permisos 0600 y la carpeta `uploads` con 0700. Un PDF de 15 MB se cifra en memoria: cabe de sobra.
- **Tipo real.** `CheckPDF` busca `%PDF-` en el primer kilobyte, como los lectores de PDF; el nombre y el tipo que
  manda el navegador no cuentan. Las 30 páginas las revisa la extracción (`pdfinfo`).
- **Borrado por `konto maintenance`**, como pide el prompt: borra del disco lo que pasó su `delete_after` (hasta
  1000 por corrida) y anota `deleted_at`; si el archivo ya no estaba, lo anota igual. Usa `files.NewCleaner`, que
  no necesita la llave maestra. Sin `KONTO_DATA_DIR` lo dice en la salida y no revisa archivos.
- **Permiso en el VPS.** El mantenimiento corría como root sin ninguna capacidad, y así no puede borrar en
  `uploads`, que es de `konto-test` con 0700. Su unidad ahora tiene solo `CAP_DAC_OVERRIDE` (como el respaldo,
  D-061) y `ReadWritePaths=-/srv/konto/test/data/uploads`; el resto del sistema sigue de solo lectura. Se
  descartó que el worker borrara los archivos: el prompt lo pide en el mantenimiento y así el worker no necesita
  la conexión del dueño para anotar `deleted_at`.

### D-068 — Extracción, PDF sintéticos y motor de perfiles

Pasos 6 a 9 del prompt de la etapa 6. `internal/extract`, `internal/synth`, `scripts/gen-statements`,
`internal/statements` y `testdata/profiles/`.

- **OCR.** La imagen va a Tesseract en PGM (en PNG, `pdftoppm` tardaba 15 s por página) con `--dpi 300` y
  umbral local Sauvola (`thresholding_method=2`): con el Otsu global, el ruido del escaneo cambiaba cifras («8.15»
  salía «8= 15», «4,627.75» salía «462/0715»). No hay más preprocesado propio: el umbral y el seguimiento de
  renglones inclinados los hace Tesseract. La salida TSV se acomoda en columnas por posición para que el texto
  del OCR se parezca al de `pdftotext -layout` y el mismo perfil lea las dos versiones. Se descartan manchas
  (signos sueltos con poca confianza, o lejos del texto al principio o al final del renglón).
- **PDF sintéticos.** `internal/synth` escribe el PDF a mano (Courier y Helvetica, sin dependencias) y lo
  «escanea» con `pdftoppm`, inclinación de ±0.4°, ruido y JPEG. Tres bancos inventados: tarjeta con adicional,
  MSI y dos páginas; tarjeta con dólares y abonos con +; débito con saldo corrido y fechas sin año. Cada página
  dice «DOCUMENTO SINTETICO DE PRUEBA». Las pruebas los generan en memoria; `scripts/gen-statements` los escribe
  en `.local/estados-sinteticos/` para probar a mano. `*.pdf` está en `.gitignore`: ningún PDF entra al
  repositorio.
- **Reglas: lo que se agregó a la sección 10.4.** Grupos del renglón `amount_in`/`amount_out` (cargos y abonos en
  columnas), `balance` (saldo corrido: la dirección sale de su cambio, partiendo del saldo anterior) y `last4`
  (plástico en el renglón); regla `movements.payment` (qué abonos de una tarjeta son pago); datos del resumen
  `period_start` y `opening_balance`. Prioridad de la dirección: columnas, luego saldo, luego `credit_when`
  (signo o descripción); si no, cargo. La sección de movimientos puede volver a abrirse en otra página.
- **Importes y fechas tolerantes.** El decimal es el último punto o coma seguido de dos cifras, así que
  `decimal_separator` solo se valida (1,234.56 y 1.234,56 se leen igual, y también los errores del OCR
  1.234.56). En los meses, un cero dentro de la palabra se lee como O («0CT»). El año que falta se deduce de la
  fecha de corte: el que deja la fecha más cerca (un 28 de diciembre en un corte de enero es del año anterior; una
  fecha límite de enero en un corte de diciembre, del siguiente).
- **Lector genérico.** Renglones que empiezan con fecha (y quizá una segunda, la de cargo) y terminan con uno o dos
  importes (importe y saldo); un importe precedido de USD/EUR es parte de la descripción. Continuaciones con
  sangría que no pasa mucho de la columna de la descripción (así no se pega un pie de página). Abonos por saldo,
  luego por signo (CR siempre; en tarjeta, si hay renglones con -, el - marca abonos; si solo hay +, el +; en
  débito, + abono y - cargo) y al final por palabras (en débito «pago» no cuenta: es pago de un servicio). Lee
  completos los tres sintéticos, también escaneados.

### D-069 — Cola de importaciones en el worker

Paso 10 del prompt de la etapa 6. `internal/ledger/imports.go`, `internal/importer`, `internal/httpapi/handlers_imports.go`
y la cola en «Sistema».

- **Dónde vive cada cosa.** Las reglas de la importación (subir, preparar el trabajo, guardar la lectura) están en
  `ledger`, detrás de `spaces.InSpace`, como el resto de los datos del espacio. `internal/importer` es solo el
  trabajo del worker: aparta, extrae, elige el perfil, lee y guarda. Con el alcance de plataforma solo aparta,
  devuelve a la cola y termina con error; todo lo demás corre con el alcance de quien subió el archivo (como los
  avisos de pago, D-060). Si esa persona ya no puede capturar en el espacio, la importación falla con ese motivo.
- **Avisos por correo siempre.** «Estado de cuenta listo» y «No se pudo leer» se mandan siempre a quien subió el
  archivo, sin interruptor por espacio: responden a algo que esa persona acaba de hacer. Los correos no llevan
  importes ni el nombre del archivo, solo el espacio, la cuenta, cuántos movimientos y el enlace. Las
  preferencias de avisos completas quedan para la etapa 8.
- **Mensajes de error fijos.** El motivo de una importación fallida es uno de una lista fija (sin contraseña, sin
  texto, sin perfil, sin archivo…). Es lo único que ve el superadministrador en «Sistema», junto con el cliente, el
  estado y los intentos; nunca datos del estado de cuenta.
- **El worker arranca aunque falten herramientas.** Si no encuentra Poppler o Tesseract, lo anota en el registro
  y sigue con el correo y los avisos; las importaciones se quedan en cola y «Sistema» lo avisa. El worker ahora
  exige `KONTO_DATA_DIR` (ahí están los archivos cifrados).
- **Subida en memoria.** El formulario multipart se lee completo en memoria con un tope de 15 MB más 64 KB: es un
  solo archivo pequeño y así no quedan temporales sin cifrar en el disco. Campos desconocidos se rechazan.
- **Interrumpidas.** Al arrancar y cada minuto (D-074), el worker devuelve a la cola las que llevan más de 10
  minutos en proceso; a la tercera vez, falla. Con el contexto cancelado (el worker se detiene) no se marca como fallida.

### D-070 — Conciliación de las líneas leídas

Paso 11 del prompt de la etapa 6. `internal/ledger/reconcile.go` e `import_lines.go`; corre al guardar la lectura,
en la misma transacción.

- **Orden.** Por cada línea: (1) huella ya usada por un movimiento vivo de la cuenta → `skip` + `duplicate`;
  (2) mensualidad de MSI → `merge` + `installment` con la mensualidad del plan de la tarjeta con el mismo número
  de meses, número de mensualidad e importe (a no más de 45 días: la mensualidad lleva la fecha del corte, no la
  de la línea); (3) movimiento manual o rápido de la cuenta, mismo importe y sentido, ±3 días y sin importación
  → `merge`, con motivo `payment` si es un pago a la tarjeta (en una línea de pago se prefiere ese) y `captured`
  si no; (4) si nada, `import`. Un movimiento se propone a una sola línea de la lectura (el más cercano en fecha).
- **Mensualidad sin plan.** Se queda en `import` con su tipo `installment`; al confirmar (paso L) se propone
  crear el plan en vez de importarla como gasto suelto.
- **Lo propuesto para importar.** Categoría: la de las reglas del espacio (sección 8.5, la misma función que la
  captura), con el tipo con que entraría (cargo de tarjeta = gasto, abono = devolución; en débito, ingreso);
  los pagos y las mensualidades no llevan. Persona: la del plástico de la línea; si no trae, la de la regla; si
  no, la del único plástico titular vigente o la dueña de la cuenta. Lo que quede sin categoría o sin persona
  entra como «Por identificar» al confirmar.
- **Líneas en la API.** `GET …/imports/{id}/lines` devuelve cada línea con lo propuesto y, si se parece a un
  movimiento, su fecha, descripción, importe, tipo y categoría, para que la vista previa lo muestre.

### D-071 — Vista previa y confirmación de una importación

Paso 12 del prompt de la etapa 6. `internal/ledger/import_review.go` y sus rutas en `handlers_imports.go`.

- **Edición.** `PUT …/summary` (todo el resumen), `PUT …/lines/{línea}` (fecha, descripción, importe, sentido,
  clase, categoría, persona, decisión) y `POST …/lines/batch` (categoría, persona o decisión: se aplica solo a las
  líneas en que tiene sentido y responde cuántas cambió y cuántas omitió). Solo en revisión y solo Titular y
  Editor. Cada cambio se guarda al momento, así que «Guardar para después» es salir de la vista previa: la
  importación sigue en revisión. No se audita cada edición, solo la confirmación y el descarte. La huella de la
  línea no cambia al editarla: es la de la línea leída, para reconocerla en un estado de cuenta encimado.
- **Confirmar, en una transacción.** `skip` no hace nada; `merge` liga el movimiento con
  `konto_link_statement_line` (conserva su categoría, persona y origen); `import` crea el movimiento con origen
  `statement`: pago → `card_payment` sin transferencia (como el abono sin cuenta de origen), cargo → gasto,
  abono a tarjeta → devolución, entrada a débito → ingreso. Queda «Por identificar» si le falta categoría
  (o es «Sin categoría») o persona; un pago entra confirmado, sin categoría (D-074). El plástico sale de la terminación de la línea. Una línea anterior al
  inicio de la cuenta, o que entró con otra importación mientras esta estaba en revisión, detiene la
  confirmación con un mensaje que dice qué línea es.
- **Mensualidad sin plan.** Se importa como gasto del mes (lo que cobra el banco en ese corte), con aviso en la
  vista previa para crear el plan; después de crearlo, `POST …/rematch` vuelve a conciliar las líneas por
  importar sin parecido y la une a la mensualidad del plan. Se descartó crear el plan desde la línea: la compra
  original suele ser anterior al inicio de la cuenta en Konto y el plan necesita la compra completa.
- **Periodo de la tarjeta.** El del corte más cercano (±10 días) toma saldo al corte, pago mínimo y pago para no
  generar intereses con origen `statement`, intereses y comisiones (los movimientos de la importación con
  categoría «Intereses y comisiones»; intereses si el comercio dice INTERES, comisiones si no), la fecha límite
  del estado de cuenta y `statement_import_id`; se audita como cambio del periodo. Las fechas de corte no
  cambian: encadenan los periodos y deciden a qué periodo va cada movimiento. Para la fecha límite se agregó
  `due_date` al permiso de actualización de `card_periods` en la 0010 (aún no publicada).
- **Archivo y texto.** Al confirmar, el PDF queda para borrarse en 30 días (sección 5.6) y se borra el texto
  extraído. Al descartar (en cola, en revisión o fallida) se borran las líneas y el texto, y el PDF queda para
  borrarse ya; el mismo archivo se puede volver a subir.

### D-072 — Bandeja «Por identificar»

Paso 13 del prompt de la etapa 6. `internal/ledger/identify.go`, `handlers_identify.go` y
`web/src/pages/identify/`.

- **Qué es identificado.** Un movimiento `to_identify` pasa a `confirmed` cuando tiene persona y categoría, y
  «Sin categoría» no cuenta (es justo no saberla). Los pagos a la tarjeta no entran a la bandeja (D-074). Se aplica igual
  en la edición rápida, en el lote y en la edición completa (`UpdateTransaction` ahora recalcula el estado). El
  cambio es de un solo sentido: uno confirmado no regresa a la bandeja aunque se le quite la persona.
- **API.** `POST …/transactions/{id}/identify` (categoría y persona; lo que no se manda se queda) y
  `POST …/transactions/identify` (hasta 500, la misma categoría o persona). La lista es la de movimientos con
  `status=to_identify`; no hizo falta otra. El lote se aplica solo a los gastos, ingresos y devoluciones que
  quien llama puede editar y cuya clase coincide con la categoría; los demás se cuentan como omitidos, como en
  el lote de la vista previa (D-071).
- **Quién.** El Titular identifica cualquiera y el Editor solo los que él capturó o importó (D-034); quien
  consulta solo ve la bandeja. La oferta de regla aprendida («¿Aplicar a futuros movimientos de…?») es solo para
  el Titular, como en el detalle del movimiento, porque crear reglas es configuración del espacio.
- **Pantalla.** `/por-identificar`, en las secciones de finanzas, con el componente de lista de la etapa 3
  (tarjetas en el celular). `?cuenta=` filtra por cuenta: la vista previa de una importación confirmada enlaza
  ahí. Cada movimiento dice qué le falta y de dónde vino.

### D-073 — Perfiles de lectura y probador en el panel

Paso 14 del prompt de la etapa 6. `internal/profiles`, `handlers_profiles.go` y `web/src/pages/admin/profiles/`.

- **Paquete propio.** Los perfiles son catálogo global del panel (como los bancos), pero dependen del motor de
  lectura y del extractor; `internal/profiles` los junta sin que `platform` dependa de `statements`. Escribe con el
  alcance de plataforma y anota en la bitácora de plataforma el alta, el cambio de datos, la publicación y la
  importación (`statement_profile.*`). El borrador no se anota: se guarda muchas veces mientras se ajusta.
- **Borrador y versiones.** Un perfil nuevo nace con un borrador inicial que ya compila y sin publicar (ninguna
  importación lo usa). El borrador solo tiene que ser un objeto JSON de hasta 64 KB; sus problemas vienen en el
  detalle. Publicar exige que compile, crea la versión siguiente (inmutable) y borra el borrador. Descartar el
  borrador deja el editor en la versión publicada; una versión vieja se lleva al editor y se publica como nueva.
  El genérico solo cambia sus notas y sus reglas, y no se desactiva.
- **Exportar e importar.** Archivo `konto-statement-profile` versión 1 con nombre, banco (nombre corto, porque los
  identificadores cambian entre bases), clase, notas, versión y reglas. Al importar, si el banco ya tiene un perfil
  con ese nombre sus reglas pasan a ser el borrador; si no, se crea. Nunca se publica solo.
- **Probador.** Corre en la API: el PDF se lee en memoria y se extrae en un temporal que `extract` borra; el texto
  queda solo en la memoria de la API, con un token del superadministrador que lo subió, una hora como máximo y
  diez textos a la vez. Cada cambio de las reglas manda el token y las reglas (no el texto) y se vuelve a leer sin
  guardar nada; al salir o al leer otro PDF se olvida. Una sola extracción a la vez (el OCR ocupa el procesador).
  El extractor se arma al usarlo, así la API arranca aunque falten Poppler o Tesseract. Las peticiones con reglas
  admiten hasta 256 KB (las demás siguen en 64 KB).
- **Arreglo.** Una lectura sin avisos guardaba `null` en `statement_imports.warnings` y la base lo rechazaba; ahora
  `statements` devuelve la lista vacía. Lo descubrió la prueba de un perfil que lee todo sin avisos.

### D-074 — Correcciones de la revisión independiente del cierre de la etapa 6

Paso 16 del prompt de la etapa 6. Un agente revisó, sin ver mis conclusiones, la importación, la conciliación, la
bandeja, los perfiles, las rutas y la migración `0010`. No encontró accesos entre espacios ni entre clientes, ni
formas de saltarse el rol. Cada hallazgo se comprobó contra el código. Se corrigió:

- **Importación atorada en proceso.** Las interrumpidas solo volvían a la cola al arrancar el worker, y solo si
  llevaban más de 10 minutos. Con un reinicio rápido la importación se quedaba en proceso hasta el siguiente
  arranque, y no se podía descartar ni volver a subir. Ahora el worker revisa la cola al arrancar y cada minuto.
  Cada importación tiene 8 minutos como máximo (`ProcessTimeout`, menos que los 10 de `StaleAfter`), así que la
  revisión nunca devuelve una que un lector sigue procesando. Al vencer ese tiempo, la importación falla con
  «Se acabó el tiempo».
- **`konto_fail_statement_import`** programaba el borrado del PDF aunque la importación ya no estuviera en cola ni
  en proceso. Ahora no toca el archivo si no cambió el estado. Se corrigió en la `0010`, que aún no se publica.
- **Intereses y comisiones del periodo.** Al confirmar, se sobrescribían con la suma de la importación. Con el mismo
  corte importado otra vez (otro archivo, mismas líneas), todo se omitía como duplicado y la suma daba cero. Ahora
  se quedan los del periodo si la importación no trae ninguno.
- **Mover o restaurar un movimiento ligado a una línea.** Cambiar de cuenta un movimiento importado o unido daba
  un error 500 por la llave foránea de la importación. Ahora es un error en `account_id`: «viene del estado de
  cuenta de su cuenta». Restaurar uno cuya línea volvió a entrar con otra importación también daba 500, por el
  índice único. Ahora es un conflicto que explica que se duplicaría.
- **Estado al importar.** Una línea con «Sin categoría» y persona entraba confirmada; ahora entra «Por
  identificar», con la misma regla de la bandeja. Un pago a la tarjeta entra confirmado aunque no tenga persona:
  no lleva categoría, no se edita y no se puede identificar, así que en la bandeja se quedaría para siempre. Se
  quitó de la regla de identificación la rama de pagos, que nunca se usaba. D-071 y D-072 se ajustaron.
- **Moneda fuera del catálogo.** El lector acepta cualquier código de tres letras. Una moneda que Konto no tiene,
  o un código mal leído por el OCR («U5D»), tumbaba la importación por la llave foránea. Ahora esa línea entra con
  su importe en pesos y el original en la descripción («GBP 100.05»).
- **Fecha de corte futura.** Un año mal leído (2062) generaba cientos de periodos futuros al confirmar. Ahora la
  fecha de corte no puede pasar de hoy más 7 días, ni al corregir el resumen ni al confirmar.
- **Motivo del fallo.** Si quien subió el archivo perdía el permiso mientras se leía, el fallo decía «error de
  Konto». Ahora dice que ya no puede capturar en el espacio.

Pruebas: `TestStatementReimportSamePeriod` (httpapi), `TestWithKnownCurrencies` (ledger) y un caso nuevo en
`TestStatementImportQueue` (db). Las cinco correcciones de `import_review.go` se quitaron una por una y la prueba
falló en cada caso. La revisión periódica de la cola y el motivo del fallo por permiso no tienen prueba propia:
dependen del reloj real y de quitar el rol a la mitad de una lectura. La función de la base ya estaba probada. Las dos
tienen prueba propia desde D-075.

## Etapa 7

### D-075 — Pruebas de D-074 y frontend partido por secciones

Pasos 1 y 2 del prompt de la etapa 7.

- **Pruebas de las dos correcciones sin prueba.** `importer.Options.RequeueEvery` (cero usa un minuto) deja que
  `TestStatementQueueRevisitedWhileRunning` revise la cola cada 20 ms: la importación interrumpida no pasa de
  `StaleAfter` al arrancar y vuelve a la cola en una revisión posterior. `importer.Ledger` ahora es una interfaz
  (`StatementWork` y `SaveStatementReading`, que cumple `*ledger.Service`): `TestStatementReadAccessLost` envuelve el
  servicio real y baja a Consulta a quien subió el archivo entre las dos llamadas. Con cada corrección quitada a mano,
  su prueba falla («processing» para siempre; «error de Konto»).
- **Una carga por sección.** Cada sección es un módulo en `web/src/sections/` que reexporta sus pantallas;
  `web/src/lazyPages.ts` las carga con `React.lazy`. Las pantallas de una sección comparten archivo. El paquete inicial
  lleva el acceso, las guardias (con «Activa los dos pasos» y «No encontrado»), el marco, «Más» y lo común. Las
  secciones: tablero, panel `/admin` (con perfiles), movimientos, cuentas, tarjetas, importación con «Por
  identificar», configuración (espacio y cliente), Mi cuenta, captura rápida, ingresos y CFDI.
- **Carga y error.** `LazySection` (en `AppShell`, alrededor de la pantalla) muestra «Cargando la sección…» y, si la
  descarga falla, `SectionErrorBoundary` dice por qué y ofrece «Reintentar», que recarga la página: los navegadores
  recuerdan que un módulo no se pudo bajar y no lo vuelven a pedir sin recargar, y al recargar llega el `index.html`
  de la versión instalada. El error se olvida al navegar a otra dirección; la navegación nunca se pierde. Un error de
  dibujo que no es de descarga se dice aparte.
- **Partición automática.** Se dejan los trozos compartidos que arma Vite (algunos de menos de 1 kB): Vite los
  precarga en paralelo con su sección, sin cascada. Juntarlos pedía opciones experimentales de rolldown o
  arriesgaba meterlos en el paquete inicial.
- **Service worker.** Sin cambios: ya guardaba todo `.js` de la compilación, así que guarda cada sección y abre sin
  conexión. Nunca guarda `/api/`.
- **Gráficas de la etapa 8.** Se importan solo desde `sections/dashboard.ts` o desde otra carga perezosa dentro del
  tablero.

### D-076 — CFDI: modelo de datos

Paso 3 del prompt de la etapa 7. Migración `0011`; pruebas en `internal/db/cfdi_test.go`.

- **La liga vive en el CFDI.** `cfdi_documents.transaction_id` (único entre los CFDI) es la única liga; no se agregó
  `transactions.cfdi_document_id` de la sección 7.5. Con una sola columna no hay dos verdades, y un Editor puede
  ligar un movimiento que capturó otra persona sin editarlo (D-034 no lo deja cambiar movimientos ajenos). El
  detalle del movimiento busca su CFDI por esa columna. Un movimiento se liga con un solo CFDI: un depósito que paga
  dos facturas PUE no se puede ligar con las dos (limitación aceptada).
- **Columnas de más.** Además de las de la 7.8: `version`, `series`, `folio`, `discount_cents` y `withheld_cents`
  (impuestos retenidos; `taxes_cents` son los trasladados, y total = subtotal − descuento + trasladados −
  retenidos), `payment_form` y, en un complemento de pago (P), `payment_date`, `payment_currency` y
  `payment_amount_cents` (el comprobante P va en ceros). `file_name` es el nombre del XML o de su entrada en el ZIP.
- **Pagos del complemento.** `cfdi_payments` guarda cada documento relacionado de un complemento: UUID de la factura,
  parcialidad, saldo anterior, pagado y saldo insoluto, en la moneda de la factura. `related_document_id` se llena
  cuando la factura está en el espacio (el complemento puede llegar antes). `konto_cfdi_settled` dice si una PPD ya
  está saldada: algún pago dejó el saldo en cero o lo pagado cubre el total.
- **Estados.** `pending`, `linked` e `ignored`. «Ligado» es tener movimiento o, solo una factura PPD, estar saldada
  por sus complementos. `direction` nula es «no se sabe» (ningún RFC del espacio coincide, o coinciden los dos): se
  pregunta, y sin sentido no se liga.
- **Los XML no se borran.** `stored_files_cfdi_kept` impide que un archivo `cfdi_xml` tenga `delete_after` o
  `deleted_at`.
- **Borrar un movimiento suelta su CFDI.** Un disparador lo regresa a pendiente (o deja ligada la PPD saldada). Corre
  con los permisos de quien borra, que siempre puede cambiar los CFDI del espacio. Restaurar el movimiento no lo
  vuelve a ligar.
- **RFC del espacio.** `space_tax_ids` con formato del SAT, sin los genéricos (`XAXX010101000`, `XEXX010101000`) y
  sin repetir en el espacio; el mismo RFC puede estar en varios espacios. Los ven los miembros y los administra el
  Titular.
- **Solo se liga un movimiento vivo del mismo espacio.** El disparador `cfdi_documents_check_transaction`
  (SECURITY DEFINER, código propio `KT012`) revisa el movimiento al guardar la liga y lo aparta con `FOR SHARE`: un
  borrado que llega a la vez espera y suelta el CFDI. Desde Go no se puede bloquear el movimiento porque la
  seguridad por fila no deja al Editor bloquear uno ajeno.

### D-077 — CFDI: subida, clasificación y liga

Pasos 6 a 8 del prompt de la etapa 7. Código en `internal/cfdi` y `internal/ledger/cfdi*.go`; pruebas en
`internal/httpapi/cfdi_test.go`.

- **Cuarto resultado: «omitido».** Además de nuevo, repetido y error, un archivo que no es XML dentro de un ZIP
  (un PDF de la factura, por ejemplo) se reporta como omitido, no como error: es normal que el ZIP lo traiga. Un
  archivo suelto que no es XML ni ZIP sí es error.
- **Una subida, una transacción.** Los XML se leen antes de abrir la transacción; los nuevos se guardan todos o
  ninguno (si falla la base, se borran los archivos cifrados ya escritos). Un archivo con error no detiene a los
  demás. Un UUID repetido, en la misma subida o en otra, regresa el CFDI que ya estaba.
- **Sentido por RFC.** Emitido si el emisor es un RFC del espacio, recibido si lo es el receptor; si no coincide
  ninguno, o coinciden los dos, queda sin sentido y se pregunta. Al agregar un RFC se clasifican los CFDI sin sentido
  que lo traen; quitarlo no cambia lo ya clasificado. El RFC repetido es un error del campo, no un conflicto.
- **Tipo del movimiento.** Factura emitida → ingreso; recibida → gasto. Nota de crédito (E) emitida → gasto;
  recibida → devolución. Complemento de pago (P): como su factura, por lo pagado y en la fecha del pago.
- **Propuesta y liga.** Se proponen movimientos vivos de la dirección que toca, sin otro CFDI, a ±10 días y con el
  mismo importe en la moneda del CFDI: el de la cuenta si es de esa moneda, o el importe original del movimiento; la
  lista muestra el más cercano. Ligar no exige el mismo importe (un depósito con comisión): decide quien liga. El Editor liga
  movimientos de otros porque la liga no edita el movimiento.
- **Crear el movimiento.** Toma tipo, importe, fecha y moneda del CFDI y la marca de negocio (cambiable); en una
  cuenta en pesos, un CFDI en otra moneda entra con su tipo de cambio como importe original. Un complemento de pago
  en otra moneda solo entra en una cuenta de esa moneda (no se guarda su tipo de cambio). Origen `cfdi`.
- **PPD.** Queda pendiente hasta que sus complementos la saldan; entonces pasa a ligada sin movimiento. El dinero se
  liga en el complemento, no en la factura.
- **Totales del mes.** Por fecha del comprobante, en pesos con el tipo de cambio de cada CFDI: emitido y recibido;
  las notas de crédito restan, los complementos no suman (su factura ya cuenta), los ignorados no cuentan y los sin
  sentido solo se cuentan aparte.
- **Ignorar.** Para un CFDI cancelado o ajeno: no se liga ni cuenta; se puede volver a pendiente. No se ignora uno
  ligado, tampoco una PPD saldada por sus complementos. Un complemento ignorado no cuenta para saldar su factura
  (D-078).
- **Un movimiento ligado no cambia de tipo.** Al editarlo, el tipo queda fijo mientras tenga CFDI (error del campo);
  el importe y lo demás sí cambian (D-078).

### D-078 — CFDI: correcciones de la revisión independiente

Paso 12 del prompt de la etapa 7. Un agente revisó la etapa sin ver mis conclusiones; cada hallazgo se comprobó
contra el código, y cada prueba nueva falla con su corrección quitada.

- **Un complemento ignorado ya no salda su factura.** `konto_cfdi_settled` (en la `0011`, aún no publicada) y lo
  pagado del detalle no cuentan los complementos ignorados. Ignorar un complemento regresa a pendiente las PPD que
  saldaba (si no tienen movimiento); restaurarlo las vuelve a saldar. La línea de pago dice el estado de su
  complemento y la pantalla lo marca «ignorado». Ignorar una PPD saldada es un conflicto: se ignora el complemento
  cancelado, no la factura.
- **Las subidas y acciones de CFDI de un espacio van una tras otra.** Candado consultivo de la clase 8725 con el
  espacio, al empezar la transacción de la subida, de cada acción sobre un CFDI y al agregar un RFC. Sin él, dos
  subidas a la vez (una con la factura y otra con su complemento) no se veían y la relación del pago con su
  factura se perdía para siempre. Un candado de fila no sirve: el Editor no puede bloquear filas ajenas (D-076).
- **El permiso se revisa antes de descomprimir.** Quien no puede capturar en el espacio recibe 403 antes de que se
  infle el ZIP o se lea un XML; al guardar se vuelve a revisar. El máximo de 200 XML se cuenta dentro del ZIP,
  antes de descomprimir cada entrada.
- **Tope de importes al leer el XML.** Ningún importe del comprobante, de un pago o de un documento relacionado pasa
  de 10,000,000,000.00, el tope de los movimientos; tampoco el comprobante ni el pago convertidos a pesos. Antes, un
  XML manipulado desbordaba el cálculo en pesos y la base tumbaba toda la subida con un 500; ahora es un error de
  ese archivo.
- **Un movimiento ligado no cambia de tipo** (pasaba de ingreso a gasto y el CFDI quedaba ligado al revés).
- **Queda pendiente:** si el proceso muere entre guardar un archivo cifrado y confirmar la transacción, el archivo
  queda en disco sin registro. Pasa igual con los PDF de la etapa 6. Está cifrado y no se ve desde Konto; un
  barrido de huérfanos en `konto maintenance` queda para después.

### D-079 — CFDI: una factura con varios pagos y un pago con varias facturas

Etapa 8, parte A. Cambia D-076 (un movimiento con un CFDI) y D-077 (la PPD solo se salda con complementos). La
`0011` ya está publicada, así que el cambio va en la `0012`.

- **Ligas, no columna.** `cfdi_documents.transaction_id` desaparece. Cada liga es una fila de `cfdi_links`:
  factura (`document_id`), movimiento, lo aplicado en la moneda de la factura (`applied_cents`), lo que toma del
  movimiento en la moneda de su cuenta (`transaction_cents`), la equivalencia entre los dos y el origen: `manual`
  (factura con movimiento) o `complement` (una línea de un complemento con el movimiento del pago). La liga de
  complemento puede no tener factura todavía, si el complemento llegó primero; la factura la adopta al subir.
- **Lo aplicado y el estado.** Lo aplicado a una factura es lo de sus ligas manuales más lo pagado en las líneas de
  sus complementos que cuentan (no ignorados y sin error de pagos); la liga de un complemento no suma otra vez,
  porque su línea ya cuenta. Estados: pendiente, pagada en parte (solo I y E con algo aplicado), ligada (saldo cero)
  e ignorada. `konto_cfdi_refresh` los recalcula después de cada cambio y cada cambio de estado queda en la
  bitácora como `cfdi.status_changed`. Un complemento queda ligado cuando cada línea con algo pagado tiene su liga.
- **Topes.** Una liga manual no pasa de lo que le falta a la factura ni de lo libre del movimiento; la base lo
  vuelve a revisar con un disparador (SQLSTATE `KT012`) para que dos sesiones no se crucen. Un complemento sí puede
  aplicar de más (el SAT ya lo timbró): la factura muestra el exceso como aviso.
- **Complemento con movimiento.** Se liga un pago (`Pago`) completo en un paso: una liga por documento relacionado.
  Lo pagado se pasa a la moneda del pago con `EquivalenciaDR` y a la de la cuenta con el tipo de cambio registrado
  en el movimiento o, en una cuenta en pesos, con `TipoCambioP`; las diferencias de redondeo se avisan. Si la suma
  convertida pasa de lo libre del movimiento (por ejemplo, el banco cobró comisión), las partes se reparten en
  proporción, con aviso.
- **Reglas del SAT al leer el complemento** (Guía de llenado del complemento de pagos 2.0, págs. 31–33, 40 y
  76–82): `EquivalenciaDR` es «1» con la misma moneda; con la misma moneda la suma de `ImpPagado` no pasa de
  `Monto`, sin tolerancia; con monedas distintas, la suma de `ImpPagado ÷ EquivalenciaDR` truncada a los decimales
  del pago no pasa de `Monto` o queda entre los límites inferior y superior de la guía; `ImpSaldoInsoluto =
  ImpSaldoAnt − ImpPagado` y no es negativo. Si no cuadra, el complemento se guarda con `payment_error`, no cuenta
  para el saldo y la pantalla dice por qué.
- **Saldo anterior que no cuadra.** Si `ImpSaldoAnt` de una línea no es lo que Konto esperaba (el total menos lo
  pagado en los complementos anteriores que cuentan), la factura lo avisa; no se bloquea, porque puede faltar un
  complemento por subir.
- **Ligas anteriores.** La `0012` copia cada liga de la `0011`: una factura, por su total; un complemento, una liga
  por línea con algo pagado, con el movimiento repartido en proporción. Las líneas de pago anteriores reciben su
  número de pago por fecha; si no se conoce su equivalencia queda vacía y ese pago se liga a mano.
- **Un movimiento ligado** no cambia de tipo, no baja de lo que aplica a facturas y solo cambia a otra cuenta de la
  misma moneda. Borrarlo suelta sus ligas y recalcula las facturas.
- **Complemento en otra moneda en una cuenta en pesos.** Ahora sí se puede crear el movimiento: entra con el
  `TipoCambioP` del pago como importe original (antes de la `0012` ese tipo no se guardaba; cambia D-077).

### D-080 — Barrido de archivos huérfanos en `konto maintenance`

Etapa 8, paso 8 (lo que D-078 dejó pendiente).

- Un archivo de `uploads/` es huérfano si tiene la forma de Konto (`<32 hex>.bin`) y no hay un registro vivo en
  `stored_files` con ese nombre (ninguno, o uno con `deleted_at`). También se borran los temporales de una
  escritura que no terminó (`.escribiendo-*`).
- Solo se borran los de más de 24 horas (por la fecha de modificación): una subida guarda el archivo antes de
  confirmar su registro, así que uno reciente puede estar en curso. Los demás nombres y las carpetas no se tocan.
- Como máximo 1,000 por corrida; lo que quede, en la siguiente. Se busca en la base en tandas de 500 nombres, con
  la conexión del rol dueño (ve los archivos de todos los clientes), dentro de la misma transacción del resto
  del mantenimiento.

### D-081 — Recurrentes, topes y avisos de la etapa 8: modelo y permisos

Etapa 8, pasos 9 a 16 (migración `0013`).

- **Movimientos de una serie.** No se agrega `transactions.recurring_series_id`: los cargos de una serie detectada
  son los gastos vivos de su comercio (`merchant_key`) y su cuenta, que es como se detectan. Así, corregir el
  comercio o la cuenta de un movimiento lo saca o lo mete en su serie sin más pasos. Hay una sola serie detectada
  por comercio y cuenta; la ignorada se queda para no volver a sugerirse.
- **Serie manual** (renta, colegiaturas): nace confirmada, con nombre, y puede no tener cuenta ni comercio todavía.
  Su importe va en la moneda de su cuenta, o en la base del espacio si no tiene.
- **Quién configura.** Confirmar, ignorar, terminar y dar de alta series, y poner topes, es de la Titular del
  espacio (sección 6.2 pone los topes con la configuración; las series van igual porque sus avisos son de los
  Titulares). Cualquier miembro las ve. La detección del worker entra con el alcance de un Titular del espacio
  (el titular del cliente si puede entrar); no va a la bitácora, que es de acciones de personas.
- **Avisos mandados por destinatario.** `budget_alerts_sent` lleva además `user_id` (la especificación lo pone
  por tope): cada Titular recibe su aviso con su propio alcance, igual que el de límite de pago (D-060), y uno que
  llegue a mitad de mes también se entera. Lo mismo `recurring_alerts_sent` (por serie, tipo y fecha de
  referencia) y `weekly_summaries_sent` (por semana, que empieza en lunes).
- **Topes**: uno por categoría de gasto, incluye sus subcategorías, en la moneda base; no se borran, se apagan.
- **Preferencias**: `notification_prefs` acepta `budget`, `recurring` y `weekly_summary`. Sin fila, los dos
  primeros están activos para los Titulares; el resumen semanal está activo para los Titulares y apagado para los
  Editores, que lo encienden si lo quieren.

### D-082 — Gasto hormiga, fugas, topes y avisos del análisis: reglas finas

Etapa 8, pasos 12, 13, 15 y 16.

- **Gasto hormiga.** Cuenta los gastos (no devoluciones) cuyo importe en la moneda base es menor al umbral del
  espacio; la compra a meses (MSI) no cuenta aunque sea chica. El umbral va de $1 a $10,000, lo cambia el Titular
  en la configuración del espacio (ruta propia `/analysis-settings`, no `PATCH /spaces/{id}`, que es de la zona
  horaria) y va a la bitácora como `space.updated`. La comparación es contra el promedio de los tres meses
  anteriores, aunque alguno no tenga datos (divide entre tres).
- **Fugas.** «Recurrente nuevo» es una serie sugerida o confirmada, vigente, cuyo primer cargo cae en el mes o en
  los dos anteriores: con la regla de tres cargos, una suscripción mensual no se detecta antes. «Por identificar»
  es todo lo pendiente del espacio, de cualquier mes (es una bandeja, no un gasto del mes). Las categorías de
  sistema no se comparan con su promedio: intereses y lo no registrado tienen su renglón, y «Sin categoría» se ve
  en lo que falta identificar. Una categoría sin gasto en los tres meses anteriores no se marca por promedio.
- **Topes.** El porcentaje se redondea hacia abajo (79.9 % es 79 %) para no avisar antes de tiempo. El aviso sale
  del worker cada 5 minutos, no en la misma petición que guarda el movimiento: así la captura, la importación y la
  edición no cargan con el correo, y el aviso llega a más tardar unos minutos después. Si en una revisión se
  cruzan los dos umbrales, sale un solo correo con el mayor, y los dos quedan anotados. Cambiar el porcentaje a
  mitad de mes puede dar un aviso más (es otro umbral).
- **Avisos de recurrentes.** Un correo por espacio y revisión con todas las series que tocan. «Nuevo»: series
  sugeridas detectadas en los últimos 7 días (si el worker estuvo parado, el aviso sale al volver; las series
  viejas no se anuncian). «Subió de precio» y «no llegó»: solo series confirmadas y detectadas (de una manual no
  hay cargos que comparar); el de precio, una vez por último cargo; el de cargo faltante, una vez por fecha
  esperada.
- **Resumen semanal.** Sale los lunes desde las 7:00 en la zona del espacio (el worker revisa cada hora) y resume
  la semana de lunes a domingo que terminó: gastos (con su número), ingresos, las tres categorías con más gasto,
  lo que falta identificar y los pagos de tarjeta de los próximos 14 días. Si el worker no corre en todo el lunes,
  ese resumen no sale.
- **Mis avisos.** La lista trae los cuatro tipos por espacio; un aviso que no aplica al rol va apagado aunque haya
  quedado guardado de un rol anterior. Solo el de pago lleva días de anticipación.

### D-083 — Tablero principal: gráficas en SVG propio y reglas de los filtros

Etapa 8, paso 14.

- **Sin biblioteca de gráficas.** El prompt sugiere Recharts «u otra, con su motivo». Las gráficas del tablero son
  barras horizontales y líneas de seis meses, todas de un solo tono, y se dibujan con SVG propio
  (`web/src/pages/home/LineChart.tsx`, `SpendBars.tsx`, `chartScale.ts`). Motivos: Recharts y sus dependencias de
  d3 suman decenas de kB comprimidos y otra cadena de paquetes que vigilar; el control de colores, del modo oscuro
  y de la accesibilidad es completo; el proyecto ya dibuja a mano sus iconos. Todo va en la sección del tablero
  (código en `dashboard-*.js`, estilos en `dashboard-*.css`, importados desde `Dashboard.tsx`): el paquete
  inicial no lleva nada de las gráficas.
- **Forma y color.** Un solo tono (`--color-chart-bar`, validado contra la superficie clara y la oscura) en todas
  las marcas: las categorías, personas y cuentas se comparan por largo, no por color, y su color propio va como
  punto junto al nombre. La evolución por categoría son gráficas pequeñas, una por categoría, con el mismo eje para
  compararlas, en vez de cinco líneas de colores encimadas (los colores de categoría los elige el usuario y pueden
  repetirse). Negocio contra personal son cifras con su porcentaje, no un pastel de dos rebanadas. Las líneas
  tienen cruz y globo con el puntero y con las flechas del teclado, y las mismas cifras están en una tabla
  plegada: el globo nunca es la única forma de leer un dato.
- **Filtros.** Mes por mes (el de entrada) o entre dos fechas de hasta 366 días; persona, cuenta y negocio o
  personal. El espacio es el de la barra superior. Aplican a todo lo que está debajo de la franja de filtros, salvo
  las facturas, que no tienen persona ni cuenta (lo dice la tarjeta cuando hay filtros). Los pagos de tarjeta y los
  compromisos fijos van arriba de los filtros porque son de hoy y no cambian con ellos. El periodo anterior es el
  mes anterior; con fechas que son meses completos (del día 1 al último día de un mes), los mismos meses completos
  de antes; con otras fechas, el mismo número de días justo antes. Un rango incompleto o al revés no se pide al
  servidor; mientras tanto se sigue viendo lo anterior.
- **Facturas.** «Facturado» es lo emitido en el periodo; «Por cobrar» es el saldo de todas las facturas emitidas
  pendientes, de cualquier fecha. Un espacio sin facturas emitidas no muestra la tarjeta.
- **Accesos rápidos.** Capturar gasto, subir estado de cuenta y «Por identificar», en el saludo de Inicio; quien
  solo consulta no los ve.

### D-084 — Rendimiento del análisis: sin índices nuevos ni vistas materializadas

Etapa 8, paso 17.

`internal/httpapi/performance_test.go` siembra 15,928 movimientos sintéticos en 36 meses (`synth.History` con 400
compras de relleno por mes) y mide cada consulta por la API, con sesión y JSON, quedándose con la más rápida de
tres. En la Mac (17 de diciembre de 2026): tablero del mes 14 ms, de otro mes 16 ms, de un año 64 ms, por persona
3 ms, por cuenta 10 ms, de negocio 4 ms; fugas 15 ms, hormiga 5 ms, topes 2 ms, gastos fijos 2 ms, recurrentes
1 ms, lista de movimientos 124 ms; la detección de recurrentes del worker, 14 ms. Todo queda muy debajo de los
500 ms con los índices que ya había (espacio y fecha de los movimientos), así que no se agregan índices ni vistas
materializadas: serían más escrituras y más cosas que refrescar sin ganancia visible. La prueba corre con la suite
de integración y falla si una consulta pasa de 500 ms; con `-short` se omite.

### D-085 — Revisión independiente de permisos y seguridad por fila antes del VPS

Etapa 8, paso 20. Dos agentes revisaron sin ver mis conclusiones toda la aplicación, no solo esta etapa: uno la
base (las 14 migraciones, la seguridad por fila, las funciones `SECURITY DEFINER`, los permisos y el contexto de
sesión) y otro las ~230 rutas de la API y el worker. Ninguno encontró un camino para leer o escribir datos de otro
cliente, ni de un espacio sin rol. Cada hallazgo se comprobó aquí, contra el código.

**Se corrigieron** (migración `0014`, `internal/ledger/recurring.go`, `internal/spaces/notifications.go` y
`deploy/nginx/`). Lo de la base solo se alcanzaba corriendo SQL propio con el alcance de un usuario, que es el
caso que cubre la seguridad por fila (D-029); la aplicación nunca escribe esos valores. Cada prueba nueva falla
sin su corrección.

- **Una importación con el XML de un CFDI** (media): un Editor podía crear una importación apuntando a un XML de
  CFDI. Al fallar su lectura, la función de error chocaba con la regla de que un XML no se borra, y la revisión de
  la cola del worker se detenía para todos los clientes. Ahora la llave foránea exige el tipo de archivo
  (`file_kind`, como `account_kind`), en las importaciones y en los CFDI. Prueba: `TestFilesKeepTheirKind`.
- **Periodos de tarjeta sin fin:** un Lector podía generar periodos cada vez más lejanos con
  `konto_ensure_card_periods`. Ningún periodo corta a más de diez años de hoy (`TestCardPeriodsHaveAHorizon`).
- **Historia falsa de un movimiento:** un Lector podía dejar registros de movimientos en la bitácora, que todos los
  miembros ven en el detalle. Ahora solo el Titular y el Editor (`TestLedgerHistoryNeedsACapturer`).
- **Aviso de pago con el periodo de otro espacio:** la llave del periodo incluye el espacio
  (`TestCardAlertsStayInTheirSpace`).
- **«Confirmada por» a nombre de otro:** lo fija la base al confirmar, como `created_by`. Las líneas de una
  importación confirmada ya no se borran: con ellas se reconocen los estados de cuenta encimados
  (`TestImportConfirmerAndLines`).
- **Titular del cliente suspendido o sin sus dos pasos:** `konto_is_client_owner` y la vista `client_directory`
  piden lo mismo que `konto_space_role` (`TestClientOwnerMustBeAbleToEnter`).
- **Intentos de acceso y cola de correo:** con alcance de usuario, un intento fallido lleva el correo propio (con
  el de otra persona la podía bloquear) y un correo solo va a usuarios del cliente: la cola no sirve para mandar
  correo a cualquiera. La dirección IP del intento no se puede comprobar en la base
  (`TestUserScopeWritesOnlyForItsOwnPeople`).
- **Fecha de una serie manual:** va de un año atrás a dos adelante; con una del año 1, la detección daba cientos de
  miles de vueltas. La base no acepta nada antes de 1990 (`TestRecurringDetection`, `TestRecurringSeriesDateFloor`).
- **Avisos de un espacio archivado:** ya no se cambian, como el último espacio recordado
  (`TestNotificationPrefsOfArchivedSpace`).
- **Sin límite general de peticiones** (media): un Lector podía pedir en un ciclo el tablero de un año o las fugas
  y cargar la base de todos. Nginx limita ahora toda la API a 20 peticiones por segundo por IP, con ráfagas de 80;
  las rutas de acceso siguen con su límite propio. Se probó con el Nginx de la Mac: la ráfaga pasa hasta 80 y
  luego responde 429 con el formato de error de Konto.

**Se quedan como están, con su motivo:**

- **Un Editor actúa sobre lo que subió otro:** revisa, confirma o descarta cualquier importación en revisión
  (D-071) y liga, suelta, reparte o ignora CFDI de movimientos ajenos (D-076, D-077, D-079), porque ligar no
  edita el movimiento. La sección 6.2 limita al Editor en los movimientos de otros, no en las importaciones ni en
  los CFDI. Si prefieres que el Editor solo toque lo que él subió, es un cambio chico en la aplicación y en la base.
- **La versión en `/api/v1/health`:** la guía de instalación la usa para comprobar qué quedó instalado, y el
  repositorio es público. Ahora la ruta tiene el límite general de Nginx.
- **«Buscar recurrentes ahora» sin pausa:** solo lo usa el Titular, tarda 14 ms con 16,000 movimientos (D-084) y
  queda bajo el límite general.
- **La lista de candidatos para agregar miembros** muestra nombre y correo de los usuarios del cliente al Titular
  de un espacio: es lo que necesita para darles un rol (sección 6.2).
- **`GET /cards` escribe periodos:** es idempotente, pasa por la función con su tope y las cookies van con
  SameSite=Lax.
- **El alcance de plataforma puede reescribir credenciales:** límite ya documentado en D-029 y D-035.

## Etapa 9

### D-086 — Pruebas y producción salen de las mismas plantillas de `deploy/`

Etapa 9, paso 1. El prompt pide `deploy/` para producción «sin duplicar lo que se pueda compartir». Las unidades,
el sitio de Nginx, la envoltura y los ejemplos de configuración de pruebas se volvieron plantillas
(`deploy/konto-ENV`, `deploy/systemd/konto-ENV-*`, `deploy/nginx/konto-ENV.conf`, `deploy/*.env.example`) con seis
marcas (`@ENV@`, `@ENV_LABEL@`, `@DOMAIN@`, `@PORT@`, `@MAINTENANCE_AT@`, `@BACKUP_AT@`). `deploy/render.sh test|prod
CARPETA` las llena con la tabla de cada entorno (sección 3.3) y `scripts/build.sh --vps` arma el paquete con
`test/` y `prod/`; el binario y `konto-backup.sh` son uno solo para los dos.

- **Por qué plantillas y no unidades `konto-api@.service` de systemd:** el prompt nombra `konto-prod-*` y
  `/usr/local/bin/konto-prod`, y los nombres con `@` cambiarían todos los comandos de la guía. Con plantillas, cada
  entorno tiene sus nombres de siempre y la guía no cambia de forma.
- **Mismo endurecimiento y mismos límites por construcción:** `TestDeployRender` (en `internal/config`) llena las
  dos, comprueba que no queda ninguna marca, que ninguna línea de configuración apunta al otro entorno (usuario,
  carpetas, puerto, dominio, roles de la base, zonas de Nginx) y que, cambiando los valores propios por marcas, las
  dos son idénticas salvo la hora de los temporizadores. `TestDeployExamplesLoad` carga los ejemplos de cada
  entorno con el cargador real.
- **Horarios escalonados:** producción hace su mantenimiento a las 02:30 y su respaldo a las 03:15; pruebas, a las
  03:30 y 04:15 (hora de Monterrey), para que los dos respaldos nunca coincidan.
- Los nombres de las zonas y de la caché TLS de Nginx llevan el prefijo `konto_<entorno>_`: los dos sitios viven en
  el mismo bloque `http` que los de ADEL POS Cloud.

### D-087 — Diferencias entre producción y pruebas

Etapa 9, paso 2. Revisado contra el código: el binario solo distingue `dev` de «no `dev`». En `test` y en `prod`
manda HSTS (`max-age=31536000`, sin `includeSubDomains`, porque los otros subdominios de `sicrat.com` no son de
Konto), las cookies llevan `__Host-` y `Secure`, solo se acepta el origen de `KONTO_PUBLIC_URL`, el registro sale en
JSON, y se rechazan `KONTO_PUBLIC_URL` con http, escuchar fuera de `127.0.0.1`, `KONTO_MAIL_DIR`, el SMTP sin TLS y la
lectura automática de `.local/`. Lo único propio de producción es el nombre en las apps autenticadoras («Konto»
en lugar de «Konto (test)»), para no confundir las dos cuentas; el panel y el correo de prueba dicen el entorno.

No se agregó nada: ya estaba cubierto por `TestLoadProductionRules`, `TestLocalPlaintextOnlyInDevelopment`, las
pruebas de `httpapi` con el servidor fuera de desarrollo (`__Host-`, HSTS, origen) y la de `.local/` en `cli`. Se
sumó `TestEnvironmentDifferences` para fijar el nombre en la app autenticadora, y los límites de Nginx iguales los
fija `TestDeployRender` (D-086). Cada entorno tiene su propia `KONTO_DATA_KEY`, su base, sus roles y su usuario de
sistema; la llave pública de `age` puede ser la misma.

### D-088 — Retención de respaldos de 30 días y espacio en disco

Etapa 9, paso 3. La copia fuera del VPS la hace el propietario a mano y sin fecha fija, así que la retención por
omisión de `deploy/konto-backup.sh` pasa de 14 a 30 días en los dos entornos (sigue configurable con
`KONTO_BACKUP_KEEP_DAYS` en `owner.env`, sin reiniciar nada). Cambia la sección 17.3 de la especificación. La prueba
de respaldo ahora deja uno de 2020 y uno de hace 20 días: el respaldo correcto borra solo el primero.

Estimación del espacio, medida en la Mac el 17 de diciembre de 2026 con el escenario de la prueba de rendimiento
(15,928 movimientos en tres años, D-084): la base ocupa 19 MB en PostgreSQL y su `pg_dump` en formato custom pesa
1.05 MB (age no comprime ni infla). Lo que más pesa en un respaldo son los archivos subidos, que ya van cifrados:
los PDF de estados de cuenta solo viven 30 días después de confirmarse (sección 5.6) y los XML de CFDI se quedan.
Con 6 estados de cuenta al mes de ~0.5 MB y 100 CFDI al mes de ~8 KB, un respaldo pesa unos 15 MB el primer año y
unos 35 MB al tercero; 30 respaldos, unos 0.5 GB y 1 GB por entorno. La guía pide dejar al menos 3 GB libres para
los dos entornos y enseña a medir el uso real con `du` y `df`.

### D-089 — Material sintético para las comprobaciones en el VPS

Etapa 9, paso 5. Lo que no se puede probar en la Mac se comprueba en `konto-test` con material inventado que
escribe `go run ./scripts/gen-samples` en `.local/muestras-instalacion/` y que se sube desde el navegador de la Mac
(no viaja en el paquete): el estado de cuenta de «Banca Imaginaria» con texto y escaneado, su perfil en el formato
de «Exportar» del panel, y `cfdi-lote-grande.zip`, con 200 facturas recibidas por el RFC sintético
`ROPR800101ZZ9` (el máximo de una subida) que pesa 19,826,206 bytes (18.9 MiB): cerca del límite de 20 MiB de
Nginx y de Konto. Para llegar a ese tamaño con XML válidos, cada factura lleva una addenda de 83 KiB
pseudoaleatorios (como la representación impresa que anexan algunos proveedores), que no se comprime;
`synth.CFDI.Addenda` es opcional y no cambia los XML de `testdata/cfdi/`. `TestLargeBatchFitsTheLimits` comprueba el
tamaño, que pasa los límites de `Expand` y que Konto lee los 200 XML con su addenda.

Las comprobaciones de los límites de Nginx sin datos (un cuerpo de 19 MB llega a Konto y uno de 21 MB recibe el
413 de Nginx con el formato de Konto) se hacen en los dos entornos; las que cargan datos (importación, CFDI,
mantenimiento con fechas forzadas) solo en pruebas.

### D-090 — Una sola guía; la llave privada de los respaldos solo en memoria

Etapa 9, paso 4. `docs/INSTALACION_VPS.md` sustituye a `docs/DEPLOY_TEST_UBUNTU_24_04.md`, que queda como enlace:
una parte A en el orden de la instalación (preparación común, pruebas, producción, ADEL POS Cloud, comprobaciones,
respaldos, PWA) y una parte B de consulta (correo, descargar respaldos, actualizar, perfiles, si algo falla). La
sección 2 explica cada paso de pruebas; la 3 repite los comandos de producción y solo explica lo que cambia. Las
secciones que sirven para los dos entornos usan `E=test` o `E=prod` con `${E:?}`, para que un `E` olvidado detenga
el comando en lugar de usar una ruta incompleta. La guía parte de un VPS sin Konto: la instalación de pruebas de
la guía anterior se pospuso desde la etapa 5 y nunca se hizo.

La llave privada de `age` nunca se escribe en un disco: se genera en la Mac en un disco en memoria
(`hdiutil attach -nomount ram://8192` y `diskutil erasevolume HFS+`), se guarda en el gestor de contraseñas y se
expulsa el disco; para la prueba de restauración en el VPS se vuelve a poner en un disco en memoria y se sube con
`ssh … cat >` a `/run/user/<uid>` (tmpfs de la sesión), de donde se borra al terminar. Se genera con
`age-keygen -pq=false` porque Ubuntu 24.04 trae `age` 1.1.1, que no entiende las llaves post-cuánticas.

`konto-backup.sh restore-test` acepta `--no-owner`, que pasa `--no-owner --no-privileges` a `pg_restore`, para
probar en la Mac un respaldo del VPS: sus roles (`konto_owner_prod`, `konto_app_prod`) no existen en el clúster local.
Las políticas de seguridad por fila no nombran roles, así que se restauran igual; lo que se omite son los dueños y
los `GRANT`. `TestBackupAndRestore` lo comprueba. La restauración de emergencia (12.4) sigue sin `--no-owner`.

Para no cambiar nada de ADEL POS Cloud en el Nginx compartido: el enlace del sitio en `sites-enabled` se llama
`zz-<dominio>`, porque si ningún sitio declara `default_server` en el 443, Nginx usa el primero en orden alfabético
para las peticiones sin un dominio conocido; y las líneas `listen [::]` se borran si ADEL POS Cloud no escucha en
IPv6, porque Konto sería el único sitio de ese protocolo y quien entrara a ADEL POS Cloud por IPv6 recibiría su
certificado. La guía guarda en 1.3 lo que responde la IP del VPS (códigos y certificado) y lo compara en 2.7, 3.7 y
4. También revisa en 1.4 que `pg_hba.conf` deje entrar por contraseña desde `127.0.0.1`, sin cambiarlo.

La revisión independiente de la guía encontró además: «Volver atrás» de 12.4 podía borrar la única base si el
`RENAME` fallaba o la sesión SSH se perdía (ahora solo actúa si la base apartada existe; probado en el clúster
local en los tres casos); la vuelta a la versión anterior con la base ya migrada debía cambiar primero el binario y
después restaurar; la revisión de la llave pública rechazaba llaves clásicas válidas que empiezan con `age1p`; y
varios `journalctl -n` dejaban fuera las líneas del script. Se corrigieron todos.
