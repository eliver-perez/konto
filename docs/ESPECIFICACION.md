# Konto — Especificación general

Versión del documento: 1.0 (9 de diciembre de 2026).
Este documento describe qué es Konto y cómo debe funcionar. Los prompts de `docs/etapas/` indican qué
secciones aplicar en cada etapa. Leer solo las secciones que pida el prompt vigente.

---

## 1. Contexto y objetivos

Konto ("Control claro de tu dinero") es una aplicación web para llevar el control de gastos e ingresos de un
hogar y responder tres preguntas:

1. ¿En qué se está yendo el dinero? (por categoría, por persona, por comercio).
2. ¿Qué gastos fijos tengo que no veo? (suscripciones, seguros, meses sin intereses, cargos que se repiten).
3. ¿Dónde están las fugas? (gasto hormiga, dinero que salió y no se registró, intereses y comisiones,
   categorías que se pasan de su tope).

Uso principal: el propietario y su familia. Debe quedar lista para dar de alta a otros clientes, con sus datos
aislados, aunque no se comercialice por ahora.

Principios:
- Capturar lo menos posible a mano: los movimientos entran principalmente desde los estados de cuenta en PDF.
  La captura manual es rápida y queda para el efectivo y lo que no aparece en un estado de cuenta.
- Nada se guarda sin revisión: lo importado pasa por una vista previa que el usuario confirma.
- Los datos son financieros y personales: la seguridad no es opcional (sección 5).
- Sencillez en los permisos: tres roles por espacio, sin listas de permisos sueltos.

Fuera de alcance de la versión 1: conexión directa con bancos, lectura de notificaciones push, SMS o correos
del banco, lectura de PDF con IA (se evaluará después), aplicación nativa (la web se instala como PWA).

## 2. Glosario

| Término | Significado |
|---|---|
| Superadministrador | El propietario de la plataforma. Da de alta clientes y usuarios, revoca accesos, administra catálogos y perfiles de lectura. No ve las finanzas de otros clientes. |
| Cliente | Organización que usa Konto. Tiene un usuario titular y hasta 2 usuarios adicionales (límite configurable por cliente). |
| Titular del cliente | Usuario principal del cliente. Crea espacios y usuarios y asigna roles. |
| Espacio | Conjunto de finanzas que se administra por separado (por ejemplo, "Casa"). Un cliente puede tener varios. |
| Rol en el espacio | Titular, Editor o Lector (sección 6). |
| Persona | Alguien que gasta dentro de un espacio. Puede estar ligada a un usuario o no (por ejemplo, quien tiene una tarjeta adicional pero no entra a Konto). |
| Cuenta | Lugar donde está el dinero: cuenta de débito, efectivo o tarjeta de crédito. |
| Plástico | Tarjeta física de una tarjeta de crédito: la titular y sus adicionales, cada una con sus últimos 4 dígitos y la persona que la usa. |
| Movimiento | Cargo, abono, ingreso o parte de una transferencia en una cuenta. |
| Transferencia | Dinero que pasa de una cuenta a otra del mismo espacio (pago de tarjeta, retiro de efectivo). No es gasto ni ingreso. |
| Periodo de tarjeta | Ciclo entre dos fechas de corte de una tarjeta de crédito, con su saldo al corte, pago mínimo y pago para no generar intereses. |
| MSI | Compra a meses sin intereses: un cargo que se reparte en mensualidades fijas. |
| Perfil de lectura | Reglas para leer el estado de cuenta de un banco (sección 10). |
| Por identificar | Movimiento importado al que le falta categoría o persona. |
| Fuga | Dinero que se va sin control: gasto hormiga, no registrado, intereses y comisiones, cargos recurrentes olvidados. |

## 3. Arquitectura y stack

### 3.1 Componentes

- Un solo binario de Go (`konto`) con subcomandos:
  - `konto api`: servidor HTTP con la API y el frontend compilado.
  - `konto migrate`: aplica las migraciones (incluidas en el binario).
  - `konto worker`: procesa la cola de importaciones, correos y tareas periódicas. En producción corre como servicio aparte.
  - `konto maintenance`: limpieza diaria (sesiones y archivos vencidos).
  - `konto admin`: tareas de administración por consola (crear el primer superadministrador, restablecer 2FA, etc.).
- Frontend React compilado con Vite e incrustado en el binario con `embed`. Un solo archivo para instalar.
- PostgreSQL 18.
- Herramientas externas para leer PDF (instaladas en el sistema): Poppler (`pdftotext`, `pdftoppm`) y Tesseract con el idioma español (`tesseract-ocr-spa`).

### 3.2 Versiones (iguales a ADEL POS Cloud)

- Go 1.27.3 (`go 1.27.0` y `toolchain go1.27.3` en `go.mod`).
- PostgreSQL 18; driver `github.com/jackc/pgx/v5`.
- Node.js LTS vigente, solo en la Mac para compilar el frontend.
- React 19, Vite, TypeScript, React Router. Gráficas con Recharts. Sin frameworks de CSS: CSS propio con variables.
- Mantener las dependencias al mínimo. Cada dependencia nueva de Go o de npm se justifica en `docs/DECISIONS.md`.

### 3.3 Dominios y entornos

| Entorno | Dominio | Base | Puerto local |
|---|---|---|---|
| Desarrollo (Mac) | `localhost` | `konto_dev` | 8720 |
| Pruebas (VPS) | `konto-test.sicrat.com` | `konto_test` | 127.0.0.1:8720 |
| Producción (VPS) | `konto.sicrat.com` | `konto_prod` | 127.0.0.1:8721 |

El panel de superadministrador vive en la misma aplicación, en la ruta `/admin`, visible solo para superadministradores.

### 3.4 Base de datos y aislamiento

- Dos roles de PostgreSQL por entorno, como en ADEL POS Cloud:
  - `konto_owner_<entorno>`: dueño del esquema. Lo usan `migrate`, `admin` y `maintenance`.
  - `konto_app_<entorno>`: lo usan `api` y `worker`. Sin permisos de DDL y sujeto a seguridad por fila (RLS).
- Se revoca `CREATE` sobre el esquema `public` a `PUBLIC`.
- Toda tabla con datos de un cliente tiene la columna `client_id` y una política RLS:
  `client_id = current_setting('konto.client_id')::uuid`.
- Cada petición abre una transacción y fija `SET LOCAL konto.client_id = '<id>'` con el cliente del usuario
  autenticado. Si no se fija, la consulta no devuelve filas.
- Las tablas de plataforma (`clients`, `users` y relacionadas) tienen además una política que permite el acceso
  cuando `current_setting('konto.is_superadmin', true) = 'on'`. Las tablas financieras **no** tienen esa
  excepción: el superadministrador no ve finanzas de otros clientes ni siquiera por error del código.
- Los catálogos globales (`banks`, `currencies`, `statement_profiles`) no llevan `client_id`; el rol de la app
  solo los lee, salvo cuando la petición es de un superadministrador (escritura controlada por la API).

### 3.5 Dinero, fechas y zonas horarias

- Importes en centavos como enteros (`BIGINT` en la base, `int64` en Go). Nunca `float`.
- Tipo de cambio como `NUMERIC(14,6)`.
- Fechas de movimientos como `DATE` (el día que dice el banco). Fechas de auditoría como `TIMESTAMPTZ`.
- Cada espacio tiene zona horaria (por omisión `America/Monterrey`). Los meses, cortes y avisos se calculan en la zona del espacio.
- En pantalla: formato es-MX (`$1,234.56`, `09 dic 2026`). La moneda se muestra cuando no es la del espacio (`US$45.00`).

### 3.6 API

- JSON sobre HTTPS, prefijo `/api/v1/`.
- Errores con formato único: `{"error": {"code": "...", "message": "mensaje en español", "fields": {...}}}`.
- Paginación por cursor en listados largos (movimientos, bitácora).
- Validación en el servidor siempre, aunque el frontend también valide.

## 4. Estructura del repositorio

```
cmd/konto/              binario único con subcomandos (api, migrate, worker, maintenance, admin)
internal/
  config/               lectura de configuración (variables de entorno y archivos .env)
  db/                   conexión, transacciones con konto.client_id, utilidades
  auth/                 contraseñas, sesiones, 2FA, dispositivos recordados, límites de intentos
  platform/             clientes, usuarios, invitaciones (superadministrador y titular)
  spaces/               espacios, miembros, roles, personas
  catalog/              bancos, monedas
  accounts/             cuentas, tarjetas, plásticos, verificaciones de saldo
  ledger/               movimientos, transferencias, categorías, reglas de categorización
  cards/                periodos de tarjeta, pagos, MSI
  income/               fuentes de ingreso
  imports/              estados de cuenta: extracción de texto, OCR, perfiles, vista previa, conciliación
  cfdi/                 lectura de XML CFDI
  insights/             recurrentes, hormiga, fugas, tablero
  budgets/              topes mensuales
  notify/               cola de correo, plantillas, avisos
  audit/                bitácora
  files/                almacenamiento cifrado de archivos subidos
  httpapi/              rutas, middleware, manejo de errores
  webui/                frontend incrustado (embed de web/dist)
migrations/             migraciones SQL numeradas (0001_*.sql), incrustadas en el binario
web/                    frontend React + Vite + TypeScript
testdata/               datos sintéticos: PDF de prueba generados, XML de ejemplo
scripts/                base local, compilación, generación de PDF sintéticos
deploy/                 archivos que se instalan en el VPS (systemd, nginx, ejemplos de .env)
docs/                   especificación, etapas, decisiones, guías de despliegue, marca
.local/                 secretos y pruebas locales del propietario (no se sube)
```

`web/dist/` no se sube; `scripts/build.sh` compila el frontend y después el binario. Si `web/dist` está vacío,
el binario sirve una página que dice que falta compilar el frontend, para que `go build` funcione siempre.

## 5. Seguridad y autenticación

### 5.1 Contraseñas

- Hash con Argon2id (parámetros guardados junto al hash para poder subirlos después).
- Mínimo 10 caracteres; se rechazan las 10,000 contraseñas más comunes (lista incluida en el binario).
- Restablecimiento por correo con enlace de un solo uso válido 30 minutos. Al restablecer o cambiar la
  contraseña se cierran todas las sesiones y se olvidan todos los dispositivos recordados.

### 5.2 Sesiones

- Cookie `konto_session` con token aleatorio de 32 bytes; en la base solo se guarda su hash SHA-256.
- Atributos: `HttpOnly`, `Secure` (fuera de desarrollo), `SameSite=Lax`, `Path=/`.
- Expiración: 12 horas sin actividad y 30 días como máximo.
- Protección CSRF: toda petición que modifica datos debe llevar el encabezado `X-CSRF-Token` con el token
  entregado al iniciar sesión.
- El usuario ve sus sesiones abiertas (dispositivo, IP aproximada, último uso) y puede cerrarlas.

### 5.3 Intentos fallidos

- 5 intentos fallidos de contraseña o de código 2FA bloquean la cuenta 15 minutos.
- Límite por IP: 20 intentos de inicio de sesión por 15 minutos.
- Los bloqueos y desbloqueos quedan en la bitácora y se avisan por correo al usuario.

### 5.4 Verificación en dos pasos (2FA)

- TOTP (RFC 6238, 6 dígitos, 30 segundos) con código QR para cualquier app autenticadora.
- 10 códigos de recuperación de un solo uso, mostrados una vez y guardados con hash.
- Obligatoria para superadministradores: no pueden usar el panel `/admin` sin 2FA activo. Opcional para los demás.
- El titular del cliente puede exigir 2FA a los usuarios de su cliente (opción en su configuración).
- "Recordar este dispositivo por 90 días": cookie `konto_trusted` con token aleatorio (hash en la base). Mientras
  sea válida no se pide el código en ese navegador. Se invalida al cambiar contraseña, al desactivar o
  restablecer 2FA, o al revocar el acceso. El usuario ve y puede borrar sus dispositivos recordados.
- El secreto TOTP se guarda cifrado (sección 5.6).
- El superadministrador puede restablecer el 2FA de un usuario (queda en la bitácora y se avisa por correo).

### 5.5 Otras medidas

- Encabezados: `Content-Security-Policy` estricta (sin scripts externos), `Strict-Transport-Security`,
  `X-Content-Type-Options`, `Referrer-Policy: same-origin`, `Permissions-Policy` mínima.
- La tipografía Nunito Sans se sirve desde el propio Konto (sin Google Fonts ni otros CDN).
- Archivos subidos: límite de 15 MB y 30 páginas por PDF; se valida el tipo real del archivo, no la extensión.
- Los procesos externos (`pdftotext`, `pdftoppm`, `tesseract`) corren con tiempo límite, en un directorio
  temporal propio que se borra al terminar, y sin pasar nunca texto del usuario a una línea de comandos de shell.
- Avisos de seguridad por correo: inicio de sesión desde un dispositivo nuevo, cambio de contraseña, cambios en 2FA, bloqueo.

### 5.6 Cifrado de datos sensibles

- Llave maestra de 32 bytes en el archivo de configuración (`KONTO_DATA_KEY`, en base64), fuera del repositorio.
- AES-256-GCM para: secretos TOTP, archivos subidos (PDF y XML) y texto extraído de los estados de cuenta.
- Los archivos cifrados se guardan en `KONTO_DATA_DIR/uploads/` con nombre aleatorio; la base guarda la ruta, el
  tamaño, el SHA-256 del original y el tipo.
- Los PDF originales se borran 30 días después de confirmar su importación (tarea de mantenimiento). Los XML de
  CFDI se conservan porque tienen valor fiscal.

## 6. Clientes, espacios, roles y permisos

### 6.1 Jerarquía

```
Plataforma (superadministrador)
└── Cliente (titular + hasta 2 usuarios adicionales; límite configurable)
    └── Espacio (uno o varios)
        ├── Miembros con rol: Titular, Editor o Lector
        ├── Personas
        ├── Cuentas y tarjetas
        └── Movimientos, categorías, topes, etc.
```

- El propietario de Konto es superadministrador y también titular de su propio cliente, con el mismo usuario.
- Un usuario pertenece a un solo cliente. El superadministrador puede no pertenecer a ningún cliente.

### 6.2 Roles por espacio (sin permisos sueltos)

| Acción | Titular | Editor | Lector |
|---|---|---|---|
| Ver movimientos, reportes y tablero | Sí | Sí | Sí |
| Capturar movimientos, importar estados de cuenta y CFDI | Sí | Sí | No |
| Editar o borrar movimientos capturados por él mismo | Sí | Sí | No |
| Editar o borrar movimientos de otros | Sí | No | No |
| Identificar movimientos importados (categoría y persona) | Sí | Sí | No |
| Cuentas, tarjetas, categorías, topes, reglas, personas | Sí | No | No |
| Miembros del espacio y sus roles | Sí | No | No |
| Ver la bitácora del espacio | Sí | No | No |

- El titular del cliente es siempre Titular en todos los espacios de su cliente.
- El titular del cliente puede dar el rol Titular de un espacio a otro usuario de su cliente.
- Un usuario sin rol en un espacio no lo ve.

### 6.3 Altas y bajas

- El superadministrador crea un cliente junto con su titular (nombre y correo). El titular recibe un correo de
  invitación para definir su contraseña (enlace válido 48 horas, reenviable).
- El titular del cliente invita a sus usuarios (hasta el límite) y les asigna rol por espacio.
- Revocar acceso: desactiva al usuario, cierra sus sesiones y olvida sus dispositivos. Sus movimientos se conservan
  con su nombre.
- El superadministrador puede suspender un cliente completo (nadie de ese cliente entra hasta que se reactive)
  y cambiar su límite de usuarios.

## 7. Modelo de datos

Convenciones:
- Llaves primarias `UUID` con `gen_random_uuid()`.
- `created_at` y `updated_at` (`TIMESTAMPTZ`) en todas las tablas; `created_by` y `updated_by` donde aplique.
- Borrado lógico (`deleted_at`) en movimientos, cuentas y categorías: nunca se borran físicamente desde la app.
- Todas las tablas de un cliente llevan `client_id` con RLS (sección 3.4); las de un espacio llevan también `space_id`.
- Los nombres siguientes son la guía; Claude Code puede ajustar detalles y los registra en `DECISIONS.md`.

### 7.1 Plataforma y acceso

- `clients`: `id`, `name`, `status` (`active`, `suspended`), `max_extra_users` (por omisión 2),
  `require_2fa` (bool), `timezone`.
- `users`: `id`, `client_id` (nulo solo para superadministradores sin cliente), `email` (único, en minúsculas),
  `name`, `password_hash`, `is_superadmin`, `is_client_owner`, `status` (`invited`, `active`, `disabled`),
  `totp_secret_enc`, `totp_enabled`, `failed_attempts`, `locked_until`, `password_changed_at`, `last_login_at`.
- `user_recovery_codes`: `user_id`, `code_hash`, `used_at`.
- `sessions`: `id`, `user_id`, `token_hash`, `csrf_token`, `created_at`, `last_seen_at`, `expires_at`,
  `ip`, `user_agent`, `revoked_at`.
- `trusted_devices`: `id`, `user_id`, `token_hash`, `label`, `created_at`, `expires_at`, `last_used_at`.
- `auth_tokens`: invitaciones y restablecimiento de contraseña: `user_id`, `kind`, `token_hash`, `expires_at`, `used_at`.
- `login_attempts`: para los límites por IP y por usuario.

### 7.2 Espacios y personas

- `spaces`: `id`, `client_id`, `name`, `base_currency` (por omisión `MXN`), `timezone`,
  `ant_expense_threshold_cents` (gasto hormiga, por omisión 20000 = $200), `archived_at`.
- `space_members`: `space_id`, `user_id`, `role` (`owner`, `editor`, `viewer`).
- `people`: `id`, `space_id`, `name`, `user_id` (opcional), `color`, `archived_at`.
  Al agregar un usuario a un espacio se crea su persona ligada si no existe.

### 7.3 Catálogos globales

- `banks`: `id`, `name`, `short_name`, `active`, `sort_order`. Datos iniciales en la sección 7.10.
  El superadministrador los edita. Al dar de alta una cuenta se puede elegir "Otro" y escribir el nombre.
- `currencies`: `code` (ISO 4217), `name`, `symbol`, `decimals`. Iniciales: MXN, USD, EUR, CAD.

### 7.4 Cuentas y tarjetas

- `accounts`: `id`, `client_id`, `space_id`, `kind` (`debit`, `cash`, `credit_card`), `name`, `bank_id`,
  `bank_other_name`, `last4`, `currency`, `opening_balance_cents`, `opening_date`, `owner_person_id`, `color`,
  `archived_at`.
  Campos solo de tarjeta de crédito: `credit_limit_cents`, `statement_day` (día de corte, 1–31),
  `payment_due_days` (días después del corte para pagar) o `payment_due_day` (día fijo), según el banco;
  se guarda uno de los dos con `payment_due_rule` (`days_after_statement`, `fixed_day`).
- `card_plastics`: `id`, `account_id`, `person_id`, `last4`, `is_additional`, `label`, `archived_at`.
- `balance_checks`: `id`, `account_id`, `check_date`, `real_balance_cents`, `computed_balance_cents`,
  `difference_cents`, `adjustment_transaction_id`, `created_by`.

### 7.5 Movimientos

- `categories`: `id`, `space_id`, `parent_id`, `name`, `kind` (`expense`, `income`), `color`, `icon`,
  `is_system` (las de sistema no se borran), `system_key` (`unrecorded`, `interest_fees`, `uncategorized`),
  `sort_order`, `archived_at`.
- `transactions`:
  - `id`, `client_id`, `space_id`, `account_id`, `date`, `description` (texto original),
    `merchant_key` (comercio normalizado, sección 12.1), `notes`.
  - `direction` (`out`, `in`) y `amount_cents` positivo, en la moneda de la cuenta.
  - `original_currency` y `original_amount_cents` (si la operación fue en otra moneda), `exchange_rate` calculado.
  - `type`: `expense`, `income`, `transfer`, `card_payment`, `adjustment`, `refund`.
  - `category_id`, `person_id` (quién lo gastó), `plastic_id`, `income_source_id`, `is_business` (bool).
  - `source`: `manual`, `quick`, `statement`, `cfdi`, `adjustment`, `installment`.
  - `status`: `confirmed`, `to_identify` (le falta categoría o persona).
  - `transfer_id`, `card_period_id`, `installment_plan_id`, `installment_number`, `statement_import_id`,
    `statement_line_hash`, `cfdi_document_id`, `recurring_series_id`.
  - `created_by`, `updated_by`, `deleted_at`.
- `transfers`: `id`, `space_id`, `from_transaction_id`, `to_transaction_id`, `kind` (`transfer`,
  `card_payment`, `cash_withdrawal`). Las dos patas tienen el mismo importe en la moneda de cada cuenta.
- `categorization_rules`: `id`, `space_id`, `match_type` (`contains`, `starts_with`, `regex`), `pattern`,
  `account_id` (opcional), `category_id`, `person_id` (opcional), `is_business` (opcional), `priority`,
  `hits`, `created_from` (`manual`, `learned`).
- `exchange_rates`: `id`, `space_id`, `currency`, `rate_date`, `rate` (`NUMERIC(14,6)`, unidades de moneda base
  por unidad de la moneda), `created_by`.
- `income_sources`: `id`, `space_id`, `name`, `expected_amount_cents`, `frequency` (`weekly`, `biweekly`,
  `monthly`, `irregular`), `expected_day`, `is_business`, `archived_at`.

### 7.6 Tarjetas de crédito

- `card_periods`: `id`, `account_id`, `period_start`, `statement_date` (corte), `due_date` (límite de pago),
  `statement_balance_cents`, `minimum_payment_cents`, `no_interest_payment_cents`, `interest_charged_cents`,
  `fees_charged_cents`, `source` (`manual`, `statement`), `statement_import_id`, `notes`.
  El estado se calcula (sección 9.2), no se guarda.
- `installment_plans` (MSI): `id`, `account_id`, `description`, `purchase_date`, `total_cents`, `months`,
  `monthly_cents`, `first_charge_period`, `person_id`, `category_id`, `status` (`active`, `finished`, `cancelled`).

### 7.7 Importaciones

- `statement_profiles` (global): `id`, `bank_id`, `name`, `kind` (`credit_card`, `debit`), `version`,
  `rules` (JSONB, sección 10.4), `is_generic`, `active`, `notes`, `updated_by`.
- `statement_imports`: `id`, `client_id`, `space_id`, `account_id`, `profile_id`, `file_id`,
  `file_sha256`, `status` (`queued`, `processing`, `review`, `confirmed`, `failed`, `discarded`),
  `extraction_method` (`text`, `ocr`), `text_enc` (texto extraído, cifrado), `summary` (JSONB con los datos
  del resumen), `warnings` (JSONB), `error`, `created_by`, `confirmed_by`, `confirmed_at`.
- `statement_import_lines`: `id`, `import_id`, `line_no`, `date`, `description`, `amount_cents`,
  `direction`, `original_currency`, `original_amount_cents`, `plastic_last4`, `confidence` (0–1),
  `proposed_category_id`, `proposed_person_id`, `match_transaction_id` (posible duplicado),
  `decision` (`import`, `skip`, `merge`), `line_hash`.
- `stored_files`: `id`, `client_id`, `kind` (`statement_pdf`, `cfdi_xml`), `path`, `sha256`, `size`,
  `mime`, `delete_after`.

### 7.8 CFDI

- `cfdi_documents`: `id`, `client_id`, `space_id`, `uuid` (folio fiscal, único por espacio), `kind`
  (`I` ingreso, `E` egreso, `P` pago), `issuer_rfc`, `issuer_name`, `receiver_rfc`, `receiver_name`,
  `issue_date`, `currency`, `exchange_rate`, `subtotal_cents`, `taxes_cents`, `total_cents`, `payment_method`
  (PUE/PPD), `file_id`, `direction` (`issued`: lo emitió el usuario, ingreso; `received`: gasto),
  `transaction_id`, `status` (`pending`, `linked`, `ignored`).
- `space_tax_ids`: RFC(s) del espacio, para saber si un CFDI es emitido o recibido.

### 7.9 Análisis, topes, avisos y bitácora

- `recurring_series`: `id`, `space_id`, `merchant_key`, `account_id`, `frequency` (`weekly`, `biweekly`,
  `monthly`, `bimonthly`, `quarterly`, `yearly`), `typical_amount_cents`, `last_amount_cents`, `last_date`,
  `next_expected_date`, `status` (`suggested`, `confirmed`, `ignored`, `ended`), `source` (`detected`, `manual`),
  `category_id`, `name`.
- `budgets`: `id`, `space_id`, `category_id`, `monthly_limit_cents`, `alert_at_percent` (por omisión 80),
  `active`.
- `budget_alerts_sent`: `budget_id`, `month`, `threshold` (80, 100): evita avisos repetidos.
- `notification_prefs`: `user_id`, `space_id`, `kind`, `enabled`, `days_before` (para avisos de pago).
- `email_outbox`: `id`, `to_email`, `subject`, `body_html`, `body_text`, `kind`, `status`, `attempts`,
  `next_attempt_at`, `sent_at`, `error`.
- `audit_log`: `id`, `client_id` (nulo en acciones de plataforma), `space_id`, `user_id`, `action`,
  `entity`, `entity_id`, `before` (JSONB), `after` (JSONB), `ip`, `created_at`. Solo inserción: el rol de la
  app no tiene `UPDATE` ni `DELETE` sobre esta tabla.

### 7.10 Datos iniciales

Bancos (el superadministrador los revisa y ajusta desde el panel): BBVA México, Banorte, Santander, Banamex,
HSBC, Scotiabank, Inbursa, Banco Azteca, BanCoppel, Banregio, Hey Banco, BanBajío, Afirme, Invex,
American Express, Nu, Mercado Pago, Stori, Klar, Liverpool, Otro.

Categorías de gasto que se crean en cada espacio nuevo (el titular las edita):
- Vivienda: Renta o hipoteca, Mantenimiento, Predial.
- Servicios: Luz, Agua, Gas, Internet y teléfono.
- Supermercado.
- Comida fuera: Restaurantes, Comida a domicilio, Café y antojos.
- Transporte: Gasolina, Casetas, Estacionamiento, Taxi y apps, Mantenimiento del auto.
- Salud: Consultas, Farmacia, Seguro médico.
- Educación.
- Entretenimiento.
- Suscripciones.
- Ropa y cuidado personal.
- Hogar y muebles.
- Mascotas.
- Regalos.
- Viajes.
- Seguros.
- Impuestos.
- De sistema: Intereses y comisiones (`interest_fees`), Sin registrar (`unrecorded`), Sin categoría (`uncategorized`).

Categorías de ingreso: Sueldo u honorarios, Facturación, Reembolsos, Intereses ganados, Otros ingresos.

## 8. Reglas de negocio: movimientos, monedas y saldos

### 8.1 Tipos de movimiento

- Gasto (`expense`): sale dinero de una cuenta; lleva categoría de gasto y persona.
- Ingreso (`income`): entra dinero; lleva categoría de ingreso y, opcionalmente, fuente de ingreso.
- Devolución (`refund`): entra dinero que reduce un gasto (por ejemplo, una compra cancelada); lleva la categoría
  del gasto original y en los reportes resta de esa categoría.
- Transferencia (`transfer`, `card_payment`, retiro de efectivo): dos movimientos ligados por `transfers`. No cuentan
  como gasto ni como ingreso en ningún reporte.
- Ajuste (`adjustment`): lo genera la verificación de saldo (sección 8.4).

### 8.2 Captura manual y rápida

- Captura completa: cuenta, fecha, descripción, importe, moneda, categoría, persona, negocio/personal, notas.
- Captura rápida (pensada para el celular): importe, categoría (las 8 más usadas como botones), cuenta (por omisión
  Efectivo) y, opcional, descripción. Fecha de hoy y persona del usuario por omisión.
- Capturar un ingreso es igual de sencillo: importe, fuente, cuenta y fecha.
- Los movimientos manuales quedan `confirmed`. Los importados quedan `to_identify` hasta tener categoría y persona.

### 8.3 Monedas

- Cada cuenta tiene una moneda; por omisión, la del espacio (MXN).
- En un movimiento se elige la moneda de la operación (por omisión, la de la cuenta). Si es distinta, se captura el
  importe original y el importe que cobró o abonó la cuenta; el tipo de cambio se calcula de esos dos.
- Los reportes del espacio suman en la moneda base. Para cuentas en otra moneda se usa el tipo de cambio del
  movimiento si existe; si no, el último tipo de cambio que el usuario registró para esa moneda (tabla
  `exchange_rates` por espacio: fecha, moneda, tasa). No se consultan servicios externos en la versión 1.

### 8.4 Saldos y verificación

- Saldo calculado de una cuenta = saldo inicial + entradas − salidas (no borradas) hasta una fecha.
- En tarjetas de crédito el saldo es deuda: los cargos la aumentan y los pagos y devoluciones la reducen.
- Verificación de saldo: el usuario captura el saldo real que ve en el banco (o el efectivo que trae). Konto muestra
  la diferencia y, si el usuario acepta, crea un movimiento `adjustment` en la categoría de sistema "Sin registrar"
  por esa diferencia. Ese monto es dinero que salió (o entró) sin registro y se muestra como fuga (sección 12.4).

### 8.5 Reglas de categorización

- Al guardar o importar un movimiento se aplican las reglas del espacio en orden de prioridad; la primera que
  coincide propone categoría, persona y negocio/personal.
- Si el usuario corrige la categoría de un movimiento importado, Konto ofrece "¿Aplicar a futuros movimientos de
  <comercio>?". Si acepta, se crea una regla `learned` con el `merchant_key`.
- El titular administra las reglas: ver, editar, cambiar prioridad, borrar y probar contra los últimos movimientos.
- Palabras clave de intereses y comisiones (`INTERES`, `COMISION`, `IVA COMISION`, `ANUALIDAD`, `CARGO POR
  PAGO TARDIO`, etc.) proponen la categoría de sistema "Intereses y comisiones" en cualquier espacio.

### 8.6 Negocio o personal

- Cada movimiento tiene la marca `is_business`. No separa cuentas: solo permite filtrar y ver cuánto de lo que entra
  y sale corresponde al negocio.
- Las fuentes de ingreso y las reglas pueden fijar la marca por omisión.

## 9. Tarjetas de crédito

### 9.1 Alta

Nombre, banco, últimos 4 dígitos, moneda, límite de crédito, día de corte, regla del límite de pago (días después del
corte o día fijo), plástico titular y adicionales (cada uno con persona y últimos 4 dígitos).

### 9.2 Periodos

- Konto genera los periodos a partir del día de corte (si el día no existe en el mes, el último día del mes).
- Cada periodo guarda, capturados a mano o tomados del estado de cuenta: saldo al corte, pago mínimo, pago para no
  generar intereses, intereses y comisiones cobrados.
- Pagos: son transferencias hacia la tarjeta (`card_payment`) desde una cuenta de débito o efectivo, o un abono
  sin cuenta de origen si se pagó desde algo que no se controla en Konto. Un pago se asocia al periodo cuyo límite
  de pago es el siguiente a su fecha.
- Estado calculado del periodo:
  - Pendiente: aún no llega el límite y lo pagado es menor al pago para no generar intereses.
  - Pagado sin intereses: lo pagado hasta el límite ≥ pago para no generar intereses.
  - Pago parcial: lo pagado está entre el mínimo y el pago para no generar intereses (generará intereses).
  - Solo mínimo o menos / Vencido: lo pagado es menor al mínimo al pasar el límite.
- Pantalla de la tarjeta: periodo actual (cargos acumulados, fecha de corte, días para pagar), historial de
  periodos con su estado, MSI vigentes y crédito disponible.

### 9.3 Meses sin intereses

- Se registra el plan: descripción, fecha de compra, total, meses, mensualidad, primer periodo, persona y categoría.
- El gasto completo de la compra se reconoce en su categoría en el mes de la compra (es cuando se decidió gastar).
  Las mensualidades son cargos de la tarjeta que no vuelven a contar como gasto, para no duplicar; se ligan al plan
  con `installment_plan_id` y `installment_number`.
- Si un estado de cuenta trae líneas de MSI (por ejemplo "3/12"), la importación las relaciona con el plan
  existente o propone crearlo.
- Vista de compromisos: suma mensual de MSI vigentes por tarjeta y en total, mes en que termina cada uno y cuánto
  baja el compromiso mes a mes.

### 9.4 Cuentas de débito y efectivo

- Saldo calculado y verificación de saldo (sección 8.4).
- Un retiro de efectivo en cajero es una transferencia de la cuenta de débito a la cuenta Efectivo.
- La comisión del cajero, si la hay, es un gasto aparte en "Intereses y comisiones".

## 10. Importación de estados de cuenta

### 10.1 Flujo

1. El usuario elige la cuenta (tarjeta o débito) y sube el PDF. Konto propone el perfil según el banco de la cuenta;
   el usuario puede elegir otro o el perfil genérico.
2. Se calcula el SHA-256: si ese archivo ya se importó en el espacio, se avisa y no se procesa de nuevo.
3. La importación entra a la cola (`queued`) y la procesa el worker (`processing`).
4. Extracción de texto (sección 10.2), aplicación del perfil (10.3–10.4) y conciliación (10.6).
5. Estado `review`: el usuario ve la vista previa (10.7), corrige y confirma.
6. Al confirmar se crean los movimientos, se actualiza o crea el periodo de la tarjeta con los datos del resumen y la
   importación queda `confirmed`. Todo en una sola transacción de base de datos.

### 10.2 Extracción de texto

- Primero `pdftotext -layout` por página.
- Si una página tiene menos de 40 caracteres útiles, se considera escaneada y pasa a OCR:
  `pdftoppm -r 300 -gray` y después `tesseract -l spa --psm 6` sobre la imagen. Antes del OCR se mejora la imagen
  (escala de grises, umbral y enderezado básico si Tesseract lo permite).
- El resultado es una lista de páginas con sus líneas de texto; se guarda cifrado en la importación.
- Si se usó OCR en cualquier página: `extraction_method = ocr`, cada línea lleva la confianza que dio Tesseract y
  la vista previa avisa que hay que revisar con más cuidado.
- Límite de tiempo por archivo (por omisión 120 segundos) y por página de OCR (30 segundos).

### 10.3 Perfiles de lectura

- Son globales: el superadministrador los crea, prueba y publica; sirven para todos los clientes.
- Cada perfil pertenece a un banco y a un tipo de cuenta (crédito o débito). Puede haber varios por banco
  (formatos distintos) y tienen versión: editar un perfil publicado crea una versión nueva; las importaciones
  guardan qué versión usaron.
- Existe un perfil genérico (`is_generic`) que intenta leer cualquier estado de cuenta (sección 10.5).
- Exportar e importar perfiles como JSON, para respaldarlos o pasarlos entre entornos.

### 10.4 Reglas de un perfil (JSON)

```json
{
  "detect": ["TEXTO QUE IDENTIFICA ESTE FORMATO"],
  "date_formats": ["02/01/2006", "02-Jan-06", "02 Jan"],
  "month_names": "es",
  "decimal_separator": ".",
  "summary": {
    "statement_date":     "(?i)fecha de corte[:\\s]+(?P<value>\\d{2}[/-]\\w{3}[/-]\\d{2,4})",
    "due_date":           "(?i)fecha l[ií]mite de pago[:\\s]+(?P<value>...)",
    "statement_balance":  "(?i)saldo al corte[:\\s]+\\$?(?P<value>[\\d,]+\\.\\d{2})",
    "minimum_payment":    "(?i)pago m[ií]nimo[:\\s]+\\$?(?P<value>[\\d,]+\\.\\d{2})",
    "no_interest_payment":"(?i)pago para no generar intereses[:\\s]+\\$?(?P<value>[\\d,]+\\.\\d{2})",
    "total_charges":      "...",
    "total_credits":      "..."
  },
  "movements": {
    "start": "(?i)detalle de movimientos",
    "end": "(?i)total de movimientos|resumen de",
    "line": "^(?P<date>\\d{2}-\\w{3}-\\d{4})\\s+(?P<description>.+?)\\s+(?P<sign>[+-])?\\s*\\$?(?P<amount>[\\d,]+\\.\\d{2})$",
    "continuation": "^\\s{10,}(?P<description>\\S.*)$",
    "credit_when": { "sign": "+", "description_regex": "(?i)su pago|abono|bonificaci" },
    "ignore": ["(?i)^saldo anterior"],
    "foreign_currency": "(?i)(?P<original_amount>[\\d,]+\\.\\d{2})\\s+(?P<original_currency>USD|EUR)",
    "installment": "(?i)(?P<number>\\d{1,2})\\s*/\\s*(?P<months>\\d{1,2})",
    "plastic_section": "(?i)tarjeta (adicional|titular).*?(?P<last4>\\d{4})"
  }
}
```

- Las expresiones regulares usan la sintaxis de Go (`regexp`, RE2). Los grupos con nombre son los que Konto
  entiende; los que no estén se ignoran.
- `plastic_section`: cuando aparece, las líneas siguientes se asignan a ese plástico (y así a su persona) hasta la
  siguiente sección.
- Validación al guardar: el JSON se valida contra un esquema y todas las expresiones deben compilar.

### 10.5 Perfil genérico

Sin reglas de banco, intenta:
- Encontrar líneas que empiezan con una fecha reconocible (formatos numéricos y con mes en español abreviado) y
  terminan con un importe.
- Tomar el texto intermedio como descripción y unir líneas de continuación con sangría.
- Detectar abonos por palabras (`PAGO`, `ABONO`, `DEPOSITO`, `BONIFICACION`, `DEVOLUCION`) o por signo.
- Buscar en el texto los datos del resumen con frases comunes ("fecha de corte", "pago mínimo", "pago para no
  generar intereses", "saldo al corte").
Su resultado siempre va con el aviso "Lectura genérica: revisa todos los movimientos".

### 10.6 Conciliación y duplicados

- `line_hash` = SHA-256 de cuenta + fecha + importe + descripción normalizada + número de ocurrencia en el archivo.
  Si ya existe un movimiento con ese hash (de otra importación con periodos encimados), la línea se marca `skip`.
- Para cada línea se buscan movimientos manuales o rápidos de la misma cuenta, mismo importe, fecha ±3 días y sin
  importación ligada. Si hay uno, se propone `merge`: se conserva el movimiento existente (con su categoría y
  persona) y se le liga la línea del estado de cuenta.
- Líneas de pago a la tarjeta: se proponen como pago (`card_payment`); si existe la transferencia desde la cuenta
  de débito, se concilian con ella.

### 10.7 Vista previa

- Encabezado: archivo, perfil y versión, método (texto u OCR), datos del resumen encontrados (editables).
- Validación de totales: si el perfil encontró total de cargos y abonos, se comparan con la suma de las líneas y
  se muestra si cuadran. Si no cuadran, aviso visible.
- Tabla de líneas: fecha, descripción, importe, plástico/persona, categoría propuesta, decisión (importar, omitir,
  unir) y confianza. Las líneas de baja confianza (OCR < 0.8) se resaltan.
- Edición en línea de fecha, descripción, importe, categoría y persona; acciones por lote (asignar categoría o
  persona a varias líneas).
- Botones: Confirmar importación, Guardar para después, Descartar.
- Las líneas sin categoría o sin persona entran como `to_identify`, con origen "Estado de cuenta". La bandeja
  "Por identificar" las reúne para todo el espacio.

### 10.8 Probador de perfiles (panel de superadministrador)

- Subir un PDF de prueba (no se guarda: vive solo en memoria o en un temporal que se borra al terminar).
- Ver el texto extraído con números de línea y el método usado.
- Editar las reglas del perfil y ver al instante qué líneas se reconocen, qué datos del resumen se encontraron y
  qué líneas quedaron sin leer dentro de la sección de movimientos.
- Guardar como borrador o publicar una versión.
- Copiar el texto extraído al portapapeles, para poder pedir ayuda con un perfil sin compartir el PDF.

## 11. CFDI

- Subir uno o varios XML (o un ZIP con XML) de CFDI 4.0 (y 3.3 para facturas anteriores).
- Se lee: UUID del timbre, tipo (I, E, P), emisor, receptor, fecha, moneda, tipo de cambio, subtotal, impuestos,
  total, método de pago.
- Si el RFC emisor está en los RFC del espacio, es un ingreso facturado; si el receptor está, es un gasto facturado.
  Si no coincide ninguno, se pregunta.
- UUID repetido en el espacio: se avisa y no se duplica.
- Para cada CFDI, Konto busca un movimiento existente con importe igual y fecha cercana (±10 días) y propone ligarlo;
  si no hay, propone crear el ingreso o gasto con la marca de negocio.
- Las facturas PPD quedan pendientes hasta que llega su complemento de pago (tipo P) o el usuario las liga a un
  movimiento.
- Vista de CFDI: lista con filtros (emitidos o recibidos, mes, ligado o pendiente) y totales del mes.
- No se valida el CFDI contra el SAT en la versión 1.

## 12. Análisis: recurrentes, hormiga y fugas

### 12.1 Comercio normalizado (`merchant_key`)

A partir de la descripción: mayúsculas, sin acentos, sin números de referencia, autorización, folios ni fechas,
sin prefijos de procesador comunes cuando no aportan (por ejemplo `CLIP*`, `MERPAGO*`, `SR*`), espacios
compactados. Ejemplos: `NETFLIX.COM 866-579` → `NETFLIX COM`; `OXXO GASOLINERA 1234 MTY` → `OXXO GASOLINERA MTY`.
Las reglas de normalización viven en código con pruebas; el usuario puede renombrar el comercio para mostrarlo.

### 12.2 Cargos recurrentes

- Proceso diario (worker) por espacio: agrupa gastos de los últimos 13 meses por `merchant_key` y cuenta.
- Es candidato si tiene al menos 3 cargos (2 para anuales con historial suficiente), intervalos consistentes
  (semanal 6–8 días, quincenal 13–17, mensual 26–35, bimestral 55–65, trimestral 85–97, anual 350–380) y
  variación del importe ≤ 15 %.
- Se crea una serie `suggested`. El usuario la confirma (con nombre y categoría), la ignora o la marca como
  terminada. Las ignoradas no se vuelven a sugerir.
- Avisos: serie nueva detectada, importe que subió más de 5 % respecto al típico, cargo esperado que no llegó
  (posible cancelación o cambio de tarjeta).
- El usuario también puede dar de alta a mano un gasto fijo (renta, colegiaturas) como serie `confirmed` con
  `source = manual`, aunque todavía no tenga historial.
- Vista "Gastos fijos": series confirmadas + MSI vigentes, con el total mensual comprometido y su peso frente al
  ingreso esperado.

### 12.3 Gasto hormiga

- Gastos con importe menor al umbral del espacio (por omisión $200).
- Por mes: total, número de compras, comercios y categorías con más compras chicas, y comparación con el promedio
  de los 3 meses anteriores.

### 12.4 Fugas

Tablero "Fugas del mes":
- Sin registrar: suma de ajustes de verificación de saldo.
- Intereses y comisiones: suma de esa categoría de sistema.
- Gasto hormiga del mes.
- Suscripciones y recurrentes: total mensual y las nuevas del mes.
- Categorías arriba de su promedio de 3 meses (más de 20 %) o arriba de su tope.
- Por identificar: cantidad e importe pendiente.

### 12.5 Tablero principal

- Mes actual (con selector de mes): ingresos, gastos, diferencia, y comparación con el mes anterior.
- Gasto por categoría (barras) y su evolución de 6 meses (líneas).
- Gasto por persona y por cuenta.
- Negocio vs personal.
- Próximos pagos de tarjeta (fecha, pago para no generar intereses, lo pagado).
- Compromisos fijos del mes (recurrentes + MSI).
- Accesos rápidos: capturar gasto, subir estado de cuenta, bandeja por identificar.
- Filtros globales: espacio, rango de fechas, persona, cuenta, negocio/personal.

## 13. Topes y avisos por correo

### 13.1 Topes

- Tope mensual por categoría (incluye sus subcategorías). Aviso al llegar al porcentaje configurado (por omisión
  80 %) y al 100 %, una sola vez por mes y umbral.
- Vista de topes: barra de avance por categoría con lo gastado y lo que queda.

### 13.2 Avisos

| Aviso | A quién | Cuándo |
|---|---|---|
| Límite de pago de tarjeta | Titulares y editores del espacio | 5 días y 1 día antes (configurable), si no está pagado el monto para no generar intereses |
| Tope al 80 % y al 100 % | Titulares del espacio | Al registrarse el movimiento que lo cruza |
| Recurrente nuevo, subió de precio o no llegó | Titulares del espacio | Proceso diario |
| Resumen semanal | Titulares (opcional para editores) | Lunes por la mañana: gastos de la semana, por identificar, próximos pagos |
| Importación lista para revisar o fallida | Quien la subió | Al terminar el proceso |
| Seguridad (sección 5.5) | El usuario | Al ocurrir |
| Invitación y restablecimiento | El usuario | Al solicitarse |

- Cada usuario activa o desactiva cada aviso por espacio (los de seguridad no se pueden desactivar).
- Envío por SMTP con la configuración del entorno; los correos pasan por la cola `email_outbox` con reintentos
  (1, 5, 30 minutos, 2 horas; después queda fallido y visible en el panel).
- Plantillas HTML sencillas con la marca (logotipo, colores), siempre con versión de texto plano.
- Los correos no incluyen números de cuenta completos ni datos más allá de lo necesario; enlazan a Konto.

## 14. Bitácora

- Se registra: altas, cambios y bajas de movimientos, cuentas, tarjetas, periodos, categorías, reglas, topes,
  miembros y roles; importaciones (subida, confirmación, descarte); verificaciones de saldo; inicios de sesión,
  fallos, bloqueos, cambios de 2FA; acciones del superadministrador.
- Cada registro guarda antes y después (JSON) de los campos que cambiaron, quién, cuándo y desde qué IP.
- Vista para el titular del espacio: filtros por fecha, usuario, tipo de entidad y acción. Desde un movimiento se
  puede ver su historial.
- El superadministrador ve la bitácora de plataforma (clientes, usuarios, accesos), no la financiera de los clientes.

## 15. Interfaz

### 15.1 Identidad

- Archivos en `docs/marca/` (logotipos claro, oscuro y monocromo; isotipo; iconos de app; favicon).
- Paleta: azul `#06469E` (principal), verde `#10D99A` (acento y positivo), oscuro `#10233B` (fondo en modo oscuro),
  claro `#E5F0FF` (texto en modo oscuro), blanco `#FFFFFF`. Rojo para alertas y negativos: definir uno que contraste
  bien en ambos modos y registrarlo en `DECISIONS.md`.
- Tipografía: Nunito Sans (licencia OFL), incluida en el frontend con el paquete `@fontsource-variable/nunito-sans`
  o con sus archivos WOFF2 copiados al proyecto; nunca cargada desde Google Fonts. Importes con
  `font-variant-numeric: tabular-nums` para que las columnas queden alineadas; si la fuente no lo soporta, usar
  la alternativa del sistema solo en importes y registrarlo.
- Modo claro y oscuro, con la preferencia del sistema por omisión y selector manual.
- Variables CSS para colores, espacios y radios en un solo archivo de tema.

### 15.2 Diseño responsivo y PWA

- Pensado primero para celular: navegación inferior con Inicio, Movimientos, Capturar (botón central), Tarjetas y Más.
  En escritorio, barra lateral.
- PWA instalable en iOS y Android: `manifest.webmanifest`, íconos de `docs/marca/`, color de tema. El service worker
  solo guarda la estructura de la app; nunca guarda datos financieros sin conexión.
- Accesible: contraste AA, navegación con teclado, etiquetas en formularios.

### 15.3 Pantallas

- Inicio de sesión, 2FA, restablecer contraseña, aceptar invitación.
- Selector de espacio (si el usuario tiene varios) en la barra superior.
- Tablero (12.5) y Fugas (12.4).
- Movimientos: lista con filtros y búsqueda, detalle con historial, captura completa y rápida.
- Por identificar: bandeja con edición rápida y por lote.
- Cuentas: lista con saldos, detalle, verificación de saldo.
- Tarjetas: lista con periodo actual y estado, detalle con periodos, pagos y MSI.
- Importar: subir PDF, historial de importaciones, vista previa.
- CFDI: subir y lista.
- Gastos fijos (recurrentes + MSI), Topes, Ingresos (fuentes y esperado vs recibido).
- Configuración del espacio (titular): categorías, reglas, personas, miembros y roles, RFC, umbral hormiga, zona horaria.
- Configuración del cliente (titular del cliente): espacios, usuarios, exigir 2FA.
- Mi cuenta: datos, contraseña, 2FA, sesiones, dispositivos recordados, avisos.
- Bitácora (titular).
- Panel `/admin` (sección 16).

## 16. Panel de superadministrador

- Acceso solo con 2FA activo.
- Clientes: lista, alta (con su titular), suspender o reactivar, límite de usuarios, ver usuarios y su último acceso.
  No muestra datos financieros.
- Usuarios: buscar, desactivar o reactivar, cerrar sesiones, restablecer 2FA, reenviar invitación, desbloquear.
- Catálogo de bancos y monedas.
- Perfiles de lectura y probador (sección 10.8).
- Estado del sistema: cola de correo (pendientes y fallidos, reintentar), cola de importaciones (en proceso,
  fallidas sin datos financieros, solo el error), versión del binario, última migración, espacio en disco del
  directorio de datos.
- Bitácora de plataforma.

## 17. Configuración, despliegue y respaldos

### 17.1 Configuración

Variables de entorno (con archivos `config.env` y `owner.env`, como ADEL POS Cloud):
`KONTO_ENV` (`dev`, `test`, `prod`), `KONTO_PUBLIC_URL`, `KONTO_LISTEN`, `KONTO_DATABASE_URL` (rol app),
`KONTO_OWNER_DATABASE_URL` (solo en `owner.env`), `KONTO_DATA_DIR`, `KONTO_DATA_KEY`, `KONTO_SMTP_HOST`,
`KONTO_SMTP_PORT`, `KONTO_SMTP_USER`, `KONTO_SMTP_PASSWORD`, `KONTO_SMTP_FROM`, `KONTO_TRUSTED_PROXIES`,
`KONTO_PDFTOTEXT`, `KONTO_PDFTOPPM`, `KONTO_TESSERACT` (rutas de los ejecutables).
`deploy/config.env.example` y `deploy/owner.env.example` documentan cada variable.

### 17.2 Despliegue (guía en `docs/INSTALACION_VPS.md`)

- Mismo esquema que ADEL POS Cloud: binario compilado en la Mac (`CGO_ENABLED=0`, `-trimpath`, `linux/amd64` o
  `arm64` según `uname -m`), copiado con `scp`, verificación SHA-256, instalado en `/srv/konto/<entorno>/bin/konto`.
- Configuración en `/srv/konto/<entorno>/shared/` (permisos 0600, solo root y el grupo del servicio).
- Datos en `/srv/konto/<entorno>/data/` (archivos cifrados), propiedad del usuario del servicio.
- Usuario de sistema `konto-<entorno>` sin shell ni home.
- Servicios systemd: `konto-<entorno>-api.service`, `konto-<entorno>-worker.service`, timers de mantenimiento y
  respaldo. Endurecimiento revisado con `systemd-analyze security`.
- PostgreSQL 18 ya instalado en el VPS por ADEL POS Cloud: Konto usa base y roles propios en el mismo clúster, sin
  tocar las bases de la nube.
- Instalación de `poppler-utils`, `tesseract-ocr` y `tesseract-ocr-spa`.
- Nginx con sitio propio por dominio, proxy a `127.0.0.1:<puerto>`, `client_max_body_size 20m`, Certbot para TLS.
- El propietario ejecuta la guía; Claude Code solo la escribe.

### 17.3 Respaldos

- Diario: `pg_dump` en formato custom de la base del entorno y copia del directorio `data/uploads` (ya cifrado),
  30 días de retención (configurable; D-088), un fallo no borra respaldos anteriores.
- La llave `KONTO_DATA_KEY` se respalda aparte (sin ella los archivos no se pueden leer): la guía lo indica con claridad.
- Copia fuera del VPS: la hace el propietario a mano, cuando decide, descargando los respaldos cifrados a su Mac
  (la guía explica cómo comprobarlos y restaurarlos ahí).
- La guía incluye prueba de restauración en una base temporal.

## 18. Pruebas

- Go: pruebas unitarias de reglas de negocio (saldos, periodos, estados de pago, MSI, recurrentes, normalización
  de comercios, perfiles de lectura, CFDI) y de integración con la base (`KONTO_REQUIRE_DB=1`), incluida una prueba
  de que RLS impide leer datos de otro cliente y de que el superadministrador no ve tablas financieras.
- Lectura de PDF: `scripts/gen-statements` genera estados de cuenta sintéticos en PDF con distintos formatos
  (texto, y versión rasterizada para probar OCR). Los perfiles de prueba en `testdata/profiles/` leen esos PDF.
  No se usan PDF reales.
- Frontend: Vitest y Testing Library para componentes con lógica (captura, vista previa, formatos de dinero).
- Prueba de punta a punta con un script que levanta la API con una base temporal y recorre: alta de cliente,
  invitación, inicio de sesión con 2FA, alta de cuenta y tarjeta, captura, importación sintética, confirmación.

## 19. Etapas y versiones

| Etapa | Contenido | Versión al terminar |
|---|---|---|
| 1 | Base del proyecto, base de datos, autenticación, 2FA, superadministrador y clientes | 0.1.0 |
| 2 | Espacios, roles, usuarios del cliente, personas, bitácora | 0.2.0 |
| 3 | Catálogos, cuentas, tarjetas, categorías, movimientos, transferencias, ingresos, captura rápida, verificación de saldo | 0.3.0 |
| 4 | Despliegue de pruebas en el VPS, respaldos, PWA | 0.4.0 |
| 5 | Periodos de tarjeta, pagos, MSI, correo y avisos de pago | 0.5.0 |
| 6 | Importación de estados de cuenta: texto, OCR, perfiles, probador, vista previa, conciliación, reglas | 0.6.0 |
| 7 | CFDI | 0.7.0 |
| 8 | Recurrentes, hormiga, fugas, tablero completo, topes y resto de avisos | 0.8.0 |
| 9 | Cierre: guía de instalación de pruebas y producción en el VPS | 1.0.0 |

Después de la etapa 9: el propietario instala los dos entornos con `docs/INSTALACION_VPS.md`, empieza el uso real
en producción de forma gradual y crea la etiqueta `v1.0.0` cuando producción ya está comprobada.
