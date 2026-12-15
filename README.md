# Konto

**Control claro de tu dinero.** Aplicación web para llevar el control de gastos e ingresos de un hogar y
detectar fugas de dinero.

- Backend: un solo binario de Go (`konto`) con subcomandos.
- Frontend: React + Vite + TypeScript, incrustado en el binario.
- Base de datos: PostgreSQL 18, con aislamiento por cliente (seguridad por fila).

La especificación completa está en [docs/ESPECIFICACION.md](docs/ESPECIFICACION.md) y el trabajo se hace por
etapas ([docs/etapas/](docs/etapas/)). El avance está en [AVANCE.md](AVANCE.md) y las decisiones en
[docs/DECISIONS.md](docs/DECISIONS.md).

## Requisitos en la Mac

- Go 1.27.3 (el archivo `go.mod` fija la versión; Go la descarga solo si hace falta).
- PostgreSQL 18 de Homebrew (`brew install postgresql@18`).
- Node.js LTS vigente, solo para compilar el frontend.

## Arranque rápido (desarrollo)

```
scripts/dev-db.sh start        # crea y arranca la base local (solo la primera vez la crea)
scripts/build.sh               # compila el frontend y el binario bin/konto
bin/konto migrate              # aplica las migraciones
bin/konto admin create-superadmin --email tu@correo.com --name "Tu nombre"
bin/konto api                  # API y frontend en http://localhost:8720
bin/konto worker               # en otra terminal: procesa la cola de correo
```

`create-superadmin` imprime un enlace de un solo uso: ábrelo en el navegador para definir la contraseña y
activar la verificación en dos pasos (sin ella no se puede usar el panel `/admin`).

En desarrollo los correos no se envían: se escriben en `.local/mail/` (un `.txt` con el enlace y un `.html`
con el correo como se vería).

Para trabajar en el frontend con recarga automática: `scripts/dev.sh` y abrir http://localhost:5173.

## Comprobaciones

```
gofmt -l . && go build ./... && go vet ./... && go test ./...
cd web && npm run lint && npm run typecheck && npm test && npm run build
```

`KONTO_REQUIRE_DB=1 go test ./...` corre además las pruebas de integración contra la base local.

`scripts/e2e.sh` corre las pruebas de punta a punta: compila el binario y recorre con él, contra bases
temporales vacías, los criterios de aceptación de cada etapa. La de la etapa 1 cubre migrar,
superadministrador, verificación en dos pasos, alta de cliente, invitación por correo, dispositivo recordado,
bloqueo por intentos fallidos y recuperación de contraseña; la de la etapa 2, espacios, usuarios del cliente
con su límite, roles por espacio, revocar un acceso, exigir la verificación en dos pasos, cambiar de app
autenticadora, la cola de correo cifrada y la bitácora del espacio.

## Estructura

```
cmd/konto/     binario único con subcomandos (api, migrate, worker, maintenance, admin)
internal/      paquetes de Go (configuración, base, acceso, plataforma, espacios, correo, bitácora, API)
migrations/    migraciones SQL numeradas, incrustadas en el binario
web/           frontend React + Vite + TypeScript
scripts/       base local, compilación, arranque de desarrollo y prueba de punta a punta
deploy/        archivos de ejemplo para instalar en el VPS
docs/          especificación, etapas, decisiones y marca
.local/        secretos y datos locales (no se sube)
```
