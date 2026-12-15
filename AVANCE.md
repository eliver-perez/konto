# Konto — Avance

Registro para el propietario: qué se hizo en cada etapa, fecha, versión y notas relevantes.
El registro corto para continuar una sesión está en `docs/REANUDAR.md`.

---

## Etapa 1 — Base del proyecto, autenticación y superadministrador

- Estado: terminada el 14 de diciembre de 2026. Falta solo lo que le toca al propietario (sección 4).
- Inicio: 14 de diciembre de 2026.
- Versión: 0.1.0.
- Prompt: `docs/etapas/ETAPA_01_base_y_acceso.md`. Decisiones de la etapa: D-001 a D-028 en `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **Binario único `konto`** (Go 1.27.3) con los subcomandos `api`, `migrate`, `worker`, `maintenance`,
  `admin` (`create-superadmin` y `reset-2fa`) y `version`. `scripts/build.sh` compila el frontend, lo incrusta
  y deja `bin/konto` (unos 15 MB). Sin `web/dist`, `go build` funciona igual y la API responde con una página
  503 de «frontend no compilado».
- **Configuración** (`internal/config`): variables `KONTO_*` y archivos `--env-file`; valida al arrancar y dice
  qué falta. Cada variable está documentada en `deploy/config.env.example` y `deploy/owner.env.example`.
- **Base de datos**: migración `0001_plataforma_y_acceso.sql` con diez tablas (`clients`, `users`,
  `user_recovery_codes`, `sessions`, `trusted_devices`, `known_devices`, `auth_tokens`, `login_attempts`,
  `email_outbox` y `audit_log`), todas con seguridad por fila. `konto migrate` lleva su tabla de control y solo
  va hacia adelante. `internal/db` fija `konto.client_id` y `konto.is_superadmin` con `SET LOCAL` en cada
  transacción.
- **Acceso** (`internal/auth`, `internal/seal`): contraseñas con Argon2id y lista de contraseñas comunes;
  sesiones con cookie y token CSRF; cinco intentos fallidos bloquean la cuenta 15 minutos (además hay un límite
  por dirección IP); verificación en dos pasos (TOTP) con código QR y diez códigos de recuperación; el secreto
  TOTP se guarda cifrado con AES-256-GCM; «recordar este dispositivo» por 90 días; invitaciones y
  restablecimiento de contraseña con enlaces de un solo uso; avisos por correo de dispositivo nuevo, bloqueo,
  cambio de contraseña y cambios en la verificación en dos pasos.
- **Correo** (`internal/notify`): cola `email_outbox` y envío por SMTP con TLS desde `konto worker`, con
  reintentos. En desarrollo los correos no salen: se escriben en `.local/mail/`.
- **API** (`internal/httpapi`): 34 rutas bajo `/api/v1` para acceso, Mi cuenta y panel. JSON estricto,
  verificación de origen y de token CSRF, y encabezados de seguridad (política de contenido sin scripts ni
  estilos en línea, `nosniff`, `X-Frame-Options`, HSTS fuera de desarrollo, entre otros).
- **Panel `/admin`** (`internal/platform`): clientes (alta con titular, edición, suspender, reactivar y límite
  de usuarios), usuarios (desactivar, reactivar, cerrar sesiones, restablecer la verificación en dos pasos,
  reenviar invitación y desbloquear) y bitácora de plataforma con filtros. Exige verificación en dos pasos
  activa.
- **Bitácora** (`internal/audit`): registra los eventos de acceso y de plataforma de la etapa.
- **Frontend** (`web/`, React 19 + Vite + TypeScript): entrar, verificación, recuperar y restablecer
  contraseña, aceptar invitación, activación obligatoria de la verificación en dos pasos para el
  superadministrador, Mi cuenta (perfil, contraseña, dos pasos, sesiones, dispositivos recordados y
  apariencia), el panel de administración y las secciones financieras con «Próximamente». Tema claro y oscuro
  con la paleta de marca, Nunito Sans local, navegación responsiva y componentes base (botón, campo, tabla,
  aviso, diálogo, formato de dinero y de fechas es-MX).
- **Scripts**: `dev-db.sh` (base local en un clúster propio, puerto 55720), `build.sh`, `dev.sh` (API, worker
  y Vite con recarga) y `e2e.sh` (prueba de punta a punta).
- **Pruebas**: 182 funciones de prueba en Go (unitarias y de integración, incluidas las de seguridad por fila
  y las de peticiones simultáneas), 171 pruebas de Vitest y una prueba de punta a punta con el binario
  compilado.
- **Revisión de seguridad independiente** de la autenticación al final de la etapa, con sus correcciones
  (sección 3).

Lo que quedó fuera y por qué:

- Espacios, roles por espacio y todo lo financiero: son de las etapas siguientes (así lo marca el prompt).
- PWA instalable (manifiesto y service worker): el prompt de la etapa 4 la incluye (D-023).
- Despliegue en el VPS: etapa 4. De `deploy/` solo existen los dos archivos de ejemplo.
- Envío de correo por un servicio real: el envío SMTP está escrito y probado contra un servidor de prueba
  local con TLS, pero no contra un proveedor real, porque eso requiere una cuenta externa.
- Pruebas automáticas dentro de un navegador: no se agregó esa dependencia (D-024). Las pantallas se revisaron
  una vez con Chrome sin ventana; el resultado está en la sección 3.

### 2. Cómo probarlo a mano

Desde la carpeta del repositorio, con la base local vacía (`scripts/dev-db.sh reset --yes` la deja así):

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate
bin/konto admin create-superadmin --email tu@correo.com --name "Tu nombre"
bin/konto api          # terminal 1: http://localhost:8720
bin/konto worker       # terminal 2: escribe los correos en .local/mail/
```

1. Abrir el enlace que imprimió `create-superadmin`, definir la contraseña (mínimo 10 caracteres) y activar la
   verificación en dos pasos con una aplicación de autenticación. Guardar los códigos de recuperación.
2. Entrar a «Panel» (menú lateral; en el celular, «Más» y «Panel de administración»), abrir «Clientes» y
   crear un cliente con su titular (usar otro correo).
3. Abrir el archivo `.txt` más reciente de `.local/mail/` (es la invitación), copiar el enlace en una ventana
   privada, definir la contraseña del titular y entrar: ve el inicio con las secciones en «Próximamente» y no
   tiene acceso a `/admin`.
4. Dispositivo recordado: en Mi cuenta del titular activar la verificación en dos pasos y cerrar sesión. Al
   volver a entrar, en la pantalla del código marcar «Recordar este dispositivo por 90 días». Cerrar sesión y
   entrar otra vez: ya no pide código. Cambiar la contraseña en Mi cuenta: la sesión se cierra y al entrar
   vuelve a pedir el código.
5. Bloqueo: escribir mal la contraseña cinco veces. La quinta responde que la cuenta quedó bloqueada 15
   minutos y aparece el correo de aviso en `.local/mail/`. El superadministrador puede desbloquearla desde
   «Usuarios».
6. Con el superadministrador, revisar «Bitácora»: aparecen todos los pasos anteriores.

Para trabajar en el frontend con recarga automática: `scripts/dev.sh` y abrir http://localhost:5173.
Al terminar, `scripts/dev-db.sh stop` detiene la base local.

### 3. Resultado de las comprobaciones

Todas se corrieron sobre el estado final del código, el 14 de diciembre de 2026.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 go test -count=1 ./...` | Los 11 paquetes con pruebas pasan, incluidas las de integración y las de seguridad por fila. Se corrió cuatro veces seguidas sin fallas. |
| `go test -race` en `auth`, `httpapi`, `platform`, `notify` y `cli` | Pasa, sin carreras de datos. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 13 archivos, 171 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript de 327 kB (100 kB comprimido) y CSS de 19 kB. |
| `scripts/build.sh` | Deja `bin/konto`, un solo binario con la API y el frontend. |
| `scripts/e2e.sh` | Pasa: 17 pasos con el binario compilado contra una base temporal vacía. |
| `npm audit` | Cero vulnerabilidades conocidas en las dependencias del frontend. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

- Binario único que sirve la API y el frontend: `scripts/build.sh` y los primeros pasos de `scripts/e2e.sh`.
- Flujo desde cero (migrar, superadministrador, enlace, contraseña, dos pasos, panel, cliente con titular,
  invitación desde el correo, contraseña del titular y su vista): `scripts/e2e.sh` por HTTP y el recorrido
  en Chrome por las pantallas.
- Dispositivo recordado 90 días y código de nuevo al cambiar la contraseña: `scripts/e2e.sh` y
  `TestRememberedDevice` en `internal/auth`, que adelanta el reloj hasta el día 90.
- Cinco intentos fallidos bloquean 15 minutos y llega el correo: `scripts/e2e.sh` y
  `TestWrongPasswordLocksAccount`.
- El superadministrador sin verificación en dos pasos no entra a `/admin`: `scripts/e2e.sh` (responde 403
  `two_factor_setup_required`) y la pantalla de activación obligatoria.
- Pruebas de seguridad por fila: `internal/db/rls_test.go`.

Revisión de las pantallas en Chrome sin ventana (escritorio de 1280 × 900 y celular de 390 × 844, modo claro
y oscuro, como superadministrador y como titular): recorrido completo sin errores de consola, sin avisos de la
política de contenido, sin peticiones a otros sitios y con la fuente servida desde el propio binario. De esa
revisión salieron tres correcciones, ya con prueba: después de cerrar sesión, quien entra empieza en el inicio
y no en la pantalla anterior; al cambiar de pantalla la página regresa arriba; las tablas vacías muestran solo
su mensaje (D-022).

**Revisión de seguridad independiente.** Un agente aparte, sin el contexto de la construcción, leyó
`internal/auth`, `internal/httpapi`, `internal/seal`, la parte de usuarios y de consola de `internal/platform`
y la migración. No encontró forma de saltarse la contraseña ni la verificación en dos pasos, tokens
predecibles o guardados en claro, ni acceso entre clientes. Reportó 2 hallazgos de gravedad media y 10 baja:

| Hallazgo | Qué se hizo |
| --- | --- |
| H-1 (media). Dentro de una sesión, el bloqueo por cinco fallos se rebasaba mandando muchas confirmaciones de contraseña a la vez. | Corregido (D-025). |
| H-2 (media). El límite por dirección IP y el de correos de restablecimiento se rebasaban con ráfagas. | Corregido (D-025). |
| H-3. En IPv6 el límite por dirección se evitaba cambiando de dirección. | Corregido: se cuenta por red /64 (D-025). Queda una nota para Nginx en la etapa 4 (D-027). |
| H-4. Activar los dos pasos no cerraba las demás sesiones. | Corregido (D-026). |
| H-5. Cambiar de app autenticadora solo pedía la contraseña. | Corregido: pide además un código (D-026). |
| H-6. Restablecer la contraseña quitaba un bloqueo causado por códigos equivocados. | Corregido: con dos pasos, el bloqueo se conserva (D-026). |
| H-7. Un extraño que fallara la contraseña podía sacar al usuario de su sesión en Mi cuenta. | Corregido (D-026). |
| H-8. Enumeración residual de correos (el bloqueo simulado no es idéntico al real). | Aceptado y documentado (D-027). |
| H-9. Un correo que ya no iba a salir conservaba su enlace de acceso. | Corregido (D-026). Cifrar la cola queda como endurecimiento posible (D-027). |
| H-10. Enlaces de restablecimiento y dispositivos recordados que sobrevivían a un cambio de contraseña, a «Cerrar sesiones» o a la suspensión del cliente. | Corregido (D-026). |
| H-11. La fila de verificaciones de contraseña no tenía tope. | Corregido: fila acotada y respuesta 503 (D-025). |
| H-12. El arranque no detectaba un rol que heredara del dueño de las tablas; faltaba comprobar que todas las tablas tienen seguridad por fila. | Corregido (D-026). |

Los dos hallazgos medios se reprodujeron primero con pruebas que fallaban: de 50 inicios de sesión simultáneos
desde una dirección pasaban los 50 (ahora pasan 20), y de 20 confirmaciones equivocadas simultáneas se probaban
las 20, con 4 bloqueos y 4 correos (ahora se cuentan 5, con un bloqueo y un correo). Cada corrección tiene su
prueba; las principales están en `internal/auth/concurrency_integration_test.go` y
`internal/auth/hardening_integration_test.go`. El agente no revisó las pruebas, los scripts ni la mayoría de
las pantallas, y no existen todavía los archivos de Nginx y systemd (etapa 4).

Al repetir varias veces todas las comprobaciones salieron dos defectos más, ya corregidos con prueba (D-028):
`konto worker` podía mandar un correo dos veces si se le detenía justo después de enviarlo, y las bases
temporales de las pruebas a veces no se borraban.

Base local: la migración 0001 cambió durante la revisión (un permiso más para el rol de la aplicación sobre
`login_attempts`). A `konto_dev`, que estaba vacía, se le aplicó ese mismo permiso y se comprobó que su esquema
es idéntico al de una base recién migrada. No hace falta volver a crearla.

### 4. Pasos para el propietario

Es el primer commit del repositorio, así que entran también tus archivos (`CLAUDE.md`,
`docs/ESPECIFICACION.md`, `docs/etapas/` y `docs/marca/`), que no se modificaron.

```
git status
git add --dry-run .     # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add .
git commit              # con el mensaje de abajo
git tag -a v0.1.0 -m "Konto 0.1.0: base del proyecto, acceso con 2FA y panel de clientes"
git push origin main
git push origin v0.1.0
```

Archivos que conviene revisar antes del commit:

- `migrations/0001_plataforma_y_acceso.sql`: modelo de datos y políticas de seguridad por fila. Mientras no
  se aplique en el VPS se puede corregir; después, los cambios van en migraciones nuevas.
- `docs/DECISIONS.md`: en especial D-005 a D-007 (alcance de plataforma y modelo), D-013 a D-016 (bloqueos,
  sesiones, reglas del panel y API), D-018 (colores) y D-025 a D-027 (lo que cambió con la revisión de
  seguridad y los riesgos que se aceptaron).
- `deploy/config.env.example` y `deploy/owner.env.example`: las variables que pedirá el VPS.
- `.gitignore` y `README.md`.

Mensaje de commit sugerido:

```
Etapa 1: base del proyecto, acceso con 2FA y panel de clientes

- Binario único konto (api, migrate, worker, maintenance, admin) con
  el frontend incrustado.
- Migración 0001: clientes, usuarios, sesiones, dispositivos, enlaces,
  cola de correo y bitácora, con seguridad por fila.
- Acceso: Argon2id, sesiones con cookie y CSRF, bloqueo por intentos,
  2FA TOTP con códigos de recuperación, dispositivo recordado 90 días,
  invitaciones y restablecimiento de contraseña.
- Correo: cola email_outbox y envío SMTP desde konto worker; en
  desarrollo se escribe en .local/mail/.
- Panel /admin: clientes, usuarios y bitácora de plataforma; exige 2FA
  activo.
- Frontend React: tema claro y oscuro, Nunito Sans local, navegación
  responsiva y componentes base.
- Encabezados de seguridad, scripts de desarrollo y prueba de punta a
  punta (scripts/e2e.sh).
- Revisión de seguridad independiente incorporada: límites de acceso
  a prueba de peticiones simultáneas y reglas de sesión más estrictas
  (D-025 a D-028).
```

Etiqueta sugerida: `v0.1.0`.

### 5. Pendientes y dudas

Reglas que cambiaron con la revisión de seguridad y conviene que conozcas (D-026). Si alguna no te parece, se
ajusta en la etapa 2:

- Activar la verificación en dos pasos cierra las demás sesiones abiertas de esa cuenta.
- Restablecer la contraseña por correo ya no quita el bloqueo de 15 minutos si la cuenta tiene dos pasos (sin
  dos pasos sí lo quita, como antes).
- Si alguien bloquea tu cuenta fallando la contraseña desde fuera, sigues dentro de tu sesión, pero no puedes
  cambiar la contraseña ni los dos pasos hasta que pase el bloqueo.
- Los riesgos que se dejaron como están, con su motivo, están en D-027.

Pendientes:

- Etapa 2: la seguridad por fila aísla por cliente, no por usuario; cuando haya rutas con alcance de cliente,
  la autorización por usuario tiene que ir en la aplicación (D-027). También faltan la ruta para exigir dos
  pasos a un cliente (`clients.require_2fa`) y la guardia de las rutas de la aplicación.
- Etapa 4: Nginx debe escribir `X-Forwarded-For` él mismo; si no, cualquiera podría falsificar su dirección y
  evitar el límite por IP (D-027 y la nota en `deploy/config.env.example`).
- Pantalla para cambiar de app autenticadora sin desactivar los dos pasos: la API ya lo permite (pide un
  código); hoy en la pantalla se desactivan y se vuelven a activar.
- Colores (D-018): para cumplir el contraste AA se definió el rojo de alertas (`#C62828` en claro y `#FF8A80`
  en oscuro), el texto «positivo» en modo claro usa `#067A55` en lugar del verde de marca, y en modo oscuro
  el color principal es el verde de marca. Si prefieres otros tonos, se cambian en
  `web/src/styles/theme.css`.
- Correo real: falta probar el envío con el proveedor SMTP definitivo (variables `KONTO_SMTP_*`). Se hará en
  la etapa 4, al desplegar, o antes si ya tienes la cuenta.
- `konto maintenance` (limpieza diaria) habrá que programarlo en el VPS en la etapa 4.
- TypeScript se queda en la serie 6.0 porque `typescript-eslint` 8 todavía no admite la 7 (D-019). Se
  actualiza cuando salga la versión compatible.
- Si un superadministrador pierde el teléfono y sus códigos de recuperación, se recupera desde la consola:
  `konto admin reset-2fa --email CORREO`.

Siguiente etapa: `docs/etapas/ETAPA_02_espacios_y_roles.md`.

---

## Etapa 2 — Espacios, roles, usuarios del cliente, personas y bitácora

- Estado: terminada el 15 de diciembre de 2026. Falta solo lo que le toca al propietario (sección 4).
- Inicio: 14 de diciembre de 2026.
- Versión: 0.2.0.
- Prompt: `docs/etapas/ETAPA_02_espacios_y_roles_v2.md`. Decisiones de la etapa: D-029 a D-035 en
  `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **Protección entre usuarios del mismo cliente, también en la base** (migración `0002`, D-029). Cada petición
  corre con el alcance de su usuario (`konto.user_id`): de las credenciales (contraseña, secretos de dos pasos,
  sesiones, códigos de recuperación, dispositivos y enlaces) cada quien ve y cambia solo las suyas, y de los
  demás usuarios de su cliente ve nombre, correo y estado. Lo que hace el titular con su cliente pasa por
  funciones de la base que comprueban que lo es.
- **Cola de correo cifrada** (migración `0003`, D-030): el asunto y los cuerpos se guardan cifrados con la
  llave maestra y se borran al enviarse. `konto worker` los descifra justo antes de enviar.
- **Espacios, miembros y personas** (migración `0004`, D-031): tablas `spaces`, `space_members` y `people`,
  con seguridad por fila por espacio. El rol efectivo lo da una sola función de la base, `konto_space_role`.
- **Servicio de autorización por espacio** (`internal/spaces`): una sola función, `InSpace`, con la tabla de
  permisos de la sección 6.2 y pruebas de la tabla completa (cada acción con cada rol).
- **Una tabla de rutas y una guardia** (`internal/httpapi/routes.go`, D-032): la revisión de dos pasos está en
  un solo lugar y una ruta nueva queda protegida sin declararlo. Una prueba recorre todas las rutas. La API
  pasó de 34 a 58 rutas.
- **Configuración del cliente** (titular): crear, renombrar, archivar y restaurar espacios; invitar usuarios
  hasta el límite, reenviar la invitación, revocar y restaurar el acceso; exigir la verificación en dos pasos.
- **Configuración del espacio** (Titular del espacio): miembros y roles, personas (con o sin usuario ligado y
  con color) y zona horaria. Al agregar a un miembro se crea su persona.
- **Selector de espacio** en la barra lateral y en la barra superior del teléfono; recuerda el último usado.
- **Bitácora del espacio**: quién hizo cada cambio, con el antes y el después, y filtros por fecha, usuario,
  tipo y acción. Las fechas van en la zona horaria del espacio.
- **Cambiar de app autenticadora** desde Mi cuenta, sin desactivar los dos pasos (D-026).
- **Pruebas**: 269 funciones de prueba en Go, 241 pruebas de Vitest y dos pruebas de punta a punta con el
  binario compilado (la nueva recorre los criterios de aceptación de esta etapa).
- **Revisión independiente** de la autorización, la protección entre usuarios y la revisión de dos pasos, al
  final de la etapa. Encontró un caso real (el titular podía restaurar a quien había desactivado el
  superadministrador) y varios endurecimientos; todo quedó corregido o aceptado con su motivo (sección 3, D-035).

Lo que quedó fuera y por qué:

- Cuentas, movimientos y todo lo financiero: es de la etapa 3 (así lo marca el prompt).
- Vista de la cola de correo en el panel: la cola ya se puede mostrar sin descifrar nada, pero la pantalla
  «Estado del sistema» no es de esta etapa (D-030). Es una duda para ti (sección 5).
- Moneda base y umbral de gasto hormiga del espacio: quedan con su valor por omisión y sin pantalla; son de
  las etapas de movimientos y de análisis (D-031).
- Pruebas automáticas dentro de un navegador: siguen fuera (D-034). Las pantallas nuevas se revisaron con
  Chrome sin ventana; el resultado está en la sección 3.

### 2. Cómo probarlo a mano

Tu base local `konto_dev` tiene solo la migración 0001. No se le aplicó nada de esta etapa, para que revises
las migraciones antes. Su cola de correo no tiene pendientes, así que se puede migrar sin perder nada.

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate      # aplica 0002, 0003 y 0004
bin/konto api          # terminal 1: http://localhost:8720
bin/konto worker       # terminal 2: escribe los correos en .local/mail/
```

1. Entra como el titular del cliente que creaste en la etapa 1. El inicio dice que todavía no hay espacios.
   Abre «Configuración del cliente» y crea dos espacios, por ejemplo «Casa» y «Negocio».
2. En la misma pantalla invita a dos usuarios. Intenta invitar a un tercero: se rechaza y el mensaje dice el
   límite y qué hacer.
3. Abre las dos invitaciones de `.local/mail/` en ventanas privadas distintas y define sus contraseñas. Cada
   uno ve que todavía no tiene acceso a ningún espacio.
4. Como titular, abre «Configuración del espacio» con «Casa» en el selector y agrega al primer usuario como
   Editor. Cambia el selector a «Negocio» y agrégalo como Lector; agrega ahí también al segundo usuario.
5. En las ventanas de los usuarios: el primero ve los dos espacios en el selector y el segundo solo «Negocio».
   Ninguno ve «Configuración del espacio», «Bitácora» ni «Configuración del cliente», y esas direcciones
   (`/espacio`, `/bitacora`, `/cliente`) les responden «Página no encontrada».
6. En «Personas» agrega a alguien sin usuario (un hijo, un empleado), cámbiale el color y archívalo.
7. Abre «Bitácora»: aparece cada cambio con quién lo hizo y el antes y el después. Prueba los filtros.
8. Revoca el acceso del segundo usuario: en su ventana, el siguiente clic lo regresa a la pantalla de entrada
   y ya no puede entrar. Restáuralo: vuelve a entrar y conserva su rol.
9. En «Configuración del cliente» pulsa «Exigirla a todos». Si tú no tienes la verificación en dos pasos, la
   pantalla te avisa que también te obliga a ti. Los usuarios sin dos pasos ven la pantalla de activación en
   cuanto tocan algo, y no llegan a ningún espacio hasta activarla.
10. En Mi cuenta, con los dos pasos activos, usa «Cambiar de app autenticadora»: pide contraseña y un código,
    muestra el QR nuevo y, al confirmarlo, entrega códigos de recuperación nuevos sin cerrar tu sesión.
11. Cola de correo: detén `konto worker`, invita o reenvía una invitación y mira la fila con
    `scripts/dev-db.sh psql` y `SELECT kind, status, subject_enc FROM email_outbox ORDER BY created_at DESC LIMIT 3;`.
    El asunto pendiente es ilegible; al arrancar el worker el correo sale y la columna queda vacía.

### 3. Resultado de las comprobaciones

Todas se corrieron sobre el estado final del código, el 15 de diciembre de 2026, después de incorporar la
revisión independiente.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 go test -count=1 ./...` | Los 12 paquetes con pruebas pasan, incluidas las de integración y las de seguridad por fila. |
| `go test -race` en `spaces`, `httpapi`, `platform`, `notify`, `auth`, `audit` y `db` | Pasa, sin carreras de datos. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 16 archivos, 241 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript de 364 kB (109 kB comprimido) y CSS de 21 kB. |
| `scripts/e2e.sh` | Pasan las dos pruebas con el binario 0.2.0: la de la etapa 1 (17 pasos) y la de la etapa 2 (22 pasos). Antes de la revisión independiente se corrió cuatro veces seguidas sin fallas; después, otra vez completa. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

- El titular crea dos espacios, invita a dos usuarios, el tercero se rechaza con un mensaje claro, da a uno
  Editor en «Casa» y Lector en el otro, y cada usuario ve solo sus espacios: `TestSpacesAcceptance` por HTTP;
  además `TestOwnerInvitesUsersUpToTheLimit` (`internal/platform`), `TestMineListsOnlySpacesWithRole`
  (`internal/spaces`) y `TestSpacesAreVisibleOnlyWithRole` (`internal/db`, contra las políticas).
- Revocar a un usuario cierra sus sesiones al instante: `TestSpacesAcceptance`,
  `TestOwnerRevokesAndRestoresAccess` y `TestRevokedUserLosesTheSpaces`.
- Con `require_2fa`, un usuario sin dos pasos no llega a ninguna ruta de espacio: `TestSpacesAcceptance`;
  `TestRoutesRequireTwoFactorSetup`, que recorre todas las rutas registradas; `TestGuardProtectsARouteThatChecksNothing`
  (una ruta nueva que no revisa nada queda protegida) y `TestTwoFactorRequirementClosesTheSpaces`.
- Nadie lee ni cambia las credenciales de otro, ni por la API ni con una consulta directa:
  `TestUserScopeCannotReadOtherUsersCredentials` y `TestUserScopeCannotModifyOtherUsersCredentials`
  (`internal/db`, con sentencias escritas a mano, JOIN y subconsultas), `TestAccountRunsInUserScope` y, sobre
  la instalación real, las consultas directas de `TestSpacesAcceptance`.
- Cambiar de app autenticadora sin perder el acceso: `TestSpacesAcceptance` (la app anterior vale hasta
  confirmar la nueva; después solo vale la nueva) y las pruebas de la pantalla en `account.test.tsx`.
- En `email_outbox` no hay asuntos ni cuerpos legibles: `TestQueueStoresNothingReadable`,
  `TestSealedMessageIsBoundToItsRow`, `TestOutboxMigrationLeavesNoReadableMail` (la migración sobre una cola de
  la etapa 1) y `TestSpacesAcceptance`, que mira la fila pendiente con el worker detenido.
- La bitácora muestra quién hizo cada cambio, con antes y después: `TestSpaceAuditShowsWhoDidWhat`,
  `TestSpaceAuditFilters`, `TestSpaceAuditIsForTheOwnerOfTheSpace` y `TestSpacesAcceptance`.
- Las pruebas de la tabla de permisos pasan: `TestPermissionTable`, `TestPermissionTableIsComplete` e
  `TestInSpaceFollowsThePermissionTable` (cada acción de la sección 6.2 con cada rol).

Pruebas de mutación: para confirmar que las pruebas detectan fallas reales, se rompió el código a propósito
en diez puntos, uno a la vez, y en los diez falló alguna prueba. En el servidor: quitar la revisión de dos
pasos de la guardia, ignorar la tabla de permisos en `InSpace`, quitar de `konto_space_role` la condición de
los dos pasos y dejar por cliente (no por usuario) la política de lectura de `users`. En el frontend: no
revisar el rol en las pantallas del Titular ni en la configuración del cliente, no reaccionar a los avisos del
servidor (espacio archivado y dos pasos obligatorios), filtrar la bitácora con los días del navegador y
ofrecer siempre el rol Titular. Las del servidor se hicieron sobre una copia del repositorio; las del
frontend se restauraron y se comprobó con `diff` que el código quedó igual.

Revisión de las pantallas en Chrome sin ventana, contra una instalación temporal con datos de ejemplo
(escritorio de 1280 × 900 y celular de 390 × 844, tema claro y oscuro, como titular y como Editor): inicio,
configuración del cliente y del espacio, personas, bitácora, Mi cuenta y sus diálogos. Se recorrieron además
cuatro flujos completos desde la interfaz: cambiar un rol, crear una persona con color, filtrar la bitácora y
exigir los dos pasos (el otro usuario pasa a la pantalla de activación). Sin errores de consola ni avisos de
la política de contenido. De esa revisión salió una corrección: la bitácora mostraba la zona horaria con su
nombre técnico (`America/Cancun`) y ahora la muestra como en los formularios («Cancún (sureste)»).

Revisión independiente (paso 13 del prompt). Dos agentes de solo lectura revisaron por separado la base
(seguridad por fila y funciones) y la API (guardia, servicios y rutas). No ejecutaron nada: razonaron sobre el
código, y cada hallazgo se comprobó aquí antes de tocar nada. Lo que encontraron y lo que se hizo (detalle en
D-035):

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| El titular podía «restaurar» a un usuario que había desactivado el superadministrador. | Media-baja; alcanzable por la API. | Corregido: la base distingue quién lo desactivó (`users.revoked_by_owner`) y el titular solo restaura lo que él revocó. Pruebas en `internal/db`, `internal/platform` y en `TestSpacesAcceptance`. |
| Reactivar en el panel no contaba el límite de usuarios adicionales. | Baja. | Corregido: cuenta igual que restaurar. `TestEnableUserRespectsTheClientLimit`. |
| Dos disparadores de guarda corrían con el `search_path` de la sesión: con un tipo temporal se podía engañar a `row_security_active`. | Baja; requiere SQL escrito a mano. | Corregido: toda función fija su `search_path`. `TestFunctionsFixTheirSearchPath`. |
| La bitácora aceptaba identificador y fecha escritos por la aplicación. | Baja. | Corregido: permiso por columna; los pone la base. `TestSpaceAuditRules`. |
| La función de invitación del titular no excluía a los superadministradores; revocar aceptaba una hora nula. | Sin uso posible hoy. | Corregido en las funciones de la base, con prueba. |
| Un manejador del panel se podía declarar como ruta de la aplicación y quedaba abierto a cualquier usuario con sesión. | Sin uso posible hoy. | Corregido: tipo propio de manejador y `checkRoutes` exige `/api/v1/admin/`. |
| Un cursor de bitácora con identificador falso respondía 500. | Menor. | Corregido: responde `invalid_cursor`. |
| Con SQL escrito a mano y el rol de la aplicación se podían anotar intentos de acceso ajenos, marcarse los dos pasos y usar las funciones del titular sin ellos. | Fuera del modelo de D-029. | Aceptado: quien tiene ese acceso ya puede tomar el alcance de plataforma. D-032 se precisó para no afirmar de más. |
| Invitar y revocar en ciclo aparta correos y manda correos sin tope. | Baja. | Aceptado por ahora; queda como duda (sección 5). |

Lo que ambos revisores dieron por correcto: credenciales ajenas inalcanzables (fila de usuario y las cinco
tablas de acceso), vistas sin columnas de acceso y con `security_barrier`, funciones `SECURITY DEFINER`
cerradas, el límite de usuarios con el cliente bloqueado, espacios, miembros y personas con permisos por
columna, el rol Titular reservado al titular del cliente, el mismo 404 para lo inexistente, lo ajeno y lo
archivado, toda operación de espacio por `InSpace`, y el cambio de app autenticadora.

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.2.0 -m "Konto 0.2.0: espacios, roles, personas y bitácora"
git push origin main
git push origin v0.2.0
```

`git add -A .` registra también dos archivos que ya no existen: `docs/etapas/ETAPA_02_espacios_y_roles.md` (lo
sustituiste tú por la versión 2 del prompt; aquí no se tocó) y `web/src/pages/admin/AuditChanges.tsx` (se movió
a `web/src/components/` porque ahora lo usan las dos bitácoras).

El repositorio es público. Se comprobó con `git add --dry-run -A .` que no entra nada de `.local/`, `bin/`,
`web/dist/` ni `web/node_modules/`, y se buscaron correos, llaves y rutas del equipo en los 145 archivos
cambiados: solo hay datos sintéticos (`@ejemplo.test`, `@*.example` y contraseñas inventadas de las pruebas).
No hay estados de cuenta, CFDI ni datos financieros.

Archivos que conviene revisar antes del commit:

- `migrations/0002_alcance_de_usuario.sql`, `0003_cola_de_correo_cifrada.sql` y `0004_espacios_y_personas.sql`.
  Mientras no se publique la etiqueta se pueden corregir; después, los cambios van en migraciones nuevas.
- `docs/DECISIONS.md`, de D-029 a D-035. En especial D-029 (qué puede el titular sobre sus usuarios), D-031
  (quién da el rol Titular y qué pasa con un espacio archivado), D-032 (exigir dos pasos también te obliga a
  ti) y D-035 (lo que cambió con la revisión independiente y los riesgos que se aceptan).
- `internal/spaces/roles.go`: la tabla de permisos de la sección 6.2, tal como quedó escrita.
- `internal/httpapi/routes.go`: la tabla de rutas y lo que exige cada tipo de acceso.
- `deploy/config.env.example`: la nota de `KONTO_DATA_KEY`.

Mensaje de commit sugerido:

```
Etapa 2: espacios, roles, personas y bitácora

- Migración 0002: alcance de usuario; cada quien ve y cambia solo sus
  credenciales, también con una consulta directa a la base.
- Migración 0003: la cola de correo guarda cifrados el asunto y los
  cuerpos, y los borra al enviar.
- Migración 0004: espacios, miembros y personas con seguridad por fila
  por espacio; el rol efectivo sale de una sola función.
- Autorización por espacio en una función (spaces.InSpace) con la
  tabla de permisos de la sección 6.2.
- Tabla única de rutas y una sola guardia: los dos pasos obligatorios
  se revisan en un solo lugar.
- Configuración del cliente: espacios, invitaciones con límite,
  revocar y restaurar acceso, exigir la verificación en dos pasos.
- Configuración del espacio: miembros y roles, personas con color y
  zona horaria. Selector de espacio y bitácora con filtros.
- Mi cuenta: cambiar de app autenticadora sin desactivar los dos pasos.
- Revisión independiente: el titular solo restaura a quien él revocó,
  el panel respeta el límite al reactivar y toda función de la base
  fija su search_path.
- Prueba de punta a punta de la etapa y versión 0.2.0.
```

Etiqueta sugerida: `v0.2.0`.

### 5. Pendientes y dudas

Dudas para ti (ninguna bloquea el commit; si alguna no te parece, se ajusta al empezar la etapa 3):

- **Vista de la cola de correo en el panel.** El prompt dice «el panel muestra el estado de la cola sin
  descifrar cuerpos». Se dejó la cola lista para eso (destinatario, tipo, estado, intentos y error quedan en
  claro), pero no se construyó la pantalla, porque «Estado del sistema» no es de esta etapa (D-030). ¿La quieres
  antes, como pantalla sola en `/admin`?
- **Exigir dos pasos también obliga al titular**, sin periodo de gracia (D-032). Si lo activa sin tenerlos, su
  siguiente clic lo lleva a activarlos. La pantalla se lo advierte antes de confirmar.
- **Solo el titular del cliente da o quita el rol Titular** de un espacio; un Titular de espacio administra a
  Editores y Lectores (D-031). Es la lectura estrecha de la sección 6.2.
- **Un espacio archivado desaparece para sus miembros** y solo el titular del cliente lo ve y lo restaura
  (D-031). No se borra nada.
- **El botón «Invitar usuario» sigue activo al llegar al límite**: el rechazo y su explicación los da el
  servidor en el mismo diálogo (D-033). Si prefieres el botón apagado, es un cambio pequeño.
- **A quien desactivas desde el panel, su titular no lo puede restaurar** (D-035). El titular ve «Desactivado
  por Konto» sin acciones. Si desactivas a alguien a quien su titular ya le había revocado el acceso, la
  decisión pasa a ti. Reactivar desde el panel ahora respeta el límite del cliente.
- **Invitaciones sin tope** (D-035): un titular puede invitar y revocar en ciclo; cada vuelta manda un correo
  y deja apartada la dirección, porque una invitación nunca aceptada no libera el correo. ¿Quieres un tope
  diario de invitaciones y que las nunca aceptadas se puedan borrar? Sería de una etapa posterior.

Pendientes:

- **Aplicar las migraciones a tu base local**: `bin/konto migrate` (sección 2). No se hizo aquí.
- **Para el VPS (etapa 4)**: `konto worker` y `konto admin reset-2fa` ahora necesitan `KONTO_DATA_KEY`, igual
  que la API. Al migrar una base con correos pendientes, esos correos quedan como fallidos (la migración no
  tiene la llave para cifrarlos): conviene migrar con la cola vacía, y quien esperaba un correo pide otro.
- **Tablas en el teléfono**: las tablas de configuración se desplazan hacia los lados y las acciones quedan al
  final del renglón, igual que las del panel desde la etapa 1. Funciona, pero no es cómodo; convertirlas en
  tarjetas en pantallas angostas tocaría el componente de tabla que usan todas las pantallas.
- **Etapa 3**: las políticas de las tablas de un espacio preguntan el rol por fila (`konto_space_role`). Con
  las tablas de esta etapa no pesa; con movimientos hay que medirlo (nota al final de D-031).
- **Etapa 3**: las rutas de cuentas y movimientos solo tienen que declararse en la tabla de rutas y entrar por
  `spaces.InSpace` con su acción de la tabla 6.2; la revisión de dos pasos y el rol ya vienen dados.
- Siguen abiertos de la etapa 1: Nginx y `X-Forwarded-For`, el correo con el proveedor real, programar
  `konto maintenance` y TypeScript 7 (sección 5 de la etapa 1).

Siguiente etapa: `docs/etapas/ETAPA_03_cuentas_y_movimientos.md`.
