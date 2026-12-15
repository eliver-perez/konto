# Reanudar

## 1. Etapa vigente

**Etapa terminada**: Etapa 2 — Espacios, roles, usuarios del cliente, personas y bitácora (versión 0.2.0).
Prompt: `docs/etapas/ETAPA_02_espacios_y_roles_v2.md`. El reporte final está en `AVANCE.md` (etapa 2).

Siguiente etapa: **Etapa 3 — Cuentas y movimientos**, con `docs/etapas/ETAPA_03_cuentas_y_movimientos.md`.
Antes de empezarla, el propietario revisa y sube la etapa 2 (commit y etiqueta `v0.2.0`, sección 4 de la etapa
2 en `AVANCE.md`).

## 2. Plan de la etapa 2

- [x] A. (5) Alcance de usuario: migración `0002`, funciones del titular en la base (D-029).
- [x] B. (11) Cola de correo cifrada: migración `0003`, `notify.Queue` y worker (D-030).
- [x] C. (1) Migración `0004`: espacios, miembros, personas, `konto_space_role` y políticas (D-031).
- [x] D. (2) `internal/spaces`: tabla de permisos 6.2 y función única `InSpace`.
- [x] E. (3) `httpapi`: tabla única de rutas y una sola guardia con la revisión de dos pasos (D-032).
- [x] F. (4, 6) Titular del cliente: exigir dos pasos, invitar con límite, reenviar, revocar y restaurar.
- [x] G. (6, 7, 8) Espacios, miembros, personas y último espacio usado.
- [x] H. (9) Bitácora del espacio con antes y después y filtros.
- [x] I. Frontend: selector, configuración del cliente y del espacio, bitácora, cambiar de app (D-033).
- [x] J. (12) Prueba de punta a punta `TestSpacesAcceptance` (D-034).
- [x] K. (13) Comprobaciones, revisión independiente (D-035), `DECISIONS.md`, `AVANCE.md`, versión y reporte.

## 3. En curso

Nada. La etapa 2 quedó terminada el 15 de diciembre de 2026: todo compila y todas las pruebas pasan (Go con
la base y con `-race`, frontend con 241 pruebas, `scripts/e2e.sh` con sus dos pruebas). No se hizo commit: le
toca al propietario.

## 4. Siguiente paso

Primera sesión de la etapa 3: leer completo `docs/etapas/ETAPA_03_cuentas_y_movimientos.md` y reescribir este
archivo con el plan de esa etapa. Para la etapa 3 conviene tener presente:

- Las rutas nuevas solo se declaran con `app(...)` en `internal/httpapi/routes.go` y entran por
  `spaces.InSpace` con su acción de la tabla 6.2 (`internal/spaces/roles.go`); la guardia ya hace la sesión,
  el token CSRF y la revisión de dos pasos.
- Las tablas de un espacio siguen el patrón de la migración `0004`: `client_id` y `space_id` con llaves
  compuestas, permisos por columna, `set_row_actor` y políticas con `konto_space_role`. Toda función nueva fija
  su `search_path` (lo exige `TestFunctionsFixTheirSearchPath`).
- Medir el costo de `konto_space_role` por fila con movimientos (nota al final de D-031).
- La migración siguiente es la `0005`. Las 0002 a 0004 quedan fijas en cuanto se publique `v0.2.0`.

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

D-001 a D-028 (etapa 1). Etapa 2: D-029 (alcance de usuario), D-030 (cola de correo cifrada), D-031 (espacios,
miembros y personas), D-032 (rutas, guardia y dos pasos), D-033 (frontend), D-034 (pruebas de punta a punta) y
D-035 (revisión independiente y riesgos aceptados).

## 7. Problemas abiertos

- `konto_dev` sigue solo con la migración 0001: el propietario aplica 0002 a 0004 con `bin/konto migrate`
  después de revisarlas (su cola de correo no tiene pendientes).
- Dudas para el propietario (detalle en la sección 5 de la etapa 2 en `AVANCE.md`): vista de la cola de correo
  en el panel; exigir dos pasos también obliga al titular; solo el titular del cliente da el rol Titular;
  espacio archivado; botón de invitar activo en el límite; a quien desactiva el panel su titular no lo
  restaura; invitaciones sin tope.
- Para el VPS (etapa 4): `konto worker` y `konto admin reset-2fa` exigen `KONTO_DATA_KEY`; migrar con la cola
  de correo vacía (los pendientes quedan como fallidos).
