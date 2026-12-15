# Reanudar

## 1. Etapa vigente

**Etapa 3 — Catálogos, cuentas, tarjetas, categorías, movimientos e ingresos** (versión 0.3.0).
**Etapa terminada** el 15 de diciembre de 2026; falta que el propietario haga el commit y la etiqueta `v0.3.0`.
Siguiente: **Etapa 4 — Despliegue de pruebas en el VPS, respaldos y PWA**,
`docs/etapas/ETAPA_04_despliegue_pruebas.md`.
Prompt: `docs/etapas/ETAPA_03_cuentas_y_movimientos_v2.md` (sustituye al de la v1, que el propietario borró).
La etapa 2 está en el commit `bb363f8` con la etiqueta `v0.2.0`: las migraciones 0001 a 0004 ya no se editan.

## 2. Plan de la etapa 3

Entre paréntesis, el número de paso del prompt.

Parte A — ajustes a la etapa 2 (migración `0005_ajustes_del_titular.sql`, D-036):
- [x] A. (1) Exigir dos pasos solo con los dos pasos activos: función de la base, servicio, pantalla, pruebas.
- [x] B. (2) "N de M usuarios" y botón "Invitar usuario" desactivado en el límite.
- [x] C. (3) Cancelar invitación pendiente (libera lugar y correo) y tope de 10 envíos al día por cliente en su
      zona horaria, con bitácora y pruebas de integración.

Parte B — cuentas y movimientos (backend; migración `0006`):
- [x] D. (4) Migración: catálogos, cuentas, plásticos, categorías, movimientos, transferencias, reglas, tipos de
      cambio, fuentes de ingreso y verificaciones de saldo; índices, seguridad por fila, permisos por columna.
      Medir el costo de `konto_space_role` por fila (nota de D-031). Pruebas de seguridad por fila.
- [x] E. (5) Datos iniciales del espacio (categorías 7.10 y cuenta Efectivo), también para los espacios que ya existen.
- [x] F. (11) `merchant_key` (sección 12.1) con pruebas: `internal/merchant`.
- [x] G. (6) Catálogo de bancos y monedas en el panel: servicio y rutas `/api/v1/admin/catalog...` y
      `GET /api/v1/catalog` (`internal/platform/catalog.go`). La pantalla del panel va en el paso O.
- [x] H. (7) Cuentas y tarjetas con plásticos; categorías del espacio (alta, edición, archivo): `internal/ledger`,
      rutas `/api/v1/spaces/{id}/accounts…` y `/categories…`, pruebas en `internal/httpapi/ledger_config_test.go`.
- [x] I. (8, 10) Movimientos: captura, edición, borrado lógico, lista con filtros y búsqueda, detalle con
      historial; monedas y tipos de cambio manuales; el Editor solo toca lo suyo (`transactions.go`,
      `exchange_rates.go`, pruebas en `internal/httpapi/transactions_test.go`).
- [x] J. (9) Transferencias, pagos de tarjeta y retiros de efectivo (dos patas que se crean y borran juntas):
      `transfers.go`, pruebas en `internal/httpapi/transfers_test.go`.
- [x] K. (12) Reglas de categorización, palabras clave de intereses y comisiones, "¿aplicar a futuros?":
      `rules.go`, rutas `/rules…`, pruebas en `internal/httpapi/rules_test.go`.
- [x] L. (13) Fuentes de ingreso; esperado contra recibido por mes: `income.go`, `money.go` (moneda base),
      rutas `/income-sources…` y `/income?month=`, pruebas en `internal/httpapi/income_test.go`.
- [x] M. (14, 15, 16) Saldos, verificación de saldo con ajuste "Sin registrar", tablero provisional y las 8
      categorías de la captura rápida: `balances.go`, `dashboard.go`, `quick.go`; pruebas en
      `internal/httpapi/balances_test.go` y `quick_test.go`. El backend de la etapa está completo.

Parte C — frontend:
- [x] N. (17) Componente de lista responsivo: `DataList` (tabla en escritorio, `CardList` bajo 640 px, con
      `useNarrowScreen`); las 10 listas de la etapa 2 y del panel ya lo usan. Columnas con `card` (title, aside,
      actions, hidden); `renderCard` y `cardLink` para tarjetas propias. Pruebas en `base.test.tsx`.
- [x] O. Catálogo en el panel (`/admin/catalogo`); cuentas y tarjetas (`/cuentas`, `/tarjetas`, `/cuentas/:id`,
      con verificación de saldo y plásticos; guardia `SpaceRequired`); categorías, reglas y tipos de cambio en
      `/espacio/…`. Datos de prueba en `web/src/test/ledgerFixtures.ts`; pruebas `accounts.test.tsx`,
      `ledgerSettings.test.tsx`, `catalog.test.tsx`.
- [x] P. Movimientos (`web/src/pages/movements`): lista `/movimientos` con filtros en la dirección (panel y
      resumen en el celular), detalle `/movimientos/:id` con historia, editar, borrar y restaurar,
      «¿aplicar a futuros?», captura completa (`TransactionDialog`, lógica en `transactionForm.ts`) y
      transferencias. Pruebas `movements.test.tsx` y `transactionForm.test.ts`.
- [x] Q. (14) Captura rápida `/capturar` (`pages/capture`), ingresos `/ingresos` (`pages/income`) y tablero
      provisional en el inicio (`pages/home/MonthDashboard.tsx`). Se retiró «Próximamente». `npm run build` pasa.
- [x] R. Revisión en Chrome a 390 × 844 y 1280 × 900, claro y oscuro: sin desborde ni errores de consola.
      Ajustes anotados al final de D-044 (`.facts`, tarjetas en el celular, pestañas, transferencias).

Parte D — cierre:
- [x] S. (18) `internal/e2e/ledger_acceptance_test.go` (`TestLedgerAcceptance`): ajustes de la parte A y
      criterios de aceptación (saldos, tablero, dólares, ajuste «Sin registrar», Editor, borrar transferencia).
- [x] T. (19) Pruebas del paso 19, comprobaciones, revisión independiente (D-045), versión 0.3.0, `AVANCE.md`
      y reporte.

## 3. En curso

Nada. Etapa 3 terminada: todas las comprobaciones pasan (Go con la base, 23 archivos y 309 pruebas de Vitest,
build, y las tres pruebas de `scripts/e2e.sh`). El reporte está en `AVANCE.md`.

## 4. Siguiente paso

Etapa 4. Primera sesión: confirmar que el propietario hizo el commit y la etiqueta `v0.3.0`. Desde ahí, las
migraciones 0005 y 0006 ya no se editan. Leer completo `docs/etapas/ETAPA_04_despliegue_pruebas.md` y rehacer
este archivo para la etapa 4.

## 5. Comandos

```
scripts/dev-db.sh start                                   # base local (clúster propio, puerto 55720)
gofmt -l . && go build ./... && go vet ./... && go test ./...
KONTO_REQUIRE_DB=1 go test ./...                          # incluye las pruebas de integración
cd web && npm run lint && npm run typecheck && npm test && npm run build
scripts/e2e.sh                                            # compila bin/konto y corre las pruebas de punta a punta
go run ./cmd/konto migrate                                # aplica migraciones a konto_dev
go run ./cmd/konto api                                    # API y frontend en http://127.0.0.1:8720
```

Si `web/node_modules` no existe: `cd web && npm ci`. Las pruebas de integración crean sus propias bases
temporales; `konto_dev` solo cambia con `konto migrate`.

## 6. Decisiones

D-001 a D-028 (etapa 1), D-029 a D-035 (etapa 2). Etapa 3: D-036 (ajustes del titular), D-037 (tablas de cuentas y movimientos), D-038 (catálogo y
configuración financiera por la API), D-039 (movimientos),
D-040 (transferencias), D-041 (reglas), D-042 (ingresos), D-043 (saldos, tablero y captura rápida), D-044 (pantallas
de finanzas), D-045 (revisión independiente). La siguiente es D-046.

## 7. Problemas abiertos

- `konto_dev` sigue solo con la migración 0001: el propietario aplica las siguientes con `bin/konto migrate`.
- Para el VPS (etapa 4): `konto worker` y `konto admin reset-2fa` exigen `KONTO_DATA_KEY`; migrar con la cola
  de correo vacía (los pendientes quedan como fallidos).
- Fuera de esta etapa (prompt): periodos de tarjeta, MSI, importación, CFDI, recurrentes, topes, vista de la
  cola de correo y estado del sistema. El abono a tarjeta sin cuenta de origen (sección 9.2) va con los periodos.
- Riesgo aceptado (D-045): capturar en el mismo instante en que el Titular mueve el inicio de una cuenta puede dejar
  un movimiento anterior; se revisa con los periodos de tarjeta (etapa 5).
- Dudas para el propietario (sección 5 de la etapa 3 en `AVANCE.md`): el Editor verifica saldos, «¿Aplicar a
  futuros?» para cualquier movimiento y la fuente que propone la captura rápida de ingreso.
