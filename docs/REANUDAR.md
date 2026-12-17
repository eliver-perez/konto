# Reanudar

## 1. Etapa vigente

**Etapa terminada:** Etapa 8 — Facturas con varios pagos, recurrentes, gasto hormiga, fugas, tablero completo,
topes y avisos (versión 0.8.0), terminada el 17 de diciembre de 2026. Prompt:
`docs/etapas/ETAPA_08_analisis_y_topes_v2.md`. El resumen, las pruebas y los pasos del propietario están en
`AVANCE.md` (sección «Etapa 8»).

**Siguiente etapa:** la de cierre: instalación en el VPS, producción en `konto.sicrat.com` y versión 1.0.0. Su
prompt todavía no existe: se escribe al terminar la etapa 8 (lo dice el prompt de la etapa 8, «Fuera de esta
etapa»). La siguiente sesión empieza leyéndolo completo y rehaciendo este archivo.

Antes del commit de la etapa 8 (lo hace el propietario) la `0012`, la `0013` y la `0014` no están publicadas; después
del commit ya no se editan.

## 2. Plan

Entre paréntesis, el número de paso del prompt.

- [x] A1. (1) Migración `0012`: ligas de muchos a muchos entre CFDI y movimientos (importe en la moneda de la
  factura y en la del movimiento, equivalencia, origen `manual` o `complement`), migrar las ligas actuales, retirar
  `cfdi_documents.transaction_id`, seguridad por fila. Datos de cada `Pago` y `EquivalenciaDR` en `cfdi_payments`.
- [x] A2. (4, 6) Lector: `EquivalenciaDR`, validación con la tolerancia de la guía, complemento inconsistente.
  XML sintéticos nuevos en `testdata/cfdi/` (tres facturas, tres parcialidades, MXN↔USD, saldo que no cuadra).
- [x] A3. (2) Saldo y estados de la factura (pendiente, pagada en parte, pagada, ignorada); topes por saldo de la
  factura e importe del movimiento.
- [x] A4. (3) Ligar un movimiento con varias facturas: reparto propuesto por saldo y fecha, corregible.
- [x] A5. (4) Complementos: aplicar `ImpPagado`, proponer el movimiento del `Pago`, ligas en un paso, otra
  moneda, aviso de saldo anterior que no cuadra.
- [x] A6. (5, 7) Pantallas: detalle de factura y de movimiento, filtro «pagada en parte».
- [x] B7. (8) Barrido de archivos huérfanos en `konto maintenance`.
- [x] C8. (9) Migración `0013`: `recurring_series`, `budgets`, avisos mandados, tipos de aviso y destinatarios.
- [x] C9. (10) Detección de recurrentes en el worker; confirmar, ignorar, terminar y alta manual (API).
- [x] C10. (11) Vista «Gastos fijos».
- [x] C11. (12) Gasto hormiga, con el umbral en la configuración del espacio.
- [x] C12. (13) Tablero «Fugas del mes».
- [x] C13. (14) Tablero principal con filtros y gráficas (carga perezosa, colores de la marca).
- [x] C14. (15) Topes con avance y avisos al 80 % y 100 %.
- [x] C15. (16) Avisos de recurrentes y resumen semanal; «Mis avisos» con los cuatro tipos.
- [x] C16. (17) Rendimiento con 15,000 movimientos sintéticos (< 500 ms).
- [x] D17. (18) Punta a punta.
- [x] D18. (19) Comprobaciones de `CLAUDE.md` y revisión en Chrome.
- [x] D19. (20) Revisión independiente de permisos y seguridad por fila de todas las rutas; `AVANCE.md` y reporte.

## 3. En curso

Nada: etapa terminada. Al cerrar pasaron todas las comprobaciones (Go con base y con OCR, 22 paquetes; frontend,
37 archivos y 422 pruebas; paquete inicial 308.53 kB; `scripts/e2e.sh`, 9 pruebas con el binario 0.8.0). Ningún
agente quedó abierto.

Dónde quedó cada parte (detalle en `AVANCE.md` y en D-079 a D-085):

- A (CFDI con varios pagos): `migrations/0012_ligas_de_cfdi.sql`, `internal/cfdi/payments.go`,
  `internal/ledger/cfdi*.go`, `web/src/pages/cfdi/` y `web/src/pages/movements/` (reparto).
- B (huérfanos): `internal/files/orphans.go` e `internal/cli/maintenance.go`.
- C (análisis): `migrations/0013_recurrentes_y_topes.sql`, `internal/insights/`, `internal/ledger/recurring.go`,
  `fixed.go`, `ant.go`, `leaks.go`, `budgets.go`, `dashboard.go`, `analysis_alerts.go`, `internal/alerts/analysis.go`,
  `internal/notify/analysis.go`; frontend en `web/src/pages/home/`, `fixed/`, `leaks/` y `budgets/`.
- D (cierre): `internal/e2e/analysis_acceptance_test.go`, `internal/httpapi/performance_test.go` y la revisión de
  permisos: `migrations/0014_endurecimiento_de_permisos.sql` con `internal/db/hardening_test.go`, y el límite
  general de la API en `deploy/nginx/konto-test.sicrat.com.conf`.

## 4. Siguiente paso

Etapa de cierre, cuando exista su prompt: leerlo completo y rehacer este archivo. Para la instalación sirven
`docs/DEPLOY_TEST_UBUNTU_24_04.md` y `deploy/`; el sitio de Nginx cambió en la etapa 8 (límite general de la API,
D-085) y se vuelve a instalar.

## 5. Comandos

```
scripts/dev-db.sh start                                   # base local (clúster propio, puerto 55720)
gofmt -l . && go build ./... && go vet ./... && go test ./...
KONTO_REQUIRE_DB=1 KONTO_REQUIRE_OCR=1 go test ./...      # incluye integración y OCR
cd web && npm run lint && npm run typecheck && npm test && npm run build
scripts/e2e.sh                                            # compila bin/konto y corre las pruebas de punta a punta
go run ./cmd/konto migrate                                # aplica migraciones a konto_dev
go run ./cmd/konto api                                    # API y frontend en http://127.0.0.1:8720
go run ./scripts/gen-cfdi                                 # rehace testdata/cfdi/ (debe quedar igual)
```

Si `web/node_modules` no existe: `cd web && npm ci`. `scripts/build.sh` corre `npm ci` si cambió
`package-lock.json`: no correr el frontend al mismo tiempo que `e2e.sh`.

## 6. Decisiones

D-001 a D-078 (etapas 1 a 7). Etapa 8: D-079 (ligas de CFDI de muchos a muchos; cambia D-076 y D-077), D-080
(barrido de huérfanos), D-081 (recurrentes, topes y avisos: modelo y permisos), D-082 (hormiga, fugas, topes y
avisos: reglas finas), D-083 (tablero: gráficas en SVG propio y filtros), D-084 (rendimiento sin índices nuevos),
D-085 (revisión independiente de permisos: migración 0014 y límite de Nginx). La siguiente es D-086.

## 7. Problemas abiertos

- Del propietario: commit y etiqueta `v0.8.0` (mensaje en `AVANCE.md`); después, la instalación en el VPS
  (respaldo con el `age` de Ubuntu, Poppler y Tesseract de Ubuntu, subida de CFDI con el tope de Nginx).
- Dudas abiertas en `AVANCE.md`: si el Editor puede actuar sobre importaciones y CFDI que subió otra persona
  (D-085), la copia de los respaldos fuera del VPS y el proveedor de correo.
- En la Mac quedaron una llave de prueba (`.local/respaldo-prueba.key`) y un respaldo cifrado en `.local/backups/`;
  `.local/` no se sube.
