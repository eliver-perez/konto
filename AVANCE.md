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

---

## Etapa 3 — Cuentas, tarjetas, movimientos e ingresos

- Estado: terminada el 15 de diciembre de 2026. Falta solo lo que le toca al propietario (sección 4).
- Inicio: 15 de diciembre de 2026.
- Versión: 0.3.0.
- Prompt: `docs/etapas/ETAPA_03_cuentas_y_movimientos_v2.md`. Decisiones de la etapa: D-036 a D-044 en
  `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **Ajustes del titular** (parte A, migración `0005`, D-036):
  - Solo puede exigir la verificación en dos pasos si él ya la tiene activa.
  - La configuración del cliente dice «N de M usuarios» y apaga «Invitar usuario» al llegar al límite.
  - Una invitación pendiente se puede cancelar: libera el lugar y el correo.
  - Hay un tope de 10 envíos de invitación al día por cliente; el 11.º responde con la hora en que se libera.
- **Base de datos de finanzas** (migración `0006`, D-037): monedas, bancos, cuentas, plásticos, categorías,
  fuentes de ingreso, transferencias, movimientos, reglas, tipos de cambio y verificaciones de saldo, todas con
  seguridad por fila por espacio. Las políticas calculan una sola vez por consulta los espacios donde el
  usuario tiene rol. Cada espacio nuevo, y los que ya existían, arranca con las categorías de la sección 7.10 y
  la cuenta Efectivo.
- **Catálogo de bancos y monedas** en el panel (`/admin/catalogo`). La aplicación lo lee y los formularios
  ofrecen solo lo activo (D-038).
- **Cuentas y tarjetas** (`/cuentas`, `/tarjetas`, `/cuentas/:id`): débito, efectivo y tarjeta de crédito, con
  saldo inicial y saldo a hoy. Las tarjetas tienen límite, corte y regla de pago, y plásticos titular y
  adicionales ligados a una persona. La verificación de saldo muestra la diferencia y, si se pide, crea el
  ajuste «Sin registrar» (D-043).
- **Movimientos** (`/movimientos` y su detalle, D-039):
  - Captura completa y edición con todos los datos, borrado lógico con restaurar, y la historia de cada
    movimiento.
  - Filtros en la dirección y búsqueda por comercio, nota o importe.
  - Compras en otra moneda, con los dos importes y el tipo de cambio que resulta.
  - El Editor solo cambia lo que él capturó.
  - El comercio se reconoce con `merchant_key` (sección 12.1, `internal/merchant`).
- **Transferencias, pagos de tarjeta y retiros de efectivo**: una captura crea dos patas, que se editan, se
  borran y se restauran juntas. La clase sale de las cuentas (D-040). No cuentan como gasto.
- **Reglas de categorización** (`/espacio/reglas`): contiene, empieza con o es igual; se prueban antes de
  guardarlas y se ordenan. Al corregir la categoría de un movimiento, Konto ofrece «¿Aplicar a futuros?»
  (D-041). Las palabras de intereses y comisiones se reconocen siempre.
- **Ingresos** (`/ingresos`): fuentes con frecuencia, importe y día esperado, y la comparación del mes entre lo
  esperado y lo recibido (D-042).
- **Tipos de cambio** por espacio (`/espacio/tipos-de-cambio`). Para sumar en la moneda base se usa el del día
  o, si falta, el anterior más cercano.
- **Tablero provisional** en el inicio:
  - Ingresos, gastos menos devoluciones, diferencia y «Sin registrar».
  - Gasto por categoría como barras de un solo tono, con el importe y el porcentaje escritos.
  - Un selector de mes.
- **Captura rápida** (`/capturar`), pensada para una mano:
  - El gasto pide el importe, una de las 8 categorías más usadas como botón y la cuenta.
  - El ingreso pide el importe, la fuente, la cuenta y la fecha.
  - En el celular el botón de guardar queda al alcance del pulgar.
- **Listas en el celular** (D-044): un solo componente, `DataList`, muestra tabla en escritorio y tarjetas bajo
  640 px. Lo usan las pantallas nuevas, las de la etapa 2 y las del panel. En el celular, los filtros de
  movimientos se abren en un panel aparte, con el resumen de los filtros activos sobre la lista. Se retiró la
  pantalla «Próximamente».
- **API**: pasó de 58 a 112 rutas, todas en la tabla de rutas y con la guardia de la etapa 2. Cada operación de
  finanzas entra por `spaces.InSpace` con su acción de la tabla 6.2.
- **Pruebas**:
  - 306 funciones de prueba en Go y 309 pruebas de Vitest (23 archivos).
  - Una tercera prueba de punta a punta, `TestLedgerAcceptance`, recorre los ajustes de la parte A y los
    criterios de aceptación.

Lo que quedó fuera y por qué (así lo marca el prompt):

- Periodos de tarjeta, MSI, importación de estados de cuenta en PDF, CFDI, recurrentes y topes: son de las
  etapas siguientes. El abono a tarjeta sin cuenta de origen (sección 9.2) llega con los periodos.
- Vista de la cola de correo y estado del sistema en el panel: el prompt los deja para la etapa 4.
- El ícono de una categoría no se edita: no hay juego de íconos todavía. La edición conserva el que tenga
  (D-044).

### 2. Cómo probarlo a mano

Tu base local `konto_dev` sigue con la migración 0001. Antes de probar, revisa las migraciones y aplícalas:

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate      # aplica 0002 a 0006
bin/konto api          # terminal 1: http://localhost:8720
bin/konto worker       # terminal 2: escribe los correos en .local/mail/
```

1. **Exigir dos pasos.** Entra como titular sin la verificación en dos pasos. En «Configuración del cliente»,
   «Exigirla a todos» se rechaza con el camino para activarla. Actívala en Mi cuenta y vuelve: ahora sí se
   puede exigir.
2. **Límite de usuarios.** Invita usuarios hasta el límite. La pantalla dice «2 de 2 usuarios» y el botón de
   invitar queda apagado. Cancela una invitación pendiente: el botón se vuelve a activar y puedes invitar otra
   vez el mismo correo. La invitación número 11 del día se rechaza con la hora en que se libera.
3. **Catálogo.** Como superadministrador abre «Panel → Catálogo» y revisa bancos y monedas.
4. **Cuentas.** Como titular, con el espacio «Casa» abierto:
   - En «Cuentas», agrega una cuenta de débito con su saldo inicial. El Efectivo ya existe.
   - En «Tarjetas», agrega una tarjeta con su plástico titular.
   - En el detalle de la tarjeta, usa «Agregar plástico» para una adicional a nombre de otra persona.
5. **Movimientos.** Usa «Capturar» de la barra o de «Movimientos»:
   - Captura un ingreso a la cuenta de débito y un par de gastos.
   - Con «Transferencia», haz un pago de la tarjeta desde el débito y un retiro de efectivo.
   - Los saldos de «Cuentas» y «Tarjetas» cuadran.
   - En el inicio, «Tu mes» no cuenta las transferencias como gasto.
6. **Dólares.** Captura un gasto con la tarjeta y «Moneda de la operación» en USD, escribiendo los dos
   importes. El detalle muestra el importe original y el tipo de cambio.
7. **Verificar saldo.** En «Cuentas → Efectivo → Verificar saldo», escribe un saldo real distinto y marca el
   ajuste. Aparece un movimiento «Sin registrar» y el inicio lo muestra aparte.
8. **Reglas.** En el detalle de un movimiento con comercio, como «OXXO …», cambia la categoría: Konto ofrece
   «¿Aplicar a futuros?». La regla aparece en «Configuración del espacio → Reglas», donde se prueba y se
   ordena.
9. **Ingresos.** En «Ingresos», agrega una fuente quincenal y captura un ingreso con ella: el mes muestra
   esperado contra recibido.
10. **Celular.** Con las herramientas del navegador a 390 px de ancho:
    - «Movimientos» se ve como tarjetas, sin desplazamiento lateral.
    - «Filtros» abre el panel, y los filtros activos quedan como etiquetas que se quitan con un toque.
    - «Capturar» se usa con el pulgar.
11. **Editor.** Entra como un usuario con rol Editor:
    - Captura y edita lo suyo.
    - En lo que capturó otro no ve «Editar» ni «Borrar».
    - No ve la configuración del espacio.

### 3. Resultado de las comprobaciones

Todas se corrieron sobre el estado final del código el 15 de diciembre de 2026, después de incorporar la
revisión independiente.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 go test -count=1 ./...` | Los 14 paquetes con pruebas pasan, incluidas las de integración y las de seguridad por fila de las tablas nuevas. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 23 archivos, 309 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript de 459 kB (132 kB comprimido) y CSS de 26 kB. |
| `scripts/e2e.sh` | Pasan las tres pruebas con el binario 0.3.0: etapa 1, etapa 2 y `TestLedgerAcceptance` de esta etapa. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

| Criterio | Dónde se comprueba |
| --- | --- |
| Un titular sin dos pasos no puede exigirlos. | `TestLedgerAcceptance` (409 y, tras activarlos, sí); `TestOwnerSetsRequireTwoFactor` (`internal/db`). |
| «2 de 2 usuarios» con el botón apagado; cancelar libera el lugar y el correo. | `TestLedgerAcceptance`; pruebas de la pantalla en `client.test.tsx`; `internal/platform/invitations_test.go`. |
| La invitación 11 del día se rechaza con un mensaje claro. | `TestLedgerAcceptance` (429 `daily_limit` con «10 invitaciones»); `invitations_test.go`. |
| Tarjeta con una adicional de otra persona, cuenta de débito y efectivo. | `TestLedgerAcceptance`; `TestSpaceAccounts`; `accounts.test.tsx`. |
| Gastos, un ingreso, un pago de tarjeta y un retiro: los saldos cuadran y el tablero no cuenta las transferencias como gasto. | `TestLedgerAcceptance` (Nómina, Efectivo y Oro); `TestBalancesAndDashboard` (también devoluciones que restan de su categoría); `TestTransfers`. |
| Una compra en dólares con tarjeta en pesos guarda los dos importes y el tipo de cambio. | `TestLedgerAcceptance` (17.250000); `TestTransactionCapture`; `TestExchangeRates`; `movements.test.tsx`. |
| Verificar el efectivo con diferencia crea el ajuste «Sin registrar». | `TestLedgerAcceptance`; `TestBalanceChecks`. |
| En el celular, los movimientos se ven como tarjetas sin desplazamiento lateral y la captura rápida es cómoda con una mano. | `movements.test.tsx` con pantalla angosta simulada (tarjetas, panel y resumen de filtros); `capture.test.tsx`; revisión en Chrome a 390 × 844 (abajo). |

Lo que pide el paso 19, además:

| Tema | Dónde se prueba |
| --- | --- |
| Saldos de débito, efectivo y crédito | `TestBalancesAndDashboard`. |
| Permisos del Editor | `TestTransactionPermissions`, `TestTransfers` y `TestLedgerAcceptance`. |
| Reglas | `TestRules`, `TestRulesOnCapture`, `TestLearnedRules`, `TestMatcher` y `TestRuleHitsAndCategoryLevels`. |
| Seguridad por fila de las tablas nuevas | `internal/db/ledger_rls_test.go`, más `TestEveryTableHasRowLevelSecurity`. |

**Revisión en Chrome.** Se usó Chrome sin ventana contra una instalación temporal con datos sintéticos. Se
revisó en escritorio (1280 × 900) y en celular (390 × 844), en tema claro y oscuro, como titular, Editor y
superadministrador.

- Pantallas recorridas:
  - inicio con el tablero;
  - captura rápida de gasto y de ingreso;
  - movimientos: lista, panel de filtros, filtros activos, detalle, edición, transferencia y compra en dólares;
  - cuentas, efectivo con su verificación, tarjeta con plásticos, y la lista de tarjetas;
  - ingresos;
  - categorías, reglas con su diálogo, y tipos de cambio;
  - el catálogo del panel;
  - las pantallas de la etapa 2 que comparten estilos.
- Sin desplazamiento lateral y sin errores de consola. El único aviso es de Chrome: no reconoce
  `browsing-topics` en la política de permisos de la etapa 1, y es inofensivo.
- Correcciones que salieron de la revisión (detalle al final de D-044):
  - Los nombres de categoría ya no se parten a la mitad en la captura rápida.
  - El botón de guardar queda fijo sobre la barra de abajo en el celular.
  - Los filtros activos tienen su propio renglón con el botón «Filtros».
  - Los indicadores del tablero caben de dos en dos.
  - Una categoría pequeña dice «<1%», no «0%».
  - En el celular, las tarjetas dejan más ancho a las listas para que sus botones quepan en un renglón.
  - La pestaña elegida se centra.
  - El detalle de una transferencia ya no muestra campos que no aplican, y su historia nombra los campos en
    español.
  - El efectivo no muestra banco ni número.
  - El tipo de cambio se lee 17.25.
  - Se corrigió una regresión: un estilo nuevo pisaba la lista de datos de Mi cuenta y del panel.

**Revisión independiente** (paso 19 del prompt; detalle en D-045). Dos agentes de solo lectura revisaron por
separado el servidor (migraciones, `internal/ledger`, manejadores) y las pantallas de finanzas. Cada hallazgo se
comprobó aquí, contra el código, antes de tocar nada:

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| Restaurar un movimiento no revisaba el inicio de su cuenta: si la fecha de inicio se movió mientras estaba borrado, no contaba en el saldo pero sí en el tablero. | Media. | Corregido: responde 409 con la fecha de inicio, también para transferencias. `TestRestoreRespectsTheOpeningDate`. |
| Dos verificaciones de saldo simultáneas (doble clic, reintento) creaban dos ajustes. | Media-baja. | Corregido: candado consultivo por cuenta. `TestConcurrentBalanceChecksAdjustOnce` comprueba el resultado (la carrera no se reproduce de forma fiable en pruebas). |
| Capturar justo cuando el Titular mueve el inicio de la cuenta puede dejar un movimiento anterior. | Baja. | Aceptado: hace falta que ocurran en el mismo instante, no se pierde nada y el Editor no puede bloquear la cuenta. Se revisa en la etapa 5. |
| Al cambiar de espacio, los filtros de la dirección eran del espacio anterior y vaciaban la lista. | Media. | Corregido en el selector; desde un detalle se va a su lista. Prueba en `spaces.test.tsx`. |
| «245,50» se guardaba como $24,550.00. | Media. | Corregido: la coma es de miles o decimal según su lugar; si es dudosa, se rechaza. Prueba en `helpers.test.ts`. |
| La fuente de ingreso podía poner una cuenta archivada. | Baja. | Corregido: solo se pone una cuenta en uso. |
| Si fallaba la carga de cuentas, categorías o personas, no había aviso. | Baja. | Corregido: error con «Reintentar». |
| «← Movimientos» perdía los filtros. | Baja. | Corregido: el enlace lleva la búsqueda. Prueba en `helpers.test.ts`. |
| Un día esperado mal escrito se mandaba vacío. | Baja. | Corregido: error en el campo. |
| La historia mostraba el importe original en dólares con «$». | Baja. | Corregido: se escribe en su moneda. Prueba en `movements.test.tsx`. |
| En una tarjeta, la diferencia en contra salía en verde. | Baja. | Corregido: en una tarjeta, positivo es deuda y va en rojo. |

Los dos revisores dieron por correctos:

- los saldos de débito, efectivo y tarjeta;
- el tablero sin transferencias y con las devoluciones restando de su categoría;
- el tipo de cambio más cercano anterior;
- las dos patas de una transferencia, que se mueven juntas;
- los permisos del Editor y del Lector, en el servidor y en las políticas de la base;
- el alcance por espacio de cada consulta y la ausencia de SQL armado con texto;
- que la edición de un movimiento conserva todos sus datos.

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.3.0 -m "Konto 0.3.0: cuentas, tarjetas, movimientos e ingresos"
git push origin main
git push origin v0.3.0
```

`git add -A .` registra también tres archivos borrados:

- `docs/etapas/ETAPA_03_cuentas_y_movimientos.md`: lo sustituiste tú por la versión 2 del prompt.
- `web/src/pages/ComingSoonPage.tsx` y `web/src/components/ComingSoon.tsx`: ya no queda ninguna pantalla
  «Próximamente».

El repositorio es público. Se comprobaron dos cosas:

- Con `git add --dry-run -A .`, que no entra nada de `.local/`, `bin/`, `web/dist/` ni `web/node_modules/`.
- En los 156 archivos cambiados, que no hay correos reales, llaves, números de tarjeta, RFC ni rutas del
  equipo. Solo hay datos sintéticos: `@ejemplo.test`, nombres y contraseñas inventados de las pruebas, y bancos
  del catálogo público.

No hay estados de cuenta, CFDI ni datos financieros reales. La prueba auxiliar de la revisión visual se borró.

Archivos que conviene revisar antes del commit:

- `migrations/0005_ajustes_del_titular.sql` y `migrations/0006_cuentas_y_movimientos.sql`. Mientras no se
  publique la etiqueta se pueden corregir; después, los cambios van en migraciones nuevas.
- `docs/DECISIONS.md`, de D-036 a D-044. En especial:
  - D-036: cancelar una invitación borra la cuenta invitada.
  - D-040: la clase de transferencia sale de las cuentas.
  - D-041: «¿Aplicar a futuros?» para cualquier movimiento.
  - D-043: el Editor también verifica saldos.
- `internal/ledger/money.go` y `internal/ledger/balances.go`: cómo se suma en la moneda base y cómo se calcula
  el saldo.
- `internal/httpapi/routes.go`: las rutas nuevas y su acceso.

Mensaje de commit sugerido:

```
Etapa 3: cuentas, tarjetas, movimientos e ingresos

- Migración 0005: el titular solo exige dos pasos si los tiene, ve
  "N de M usuarios", cancela invitaciones y tiene tope de 10 al día.
- Migración 0006: catálogo, cuentas, plásticos, categorías,
  movimientos, transferencias, reglas, fuentes de ingreso, tipos de
  cambio y verificaciones de saldo, con seguridad por fila.
- Catálogo de bancos y monedas en el panel.
- Cuentas y tarjetas con plásticos, saldo a hoy y verificación de
  saldo con ajuste "Sin registrar".
- Movimientos con filtros, búsqueda, historia, otra moneda y borrado
  lógico; transferencias, pagos de tarjeta y retiros en dos patas.
- Reglas de categorización y "¿Aplicar a futuros?"; ingresos
  esperados contra recibidos; tablero provisional del mes.
- Captura rápida para una mano y listas como tarjetas en el celular.
- Prueba de punta a punta de la etapa y versión 0.3.0.
```

Etiqueta sugerida: `v0.3.0`.

### 5. Pendientes y dudas

Dudas para ti (ninguna bloquea el commit):

- **El Editor verifica saldos y crea ajustes** (D-043), porque es quien captura. Si prefieres que solo lo haga
  el Titular, es un cambio pequeño en la tabla de permisos.
- **«¿Aplicar a futuros?» se ofrece para cualquier movimiento con comercio reconocido**, no solo para los
  importados, que llegan en la etapa 6 (D-044). Solo lo ve el Titular.
- **La captura rápida de ingreso propone la primera fuente en uso**, en orden alfabético. ¿Prefieres la que
  toca por fecha?
- **Al ver una tarjeta**, la barra lateral marca «Cuentas», porque el detalle vive en `/cuentas/:id`, y la
  lista de «Tarjetas» repite la columna «Clase». Son detalles menores; se pueden pulir con los periodos de la
  etapa 5.

Pendientes:

- **Aplicar las migraciones a tu base local**: `bin/konto migrate` (sección 2). No se hizo aquí.
- **Para el VPS (etapa 4)**:
  - `konto worker` y `konto admin reset-2fa` necesitan `KONTO_DATA_KEY`.
  - Migrar con la cola de correo vacía.
  - Programar `konto maintenance`.
  - Siguen abiertos Nginx con `X-Forwarded-For`, el correo con el proveedor real y TypeScript 7.

Siguiente etapa: `docs/etapas/ETAPA_04_despliegue_pruebas.md` (despliegue de pruebas en el VPS, respaldos y PWA).

---

## Etapa 4 — Despliegue de pruebas, respaldos, PWA y estado del sistema

- Estado: terminada el 15 de diciembre de 2026 en lo que toca al código y la guía. La instalación en el VPS la
  hace el propietario (sección 4).
- Inicio: 15 de diciembre de 2026.
- Versión: 0.4.0.
- Prompt: `docs/etapas/ETAPA_04_despliegue_pruebas_v2.md`. Decisiones de la etapa: D-046 a D-057 en
  `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **Ajustes de la etapa 3:**
  - La captura rápida de ingreso propone la fuente que toca: la de fecha esperada más cercana a hoy sin ingreso
    en el mes; si no hay, la última que usó la persona; si no, ninguna (D-046).
  - Una prueba reproduce la carrera de la doble verificación de saldo: falló 3 de 3 veces sin el candado y pasa
    con él (D-047).
- **Correo sin servidor SMTP** (D-048 a D-050):
  - Sin `KONTO_SMTP_*`, la API y el worker arrancan. Los correos esperan en la cola sin gastar reintentos y el
    worker lo avisa una vez.
  - Cada correo tiene vigencia: invitación 48 horas, restablecimiento 30 minutos y avisos 7 días. Al vencer
    quedan como fallidos con «Venció sin enviarse».
  - Sin SMTP, «Reenviar invitación» del panel muestra el enlace una sola vez, anula el anterior y queda en la
    bitácora. El titular no tiene esta opción.
  - `konto admin send-test-email --to CORREO` prueba el SMTP directo, sin la cola.
- **Panel** (D-051):
  - Pestaña «Correo»: pendientes, enviados y fallidos, sin descifrar asunto ni cuerpo, y «Reintentar» para un
    fallido vigente.
  - Pestaña «Sistema»: versión, entorno, migración aplicada y esperada, correo, `pdftotext`, `pdftoppm` y
    `tesseract` con su versión, espacio libre y último respaldo correcto.
- **Respaldo** (D-052): `deploy/konto-backup.sh` hace el respaldo diario (`pg_dump` custom y archivos subidos,
  14 días, un fallo no borra nada) y la prueba de restauración en una base temporal. Es el mismo script en la
  Mac y en el VPS.
- **Mantenimiento:** ahora también borra los envíos del tope diario de invitaciones (etapa 2) de más de 7 días.
  Lo demás de las etapas 2 y 3 no vence.
- **Despliegue** (D-053, D-055):
  - `deploy/systemd/`: API, worker, y mantenimiento y respaldo con sus temporizadores, todos endurecidos.
  - `deploy/nginx/`: el sitio de `konto-test.sicrat.com` con `X-Forwarded-For` propio, 20 MB y límite en las
    rutas de acceso.
  - La envoltura `deploy/konto-test` y los ejemplos con SMTP vacío.
  - `scripts/build.sh --vps amd64|arm64` arma el paquete para el VPS con su SHA-256.
  - `docs/DEPLOY_TEST_UBUNTU_24_04.md`: la guía paso a paso, con «Configurar el correo después», «Actualizar a
    una versión nueva», respaldos, restauración e instalación de la PWA.
- **PWA** (D-054): manifiesto, íconos de `docs/marca/` (incluidos el de iOS y los «maskable» de Android) y un
  service worker sin dependencias que guarda solo la estructura de la app. Nunca toca `/api/`.
- **Revisión para internet** (D-056): encabezados, cookies, IP real, límites y errores confirmados. Aviso
  nuevo al arrancar si falta `KONTO_TRUSTED_PROXIES` detrás de un proxy.
- **Pruebas:**
  - 324 funciones de prueba en Go y 324 pruebas de Vitest (25 archivos).
  - Dos pruebas de punta a punta nuevas: `TestMailWithoutServerAcceptance` y `TestBackupAndRestore`.

Lo que quedó fuera y por qué:

- **La instalación en el VPS:** la hace el propietario con la guía (CLAUDE.md). Por eso las unidades de systemd
  no se verificaron con `systemd-analyze` (no hay Linux en la Mac): la guía lo pide en el VPS. El sitio de Nginx
  sí se probó en la Mac.
- **La copia de los respaldos fuera del VPS:** decisión pendiente del propietario (sección 17.3). La guía da
  una forma manual mientras tanto.
- **La cola de importaciones** de la sección 16: llega con la importación (etapa 6).
- **Revisión visual en el navegador** de «Correo» y «Sistema»: no se hizo. Usan los componentes de las
  etapas anteriores y las cubren las pruebas de Vitest; la guía las revisa en su paso 12.

### 2. Cómo probarlo a mano

En la Mac, con la base local:

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate
```

1. **Correo sin servidor.** Arranca sin la carpeta de correos de desarrollo (la variable vacía gana a
   `.local/config.env`):

   ```
   KONTO_MAIL_DIR= bin/konto api       # terminal 1
   KONTO_MAIL_DIR= bin/konto worker    # terminal 2: avisa que no hay servidor de correo
   ```

   - En el panel, da de alta un cliente: la invitación del titular queda en «Correo → Pendientes», con 0
     intentos, y el aviso explica que no hay servidor.
   - En «Usuarios», abre al titular y usa «Reenviar invitación»: aparece el enlace para copiar, una sola vez. En
     «Correo → Fallidos», la invitación anterior dice «Anulado: se generó otro enlace de invitación».
   - «Sistema» dice que no hay servidor de correo, cuántos esperan, la migración, las herramientas y el disco.
2. **Correo con servidor.** Detén las dos terminales y arráncalas sin `KONTO_MAIL_DIR=`: los pendientes
   vigentes se escriben en `.local/mail/`. Para probar SMTP de verdad necesitas un servidor local, por ejemplo
   Mailpit (no viene con el proyecto).
3. **Respaldo.**

   ```
   deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env backup
   deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env restore-test
   ```

   El primero deja la carpeta en `.local/backups/` y «Sistema» muestra la fecha y el tamaño. El segundo
   restaura en `konto_dev_restore_test`, lista las filas por tabla y la borra.
4. **PWA.** Con `bin/konto api` corriendo, abre `http://localhost:8720` en Chrome. En las herramientas de
   desarrollo, «Application» muestra el manifiesto con sus íconos y el service worker activo. Marca «Offline» y
   recarga: abre la pantalla que dice que no se puede conectar, sin datos.
5. **Captura rápida de ingreso.** Con dos fuentes de ingreso, una con día esperado cercano a hoy y sin ingreso
   este mes, «Capturar → Ingreso» la propone. Al guardar un ingreso con ella, propone la siguiente.
6. **Paquete para el VPS.** `scripts/build.sh --vps amd64` deja `bin/konto-0.4.0-linux-amd64.tar.gz` y su
   `.sha256`.

### 3. Resultado de las comprobaciones

Todas se corrieron sobre el estado final del código el 15 de diciembre de 2026, después de incorporar la
revisión independiente.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 go test -count=1 ./...` | Los 15 paquetes con pruebas pasan, incluidas las de integración. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto, también el complemento del service worker (`tsconfig.node.json`). |
| `npm test` | 25 archivos, 324 pruebas, todas pasan. |
| `npm run build` | Correcto y sin avisos: JavaScript de 469 kB (135 kB comprimido), CSS de 27 kB, `sw.js` y el manifiesto. |
| `scripts/e2e.sh` | Pasan las cinco pruebas con el binario 0.4.0: las de las etapas 1 a 3, `TestMailWithoutServerAcceptance` y `TestBackupAndRestore`. |
| `scripts/build.sh --vps amd64` | Paquete `konto-0.4.0-linux-amd64.tar.gz` con sus sumas correctas y el binario estático para Linux x86-64. |

Probado a mano en la Mac:

- **Script de respaldo** contra `konto_dev`: respaldo, prueba de restauración, rechazo de destinos que no debe
  tocar, un fallo que conserva los respaldos anteriores, candado viejo y retención.
- **Sitio de Nginx** con `nginx -t` y en marcha contra un servidor de eco:
  - redirección a HTTPS y `X-Forwarded-For` agregado por Nginx;
  - 413 y 429 con el formato de error de Konto, y el límite solo en las rutas de acceso;
  - la API sin comprimir aun con `gzip` global que incluya JSON, y el JavaScript de `/assets/` comprimido.
- **La API en modo `test` detrás de Nginx:** aviso si falta `KONTO_TRUSTED_PROXIES`, encabezados de seguridad y
  errores en JSON.
- **El binario sirve** `sw.js` y el manifiesto con sus tipos y sin caché.

Criterios de aceptación del prompt y dónde se comprueba cada uno:

| Criterio | Dónde se comprueba |
| --- | --- |
| Sin SMTP, Konto arranca, el superadministrador da de alta un cliente copiando el enlace desde el panel y los correos quedan pendientes sin fallar; al configurar el SMTP de prueba y reiniciar el worker, salen. | `TestMailWithoutServerAcceptance`; `internal/notify/worker_test.go`; `admin.test.tsx`. |
| La cola y el estado del sistema se ven en el panel sin mostrar el contenido de ningún correo. | `TestMailWithoutServerAcceptance` (la respuesta no trae asunto ni cuerpo); `internal/httpapi/admin_test.go`; `admin.test.tsx`. |
| La doble verificación de saldo tiene una prueba que falla sin la corrección. | `TestConcurrentBalanceChecksAdjustOnce`: falló 3 de 3 veces sin el candado (D-047). |
| La guía se puede seguir sin conocer el proyecto y termina con Konto funcionando por HTTPS. | Revisión independiente de la guía (abajo) y Nginx probado en la Mac. La prueba final es tu instalación. |
| El respaldo y la restauración están probados en la Mac con el mismo script que usará el VPS. | `TestBackupAndRestore` y las corridas a mano de arriba. |
| La app se instala desde Safari en iPhone y desde Chrome en Android con el ícono de Konto. | Manifiesto, íconos y service worker (`web/build/serviceWorker.test.ts`). La instalación en los teléfonos necesita HTTPS: queda para el paso 14 de la guía. |

**Revisión independiente** (paso 16 del prompt; detalle en D-057). Un agente revisó `deploy/`,
`scripts/build.sh` y la guía sin ver mis conclusiones. Cada hallazgo se comprobó aquí, contra el código:

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| El respaldo, como root, escribía la marca por un temporal de nombre fijo en la carpeta de `konto-test`: un enlace simbólico ahí le haría escribir o cambiar permisos de cualquier archivo. | Alta. | Corregido: nombre al azar, sin pisar nada y sin seguir enlaces. La prueba de aceptación prepara los enlaces. |
| La restauración de emergencia fallaba si `konto_test` ya no existía. | Alta. | Corregido: el catálogo se consulta en `postgres`; la guía usa `dropdb --if-exists`. Cubierto por la prueba. |
| `http2` en `listen` cambiaría también los sitios de ADEL POS Cloud. | Media. | Quitado. |
| Si el `nginx.conf` global comprimiera JSON, se comprimiría la API. | Baja. | `gzip off` en el sitio; `text/javascript` en los recursos. |
| Candado de carpeta con una carrera posible; variables de limpieza sin iniciar; `%XX` dependiente de la versión de bash. | Baja. | `flock` en Linux, variables al inicio y decodificación con `sed`. |
| `certbot plugins` y `journalctl` sin `sudo`; `createdb` sin `template0`; escala de `systemd-analyze`; texto del registro del respaldo. | Baja. | Corregidos en la guía. |

El revisor dio por correctos las directivas de systemd, las ubicaciones de Nginx, la retención, que la
restauración nunca toca la base real y que las salidas que cita la guía coinciden con el código.

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.4.0 -m "Konto 0.4.0: despliegue de pruebas, respaldos, PWA y estado del sistema"
git push origin main
git push origin v0.4.0
```

`git add -A .` registra también un archivo borrado: `docs/etapas/ETAPA_04_despliegue_pruebas.md`, que
sustituiste por la versión 2 del prompt. Esta etapa no agrega migraciones: el VPS empieza con la 0001 a la 0006.

El repositorio es público. Se comprobó:

- Con `git add --dry-run -A .` (101 entradas), que no entra nada de `.local/`, `bin/`, `web/dist/` ni
  `web/node_modules/`.
- En los 96 archivos de texto que entran, que no hay correos reales, llaves, contraseñas ni números de tarjeta.
  Los ejemplos de `deploy/` solo traen `CAMBIAR` y el SMTP vacío; ningún archivo de `deploy/` trae contraseñas
  o llaves: la guía las genera en el VPS. Las imágenes nuevas son los íconos de `docs/marca/`.
- No hay estados de cuenta, CFDI ni datos financieros reales.

Archivos que conviene revisar antes del commit:

- `deploy/` completo, porque se instala con root en el VPS que comparten ADEL POS Cloud y los demás proyectos:
  las unidades de `systemd/`, el sitio de `nginx/`, `konto-backup.sh` y `konto-test`.
- `docs/DEPLOY_TEST_UBUNTU_24_04.md`, completo, antes de seguirlo.
- `docs/DECISIONS.md`, de D-046 a D-057. En especial:
  - D-048: vigencia de cada correo.
  - D-049: el enlace de invitación en el panel.
  - D-053: el mantenimiento y el respaldo corren como root endurecido, y la configuración es `root:root 0600`.
  - D-057: lo que corrigió la revisión.
- `internal/notify/worker.go` (sin SMTP) e `internal/system/` (estado del sistema).

Mensaje de commit sugerido:

```
Etapa 4: despliegue de pruebas, respaldos, PWA y estado del sistema

- Captura rápida de ingreso: propone la fuente que toca por fecha.
- Prueba que reproduce la carrera de la doble verificación de saldo.
- Correo sin SMTP: la cola espera sin gastar reintentos, vigencia
  por tipo, enlace de invitación en el panel y send-test-email.
- Panel: pestañas Correo (cola sin contenido) y Sistema (versión,
  migración, correo, herramientas, disco y último respaldo).
- deploy/: unidades de systemd endurecidas, temporizadores de
  mantenimiento y respaldo, sitio de Nginx, envoltura konto-test y
  ejemplos de configuración.
- Respaldo diario y prueba de restauración con konto-backup.sh.
- PWA: manifiesto, íconos y service worker solo con la estructura.
- Guía de instalación en Ubuntu 24.04 y paquete para el VPS.
- Pruebas de punta a punta de la etapa y versión 0.4.0.
```

Etiqueta sugerida: `v0.4.0`.

Lo que haces en el VPS, en orden. Los números son las secciones de `docs/DEPLOY_TEST_UBUNTU_24_04.md`, que
trae los comandos y la comprobación de cada paso:

1. Haz el commit y la etiqueta de arriba: el paquete toma la versión del código.
2. Crea el registro DNS de `konto-test.sicrat.com` hacia el VPS (2).
3. Instala `poppler-utils`, `tesseract-ocr` y `tesseract-ocr-spa`, y revisa PostgreSQL 18, Nginx y Certbot (3).
4. Crea el usuario `konto-test` y las carpetas de `/srv/konto/test` (4).
5. En la Mac, arma el paquete con `scripts/build.sh --vps amd64` (o `arm64`, según `uname -m` en el VPS),
   cópialo y compara la suma (5).
6. Instala el binario, el script de respaldo, la envoltura, las unidades y el sitio (6).
7. Genera los secretos, guarda `KONTO_DATA_KEY` en tu gestor de contraseñas, escribe `config.env` y
   `owner.env`, y crea los roles y la base `konto_test` (7).
8. Migra la base (8).
9. Activa la API, el worker y los dos temporizadores (9).
10. Saca el certificado, activa el sitio y comprueba que los sitios de ADEL POS Cloud siguen igual (10).
11. Crea el superadministrador y activa los dos pasos (11).
12. Haz la verificación final, incluido `systemd-analyze security` (12).
13. Corre el primer respaldo y la prueba de restauración (13.1 y 13.2).
14. Baja una copia del respaldo a la Mac mientras decides dónde guardarla fuera del VPS (13.3).
15. Instala la app en el iPhone y en el Android (14).
16. Cuando tengas el proveedor de correo, configura el SMTP (15).

### 5. Pendientes y dudas

Dudas para ti (ninguna bloquea el commit):

- **¿Dónde va la copia de los respaldos fuera del VPS?** Sigue pendiente, igual que en ADEL POS Cloud. Mientras
  tanto, la guía la baja a la Mac a mano (13.3).
- **¿Qué proveedor de correo y qué remitente?** Sin SMTP todo funciona copiando los enlaces desde el panel;
  cuando lo decidas, la sección 15 de la guía lo configura sin reinstalar.
- **El mantenimiento y el respaldo corren como root endurecido** y no como `konto-test` (D-053), para que la
  API nunca tenga a su alcance la conexión del dueño ni los respaldos. ¿De acuerdo?
- **HTTP/2:** el sitio no lo activa por su cuenta para no cambiar los sitios de ADEL POS Cloud. Si alguno ya lo
  tiene en el puerto 443, Konto lo usa también.

Pendientes:

- **La instalación en el VPS** y lo que solo se puede comprobar allá:
  - `systemd-analyze verify` y `security` de las unidades;
  - `flock` y `mv -T` del script de respaldo, que en la Mac no existen (ahí usa sus alternativas);
  - que la guía termine con Konto por HTTPS;
  - la instalación de la app en los teléfonos.

  Son criterios de aceptación que dependen de tu instalación.
- **Revisión visual en el navegador** de las pestañas «Correo» y «Sistema»: no se hizo (sección 1).
- **Riesgo aceptado (D-045):** capturar justo cuando el Titular mueve el inicio de una cuenta. Se revisa con los
  periodos de tarjeta de la etapa 5.

Siguiente etapa: `docs/etapas/ETAPA_05_tarjetas_msi_avisos.md` (periodos de tarjeta, pagos, meses sin intereses y avisos de pago).

---

## Etapa 5 — Periodos de tarjeta, pagos, meses sin intereses, avisos de pago y respaldos cifrados

- Estado: terminada el 16 de diciembre de 2026. La instalación en el VPS sigue pospuesta hasta después de la
  etapa 8.
- Inicio: 16 de diciembre de 2026.
- Versión: 0.5.0.
- Prompt: `docs/etapas/ETAPA_05_tarjetas_msi_avisos_v2.md`. Decisiones de la etapa: D-058 en adelante en
  `docs/DECISIONS.md`.

### Notas mientras avanza la etapa

**Mover el inicio de una cuenta mientras alguien captura** (paso 2, D-058). Quedó cerrado en la base (migración
`0007`): la captura espera a que termine un cambio de la cuenta en curso y se revisa contra el inicio que quedó. La
prueba `TestOpeningDateAndCaptureAreSerialized` reproduce la carrera: sin la migración, el movimiento se guardaba
antes del inicio nuevo.

**Revisión visual de «Correo» y «Sistema»** (paso 1, D-059). Con Chrome sin ventana contra una instalación temporal
con datos sintéticos, a 390 × 844 y 1280 × 900, en claro y oscuro. Estados revisados:

- «Correo»: cola vacía sin servidor de correo; tres pendientes sin servidor (con un correo muy largo); enviados y
  un fallido con un error largo, ya con servidor SMTP.
- «Sistema»: con herramientas de PDF y sin respaldo; sin herramientas (un `PATH` sin ellas) y sin carpeta de
  datos; con herramientas y con respaldo.
- Sin errores de consola ni desplazamiento lateral. El único aviso sigue siendo el de Chrome sobre
  `browsing-topics` (etapa 3).

Corregido:

- El selector «Pendientes / Fallidos / Enviados» dejaba «Enviados» sola en un segundo renglón, en celular y en
  escritorio. La causa: dos reglas `.segmented` en la hoja de estilos (la del tema y la de la captura rápida, de
  dos columnas), y la segunda ganaba. Ahora hay una sola, con tantas columnas como botones. De paso se arregló el
  selector de tema de «Mi cuenta», que también partía sus tres opciones en dos renglones.
- En escritorio, la tabla de la cola no cabía: se cortaban «Último error» y el botón «Reintentar». Las fechas ahora
  pueden pasar la hora al renglón de abajo sin partirse (`DateTimeText`), y un correo largo se parte donde haga
  falta.
- En el celular, «Pendientes (3)» se partía en dos renglones: el selector de la cola usa letra más chica y cada
  opción toma el ancho de su texto.

Visto y sin cambios: la barra lateral del superadministrador ofrece «Inicio», «Movimientos», «Capturar» y
«Tarjetas», que sin espacio llevan a la pantalla de «sin espacio». Es así desde la etapa 2; se anota para que el
propietario decida si el superadministrador sin cliente debe ver solo el panel.

**Tarjetas, MSI y avisos de pago** (pasos 6 a 13, D-060). Migración `0008`, servicio en Go, API, worker y
pantallas:

- `/tarjetas` muestra cada tarjeta con el estado del último corte (lo que falta para no generar intereses y
  cuándo vence), el próximo corte, el crédito disponible y la deuda; debajo, los compromisos de MSI por tarjeta y
  mes a mes. `/tarjetas/:id` reúne los indicadores, el pago del último corte (con sus datos del estado de cuenta),
  las compras a MSI (alta, cancelación y borrado) y el historial de periodos. Los pagos se registran desde una
  cuenta (transferencia) o como abono desde fuera de Konto.
- La compra a MSI cuenta completa como gasto en su mes; sus mensualidades son cargos de la tarjeta que no vuelven a
  sumar. La compra no se borra suelta desde Movimientos: se borra o se cancela desde su plan.
- El worker revisa cada hora los avisos de pago y manda uno por umbral (5 y 1 días por omisión). Cada quien los
  configura por espacio en «Mi cuenta → Mis avisos»; el Lector no los recibe. El enlace del correo abre la tarjeta
  en su espacio (`?espacio=`).

**Revisión visual de las pantallas de tarjetas y «Mis avisos».** Con Chrome sin ventana contra una instalación
temporal con datos sintéticos (tres tarjetas: pendiente, pago parcial vencido y pagada; un plan activo y uno
cancelado), a 390 × 844 y 1280 × 900, en claro y oscuro. Sin errores de consola ni desplazamiento lateral. Se
corrigió: las fechas del historial se partían en dos renglones, el próximo corte de la lista va en dos líneas
(fecha y «Corta en N días»), y los cargos del periodo ya no suman dos veces la compra a MSI (la compra cuenta
completa y la mensualidad se muestra aparte).

**Punta a punta.** `TestCardsAcceptance` recorre con el binario real y el reloj de verdad: corte hace 7 días, cargo
y compra de $12,000 a 12 MSI, meta estimada de $4,000, datos del estado de cuenta, pago parcial, aviso de pago al
arrancar el worker (con el enlace a la tarjeta), sin repetirse al reiniciarlo, «Mis avisos» de Luis respetado y el
periodo «Pagado sin intereses» con un segundo abono.

**Respaldos cifrados** (paso C, D-061). `age` 1.4 se instaló en la Mac con Homebrew, con permiso del propietario.
`deploy/konto-backup.sh` cifra la base y los archivos subidos por tuberías; `restore-test` pide la llave privada
con `--identity`. La guía explica cómo generar las llaves en la Mac y cómo subir la privada solo para restaurar.
`TestBackupAndRestore` usa llaves de prueba en una carpeta temporal.

### 1. Resumen

Lo construido:

- **Ajustes de las etapas 3 y 4:**
  - Revisión visual de «Correo» y «Sistema» en celular y escritorio, claro y oscuro, con sus correcciones (D-059).
  - Mover el inicio de una cuenta y capturar movimientos ya no pueden cruzarse: la base los hace esperar
    (migración `0007`, D-058). Una prueba reproduce la carrera y falla sin la migración.
- **Respaldos cifrados con `age`** (D-061):
  - `pg_dump` y `tar` escriben directo a `age` por tuberías: nada sin cifrar toca el disco. La revisión del
    respaldo (`pg_restore --list`, `tar -t`) lee una copia por una FIFO.
  - Sin `KONTO_BACKUP_AGE_RECIPIENT` el respaldo no corre, y rechaza una llave privada puesta por error. Admite
    varias llaves públicas.
  - `restore-test --identity LLAVE` comprueba la llave antes de crear la base temporal y restaura por tubería.
  - La marca del respaldo y «Sistema» dicen «Cifrado con age», y avisan si el último respaldo no lo está.
  - La guía cubre instalar `age`, generar el par en la Mac (`-pq=false`, por el `age` 1.1 de Ubuntu), restaurar
    subiendo la llave y borrándola, y actualizar desde la 0.4.0.
  - `.gitignore` excluye `*.key` y `*.age`.
- **Tarjetas de crédito** (D-060, migración `0008`):
  - Periodos de corte calculados por la base: un corte el día 31 cae el último día de los meses cortos. El
    límite de pago es en días después del corte o en un día fijo del mes.
  - Cada periodo tiene su pago para no generar intereses. Lo da el estado de cuenta o, si falta, se estima con
    la deuda al corte menos las mensualidades futuras. Su estado sale de los pagos y abonos: pendiente, pago
    parcial, vencido o «Pagado sin intereses».
  - Pagos desde una cuenta (transferencia) o abonos desde fuera de Konto.
  - Compras a meses sin intereses: la compra cuenta completa como gasto en su mes y genera sus mensualidades
    como cargos de la tarjeta que no vuelven a sumar como gasto. Se pueden cancelar (se borran las mensualidades
    que faltan) o borrar. Hay compromisos por tarjeta y mes a mes.
  - Pantallas `/tarjetas` y `/tarjetas/:id` con indicadores, pago del corte, compras a MSI e historial de
    periodos. Diálogos de estado de cuenta, pago y compra a MSI.
- **Avisos de pago** (D-060):
  - El worker revisa cada hora y manda un correo por umbral (5 y 1 días antes por omisión), una sola vez por
    periodo, usuario y umbral.
  - El enlace del correo abre la tarjeta en su espacio.
  - Cada quien los configura por espacio en «Mi cuenta → Mis avisos». El Lector no los recibe.
- **Pruebas:**
  - 336 funciones de prueba en Go y 343 pruebas de Vitest (26 archivos).
  - `TestCardsAcceptance` es nueva y `TestBackupAndRestore` se reescribió para el cifrado.

Lo que quedó fuera y por qué:

- **Lectura automática del periodo desde el PDF del estado de cuenta:** es de la etapa 6 (importación). Por
  ahora los datos del estado de cuenta se capturan a mano.
- **Instalación en el VPS:** se pospuso hasta después de la etapa 8. El cifrado se probó en la Mac con `age`
  1.4 y llaves X25519, el formato que entiende el `age` 1.1.1 de Ubuntu 24.04. Probarlo con ese `age` queda
  para la instalación.
- **Restaurar los respaldos anteriores, sin cifrar, con el script nuevo:** no se puede a propósito. En la Mac
  no hay respaldos de valor y el VPS empieza ya cifrado.

### 2. Cómo probarlo a mano

En la Mac, con la base local:

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate
bin/konto api       # terminal 1
bin/konto worker    # terminal 2: los correos se escriben en .local/mail/
```

1. **Tarjeta y periodos.** En «Tarjetas → Agregar tarjeta», da de alta una con límite de crédito, día de corte 31
   y 20 días para pagar. En «Historial de periodos», el corte de febrero cae el 28 (o el 29 en año bisiesto).
2. **Compra a MSI.** En la tarjeta, «Compra a MSI» de $12,000 a 12 meses: el plan dice «12 × $1,000.00». En
   «Movimientos», la compra cuenta $12,000 de gasto en su mes. Las mensualidades aparecen como cargos de la
   tarjeta y no suman otra vez al gasto.
3. **Pago en dos partes.** En «Pago del corte», abre «Datos del estado de cuenta» y escribe el pago para no
   generar intereses. Con «Registrar pago», paga una parte desde una cuenta: el estado es «Pago parcial». Paga
   el resto como abono «Fuera de Konto»: queda «Pagado sin intereses».
4. **Aviso de pago.** Con una tarjeta cuyo corte ya pasó, sin pagar y con el límite dentro de 5 días, el worker
   escribe en `.local/mail/` un archivo `…_payment_due_…`. El correo trae el enlace a la tarjeta. Al reiniciar el
   worker no se repite. En «Mi cuenta → Mis avisos» puedes cambiar los días o desactivar el aviso por espacio.
5. **Respaldo cifrado.** Con una llave de prueba en `.local/`, que no se sube:

   ```
   age-keygen -pq=false -o .local/respaldo-prueba.key
   export KONTO_BACKUP_AGE_RECIPIENT="$(age-keygen -y .local/respaldo-prueba.key)"
   deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env backup
   deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env \
       restore-test --identity .local/respaldo-prueba.key
   ```

   - Sin la variable, el respaldo no corre y lo explica.
   - En `.local/backups/<fecha>/` quedan `konto_dev-<fecha>.dump.age`, `uploads.tar.age` (si hay archivos
     subidos), `MANIFEST` y `SHA256SUMS`.
   - `head -c 100` del `.dump.age` muestra `age-encryption.org/v1` y lo demás es ilegible.
   - «Sistema» dice «Cifrado con age».
   - En la Mac, `age` avisa «could be decrypted by a future quantum computer»: es esperado (D-061).

### 3. Resultado de las comprobaciones

Se corrieron sobre el estado final del código el 16 de diciembre de 2026.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 go test -count=1 ./...` | Los 15 paquetes con pruebas pasan, incluidas las de integración. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 26 archivos, 343 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript de 497 kB (142 kB comprimido) y CSS de 27 kB. |
| `scripts/e2e.sh` | Pasan las seis pruebas con el binario 0.5.0: las de las etapas 1 a 4, `TestCardsAcceptance` y `TestBackupAndRestore` con cifrado. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

| Criterio | Dónde se comprueba |
| --- | --- |
| «Correo» y «Sistema» se ven bien en celular y escritorio, en claro y oscuro. | Revisión visual con Chrome sin ventana (notas de arriba, D-059). |
| Mover el inicio de una cuenta mientras se captura no deja movimientos antes del inicio, y hay una prueba que lo reproduce. | `TestOpeningDateAndCaptureAreSerialized` (falla sin la migración `0007`) y `TestDatabaseKeepsMovementsAfterOpening`. |
| Sin destinatario de `age` el respaldo no corre. Con destinatario, el archivo no contiene texto legible y `restore-test` lo restaura con la llave privada. | `TestBackupAndRestore`: rechaza la falta de llave y la llave privada; busca el correo, nombres de tabla, la firma de `pg_dump` y de `tar`, y tiras de 32 caracteres legibles; prueba llave equivocada, llave de reserva y emergencia. |
| Una tarjeta con corte el día 31 tiene el corte de febrero el último día de febrero. | `TestCardPeriodDates` (`internal/db`) y `TestCardPeriodsAndPayments`. |
| Un periodo pagado en dos abonos que suman el pago para no generar intereses queda «Pagado sin intereses». | `TestCardPeriodsAndPayments`, `TestPeriodStatus` y `TestCardsAcceptance`. |
| Una compra de $12,000 a 12 MSI cuenta $12,000 de gasto en su mes y genera 12 cargos de $1,000 que no se vuelven a sumar. | `TestInstallmentPlans` y `TestCardsAcceptance` (gasto por categoría del mes). |
| El aviso de pago se envía una sola vez por umbral. | `TestPaymentDueAlerts` y `TestCardsAcceptance` (no se repite al reiniciar el worker). |

**Revisión independiente** (paso 15 del prompt). Un agente revisó, sin ver mis conclusiones, el script de
respaldo, la guía y la autorización de tarjetas, MSI y avisos. Cada hallazgo se comprobó aquí, contra el código:

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| Si `mkfifo` fallaba (un disco montado por red o exFAT), `tee` escribía el volcado en claro en un archivo normal: dentro de `… \|\| fail`, `set -e` no aplica. | Media. | Corregido: el script revisa que la FIFO exista y se detiene antes de escribir. Paso nuevo en `TestBackupAndRestore`, que falla sin la corrección. |
| La restauración de emergencia era un solo bloque: con un fallo, borraba `konto_test` y arrancaba con una base vacía. | Media. | Corregido: la sección 17 va paso por paso con comprobaciones, aparta la base dañada con otro nombre (no la borra) y explica cómo volver atrás. |
| Al actualizar desde la 0.4.0, el respaldo de antes de migrar lo hacía todavía el script viejo, sin cifrar y sin forma documentada de restaurarlo. | Media. | Corregido: el script y la envoltura nuevos se instalan antes de ese respaldo. Después de la primera prueba de restauración correcta, se borran los respaldos sin cifrar. |
| La llave privada se subía al disco del VPS, donde `shred` no garantiza el borrado, y se quedaba ahí si se cortaba la sesión. | Media o baja. | Corregido: se sube a `/run/user/<uid>`, que es memoria, se borra con `rm` y desaparece sola al cerrar la última sesión. |
| El comentario decía que no se ve cuántos archivos subidos hay, pero el `MANIFEST` en claro lo dice. | Baja. | Comentario corregido y anotado en D-061: es un metadato que necesita `restore-test`. |
| `scp` a `~/RespaldosKonto/` fallaba porque la carpeta no existía. | Baja. | Corregido: `mkdir -p -m 700` antes. |
| La comprobación de `owner.env` contaba 2 variables aunque la llave pública estuviera vacía. | Baja. | Corregido: se comprueba que `KONTO_BACKUP_AGE_RECIPIENT` empiece con `age1`. |

El revisor dio por buenos el resto del script (probó con `age` real fallas de `pg_dump`, de la revisión y de `age`,
también con SIGPIPE ignorado como en systemd, y ningún proceso se cuelga), la compatibilidad con bash 3.2 y con
`age` 1.1.1, y la autorización de tarjetas, MSI y avisos: las lecturas piden ver, las altas piden capturar, las
funciones `SECURITY DEFINER` revisan el rol y el worker entra con el alcance de cada destinatario. Que funcione bajo
la unidad de systemd queda para la instalación en el VPS.

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.5.0 -m "Konto 0.5.0: periodos de tarjeta, MSI, avisos de pago y respaldos cifrados"
git push origin main
git push origin v0.5.0
```

`git add -A .` también registra un archivo borrado: `docs/etapas/ETAPA_05_tarjetas_msi_avisos.md`, que
sustituiste por la versión 2 del prompt. Esta etapa agrega las migraciones `0007` y `0008`.

El repositorio es público. Se comprobó:

- Con `git add --dry-run -A .` (92 entradas), que no entra nada de `.local/`, `bin/`, `web/dist/` ni
  `web/node_modules/`.
- En los archivos de texto que entran no hay llaves de `age`, ni privadas ni públicas: las de la prueba se
  generan en una carpeta temporal y se borran. Tampoco hay llaves privadas de otro tipo, correos reales ni
  números de tarjeta o RFC.
- `.gitignore` excluye ahora `*.key` y `*.age`.
- No hay estados de cuenta, CFDI ni datos financieros reales: las pruebas usan datos sintéticos.

Archivos que conviene revisar antes del commit:

- `deploy/konto-backup.sh`, `deploy/owner.env.example` y las secciones 3, 7.2, 7.3, 13, 16, 17 y 18 de
  `docs/DEPLOY_TEST_UBUNTU_24_04.md`. Cambian cómo se respalda y cómo se restaura.
- `migrations/0007_inicio_de_cuenta_y_captura.sql` y `migrations/0008_tarjetas_msi_y_avisos.sql`, en especial las
  funciones que corren como dueño (`konto_ensure_card_periods`, `konto_recalculate_card_periods`,
  `konto_payment_alert_recipients`).
- `docs/DECISIONS.md`, de D-058 a D-061.
- `internal/ledger/cards.go`, `internal/ledger/installments.go`, `internal/alerts/` y `web/src/pages/cards/`.

Mensaje de commit sugerido:

```
Etapa 5: periodos de tarjeta, MSI, avisos de pago y respaldos cifrados

- Revisión visual de Correo y Sistema en celular y escritorio.
- El inicio de una cuenta y la captura ya no se cruzan (migración 0007).
- Periodos de tarjeta, pago para no generar intereses, pagos y abonos
  con estado por periodo (migración 0008).
- Compras a meses sin intereses con mensualidades, cancelación y
  compromisos por mes.
- Avisos de límite de pago por correo, una vez por umbral, y Mis
  avisos por espacio.
- Pantallas de tarjetas: lista, detalle, historial y diálogos.
- Respaldos cifrados con age por tuberías; restore-test con
  --identity; Sistema dice si el respaldo está cifrado.
- Guía de despliegue con las llaves de age y versión 0.5.0.
```

Etiqueta sugerida: `v0.5.0`.

Cuando instales el VPS (después de la etapa 8), la guía ya incluye `age` y las llaves. Si llegaras a instalar la
0.4.0 antes, la sección 16 explica cómo pasar a respaldos cifrados.

### 5. Pendientes y dudas

Dudas para ti (ninguna bloquea el commit):

- **Una llave de reserva para los respaldos:** el script acepta varias llaves públicas. ¿Quieres una segunda,
  guardada en otro lugar, por si pierdes el acceso al gestor de contraseñas?
- **¿Dónde va la copia de los respaldos fuera del VPS?** Sigue pendiente, pero lo que se copie ya va cifrado.
- **El superadministrador sin cliente** ve en la barra lateral «Inicio», «Movimientos», «Capturar» y «Tarjetas»,
  que llevan a la pantalla de «sin espacio» (desde la etapa 2). ¿Debe ver solo el panel?
- **Siguen abiertas las de la etapa 4:** el proveedor de correo y que el mantenimiento y el respaldo corran como
  root endurecido.

Pendientes:

- **Probar en el VPS:** el respaldo cifrado con el `age` 1.1.1 de Ubuntu y bajo la unidad de systemd, junto con
  lo que ya estaba pendiente de la etapa 4 (`systemd-analyze`, `flock`, HTTPS y la app en los teléfonos).
- **Leer el periodo desde el PDF del estado de cuenta:** llega con la importación (etapa 6).

Siguiente etapa: `docs/etapas/ETAPA_06_importacion_pdf.md` (importación de estados de cuenta en PDF).

## Etapa 6 — Importación de estados de cuenta: texto, OCR, perfiles, probador, vista previa y conciliación

- Estado: terminada el 16 de diciembre de 2026. La instalación en el VPS sigue pospuesta hasta después de la
  etapa 8.
- Inicio: 16 de diciembre de 2026.
- Versión: 0.6.0.
- Prompt: `docs/etapas/ETAPA_06_importacion_pdf_v2.md`, que sustituye a `ETAPA_06_importacion_pdf.md`. Decisiones
  de la etapa: D-062 a D-074 en `docs/DECISIONS.md`.
- Guía nueva para ti: `docs/PERFILES_DE_LECTURA.md` (cómo crear un perfil con el probador, paso a paso con un PDF
  sintético).

### 1. Resumen

Lo construido:

- **Ajustes de la etapa 5:**
  - El pago mínimo y el pago para no generar intereses guardan su origen: estimado, capturado o del estado de
    cuenta (migración `0009`, D-062). El estimado se ve como «Estimado» en la tarjeta, el historial, la lista, el
    tablero y el aviso de pago. Se puede corregir a mano, y la importación lo reemplaza por el del estado de
    cuenta.
  - El superadministrador sin cliente ve solo el panel (D-063).
  - Quedaron registradas tus respuestas: el mantenimiento y el respaldo siguen como root con restricciones
    (D-064) y los respaldos usan una sola llave de `age` por ahora (D-065).
- **Archivos cifrados** (D-067):
  - Cada PDF subido se guarda cifrado con AES-256-GCM, con un nombre al azar, y se revisa que de verdad sea PDF.
  - `konto maintenance` borra los PDF 30 días después de confirmar o de fallar, y de inmediato al descartar.
- **Extracción de texto** (D-068):
  - `pdftotext -layout` por página; si una página no trae texto, OCR con `pdftoppm` y Tesseract en español.
  - El texto del OCR se acomoda en columnas para que el mismo perfil lea las dos versiones.
  - Máximo 30 páginas. Los PDF con contraseña se rechazan con un mensaje claro.
- **Estados de cuenta sintéticos** (D-068):
  - Tres bancos inventados, cada uno en versión de texto y escaneada: tarjeta con adicional, MSI y dos páginas;
    tarjeta con dólares; débito con saldo corrido y fechas sin año.
  - Las pruebas los generan en memoria. `go run ./scripts/gen-statements` los escribe en
    `.local/estados-sinteticos/` para probar a mano.
- **Motor de perfiles y lector genérico** (D-068):
  - Un perfil es un JSON de reglas que se valida al guardarlo y dice qué campo está mal.
  - Lee el resumen, las secciones, las continuaciones, los plásticos, las mensualidades de MSI, la moneda
    extranjera, los pagos y el saldo corrido, y comprueba que los totales cuadren.
  - El perfil genérico lee formatos desconocidos y siempre pide revisar.
- **Modelo y cola** (D-066, D-069, migración `0010`):
  - Perfiles con versiones publicadas que no se cambian. Cada importación guarda la versión con que se leyó.
  - El mismo PDF solo se acepta una vez por espacio.
  - El worker atiende la cola, dos importaciones a la vez, con el alcance de quien subió el archivo.
  - Correos «Estado de cuenta listo» y «No se pudo leer», sin importes ni nombre de archivo.
  - «Sistema» muestra la cola sin datos del estado de cuenta.
- **Conciliación** (D-070):
  - Cada línea leída se compara con lo que ya hay. Si ya entró, se omite como duplicada. Si es una mensualidad de
    MSI, se une al plan. Si es un gasto capturado a mano, se une a él. Si es un pago a la tarjeta, se une al pago.
    Si nada coincide, se importa.
  - Se propone la categoría según las reglas del espacio y la persona según el plástico.
- **Vista previa y confirmación** (D-071):
  - Se edita el resumen y cada línea: fecha, descripción, importe, categoría, persona y decisión. También hay
    cambios por lote.
  - Al confirmar, todo pasa en una transacción.
  - El periodo de la tarjeta toma del estado de cuenta el saldo, el pago mínimo, el pago para no generar
    intereses, los intereses, las comisiones y la fecha límite, con origen `statement`.
  - Al confirmar, el texto extraído se borra.
- **Bandeja «Por identificar»** (D-072):
  - `/por-identificar` lista los movimientos sin categoría o sin persona, con su origen.
  - Se identifican uno por uno o por lote. Al Titular se le ofrece crear una regla.
  - El Editor solo identifica lo que él capturó o importó.
- **Perfiles y probador en el panel** (D-073):
  - «Panel → Perfiles»: alta, edición, borrador, publicación con versiones, exportar e importar en JSON.
  - El probador lee un PDF sin guardarlo: el texto queda solo en memoria, una hora como máximo, y solo lo ve quien
    lo subió.
  - Muestra cada renglón numerado, marcado como movimiento, resumen o sin leer, y la lectura se actualiza mientras
    se editan las reglas.
- **Correcciones:**
  - Una lectura sin avisos guardaba `null` en lugar de una lista vacía, y la base la rechazaba (D-073).
  - Los ocho hallazgos de la revisión independiente (D-074, sección 3).
- **Pruebas:**
  - 372 funciones de prueba en Go (eran 336) y 371 pruebas de Vitest en 29 archivos (eran 343 en 26).
  - `TestImportsAcceptance` es nueva, de punta a punta.

Lo que quedó fuera y por qué:

- **Lectura con IA:** el prompt la deja para evaluarla después.
- **Perfiles de bancos reales:** los creas tú desde el panel con tus estados de cuenta. Ninguno entra al
  repositorio. `docs/PERFILES_DE_LECTURA.md` explica cómo.
- **Instalación en el VPS:** después de la etapa 8. La guía ya instala Poppler y Tesseract en español, y explica
  que la API también los usa para el probador.

### 2. Cómo probarlo a mano

En la Mac, con la base local. Si tu base de desarrollo ya tenía la migración `0010` de una sesión anterior,
rehazla: la versión final agrega `due_date` al permiso de `card_periods`.

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate
go run ./scripts/gen-statements   # PDF sintéticos en .local/estados-sinteticos/
bin/konto api       # terminal 1
bin/konto worker    # terminal 2: los correos se escriben en .local/mail/
```

1. **Perfil desde el probador** (como superadministrador): sigue `docs/PERFILES_DE_LECTURA.md` con
   `imaginaria-tarjeta-texto.pdf`. Da de alta el banco «Imaginaria», crea el perfil, sube el PDF al probador,
   pega las reglas de ejemplo y publica. La lectura en vivo debe decir 9 movimientos y «Los totales cuadran».
2. **Importar** (como Titular de un espacio): crea una tarjeta del banco «Imaginaria» con día de corte 4 y
   terminación 3307. En la tarjeta, elige «Importar estado de cuenta» y sube el mismo PDF. En unos segundos el
   worker la deja «En revisión» y escribe un correo `…_statement_ready_…` en `.local/mail/`.
3. **Vista previa:** revisa el resumen y las líneas. Cambia la categoría de una línea y confirma. El periodo de la
   tarjeta toma el saldo y los pagos del estado de cuenta: ya no dicen «Estimado».
4. **Por identificar:** el aviso de la vista previa confirmada lleva a `/por-identificar` con los movimientos sin
   categoría. Identifica uno y luego varios por lote.
5. **Reimportar:** subir otra vez el mismo PDF se rechaza.
6. **OCR:** repite el paso 2 con `imaginaria-tarjeta-escaneado.pdf` en otra tarjeta. La importación avisa que se
   leyó con OCR y marca las líneas dudosas con «Revisar: lectura dudosa».
7. **Genérico:** sube `norte-tarjeta-texto.pdf` a una tarjeta de un banco sin perfil. Se lee con el perfil
   genérico, que pide revisar todas las líneas.
8. **Unir lo capturado:** captura a mano un gasto con el importe y la fecha de una línea del estado de cuenta, y
   luego importa. La vista previa propone unirlo en lugar de duplicarlo.

### 3. Resultado de las comprobaciones

Se corrieron sobre el estado final del código el 16 de diciembre de 2026.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 KONTO_REQUIRE_OCR=1 go test ./...` | Los 20 paquetes con pruebas pasan, incluidas las de integración y las de OCR con Poppler y Tesseract. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 29 archivos, 371 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript de 554 kB (156 kB comprimido) y CSS de 28 kB. Vite avisa que el JavaScript pasa de 500 kB (ver pendientes). |
| `scripts/e2e.sh` | Pasan las siete pruebas con el binario 0.6.0: las de las etapas 1 a 5 y `TestImportsAcceptance`. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

| Criterio | Dónde se comprueba |
| --- | --- |
| Un pago estimado se ve como «Estimado» en todas las pantallas y en el aviso, se puede corregir, y la importación lo reemplaza. | `TestEstimatePayments`, `TestCompletePeriodKeepsConfirmedPayments`, `TestCardPaymentSources`, el aviso en `internal/notify/compose_test.go`, `cards.test.tsx` y, el reemplazo, `TestStatementConfirm` y `TestImportsAcceptance`. |
| Un superadministrador sin cliente ve solo el panel. | `App.test.tsx` («el superadministrador sin cliente ve solo el panel»). |
| Los tres formatos sintéticos se leen completos y con los totales cuadrados, en texto y en OCR, con las líneas dudosas resaltadas. | `TestProfilesReadSyntheticStatements` (seis casos), `TestExtractOCR`, el caso escaneado de `TestStatementProfiles` (por el worker) e `imports.test.tsx` («Revisar: lectura dudosa»). |
| El genérico lee los movimientos de los PDF sintéticos de texto, con su aviso de revisión. | `TestGenericReadsSyntheticStatements`. |
| Desde el probador se crea un perfil nuevo sin tocar código. | `TestStatementProfiles`, `profiles.test.tsx` y `TestImportsAcceptance`, donde root crea y publica el perfil por la API del probador. |
| Un movimiento importado sin categoría queda en «Por identificar» con origen «Estado de cuenta». | `TestToIdentifyInbox`, `TestImportsAcceptance` e `identify.test.tsx`. |
| Ningún PDF real se agregó al repositorio. | `*.pdf` está en `.gitignore` y `git add --dry-run -A .` no lista ningún PDF (sección 4). |

Pruebas del paso 16: reimportar el mismo archivo se rechaza (`TestStatementUploadAndQueue` y
`TestImportsAcceptance`). Un periodo encimado no duplica: la línea ya importada se omite (`TestStatementReconciliation`,
`TestLinkStatementLine`). Un gasto capturado a mano se une con su línea (`TestStatementReconciliation` y
`TestStatementConfirm`).

**Revisión independiente** (paso 16 del prompt). Un agente revisó, sin ver mis conclusiones, la importación, la
conciliación, la confirmación, la bandeja, los perfiles, las rutas y la migración `0010`. Cada hallazgo se
comprobó aquí, contra el código. Todos eran reales y se corrigieron (D-074):

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| Con un reinicio rápido del worker (menos de 10 minutos), una importación cortada se quedaba «En proceso» hasta el siguiente arranque, sin poder descartarse ni volver a subirse. | Alta. | El worker revisa la cola al arrancar y cada minuto. Cada importación tiene 8 minutos como máximo, menos que los 10 que la dan por interrumpida, así que nunca se devuelve una que se sigue leyendo. |
| Importar otra vez el mismo corte (otro archivo, mismas líneas) ponía en cero los intereses y comisiones del periodo. | Media. | Se quedan los del periodo si la importación no trae ninguno. Prueba nueva. |
| Mover de cuenta un movimiento importado, o restaurar uno cuya línea volvió a entrar con otra importación, daba error 500. | Media. | Ahora son un error en la cuenta y un conflicto, con un mensaje que explica por qué. Prueba nueva. |
| Una línea con «Sin categoría» y persona entraba confirmada. Un pago sin persona habría ido a «Por identificar», donde no se puede identificar. | Media. | «Sin categoría» entra «Por identificar», con la regla de la bandeja; el pago entra confirmado. Se ajustaron D-071 y D-072. Prueba nueva. |
| Una moneda que Konto no tiene (GBP) o un código mal leído por el OCR tumbaba toda la importación. | Media. | La línea entra con su importe en pesos y el original en la descripción. Prueba nueva. |
| Al terminar con error una importación que ya estaba en revisión, se programaba el borrado de su PDF. | Baja. | La función de la base ya no toca el archivo si no cambió el estado (en la `0010`, aún no publicada). Caso nuevo en la prueba de la cola. |
| Un año mal leído en la fecha de corte (2062) generaba cientos de periodos futuros al confirmar. | Baja. | La fecha de corte no puede pasar de hoy más 7 días, ni al corregir el resumen ni al confirmar. Prueba nueva. |
| Si quien subió el archivo perdía el permiso mientras se leía, el fallo decía «error de Konto». | Baja. | Ahora dice que ya no puede capturar en el espacio. |

Las cinco correcciones de la confirmación se quitaron una por una, y en cada caso la prueba nueva falló. El revisor
dio por buenos:

- El aislamiento entre espacios y clientes: toda importación se busca por su espacio.
- Los roles: el Lector solo lee, y el Editor no puede apuntar una unión al movimiento que quiera.
- Las carreras al confirmar, descartar y volver a conciliar: bloqueo de la fila y revisión del estado.
- El probador: cada texto es de quien lo subió, con 10 como máximo y una hora.
- Los topes de tamaño de las peticiones.

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.6.0 -m "Konto 0.6.0: importación de estados de cuenta con perfiles y OCR"
git push origin main
git push origin v0.6.0
```

`git add -A .` también registra un archivo borrado: `docs/etapas/ETAPA_06_importacion_pdf.md`, que sustituiste por
la versión 2 del prompt. Esta etapa agrega las migraciones `0009` y `0010`.

El repositorio es público. Se comprobó:

- Con `git add --dry-run -A .` (152 entradas), que no entra nada de `.local/`, `bin/`, `web/dist/` ni
  `web/node_modules/`.
- No entra ningún PDF: `*.pdf` está en `.gitignore`, las pruebas generan los sintéticos en memoria y
  `scripts/gen-statements` los escribe en `.local/`.
- En los archivos que entran no hay llaves de `age` ni privadas de otro tipo, contraseñas, correos reales ni
  números de tarjeta o RFC. Las terminaciones de plástico y los bancos de `testdata/` y de la documentación son
  inventados.
- No hay estados de cuenta, CFDI ni datos financieros reales.

Archivos que conviene revisar antes del commit:

- `migrations/0009_origen_de_pagos_de_tarjeta.sql` y `migrations/0010_importacion_de_estados_de_cuenta.sql`, en
  especial los permisos, la seguridad por fila y las funciones que corren como dueño
  (`konto_link_statement_line` y las de la cola).
- `docs/DECISIONS.md`, de D-062 a D-074.
- `docs/PERFILES_DE_LECTURA.md`.
- `internal/ledger/imports.go`, `reconcile.go`, `import_review.go` e `identify.go`; `internal/importer/`;
  `internal/profiles/`; `internal/files/`.
- `deploy/systemd/konto-test-maintenance.service` y `konto-test-worker.service`, y las secciones de Poppler,
  Tesseract y `KONTO_DATA_DIR` de `docs/DEPLOY_TEST_UBUNTU_24_04.md`.
- `web/src/pages/imports/`, `web/src/pages/identify/` y `web/src/pages/admin/profiles/`.

Mensaje de commit sugerido:

```
Etapa 6: importación de estados de cuenta con perfiles y OCR

- Origen del pago mínimo y del pago para no generar intereses:
  estimado, capturado o del estado de cuenta (migración 0009).
- El superadministrador sin cliente ve solo el panel.
- PDF cifrados en disco y borrados por el mantenimiento.
- Extracción con pdftotext y OCR con Tesseract; PDF sintéticos.
- Perfiles de lectura con versiones, lector genérico y cola de
  importaciones en el worker (migración 0010).
- Conciliación con lo capturado, vista previa y confirmación que
  actualiza el periodo de la tarjeta.
- Bandeja Por identificar, uno por uno y por lote.
- Perfiles y probador en vivo en el panel; guía de perfiles.
- Correcciones de la revisión independiente: cola, comisiones al
  reimportar, monedas fuera del catálogo y fecha de corte.
- Guía de despliegue con Poppler y Tesseract; versión 0.6.0.
```

Etiqueta sugerida: `v0.6.0`.

### 5. Pendientes y dudas

Dudas resueltas en esta etapa:

- **El superadministrador sin cliente** ve solo el panel (D-063).
- **El mantenimiento y el respaldo como root con restricciones:** aceptado (D-064).
- **La llave de reserva de los respaldos:** por ahora una sola llave (D-065).

Dudas para ti (ninguna bloquea el commit):

- **¿Dónde va la copia de los respaldos fuera del VPS?** Sigue pendiente.
- **El proveedor de correo** para el VPS sigue pendiente.
- **El tamaño del frontend:** el JavaScript pasó de 500 kB y Vite lo avisa. Con 156 kB comprimido carga bien,
  pero conviene partirlo por secciones (el panel, por ejemplo, solo lo usa el superadministrador). ¿Lo hago en la
  etapa 7 o lo dejamos para después de la etapa 8?

Pendientes:

- **Probar en el VPS** (después de la etapa 8): la importación con el Poppler y el Tesseract de Ubuntu, el borrado
  de PDF por el mantenimiento con `CAP_DAC_OVERRIDE`, y lo que ya estaba pendiente (respaldo cifrado con el
  `age` 1.1.1, `systemd-analyze`, `flock`, HTTPS y la app en los teléfonos).
- **Tus perfiles de bancos reales:** se crean en el panel con tus estados de cuenta, ya en el VPS. Los PDF que
  uses en el probador no se guardan.

Siguiente etapa: `docs/etapas/ETAPA_07_cfdi.md` (CFDI, versión 0.7.0).

## Etapa 7 — CFDI y frontend por secciones

- Estado: terminada el 16 de diciembre de 2026. La instalación en el VPS sigue pospuesta hasta después de la
  etapa 8.
- Inicio: 16 de diciembre de 2026.
- Versión: 0.7.0.
- Prompt: `docs/etapas/ETAPA_07_cfdi_v2.md`, que sustituye a `ETAPA_07_cfdi.md`. Decisiones de la etapa: D-075 a
  D-077 en `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **Ajustes de la etapa 6** (D-075):
  - Las dos correcciones de D-074 que no tenían prueba ya la tienen. `TestStatementQueueRevisitedWhileRunning`
    comprueba que una importación cortada vuelve a la cola en una revisión periódica, no solo al arrancar.
    `TestStatementReadAccessLost` comprueba que, si quien subió el archivo pierde el permiso mientras se lee, el
    fallo dice que ya no puede capturar en el espacio. Con cada corrección quitada a mano, su prueba falla.
  - El frontend se carga por secciones con `React.lazy`. El paquete inicial lleva solo el acceso, las guardias, el
    marco de la app y lo común. Cada sección (tablero, movimientos, cuentas, tarjetas, importación, configuración,
    Mi cuenta, captura, ingresos, CFDI y el panel) baja su propio archivo al abrirla.
  - Mientras baja una sección se ve «Cargando la sección…». Si no se puede bajar, se explica y se ofrece
    «Reintentar», que recarga la página. El menú siempre queda a la mano.
  - El service worker guarda cada sección, así que la app sigue abriendo sin conexión.
  - El tablero queda listo para las gráficas de la etapa 8: se importan solo desde su sección.
- **Tamaño del frontend** (comprimido con gzip, que es lo que viaja):

  | Archivo | Antes | Después |
  | --- | --- | --- |
  | JavaScript inicial (`index-*.js`) | 553.73 kB (157.20 kB) | 307.18 kB (96.40 kB) |
  | CSS | 28.14 kB (5.87 kB) | 28.62 kB (5.97 kB) |
  | Aviso de Vite de más de 500 kB | Sí | No |

  Cada sección (sin contar los trozos chicos que comparten, de 0.2 a 5 kB, que Vite baja junto con ella):

  | Sección | Tamaño | Comprimido |
  | --- | --- | --- |
  | Captura rápida | 5.66 kB | 2.02 kB |
  | Tablero | 5.92 kB | 2.20 kB |
  | Ingresos | 7.75 kB | 2.87 kB |
  | Cuentas | 13.33 kB | 4.11 kB |
  | Mi cuenta | 13.82 kB | 4.36 kB |
  | Movimientos | 22.81 kB | 7.04 kB |
  | Tarjetas | 23.57 kB | 6.82 kB |
  | CFDI (nueva) | 24.35 kB | 7.19 kB |
  | Importación y «Por identificar» | 29.95 kB | 8.95 kB |
  | Configuración del espacio y del cliente | 45.52 kB | 11.74 kB |
  | Panel del superadministrador | 55.54 kB | 15.45 kB |

  La página de acceso baja ahora 96 kB comprimidos en lugar de 157 kB, aunque la app ya tiene una sección más.
- **RFC del espacio** (D-076, D-077): pestaña «RFC» en la configuración del espacio (`/espacio/rfc`). El Titular
  agrega y quita los RFC del espacio y los demás miembros los ven. Se valida el formato del SAT y se rechazan los
  RFC genéricos.
- **Lector de CFDI** (`internal/cfdi`): lee CFDI 4.0 y 3.3 con `encoding/xml`, con sus complementos de pago 1.0 y
  2.0. Los importes se calculan sin redondeos de punto flotante. Un archivo que no es CFDI, o que no está timbrado,
  da un mensaje claro.
- **Subida** (D-077):
  - Uno o varios XML, o un ZIP, hasta 200 XML y 20 MB por subida.
  - Cada archivo dice su resultado: nuevo, repetido (mismo UUID), error (con el motivo) u omitido. Omitido es un
    archivo que no es XML dentro de un ZIP, como el PDF de la factura.
  - Cada XML se guarda cifrado con `internal/files` y nunca se borra (la base lo impide). Se puede descargar el
    original desde el detalle.
- **Clasificación** (D-077): emitido si el emisor es un RFC del espacio, recibido si lo es el receptor. Si no
  coincide ninguno, se pregunta con «Lo emití» o «Lo recibí». Al agregar un RFC se clasifican los CFDI que lo
  esperaban.
- **Liga con movimientos** (D-076, D-077):
  - El detalle del CFDI propone movimientos del mismo importe a ±10 días y los liga con un clic. También se puede
    buscar otro movimiento, o crear el ingreso o gasto desde el CFDI, marcado como de negocio, con su tipo de cambio
    si viene en otra moneda.
  - Una factura PPD queda pendiente hasta que sus complementos de pago la saldan. El dinero se liga en cada
    complemento.
  - Un CFDI cancelado o ajeno se puede ignorar y después regresar a pendiente.
  - El detalle del movimiento enlaza a su CFDI, y el CFDI a su movimiento. Borrar el movimiento suelta el CFDI.
- **Vista de CFDI** (`/cfdi`, en el menú de finanzas): lista con filtros por mes, sentido, estado y tipo, en
  tabla en la computadora y en tarjetas en el celular. Arriba, los totales del mes de emitidos y recibidos
  (subtotal, impuestos, retenciones y total en pesos), y cuántos quedan pendientes o sin sentido.
- **Modelo** (migración `0011`, D-076): `space_tax_ids`, `cfdi_documents` y `cfdi_payments`, con seguridad por fila
  por espacio. Un disparador revisa que el movimiento ligado esté vivo y sea del mismo espacio (código `KT012`).
- **CFDI sintéticos:** `internal/synth` arma los XML de prueba con RFC, nombres y UUID inventados. Están en
  `testdata/cfdi/` para probar a mano, y una prueba revisa que sigan iguales a los que genera
  `go run ./scripts/gen-cfdi`.
- **Revisión visual en Chrome** (390 × 844 y 1280 × 900, claro y oscuro): se corrigieron los valores
  desalineados de los totales en el celular y los nombres y el UUID que se partían a media palabra en el detalle.
- **Correcciones de la revisión independiente** (D-078, sección 3): complementos ignorados, subidas a la vez,
  permiso antes de descomprimir, tope de importes y tipo de un movimiento ligado.
- **Pruebas:**
  - 399 funciones de prueba en Go (eran 372) y 389 pruebas de Vitest en 32 archivos (eran 371 en 29).
  - `TestCFDIAcceptance` es nueva, de punta a punta.

Lo que quedó fuera y por qué:

- **Validar los CFDI ante el SAT y calcular impuestos:** fuera del alcance del prompt. Konto lee el XML y confía en
  el timbre.
- **Un movimiento con varios CFDI:** un depósito que paga dos facturas PUE solo se liga con una (D-076). Para las
  facturas que se pagan juntas conviene la PPD con su complemento.
- **Un complemento de pago en otra moneda en una cuenta en pesos:** no se guarda su tipo de cambio, así que solo
  entra en una cuenta de su moneda (D-077).
- **Instalación en el VPS:** después de la etapa 8.

### 2. Cómo probarlo a mano

En la Mac, con la base local. Si tu `konto_dev` ya tenía la migración `0011` de una sesión anterior, ya tiene el
disparador `KT012`: se aplicó a mano en esta sesión.

```
scripts/dev-db.sh start
scripts/build.sh
bin/konto migrate
bin/konto api       # terminal 1
bin/konto worker    # terminal 2
```

Los archivos de prueba están en `testdata/cfdi/`. El espacio de ejemplo es de «Rosa Robles Pérez», con RFC
`ROPR800101ZZ9`.

1. **RFC** (como Titular): en «Espacio → RFC», agrega `ROPR800101ZZ9`.
2. **Depósito:** en una cuenta en pesos, captura un ingreso de $11,600.00 el 6 de noviembre de 2026.
3. **Subir:** en «CFDI», elige «Subir CFDI» y sube juntos `lote-noviembre.zip`, `no-es-cfdi.xml` y
   `sin-timbre.xml`. El resultado dice 6 nuevos, 1 repetido (la copia dentro del ZIP) y 2 errores con su motivo.
4. **Totales:** la lista de noviembre de 2026 muestra Emitidos $30,666.67 y Recibidos $3,161.00 (la nota de crédito
   resta y la factura en dólares cuenta con su tipo de cambio), y avisa de 1 CFDI sin sentido.
5. **Sin sentido:** abre el de «EMPRESA AJENA». Pregunta si lo emitiste o lo recibiste; elige «Ignorar». Deja de
   contar y se puede regresar a pendiente.
6. **PUE:** abre la factura de $11,600.00. Propone el depósito del paso 2: «Ligar». El detalle del movimiento
   muestra ahora el enlace «CFDI».
7. **PPD:** la factura de $19,066.67 dice que queda pendiente hasta sus complementos. Sube `pago-ppd.xml`: la
   factura pasa a «Ligado», saldada por su complemento, y el complemento ofrece «Crear un ingreso» del 2 de
   diciembre.
8. **Crear el movimiento:** en la factura recibida en dólares, elige «Crear un gasto» en una cuenta en pesos.
   Entra por $2,001.00, con US$116.00 como importe original y marcado como de negocio.
9. **Repetidos:** sube otra vez el ZIP: todos salen repetidos.
10. **Secciones:** con las herramientas del navegador (pestaña «Red»), entra a `/entrar`: solo baja `index-*.js`.
    Al abrir «Tarjetas» baja `cards-*.js`. Recarga directo en `/cfdi`: abre igual. Sin conexión, la app sigue
    abriendo las secciones ya visitadas.
11. **Celular:** en la vista de 390 de ancho, la lista de CFDI se ve en tarjetas.

### 3. Resultado de las comprobaciones

Se corrieron sobre el estado final del código el 16 de diciembre de 2026.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 KONTO_REQUIRE_OCR=1 go test ./...` | Los 21 paquetes con pruebas pasan, incluidas las de integración y las de OCR. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 32 archivos, 389 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript inicial de 307 kB (96 kB comprimido), sin aviso de Vite. |
| `scripts/e2e.sh` | Pasan las ocho pruebas con el binario 0.7.0: las de las etapas 1 a 6 y `TestCFDIAcceptance`. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

| Criterio | Dónde se comprueba |
| --- | --- |
| Las dos correcciones de la etapa 6 tienen prueba, y cada una falla sin su corrección. | `TestStatementQueueRevisitedWhileRunning` y `TestStatementReadAccessLost` (D-075). |
| El paquete inicial es más chico, Vite no avisa y las secciones no se rompen al navegar ni al abrirlas directo. | La tabla de tamaños de la sección 1, `LazySection.test.tsx`, `build/serviceWorker.test.ts`, `TestCFDIAcceptance` (`/entrar` no pide secciones) y la revisión en Chrome. |
| Un ZIP con emitidos, recibidos y repetidos se clasifica, y los repetidos se reportan. | `TestCFDIUploadBatch` y `TestCFDIAcceptance`. |
| Una PUE se liga con su movimiento. | `TestCFDILinkPUE` y `TestCFDIAcceptance`. |
| Una PPD queda pendiente hasta su complemento. | `TestCFDIPaymentComplement`, `TestCFDIPaymentSettlement` y `TestCFDIAcceptance`. |
| Los totales del mes coinciden con los XML. | `TestCFDIUploadBatch` (subtotal, impuestos, retenciones y total de noviembre) y `TestCFDIAcceptance`. |

**Revisión en Chrome** (paso 12). En 390 × 844 y 1280 × 900, en tema claro y oscuro, con datos sintéticos:

- Se abrieron directo 22 pantallas: tablero, movimientos, captura, tarjetas, cuentas, ingresos, importaciones,
  «Por identificar», CFDI por mes y todos, cinco detalles de CFDI, un movimiento con CFDI, RFC, miembros,
  bitácora, cliente, Mi cuenta y «Más». También la recarga de un detalle y los diálogos de subida y de crear
  gasto.
- Todas cargan su sección, con título, sin desbordes y sin errores.
- La navegación con clics y el botón «atrás» funcionan entre secciones.
- `/entrar` solo pide `index-*.js`.
- Se corrigieron dos detalles de estilo (sección 1).

**Revisión independiente** (paso 12). Un agente revisó la etapa sin ver mis conclusiones: la migración `0011`, el
lector, la subida, las acciones, las rutas y las pantallas. Cada hallazgo se comprobó aquí, contra el código.
Todos eran reales y se corrigieron (D-078):

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| Un complemento de pago ignorado (cancelado) seguía saldando su factura PPD, que se quedaba «Ligada». | Media. | Un complemento ignorado ya no cuenta, ni en la base ni en el detalle. Ignorarlo regresa la factura a pendiente; restaurarlo la vuelve a saldar. La pantalla lo marca «ignorado». |
| Dos subidas al mismo tiempo, una con la factura y otra con su complemento, perdían para siempre la relación del pago con su factura. | Media. | Las subidas y acciones de CFDI de un espacio se atienden una tras otra, con un candado de la base. |
| El ZIP se descomprimía y los XML se leían antes de revisar el permiso. El máximo de 200 XML se revisaba hasta terminar el ZIP. | Media. | El permiso se revisa primero (quien solo consulta recibe 403), y el máximo se cuenta dentro del ZIP. |
| Un XML manipulado con importes enormes tumbaba toda la subida con un error 500. | Baja. | Ningún importe pasa de 10,000,000,000.00, tampoco convertido a pesos. El archivo sale con su error y los demás se guardan. |
| La API dejaba ignorar una PPD saldada. | Baja. | Ahora es un conflicto que manda a ignorar el complemento. |
| Un movimiento ligado se podía cambiar de ingreso a gasto, y el CFDI quedaba ligado al revés. | Baja. | El tipo queda fijo mientras tenga CFDI; el importe sí cambia. |
| Si el proceso muere a media subida, el XML cifrado queda en disco sin registro. | Baja. | Pendiente: igual pasa con los PDF de la etapa 6 (sección 5). |

Cada corrección se quitó una por una, y en cada caso su prueba nueva falló. Son diez casos, entre ellos
`TestCFDIUploadLimits`, `TestCFDIUploadsTakeTurns`, `TestExpandStopsAtMaxFiles` y casos nuevos en
`TestCFDIPaymentComplement`, `TestCFDILinkPUE`, `TestRejected` y `TestCFDIPaymentSettlement`. El revisor dio por
buenos:

- La seguridad por fila y los permisos por columna de las tablas nuevas.
- El disparador `KT012`: no deja ver datos de otro espacio y cierra la carrera con un borrado.
- La descarga del XML.

### 4. Pasos para el propietario

**La etapa 6 sigue sin commit.** La etapa 7 se construyó encima, en el mismo árbol de trabajo, y varios archivos
tienen cambios de las dos etapas (por ejemplo `routes.go`, `App.tsx` y `labels.ts`). Separarlas ahora pediría
partir archivos a mano. Por eso propongo un solo commit para las dos etapas, con la etiqueta `v0.7.0`. No
habría `v0.6.0` porque el código dice 0.7.0; la etapa 6 queda descrita en este archivo. Si prefieres dos commits,
dímelo y te preparo la lista de archivos de cada uno.

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.7.0 -m "Konto 0.7.0: estados de cuenta, CFDI y frontend por secciones"
git push origin main
git push origin v0.7.0
```

`git add -A .` también registra dos archivos borrados: `docs/etapas/ETAPA_06_importacion_pdf.md` y
`docs/etapas/ETAPA_07_cfdi.md`, que sustituiste por la versión 2 de cada prompt. Entran las migraciones `0009`,
`0010` y `0011`.

El repositorio es público. Se comprobó:

- Con `git add --dry-run -A .` (227 entradas), que no entra nada de `.local/`, `bin/`, `web/dist/` ni
  `web/node_modules/`, ni ningún PDF.
- Los únicos XML y ZIP son los de `testdata/cfdi/`, generados por `scripts/gen-cfdi` con RFC de homoclave «ZZ»,
  nombres y UUID inventados. `*.xml` y `*.zip` están en `.gitignore` salvo esa carpeta.
- En los archivos que entran no hay llaves privadas ni contraseñas. `AGE-SECRET-KEY` solo aparece en la
  documentación, como explicación. Los correos son de `example.test` y `ejemplo.test`, y el dominio
  `sicrat.com` es el tuyo, que ya estaba en el repositorio.
- No hay estados de cuenta, CFDI ni datos financieros reales.

Archivos que conviene revisar antes del commit (además de los de la etapa 6, en su sección):

- `migrations/0011_cfdi.sql`: la seguridad por fila, los permisos por columna, `konto_cfdi_settled` y los dos
  disparadores (el que suelta el CFDI al borrar el movimiento y el de `KT012`).
- `docs/DECISIONS.md`, de D-075 a D-078.
- `internal/cfdi/`, `internal/ledger/cfdi.go`, `cfdi_upload.go`, `cfdi_actions.go` y `tax_ids.go`, e
  `internal/httpapi/handlers_cfdi.go`.
- `web/src/sections/`, `web/src/lazyPages.ts`, `web/src/components/LazySection.tsx` y
  `SectionErrorBoundary.tsx`.
- `web/src/pages/cfdi/` y `web/src/pages/space/TaxIdsPage.tsx`.

Mensaje de commit sugerido:

```
Etapas 6 y 7: estados de cuenta, CFDI y frontend por secciones

- Etapa 6: origen de los pagos de tarjeta (migración 0009), PDF
  cifrados, extracción con pdftotext y OCR, perfiles de lectura
  con probador, cola de importaciones (migración 0010),
  conciliación, vista previa y bandeja Por identificar.
- Pruebas de las dos correcciones de la etapa 6 sin prueba.
- Frontend cargado por secciones con React.lazy: el inicial baja
  de 157 a 96 kB comprimido y Vite ya no avisa.
- RFC del espacio y CFDI 4.0 y 3.3 con complementos de pago
  (migración 0011); XML cifrados que no se borran.
- Subida de XML y ZIP con resultado por archivo, clasificación
  por RFC, liga con movimientos y PPD saldada por complementos.
- Vista de CFDI con filtros y totales del mes; enlace entre el
  CFDI y su movimiento.
- Correcciones de la revisión independiente: complementos
  ignorados, subidas a la vez, permisos y tope de importes.
- CFDI sintéticos en testdata/cfdi; versión 0.7.0.
```

Etiqueta sugerida: `v0.7.0`.

### 5. Pendientes y dudas

Duda resuelta en esta etapa:

- **El tamaño del frontend:** se partió por secciones en esta etapa, como pedía el prompt (D-075).

Dudas para ti (ninguna bloquea el commit):

- **¿Un commit para las etapas 6 y 7, o dos?** Recomiendo uno (sección 4).
- **¿Dónde va la copia de los respaldos fuera del VPS?** Sigue pendiente.
- **El proveedor de correo** para el VPS sigue pendiente.

Pendientes:

- **Archivos cifrados huérfanos:** si el proceso muere entre guardar un archivo y confirmar la transacción, queda
  en disco sin registro. Pasa con los XML y con los PDF. No se ve desde Konto; un barrido en `konto maintenance`
  queda para una etapa posterior (D-078).
- **Un depósito que paga dos facturas PUE** solo se liga con una (D-076).
- **Probar en el VPS** (después de la etapa 8): la subida de CFDI con el tope de 20 MB de Nginx, y lo que ya
  estaba pendiente de las etapas 4 a 6.

Siguiente etapa: `docs/etapas/ETAPA_08_analisis_y_topes.md`.

## Etapa 8 — Facturas con varios pagos, recurrentes, gasto hormiga, fugas, tablero, topes y avisos

- Estado: terminada el 17 de diciembre de 2026. Sigue la etapa de cierre: instalación en el VPS, producción en
  `konto.sicrat.com` y versión 1.0.0. Su prompt se escribe después de esta etapa.
- Inicio: 17 de diciembre de 2026.
- Versión: 0.8.0.
- Prompt: `docs/etapas/ETAPA_08_analisis_y_topes_v2.md`, que sustituye a `ETAPA_08_analisis_y_topes.md`. Decisiones
  de la etapa: D-079 a D-085 en `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **Facturas con varios pagos y pagos con varias facturas** (parte A, D-079, migración `0012`):
  - Una factura se paga con uno o varios movimientos, y un movimiento paga una o varias facturas. Cada liga guarda
    lo aplicado en la moneda de la factura, lo que toma del movimiento en la moneda de su cuenta y la equivalencia.
  - Estados de la factura: pendiente, pagada en parte, pagada (saldo cero) e ignorada. El detalle muestra el saldo
    y cada pago; la lista de CFDI filtra «Pagada en parte».
  - «Repartir entre facturas», en el detalle del movimiento: Konto propone cuánto va a cada factura, primero las
    más viejas, y se corrige antes de guardar. Una liga no pasa del saldo de la factura ni de lo libre del
    movimiento; la base lo vuelve a revisar para que dos sesiones no se crucen.
  - Complementos de pago: cada `ImpPagado` se aplica a su factura. El complemento propone el movimiento de su pago
    y liga todas sus líneas en un paso, también en otra moneda, con la `EquivalenciaDR` del complemento.
  - Si el saldo anterior de un complemento no cuadra con lo que Konto esperaba, la factura lo avisa sin bloquear.
    Un complemento que no cumple las reglas de la guía del SAT se guarda, no cuenta para el saldo y la pantalla
    dice por qué.
  - Las ligas de la etapa 7 se copian a las nuevas al migrar. Un complemento en dólares ya puede crear su
    movimiento en una cuenta en pesos (antes no se guardaba su tipo de cambio).
- **Barrido de archivos huérfanos** (parte B, D-080): `konto maintenance` borra de `uploads/` los archivos
  cifrados sin registro vivo y los temporales de una escritura que no terminó, solo si tienen más de 24 horas. A lo
  más 1,000 por corrida; los demás archivos y carpetas no se tocan.
- **Recurrentes** (D-081, migración `0013`): el worker busca cada día, por espacio, cargos que se repiten en el
  mismo comercio y cuenta: semanal, quincenal, mensual, bimestral, trimestral y anual, con tolerancia en la fecha
  y en el importe. Lo que encuentra queda sugerido; la Titular lo confirma, lo ignora o lo termina, y puede dar de
  alta una serie a mano (renta, colegiaturas). «Buscar recurrentes ahora» no espera al worker.
- **Gastos fijos** (`/gastos-fijos`): las series confirmadas y las compras a meses, el total mensual comprometido y
  su peso frente al ingreso esperado; abajo, lo sugerido por confirmar y lo terminado o ignorado.
- **Gasto hormiga** (D-082): los gastos de menos del umbral del espacio ($200.00 de entrada; de $1 a $10,000, en
  «Configuración del espacio → General»), por categoría, contra el promedio de los tres meses anteriores.
- **Fugas del mes** (`/fugas`): dinero sin registrar, intereses y comisiones, gasto hormiga, recurrentes nuevos,
  categorías arriba de su promedio y lo que falta identificar.
- **Tablero principal** (Inicio, D-083), que sustituye al provisional de la etapa 3:
  - Arriba, el saludo con accesos rápidos (capturar, subir estado de cuenta, «Por identificar»), los pagos de
    tarjeta y los compromisos fijos del mes.
  - Filtros: mes por mes o entre dos fechas (hasta 366 días), persona, cuenta y negocio o personal.
  - Resumen con ingresos, gastos, diferencia y lo no registrado, cada uno contra el periodo anterior.
  - Gasto por categoría, por persona y por cuenta; evolución de seis meses por categoría; negocio contra personal;
    lo facturado en el periodo y lo pendiente de cobro.
  - Gráficas en SVG propio, sin biblioteca, de un solo tono validado en claro y oscuro. Las líneas se leen con el
    puntero o con las flechas del teclado, y las mismas cifras están en una tabla plegada.
- **Topes** (`/topes`, D-081, D-082): uno por categoría de gasto (con sus subcategorías), con su barra de avance.
  Aviso por correo al porcentaje elegido (80 % de entrada) y al 100 %, una vez por mes, umbral y Titular. El
  worker revisa cada 5 minutos.
- **Avisos** (D-082): recurrente nuevo, que subió de precio o que no llegó; resumen semanal los lunes desde las
  7:00 en la zona del espacio. «Mis avisos» trae los cuatro tipos (pago de tarjeta, topes, recurrentes y resumen
  semanal), cada uno con su interruptor por espacio.
- **Rendimiento** (D-084): con 15,928 movimientos sintéticos en 36 meses, la consulta más lenta del análisis tarda
  64 ms (el tablero de un año) y la lista de movimientos 124 ms. No hicieron falta índices ni vistas
  materializadas.
- **Tamaño del frontend** (comprimido con gzip):

  | Archivo | Al cerrar la etapa 7 | Ahora |
  | --- | --- | --- |
  | JavaScript inicial (`index-*.js`) | 307.18 kB (96.40 kB) | 308.53 kB (96.82 kB) |
  | CSS inicial | 28.62 kB (5.97 kB) | 28.94 kB (6.01 kB) |
  | Tablero: JavaScript (`dashboard-*.js`) | 5.92 kB (2.20 kB) | 19.44 kB (6.47 kB) |
  | Tablero: CSS (`dashboard-*.css`) | No tenía | 3.21 kB (1.00 kB) |

  El JavaScript inicial creció 1.35 kB (0.42 kB comprimido) por el menú, los íconos y la carga de las tres secciones
  nuevas (Gastos fijos, Fugas del mes y Topes). Las gráficas no suman nada al paquete inicial: van completas en la
  sección del tablero, y su entrada en el mapa de precarga son 70 bytes. El CSS inicial creció por los estilos
  compartidos de las pantallas nuevas (barras de avance y renglones con importe).
- **Revisión visual en Chrome** (390 × 844 y 1280 × 900, claro y oscuro): se corrigieron la altura de la
  evolución por categoría, el globo que tapaba el punto, el importe partido en «Fugas», los accesos rápidos
  vacíos de quien solo consulta y el periodo anterior de un rango de meses completos.
- **Correcciones de la revisión independiente** (D-085, sección 3): la migración `0014` cierra en la base nueve
  casos que solo se alcanzaban con SQL propio, la API valida la fecha de las series manuales y los avisos de un
  espacio archivado, y Nginx limita toda la API.
- **Pruebas:**
  - 442 funciones de prueba en Go (eran 399) y 422 pruebas de Vitest en 37 archivos (eran 389 en 32).
  - `TestAnalysisAcceptance` es nueva, de punta a punta, y `TestCFDIAcceptance` suma los pasos de la parte A.
  - `TestAnalysisPerformance` mide el análisis con la historia sintética de tres años.

Lo que quedó fuera y por qué:

- **Instalación en el VPS, producción y 1.0.0:** van en la etapa de cierre, según el prompt.
- **Recharts u otra biblioteca de gráficas:** no hizo falta (D-083). Las gráficas son barras y líneas de un tono,
  y dibujarlas a mano dejó todo el control del color y la accesibilidad sin sumar paquetes.
- **Movimientos marcados como de una serie:** no hay columna; la serie son los gastos de su comercio y cuenta
  (D-081). Corregir el comercio de un movimiento lo saca de la serie sin más pasos.
- **Aviso de tope en el momento de guardar el gasto:** sale del worker a más tardar 5 minutos después, para que la
  captura y la importación no esperen al correo (D-082).
- **El resumen semanal de un lunes en que el worker no corrió** no se manda después (D-082).

### 2. Cómo probarlo a mano

En la Mac, con la base local y **en un espacio de prueba**, no en tus datos reales. `bin/konto migrate` aplica la
`0012` y la `0013`. Si tenías CFDI ligados de la etapa 7, siguen ligados después de migrar.

```
scripts/dev-db.sh start
scripts/build.sh        # corre npm ci porque cambió package-lock.json
bin/konto migrate
bin/konto api       # terminal 1
bin/konto worker    # terminal 2
```

Los archivos de prueba están en `testdata/cfdi/`. Las facturas son de «Rosa Robles Pérez», con RFC
`ROPR800101ZZ9`, a «Comercializadora Lince».

1. **RFC** (como Titular): en «Espacio → RFC», agrega `ROPR800101ZZ9`.
2. **Un depósito y tres facturas:** sube `emitida-tres-a.xml`, `emitida-tres-b.xml` y `emitida-tres-c.xml`
   (A-201 por $5,800.00, A-202 por $11,600.00 y A-203 por $2,320.00). Captura un ingreso de $19,000.00 el 10 de
   diciembre de 2026. En su detalle, «Repartir entre facturas» y elige las tres: propone $5,800.00, $11,600.00 y
   $1,600.00. Guarda. A-201 y A-202 quedan «Pagada»; A-203, «Pagada en parte» con saldo de $720.00.
3. **Parcialidades:** sube `emitida-parcialidades.xml` (A-210 por $34,800.00) y los tres
   `pago-parcialidad-*.xml`. La factura queda «Pagada» con saldo $0.00 y su detalle muestra los tres pagos de
   $11,600.00. Cada complemento propone su movimiento, o «Crear un ingreso».
4. **Otra moneda:** sube `emitida-pesos.xml` (A-220 por $348,000.00) y `pago-dolares.xml` (US$19,624.32). La factura
   queda «Pagada» y el pago muestra la equivalencia 17.7331.
5. **Saldo que no cuadra:** sube `emitida-saldo.xml` (A-240 por $11,600.00) y `pago-saldo-no-cuadra.xml`, que dice
   un saldo anterior de $5,800.00. La factura avisa que no cuadra y queda «Pagada en parte».
6. **Huérfanos:** crea en la carpeta de archivos uno viejo y otro de hoy, con nombre de Konto y sin registro, y
   corre el mantenimiento. Borra solo el viejo:

   ```
   set -a; source .local/config.env; set +a
   touch -t 202612010000 "$KONTO_DATA_DIR/uploads/00000000000000000000000000000001.bin"
   touch "$KONTO_DATA_DIR/uploads/00000000000000000000000000000002.bin"
   bin/konto maintenance
   ```

7. **Recurrentes:** captura tres gastos de «NETFLIX.COM» de $219.00 en la misma cuenta, hoy y hace 30 y 60 días.
   En «Gastos fijos», «Buscar recurrentes ahora» la sugiere como mensual. Mientras siga sugerida, la siguiente
   revisión del worker (cada hora, o al reiniciarlo) deja el correo «por confirmar» en la carpeta de
   `KONTO_MAIL_DIR`. Después confírmala: entra al total mensual comprometido.
8. **Gasto hormiga y fugas:** captura varios gastos de menos de $200.00 en «Comida fuera». «Fugas del mes» los
   suma en hormiga, y la serie del paso 7 sale en recurrentes nuevos. Cambia el umbral en «Espacio → General».
9. **Topes:** en «Topes», pon $1,000.00 a «Supermercado» y captura un gasto de $850.00. La barra dice 85 %, y en
   menos de 5 minutos llega un correo. Captura otro gasto chico: no llega otro aviso del 80 % este mes.
10. **Tablero:** en Inicio, cambia de mes, elige «Elegir fechas» y un rango, y filtra por persona, cuenta y negocio.
    Pasa el puntero por la evolución por categoría, o enfócala con Tab y usa las flechas; abre «Ver las cifras en
    una tabla». Entra con alguien que solo consulta: no ve los accesos rápidos.
11. **Mis avisos:** en «Mi cuenta», cada espacio trae los cuatro tipos de aviso.
12. **Secciones:** con la pestaña «Red» del navegador, `/entrar` solo baja `index-*.js`, y Inicio baja
    `dashboard-*.js` y `dashboard-*.css`.

El resumen semanal sale el lunes desde las 7:00 en la zona del espacio; a mano solo se ve si el worker corre un
lunes. Lo comprueba `TestWeeklySummary`.

### 3. Resultado de las comprobaciones

Se corrieron sobre el estado final del código el 17 de diciembre de 2026.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 go test ./...` | Los 22 paquetes con pruebas pasan, incluidas las de integración, la de rendimiento y las ocho nuevas de la `0014`. Con `KONTO_REQUIRE_OCR=1` pasan también las de OCR. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 37 archivos, 422 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript inicial de 308.53 kB (96.82 kB comprimido), sin aviso de Vite. |
| `scripts/e2e.sh` | Pasan las nueve pruebas con el binario 0.8.0, entre ellas `TestAnalysisAcceptance` (nueva) y `TestCFDIAcceptance` con los pasos de la parte A. |
| `nginx -t` con una copia del sitio | Correcto. Una ráfaga a la API recibe 429 después de 80 peticiones, y las rutas de acceso conservan su límite. |

Criterios de aceptación del prompt y dónde se comprueba cada uno:

| Criterio | Dónde se comprueba |
| --- | --- |
| Un depósito se liga con tres facturas repartiendo su importe, y cada factura muestra su saldo. | `TestCFDIAllocation`, `TestCFDIComplementThreeInvoices` y `TestCFDIAcceptance`. |
| Una factura pagada en tres parcialidades llega a saldo cero y su detalle muestra los tres pagos. | `TestCFDIInstallments` y `TestCFDIAcceptance`. |
| Un complemento de una factura en pesos pagada en dólares la salda con la equivalencia del complemento. | `TestCFDIOtherCurrency`, `TestConvertWithEquivalence` y `TestCFDIAcceptance`. |
| Un complemento con saldo anterior que no cuadra muestra un aviso. | `TestCFDIPreviousBalanceWarning` (y `TestCFDIInconsistentComplement` para el que no cumple la guía del SAT). |
| Las ligas que existían antes de esta etapa se conservan. | `TestCFDILinksMigration`: siembra con el esquema de la `0011` y migra. |
| El mantenimiento borra los huérfanos de más de 24 horas y respeta los demás. | `TestMaintenanceRemovesOrphanFiles`. |
| Con un año de datos sintéticos se detectan las suscripciones mensuales y la anual, y no un comercio irregular. | `TestRecurringDetection`, `TestDetectEachFrequency`, `TestDetectRejectsIrregular` y `TestAnalysisAcceptance`. |
| Las fugas muestran sin registrar, intereses y comisiones, hormiga, recurrentes nuevos y categorías arriba de su promedio. | `TestLeaks` y `TestAntExpenses`. |
| Un tope al 80 % envía un solo aviso en el mes. | `TestBudgetAlerts` y `TestAnalysisAcceptance` (el aviso no se repite aunque se reinicie el worker). |
| El resumen semanal llega el lunes en la zona horaria del espacio. | `TestWeeklySummary`. |
| El paquete inicial no creció por las gráficas. | La tabla de tamaños de la sección 1: las gráficas van completas en `dashboard-*.js` y `dashboard-*.css`. |

**Rendimiento** (paso 17, D-084): `TestAnalysisPerformance` corre con la suite de integración y falla si una
consulta pasa de 500 ms. La más lenta del análisis es el tablero de un año (64 ms).

**Revisión en Chrome** (paso 19). En 390 × 844 y 1280 × 900, en tema claro y oscuro, con Chrome sin ventana y una
instalación temporal con datos sintéticos:

- Pantallas: Inicio (por mes, entre fechas, con el globo de la gráfica y como Lector), «Fugas del mes», «Topes»,
  «Gastos fijos», «Espacio → General» (umbral hormiga), «Mis avisos», la lista de CFDI, una factura pagada en parte,
  la de parcialidades y un depósito ligado a tres facturas.
- Sin desplazamiento lateral ni errores de consola (solo el aviso conocido de `browsing-topics` del navegador).
- Se corrigieron cinco detalles (sección 1).

**Revisión independiente** (paso 20, D-085). Dos agentes revisaron toda la aplicación sin ver mis conclusiones:
uno la base (las 14 migraciones, la seguridad por fila, las funciones `SECURITY DEFINER` y los permisos) y otro las
~230 rutas de la API y el worker. Ninguno encontró un camino para leer o escribir datos de otro cliente, ni de un
espacio sin rol. Cada hallazgo se comprobó aquí, contra el código, y todos eran reales:

| Hallazgo | Gravedad | Qué se hizo |
| --- | --- | --- |
| Con SQL propio, un Editor creaba una importación con el XML de un CFDI; su error detenía la revisión de la cola del worker para todos los clientes. | Media. | La llave foránea exige el tipo de archivo, en importaciones y en CFDI. |
| Sin límite general de peticiones: un Lector podía pedir en un ciclo el tablero de un año y cargar la base de todos. | Media. | Nginx limita la API a 20 por segundo por IP, con ráfagas de 80. Probado con el Nginx de la Mac. |
| Con SQL propio, un Lector generaba periodos de tarjeta sin fin. | Baja. | Ningún periodo corta a más de diez años. |
| Con SQL propio, un Lector dejaba registros falsos en la historia de un movimiento. | Baja. | Solo Titular y Editor. |
| La llave del periodo de un aviso de pago mandado no incluía el espacio. | Baja. | Ahora lo incluye. |
| «Confirmada por» aceptaba a cualquier usuario, y se podían borrar las líneas de una importación confirmada. | Baja. | Lo fija la base al confirmar; las líneas confirmadas no se borran. |
| La base reconocía al titular del cliente con el cliente suspendido o sin sus dos pasos exigidos. | Baja. | Pide lo mismo que para entrar a un espacio, también en el directorio. |
| Con SQL propio, se anotaban intentos fallidos con el correo de otra persona (la bloqueaba) o se encolaba correo a cualquier dirección. | Baja. | Intentos con el correo propio; correo solo a usuarios del cliente. |
| La fecha del siguiente cargo de una serie manual no tenía rango: con una muy vieja, la detección daba miles de vueltas. | Baja. | De un año atrás a dos adelante, y nada antes de 1990 en la base. |
| Un aviso de un espacio archivado se podía cambiar. | Baja. | Ya no, como el último espacio recordado. |

Cada corrección tiene su prueba, y cada prueba falló al quitar su corrección: las ocho de
`internal/db/hardening_test.go` sin la `0014`, `TestRecurringDetection` y `TestNotificationPrefsOfArchivedSpace`.
Quedaron como están, con su motivo en D-085: que el Editor actúe sobre importaciones y CFDI que subió otra persona
(es el diseño de D-071 y D-076; ver la duda de la sección 5), la versión en `/api/v1/health` (la usa la guía de
instalación), «Buscar recurrentes ahora» sin pausa y la lista de candidatos al agregar miembros.

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git tag -a v0.8.0 -m "Konto 0.8.0: facturas con varios pagos, fugas, tablero y topes"
git push origin main
git push origin v0.8.0
```

`git add -A .` también registra:

- Tres archivos borrados: `docs/etapas/ETAPA_08_analisis_y_topes.md` (lo sustituiste por la versión 2),
  `web/src/pages/cfdi/CfdiLinkCard.tsx` y `web/src/pages/home/MonthDashboard.tsx` (el tablero provisional).
- Un archivo renombrado: `web/src/pages/home/CategoryBars.tsx` pasó a `SpendBars.tsx`.
- Tres migraciones nuevas: `0012`, `0013` y `0014`.

El repositorio es público. Se comprobó sobre el estado final:

- Con `git add --dry-run -A .` (167 entradas), que no entra nada de `.local/`, `bin/`, `web/dist/` ni `web/node_modules/`, ningún
  PDF y ninguna llave privada.
- Los únicos XML son los de `testdata/cfdi/`: 14 nuevos, generados por `scripts/gen-cfdi` con RFC de homoclave «ZZ»
  (o los genéricos del SAT), nombres y UUID inventados. `go run ./scripts/gen-cfdi` los rehace idénticos.
- Los correos son de `example.test`, `ejemplo.test` y los dominios reservados `.example` de las pruebas, más el
  ejemplo `tu@correo.com` de la guía de instalación.
- No hay estados de cuenta, CFDI ni datos financieros reales. La revisión en Chrome usó una instalación temporal
  con datos sintéticos; `konto_dev` no se tocó.

Archivos que conviene revisar antes del commit:

- `migrations/0012_ligas_de_cfdi.sql`, `0013_recurrentes_y_topes.sql` y `0014_endurecimiento_de_permisos.sql`.
- `docs/DECISIONS.md`, de D-079 a D-085.
- Parte A: `internal/cfdi/payments.go`, `internal/ledger/cfdi_links.go` y `cfdi_allocation.go`.
- Análisis: `internal/insights/`, `internal/ledger/recurring.go`, `fixed.go`, `ant.go`, `leaks.go`, `budgets.go`,
  `dashboard.go` y `analysis_alerts.go`; `internal/alerts/analysis.go` y `internal/notify/analysis.go`.
- Huérfanos: `internal/files/orphans.go` e `internal/cli/maintenance.go`.
- `deploy/nginx/konto-test.sicrat.com.conf`: el límite general de la API (D-085). Se aplica al instalar en el VPS.
- Frontend: `web/src/pages/home/`, `leaks/`, `budgets/`, `fixed/`, `cfdi/` y `movements/`.

Mensaje de commit sugerido:

```
Etapa 8: facturas con varios pagos, fugas, tablero y topes

- CFDI con ligas de muchos a muchos (migración 0012): reparto de
  un depósito entre facturas, parcialidades, pago en otra moneda
  con su equivalencia y aviso de saldo anterior que no cuadra.
- Barrido de archivos cifrados huérfanos en konto maintenance.
- Recurrentes detectados por el worker, gastos fijos, gasto
  hormiga con umbral por espacio y fugas del mes (migración 0013).
- Tablero principal con filtros, periodo anterior y gráficas en
  SVG propio, cargadas solo en su sección.
- Topes por categoría con avisos al 80 % y al 100 %, avisos de
  recurrentes y resumen semanal; Mis avisos con cuatro tipos.
- Revisión de permisos de todas las rutas (migración 0014) y
  límite general de la API en Nginx.
- Pruebas de rendimiento y de punta a punta; versión 0.8.0.
```

Etiqueta sugerida: `v0.8.0`.

### 5. Pendientes y dudas

Resueltos en esta etapa (venían de la etapa 7):

- **Archivos cifrados huérfanos:** los barre `konto maintenance` (D-080).
- **Un depósito que paga varias facturas:** ya se reparte entre ellas (D-079).

Dudas para ti (ninguna bloquea el commit):

- **¿El Editor puede actuar sobre lo que subió otra persona?** Hoy revisa, confirma o descarta cualquier
  importación y liga o ignora cualquier CFDI (D-071, D-076, D-085). Si prefieres que solo toque lo suyo, es un
  cambio chico.
- **¿Dónde va la copia de los respaldos fuera del VPS?** Sigue pendiente.
- **El proveedor de correo** para el VPS sigue pendiente.

Pendientes:

- **Instalación en el VPS** (etapa de cierre): migraciones `0012` a `0014`, el sitio de Nginx con el límite general
  de la API y lo que ya estaba pendiente de probar allá (la subida de CFDI con el tope de 20 MB de Nginx, el respaldo
  con el `age` de Ubuntu, Poppler y Tesseract).
- **El resumen semanal de un lunes en que el worker no corrió** no se manda después (D-082).
- **La dirección IP de un intento de acceso** la escribe la aplicación; la base no la puede comprobar (D-085).

Siguiente etapa: la de cierre (instalación en el VPS, producción en `konto.sicrat.com` y versión 1.0.0). Su prompt
se escribe al terminar esta.

## Etapa 9 — Cierre: guía de instalación de pruebas y producción, y versión 1.0.0

- Estado: terminada el 17 de diciembre de 2026 en lo que toca al código y la guía. La instalación en el VPS la
  haces tú con `docs/INSTALACION_VPS.md`.
- Inicio: 17 de diciembre de 2026.
- Versión: 1.0.0.
- Prompt: `docs/etapas/ETAPA_09_cierre_produccion_v2.md`. Decisiones de la etapa: D-086 a D-090 en
  `docs/DECISIONS.md`.

### 1. Resumen

Lo construido:

- **`deploy/` para los dos entornos** (D-086): los archivos de pruebas pasaron a ser plantillas únicas
  (`konto-ENV`, `systemd/konto-ENV-*`, `nginx/konto-ENV.conf`, los dos `*.env.example`) y `deploy/render.sh test|prod`
  pone los valores de cada entorno: dominio, puerto (8720 y 8721), usuario, carpeta, base, roles, prefijo de las
  zonas de Nginx y horarios (producción: mantenimiento 02:30 y respaldo 03:15; pruebas: 03:30 y 04:15). Así los dos
  entornos tienen exactamente los mismos límites y el mismo endurecimiento. `scripts/build.sh --vps` arma el paquete
  con el binario, `konto-backup.sh` y las carpetas `test/` y `prod/`. `TestDeployRender` compara los dos entornos
  línea por línea y `TestDeployExamplesLoad` carga los ejemplos de cada uno con las reglas de producción.
- **Diferencias de producción revisadas** (D-087): el binario solo distingue desarrollo de lo demás; `KONTO_ENV=prod`
  exige lo mismo que `test` (HSTS, cookies `__Host-`, nada de `.local/` ni de `KONTO_MAIL_DIR`). Lo único propio es
  el nombre en la app autenticadora («Konto» y «Konto (test)»), fijado con `TestEnvironmentDifferences`. Cada entorno
  tiene su `KONTO_DATA_KEY`; la llave pública de `age` es la misma.
- **Respaldos de 30 días** (D-088): la retención por omisión pasó de 14 a 30 días, configurable con
  `KONTO_BACKUP_KEEP_DAYS`. Con la base de la prueba de rendimiento (15,928 movimientos), el `pg_dump` pesa 1.05 MB;
  con los archivos subidos, un respaldo pesa unos 15 MB el primer año y 35 MB el tercero: entre 0.5 y 1 GB por
  entorno. La guía pide 3 GB libres.
- **`restore-test --no-owner`** (D-090): restaura en la Mac un respaldo del VPS, cuyos roles no existen en la Mac.
- **Material sintético para las comprobaciones en el VPS** (D-089): `go run ./scripts/gen-samples` escribe en
  `.local/muestras-instalacion/` un estado de cuenta con texto y escaneado, su perfil de lectura y un ZIP de 200 CFDI
  de 19.8 MB, cerca del límite de 20 MB. Se suben desde el navegador; no van en el paquete.
- **La guía `docs/INSTALACION_VPS.md`** (D-090), que sustituye a `docs/DEPLOY_TEST_UBUNTU_24_04.md` (quedó como
  enlace). Parte A, en orden: preparación común (paquetes, usuarios, carpetas, llave de `age` generada en la Mac),
  pruebas, producción, comprobar que ADEL POS Cloud sigue igual (foto antes y después), superadministradores y
  comprobaciones de funcionamiento, primer respaldo y prueba de restauración en cada entorno, y la app en el
  celular. Parte B, de consulta: correo (con SPF, DKIM y DMARC), descargar respaldos a la Mac, actualizar (primero
  pruebas), perfiles de los bancos y qué hacer si algo falla (registros, problemas comunes, volver a la versión
  anterior, restauración de emergencia y qué copiar para pedir ayuda sin secretos).
- **Comprobaciones dentro de la guía** de lo que no se puede probar en la Mac: systemd, temporizadores, `flock` y
  `mv -T` de Ubuntu; `X-Forwarded-For` con una petición real cruzada con el registro de Nginx; la `KONTO_DATA_KEY`
  de cada entorno y la llave privada guardadas en el gestor (con una suma, sin volver a mostrarlas); respaldo y
  restauración con el `age` de Ubuntu bajo systemd, con la llave privada subida solo a memoria; lectura de PDF con
  el Poppler y el Tesseract de Ubuntu (texto y OCR); el ZIP de casi 20 MB a través de Nginx; el mantenimiento con
  fechas forzadas (PDF vencidos, huérfanos y temporales); «Sistema» en verde; y `systemd-analyze security`.
- **La llave privada de los respaldos nunca toca un disco**: se genera en un disco en memoria de la Mac, se guarda
  en el gestor de contraseñas y, para cada prueba, se vuelve a poner en un disco en memoria y se sube a
  `/run/user/<uid>` del VPS (memoria), de donde se borra al terminar.
- **Versión 1.0.0**: `internal/version`, `web/package.json`, la tabla de etapas de la especificación (sección 19),
  `README.md` al día (qué es Konto, cómo compilarlo, dónde están las guías) y `CHANGELOG.md` nuevo, de la 0.1.0 a la
  1.0.0.

Lo que quedó fuera:

- **La instalación en el VPS**: la haces tú. Claude Code no entra al VPS.
- **La copia de los respaldos fuera del VPS** es manual, cuando decidas (sección 9 de la guía), como pediste.
- **El correo** se configura después (sección 8); Konto funciona sin él.
- **Los perfiles de tus bancos** los creas tú en el probador de `konto-test` (sección 11).

### 2. Cómo probarlo a mano

Todo se prueba siguiendo la guía en el VPS. En la Mac se puede revisar antes:

1. `deploy/render.sh prod /tmp/konto-prod` y leer lo que genera (unidades, sitio, envoltura y ejemplos de
   producción); `diff -r` contra `deploy/render.sh test` muestra que solo cambian los valores del entorno.
2. `scripts/build.sh --vps amd64` y `tar -tzf bin/konto-1.0.0-linux-amd64.tar.gz`: el binario, `konto-backup.sh`,
   `test/` y `prod/`.
3. `go run ./scripts/gen-samples`: escribe el material sintético en `.local/muestras-instalacion/`.
4. Leer `docs/INSTALACION_VPS.md` completa antes de empezar, y tener a la mano lo de 1.1.

### 3. Resultado de las comprobaciones

Se corrieron sobre el estado final del código el 17 de diciembre de 2026.

| Comprobación | Resultado |
| --- | --- |
| `gofmt -l .` | Sin archivos por formatear. |
| `go build ./...` | Correcto. |
| `go vet ./...` | Sin avisos. |
| `KONTO_REQUIRE_DB=1 KONTO_REQUIRE_OCR=1 go test ./...` | Todos los paquetes con pruebas pasan, incluidas las nuevas: `TestDeployRender`, `TestDeployExamplesLoad` (para los dos entornos), `TestEnvironmentDifferences`, `TestLargeBatchFitsTheLimits`, `TestCFDIUploadLargeBatch` (el ZIP de 19.8 MB da 200 nuevos en ~1.7 s) y `TestProfileExportMatchesTheGuide`. |
| `npm run lint` | ESLint y Prettier sin avisos. |
| `npm run typecheck` | Correcto. |
| `npm test` | 37 archivos, 422 pruebas, todas pasan. |
| `npm run build` | Correcto: JavaScript inicial de 308.53 kB (96.82 kB comprimido). |
| `scripts/e2e.sh` | Pasan todas con el binario 1.0.0; `TestBackupAndRestore` cubre ahora la retención de 30 días y `--no-owner`. |
| Paquete del VPS | `bin/konto-1.0.0-linux-amd64.tar.gz` con sus 22 sumas correctas, armado otra vez después de las correcciones. |

Simulación en la Mac de lo que se podía simular de la guía:

| Qué | Resultado |
| --- | --- |
| Sitio de Nginx de pruebas (generado por `render.sh`, con el Nginx de Homebrew; solo cambian puertos, certificado y registros) | `nginx -t` correcto. Con los comandos de 2.9: 19 MiB llegan a Konto (403 `origin_not_allowed`) y 21 MiB reciben el 413 `body_too_large` de Nginx. El `X-Request-Id` cruza el registro de Konto con el de Nginx. |
| 1.6, 2.2 a 2.5, 6.2 y 6.3 con un entorno con roles propios en el clúster local | Llave generada en el disco en memoria, clásica (`age1…`); respaldo cifrado; sin la base temporal, el script explica el `createdb`; con ella, «Prueba de restauración correcta». |
| 12.4, restauración de emergencia, y «Volver atrás» | La base se aparta, se restaura con `age -d \| pg_restore` y los archivos subidos vuelven a su lugar; los permisos del esquema y el acceso del rol de la aplicación quedan igual; «Volver atrás» deja todo como estaba. |
| 9, descargar a la Mac | Sumas iguales, `shasum -c` correcto; sin `--no-owner` la restauración falla (los roles no existen) y con `--no-owner` pasa. El disco en memoria se expulsa con la llave adentro. |

Corrección que salió de la simulación: la guía esperaba un 405 para el POST de 19 MB y Konto contesta 403
(`origin_not_allowed`), porque revisa el origen antes que la ruta. Se corrigieron 2.9 y 3.9.

También con el Nginx de la Mac: un sitio «de ADEL» sin `default_server` y el de Konto en el mismo puerto. Una
petición con un dominio desconocido la contesta Konto si su enlace se llama `konto.…` y el otro sitio si se llama
`zz-konto.…`. Por eso la guía usa el prefijo `zz-`.

Todos los bloques `bash` de la guía (96) pasan `bash -n` y `zsh -n`. El único bloque de la Mac con comentarios al
final de la línea (que la terminal de macOS no toma como comentarios) se corrigió.

**Revisión independiente de la guía** (un agente, sin ver las conclusiones de la simulación). Encontró 12 puntos;
todos se verificaron contra el código y se corrigieron:

| Hallazgo | Corrección |
| --- | --- |
| «Volver atrás» de 12.4 podía borrar la única base si el `RENAME` del paso 4 fallaba o se perdía la sesión SSH. | Solo actúa si la base apartada existe; se probó en el clúster local en los tres casos. Las variables de 12.4 llevan `${…:?}`. |
| Volver a la versión anterior con la base ya migrada: al restaurar con el binario nuevo, su `migrate` la volvía a migrar. | 12.3 cambia primero el binario y después restaura. |
| La revisión de la llave pública (`^age1[^p]`) rechazaba llaves clásicas válidas que empiezan con `age1p` (una de cada ~32). | Revisa la forma completa: `age1` y 58 caracteres. |
| Varios `journalctl -n 3` o `-n 5` dejaban fuera las líneas del script. | `--since` y `grep` de `ERROR`, `AVISO` y `terminado`. |
| El `grep` del registro de la subida de CFDI encontraba el GET de la lista, no el POST. | Busca `"method":"POST"`. |
| `admin help` no ofrece restablecer contraseñas. | 12.2 dice que hace falta el correo, o crear otro superadministrador. |
| Si ningún sitio de ADEL declara `default_server`, Konto podía volverse el sitio por omisión; y con `listen [::]`, el único en IPv6. | Enlace `zz-…`, `listen [::]` solo si ADEL ya escucha en IPv6, y la respuesta de la IP del VPS se compara antes y después. |
| `pg_hba.conf` no se revisaba. | 1.4 revisa que deje entrar por contraseña desde `127.0.0.1`, sin cambiarlo. |
| Escala de `systemd-analyze security` incompleta; `konto version` imprime `konto 1.0.0 (…)`; una referencia a 12.3 que era 12.2; una contraseña SMTP con comillas o `\` la leen distinto systemd y la consola. | Corregidos en la guía. |

Criterios del prompt y dónde se cumplen:

| Criterio | Dónde |
| --- | --- |
| `deploy/` de producción sin duplicar lo compartido | Plantillas y `deploy/render.sh` (D-086); `TestDeployRender`. |
| Diferencias de producción revisadas | D-087; `TestEnvironmentDifferences`, `TestDeployExamplesLoad`. |
| Retención de 30 días y espacio estimado | D-088; `TestBackupAndRestore`; guía 6.6. |
| Una sola guía en el orden pedido, con las secciones de consulta | `docs/INSTALACION_VPS.md` (D-090). |
| Comprobaciones de lo que no se prueba en la Mac | Guía 2.6 a 2.10, 3.6 a 3.10, 5.3 a 5.7, 6.2 a 6.5; material de D-089. |
| Versión 1.0.0, README y CHANGELOG | `internal/version`, `web/package.json`, `README.md`, `CHANGELOG.md`. |
| Comprobaciones, simulación y paquete con sumas | Tablas de arriba. |

### 4. Pasos para el propietario

```
git status
git add --dry-run -A .  # lista lo que entraría; no debe aparecer nada de .local/, bin/, web/dist/ ni web/node_modules/
git add -A .
git commit              # con el mensaje de abajo
git push origin main
```

**La etiqueta `v1.0.0` no se crea todavía**: se crea al final de la instalación, cuando producción ya está
comprobada (sección 6.7 de la guía, que trae los comandos). Después del commit, compila el paquete otra vez
(sección 1.7): el que quedó en `bin/` se armó con cambios sin confirmar y su versión dice `+cambios`.

`git add -A .` también registra:

- Ocho archivos renombrados en `deploy/`: los de pruebas pasaron a plantillas (`konto-test` → `konto-ENV`,
  `konto-test-*.service|timer` → `konto-ENV-*`, `konto-test.sicrat.com.conf` → `konto-ENV.conf`).
- `docs/DEPLOY_TEST_UBUNTU_24_04.md` reducido a un enlace a la guía nueva (la versión completa queda en `v0.8.0`).
- El prompt de la etapa, `docs/etapas/ETAPA_09_cierre_produccion_v2.md`.

El repositorio es público. Se comprobó sobre el estado final:

- Con `git add --dry-run -A .` (34 entradas), que no entra nada de `.local/`, `bin/`, `web/dist/` ni
  `web/node_modules/`, ningún PDF, ZIP ni llave. El material de `gen-samples` vive en `.local/`.
- En `deploy/`, la guía y los ejemplos no hay llaves, contraseñas ni `KONTO_DATA_KEY`: solo marcadores
  (`CAMBIAR`, `la-contraseña-del-buzón`, `age1…`) y variables de la terminal que se llenan en el VPS. La llave de
  `age` y los roles de la simulación vivieron en un disco en memoria y en el scratchpad, y se borraron.
- Los únicos RFC son los sintéticos (homoclave `ZZ`) y los genéricos del SAT; los dominios son los tuyos
  (`sicrat.com`) y los de ejemplo reservados.
- No hay estados de cuenta, CFDI ni datos financieros reales.

Archivos que conviene revisar antes del commit:

- `docs/INSTALACION_VPS.md`, completa: es lo que vas a seguir.
- `deploy/render.sh` y las plantillas de `deploy/`; `scripts/build.sh`. En el sitio de Nginx solo cambió el
  comentario del encabezado (el enlace `zz-` y la regla de IPv6).
- `deploy/konto-backup.sh`: retención de 30 días y `--no-owner`.
- `docs/DECISIONS.md`, de D-086 a D-090.
- `README.md` y `CHANGELOG.md`.

Mensaje de commit sugerido:

```
Etapa 9: guía de instalación de pruebas y producción, versión 1.0.0

- deploy/ con plantillas únicas para pruebas y producción
  (deploy/render.sh); el paquete del VPS trae test/ y prod/.
- Diferencias de producción revisadas y fijadas con pruebas.
- Respaldos de 30 días por omisión y restore-test --no-owner
  para probar en la Mac un respaldo del VPS.
- Material sintético para comprobar en el VPS la lectura de PDF
  y un ZIP de CFDI cerca del límite de 20 MB (gen-samples).
- Guía única docs/INSTALACION_VPS.md, con comprobaciones en cada
  paso y secciones de consulta; sustituye a la de pruebas.
- Versión 1.0.0, README al día y CHANGELOG.
```

Etiqueta sugerida: `v1.0.0`, **después** de instalar y comprobar producción con la guía (sección 6.7).

### 5. Pendientes y dudas

Resueltos en esta etapa:

- **La copia de los respaldos fuera del VPS:** manual, cuando decidas (sección 9 de la guía).
- **El proveedor de correo:** se configura después, sin reinstalar (sección 8).
- **Probar en el VPS** lo pendiente de las etapas 4 a 8 (CFDI con el tope de Nginx, `age` de Ubuntu, Poppler y
  Tesseract, huérfanos): son comprobaciones de la guía (secciones 2, 5 y 6).

Dudas para ti (ninguna bloquea el commit):

- **¿El Editor puede actuar sobre lo que subió otra persona?** Sigue abierta desde la etapa 8 (D-085).

Pendientes:

- **Instalar** pruebas y producción con la guía. Si algo no sale como dice una comprobación, tráelo a una sesión
  nueva con lo que pide la sección 12.5.
- **Crear la etiqueta `v1.0.0`** al terminar la instalación (6.7).
- **Los perfiles de tus bancos**, en el probador de `konto-test` (sección 11).

Siguiente etapa: no hay otra planeada. Lo que siga (correcciones del uso real, mejoras) se pide con un prompt nuevo.
