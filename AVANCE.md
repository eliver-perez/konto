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
