# Konto

**Control claro de tu dinero.** Aplicación web para llevar el control de gastos e ingresos de un hogar y
detectar fugas de dinero. Versión 1.0.0; los cambios de cada versión están en [CHANGELOG.md](CHANGELOG.md).

## Qué hace

- **Cuentas y tarjetas:** cuentas de débito, efectivo y tarjetas de crédito con sus plásticos, periodos de corte,
  pago para no generar intereses, compras a meses sin intereses y verificación de saldo.
- **Movimientos e ingresos:** captura rápida desde el celular, transferencias, otra moneda, reglas de
  categorización, e ingresos esperados contra recibidos.
- **Estados de cuenta en PDF:** los lee con texto o con OCR según un perfil de lectura por banco, muestra una vista
  previa y concilia con lo ya capturado. Los perfiles se crean y se prueban en el panel
  ([docs/PERFILES_DE_LECTURA.md](docs/PERFILES_DE_LECTURA.md)).
- **CFDI:** sube XML o ZIP de facturas 4.0 y 3.3, los clasifica por RFC y los liga con los movimientos, incluidos
  los complementos de pago.
- **Fugas de dinero:** gastos recurrentes y fijos, gasto hormiga, fugas del mes, tablero con el periodo anterior y
  topes por categoría.
- **Avisos por correo:** límite de pago de la tarjeta, topes, recurrentes y un resumen semanal.
- **Varios hogares en una instalación:** cada cliente está aislado en la base (seguridad por fila de PostgreSQL),
  con espacios, roles, verificación en dos pasos y bitácora.
- **App en el celular:** se instala desde el navegador (PWA), sin tienda.
- **Respaldos:** diarios, cifrados con `age`, con prueba de restauración.

## Cómo está hecho

- Backend: un solo binario de Go (`konto`) con subcomandos: `api`, `worker`, `migrate`, `maintenance` y `admin`.
- Frontend: React + Vite + TypeScript, incrustado en el binario.
- Base de datos: PostgreSQL 18.
- En el servidor: Ubuntu 24.04 con systemd y Nginx; Poppler y Tesseract para leer los PDF.

## Requisitos en la Mac

- Go 1.27.3 (el archivo `go.mod` fija la versión; Go la descarga solo si hace falta).
- PostgreSQL 18 de Homebrew (`brew install postgresql@18`).
- Node.js LTS vigente, solo para compilar el frontend.
- Para leer PDF y probar los respaldos: `brew install poppler tesseract tesseract-lang age`.

## Arranque rápido (desarrollo)

```
scripts/dev-db.sh start        # crea y arranca la base local (solo la primera vez la crea)
scripts/build.sh               # compila el frontend y el binario bin/konto
bin/konto migrate              # aplica las migraciones
bin/konto admin create-superadmin --email tu@correo.com --name "Tu nombre"
bin/konto api                  # API y frontend en http://localhost:8720
bin/konto worker               # en otra terminal: cola de correo, importaciones y avisos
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

`KONTO_REQUIRE_DB=1 go test ./...` corre además las pruebas de integración contra la base local, y
`KONTO_REQUIRE_OCR=1` exige las de lectura con OCR (sin estas variables, se omiten si falta la base o Tesseract).

`scripts/e2e.sh` corre las pruebas de punta a punta: compila el binario y recorre con él, contra bases temporales
vacías, los criterios de aceptación de cada etapa, incluido el respaldo cifrado y su restauración.

Las pruebas usan solo datos sintéticos que genera el propio proyecto: `scripts/gen-statements` (estados de cuenta
en PDF), `scripts/gen-cfdi` (XML de CFDI en `testdata/cfdi/`) y `scripts/gen-samples` (el material de las
comprobaciones en el VPS).

## Instalar en el servidor

`scripts/build.sh --vps amd64` (o `arm64`) arma en `bin/` el paquete para el VPS, con su suma SHA-256: el binario,
el script de respaldo y, para cada entorno (pruebas y producción), sus unidades de systemd, su sitio de Nginx, su
envoltura de consola y sus ejemplos de configuración. Los archivos de `deploy/` son plantillas que
`deploy/render.sh` llena con los valores de cada entorno.

La guía completa, paso a paso y con una comprobación en cada paso, es
[docs/INSTALACION_VPS.md](docs/INSTALACION_VPS.md): instalación de pruebas y producción, primer respaldo, correo,
descarga de respaldos, actualizaciones y qué hacer si algo falla.

## Documentos

| Documento | Para qué |
| --- | --- |
| [docs/INSTALACION_VPS.md](docs/INSTALACION_VPS.md) | Instalar, actualizar y mantener Konto en el VPS |
| [docs/PERFILES_DE_LECTURA.md](docs/PERFILES_DE_LECTURA.md) | Crear y probar los perfiles de lectura de los bancos |
| [docs/ESPECIFICACION.md](docs/ESPECIFICACION.md) | La especificación completa |
| [docs/DECISIONS.md](docs/DECISIONS.md) | Las decisiones y desviaciones del plan, con su motivo |
| [AVANCE.md](AVANCE.md) | El registro de cada etapa: qué se hizo, cómo probarlo y qué quedó pendiente |
| [CHANGELOG.md](CHANGELOG.md) | Lo nuevo en cada versión |
| [docs/etapas/](docs/etapas/) | Los prompts con los que se construyó cada etapa |

## Estructura

```
cmd/konto/     binario único con subcomandos (api, worker, migrate, maintenance, admin)
internal/      paquetes de Go: configuración, base, acceso, espacios, finanzas, importación, CFDI, avisos, API
migrations/    migraciones SQL numeradas, incrustadas en el binario
web/           frontend React + Vite + TypeScript
scripts/       base local, compilación, desarrollo, pruebas de punta a punta y generadores de datos sintéticos
testdata/      CFDI y perfiles de lectura sintéticos para las pruebas
deploy/        plantillas para instalar en el VPS (systemd, Nginx, configuración) y el script de respaldo
docs/          guías, especificación, decisiones, etapas y marca
.local/        secretos y datos locales (no se sube)
```

Nunca se suben al repositorio secretos, estados de cuenta, CFDI ni otros datos financieros reales.
