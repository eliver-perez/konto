# Reanudar

## 1. Etapa vigente

Etapa 1 — Base del proyecto, autenticación y superadministrador (versión al terminar: 0.1.0).
Prompt: `docs/etapas/ETAPA_01_base_y_acceso.md`.

## 2. Plan

- [x] 1. Estructura del repositorio: `go.mod`, `.gitignore`, `README.md`, `AVANCE.md`, `docs/DECISIONS.md`, `docs/REANUDAR.md`.
- [x] 2. `scripts/`: `dev-db.sh` (probado), `build.sh` y `dev.sh` (escritos; se prueban en el paso 14).
- [x] 3. `internal/config`: variables y archivos `.env`, validación; `deploy/*.env.example`.
- [x] 4. Migraciones incrustadas y `konto migrate`; `migrations/0001_plataforma_y_acceso.sql`.
- [x] 5. `internal/db`: `WithScope`, `InClient`, `InPlatform`; pruebas de RLS (`internal/db/rls_test.go`).
- [x] 6. Autenticación (`internal/auth`, `internal/seal`): Argon2id, contraseñas comunes, sesiones, CSRF, límites,
      2FA TOTP con QR, códigos de recuperación, dispositivo recordado, restablecimiento, invitaciones. Con pruebas.
- [x] 7. Correo (`internal/notify`): `email_outbox`, SMTP desde `konto worker`, modo de desarrollo en `.local/mail/`. Con pruebas.
- [x] 8. `konto admin create-superadmin --email --name` y `reset-2fa`; `konto maintenance` (`internal/cli`,
      `internal/platform/console.go`). Con pruebas.
- [x] 9. Acceso: API (`internal/httpapi`, `konto api`) y pantallas (`web/src/pages/`, `web/src/pages/account/`).
- [x] 10. Panel `/admin`: API (`internal/platform`, `handlers_admin.go`) y pantallas (`web/src/pages/admin/`).
- [x] 11. Bitácora: se escribe en todas las acciones; `GET /api/v1/admin/audit` y vista `/admin/bitacora`.
- [x] 12. Frontend base (`web/`): tema, Nunito Sans local, claro y oscuro, navegación responsiva, componentes base,
      formato de dinero y fechas. 171 pruebas de Vitest.
- [x] 13. Encabezados de seguridad (`internal/httpapi/middleware.go`) y página de «frontend no compilado»
      (`internal/webui`, `web/embed.go`). Con pruebas.
- [x] 14. Pruebas, comprobaciones de `CLAUDE.md`, revisión de seguridad (D-025 a D-028), prueba de punta a punta
      y reporte final.

## 3. En curso

**Etapa terminada** (14 de diciembre de 2026, versión 0.1.0). No queda trabajo a medias.

El reporte final está en `AVANCE.md` (resumen, cómo probarlo, comprobaciones, revisión de seguridad, pasos
para el propietario y pendientes). El commit y la etiqueta `v0.1.0` los hace el propietario.

## 4. Siguiente paso

Etapa 2: `docs/etapas/ETAPA_02_espacios_y_roles.md`. Al empezarla: leer completo ese prompt, sustituir este
archivo por el plan de la etapa 2 y tener presentes las notas de D-027 para esa etapa (la seguridad por fila
aísla por cliente, no por usuario; falta la ruta de `clients.require_2fa` y la guardia de las rutas de la
aplicación). El plan de arriba queda como registro de la etapa 1.

## 5. Comandos

```
scripts/dev-db.sh start                                   # base local (clúster propio, puerto 55720)
gofmt -l . && go build ./... && go vet ./... && go test ./...
KONTO_REQUIRE_DB=1 go test ./...                          # incluye las pruebas de integración
cd web && npm run lint && npm run typecheck && npm test && npm run build
scripts/e2e.sh                                            # compila bin/konto y corre la prueba de punta a punta
go run ./cmd/konto migrate                                # aplica migraciones a konto_dev
go run ./cmd/konto admin create-superadmin --email CORREO --name NOMBRE
go run ./cmd/konto api                                    # API y frontend en http://127.0.0.1:8720
scripts/dev-db.sh reset --yes                             # deja konto_dev vacía
```

Si `web/node_modules` no existe: `cd web && npm ci`. Sin `web/dist`, la API muestra la página 503 de
«frontend no compilado» y las pruebas de Go pasan igual.

## 6. Decisiones

D-001 a D-028.

## 7. Problemas abiertos

Ninguno. Pasan todas las comprobaciones de Go (incluidas las de integración, cuatro corridas seguidas), las del
frontend y `scripts/e2e.sh`. Dudas para el propietario: las de la sección 5 de `AVANCE.md` (colores de D-018 y
las reglas de acceso que cambiaron con la revisión de seguridad, D-026).
