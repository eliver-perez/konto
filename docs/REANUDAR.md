# Reanudar

## 1. Etapa vigente

**Etapa 7 — CFDI y frontend por secciones** (versión 0.7.0): **Etapa terminada** el 16 de diciembre de 2026.
Prompt: `docs/etapas/ETAPA_07_cfdi_v2.md`. El reporte completo está en `AVANCE.md` («Etapa 7»).

**Siguiente: Etapa 8** — `docs/etapas/ETAPA_08_analisis_y_topes.md` (versión 0.8.0). En la primera sesión de la
etapa 8: leer completo ese prompt (o su versión 2, si el propietario la agregó) y reescribir este archivo con su
plan.

Las etapas 6 y 7 siguen **sin commit** en el árbol de trabajo: las migraciones `0009` a `0011` no están
publicadas. Se propuso al propietario un solo commit para las dos con la etiqueta `v0.7.0` (sección 4 de la etapa
7 en `AVANCE.md`). La instalación en el VPS sigue pospuesta hasta terminar la etapa 8.

## 2. Plan de la etapa 7

Entre paréntesis, el número de paso del prompt. Todo hecho.

- [x] A, B. (1) Pruebas de las dos correcciones de D-074 (D-075).
- [x] C. (2) Frontend por secciones con `React.lazy` (D-075).
- [x] D. (3) Migración `0011` (D-076).
- [x] E. (4) RFC del espacio.
- [x] F. (5) Lector de CFDI 4.0 y 3.3 (`internal/cfdi`).
- [x] G. (10) CFDI sintéticos (`internal/synth`, `scripts/gen-cfdi`, `testdata/cfdi/`).
- [x] H, I. (6, 7) Subida y clasificación por RFC (D-077).
- [x] J. (8) Liga, PPD y complementos (D-077).
- [x] K. (9) Vista de CFDI y enlaces con el movimiento.
- [x] L. (11) Punta a punta: `TestCFDIAcceptance`.
- [x] M. (12) Comprobaciones, Chrome, revisión independiente (D-078), `AVANCE.md` y reporte.

## 3. En curso

Nada. Todo compila y pasa sobre el estado final: Go con integración y OCR (21 paquetes), frontend (lint,
typecheck, 389 pruebas, build sin aviso) y `scripts/e2e.sh` (8 pruebas, binario 0.7.0).

## 4. Siguiente paso

Etapa 8. Leer su prompt completo. Lo que ya está listo para ella:

- Las gráficas se importan solo desde `web/src/sections/dashboard.ts` o desde otra carga perezosa dentro del
  tablero (D-075), para no crecer el paquete inicial.
- Los totales de CFDI por mes están en `internal/ledger/cfdi.go` (`cfdiMonthTotals`), en pesos.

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

`konto_dev` ya tiene la `0011` final: el disparador `KT012` y el `konto_cfdi_settled` que no cuenta complementos
ignorados se aplicaron a mano con la conexión de `.local/owner.env`.

## 6. Decisiones

D-001 a D-074 (etapas 1 a 6). Etapa 7: D-075 (pruebas de D-074 y frontend partido), D-076 (modelo de CFDI),
D-077 (subida, clasificación y liga), D-078 (correcciones de la revisión independiente). La siguiente es D-079.

## 7. Problemas abiertos

- Del propietario: commit de las etapas 6 y 7 (uno o dos, ver `AVANCE.md`) y etiqueta `v0.7.0`; después de la
  etapa 8, la instalación en el VPS (respaldo con el `age` de Ubuntu, Poppler y Tesseract de Ubuntu, subida de CFDI
  con el tope de Nginx). Dudas abiertas en `AVANCE.md`: copia fuera del VPS y proveedor de correo.
- Pendiente técnico (D-078): barrido de archivos cifrados huérfanos en `konto maintenance`.
- En la Mac quedaron una llave de prueba (`.local/respaldo-prueba.key`) y un respaldo cifrado en `.local/backups/`;
  `.local/` no se sube.
