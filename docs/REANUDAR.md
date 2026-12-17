# Reanudar

## 1. Etapa vigente

**Etapa 9** — Cierre: guía de instalación de pruebas y producción, y versión 1.0.0. Prompt:
`docs/etapas/ETAPA_09_cierre_produccion_v2.md` (ya leído completo; releerlo solo si hay duda de un paso).
Secciones de la especificación: 3.3 y 17.

Claude Code no entra al VPS: prepara `deploy/`, la guía y el paquete, y termina con su reporte. La etiqueta
`v1.0.0` la crea el propietario después de instalar y comprobar producción, no antes.

## 2. Plan

Entre paréntesis, el número de paso del prompt.

- [x] A1. (1) Plantillas únicas en `deploy/` para los dos entornos (`deploy/render.sh test|prod`): unidades
  `konto-<entorno>-*`, sitio de Nginx, envoltura `konto-<entorno>` y ejemplos de configuración. Horarios de
  mantenimiento y respaldo escalonados. `scripts/build.sh --vps` arma `test/` y `prod/` en el paquete. Prueba en
  Go del renderizado y de que los ejemplos cargan en cada entorno.
- [x] A2. (2) Diferencias de producción revisadas y fijadas con pruebas: `KONTO_ENV=prod`, HSTS, cookies
  `__Host-`, nada de desarrollo, mismos límites de Nginx.
- [x] A3. (3) Retención de respaldos de 30 días por omisión (script, ejemplos, unidades, especificación 17.3,
  prueba e2e). Estimar el espacio con un respaldo de tamaño realista.
- [x] B4. (5) Material sintético para las comprobaciones en el VPS, generado en la Mac (`scripts/gen-samples`): PDF con texto, PDF
  escaneado y ZIP de CFDI cerca del límite de 20 MB. Revisar cómo forzar fechas de PDF vencidos y huérfanos y cómo
  comprobar `X-Forwarded-For` con una petición real.
- [x] B5. (4, 5) `docs/INSTALACION_VPS.md`, partes 1 a 3: preparación común, instalar pruebas, instalar
  producción, con sus comprobaciones.
- [x] B6. (4, 5) Partes 4 a 7: ADEL POS Cloud, superadministradores, respaldo y restauración, PWA.
- [x] B7. (4) Secciones de consulta: correo, descargar respaldos a la Mac, actualizar, perfiles de bancos, si algo
  falla. `docs/DEPLOY_TEST_UBUNTU_24_04.md` queda como enlace; referencias actualizadas.
- [x] C8. (6) Versión 1.0.0: `internal/version`, `web/package.json`, `README.md`, `CHANGELOG.md`.
- [x] C9. (7) Simulación en la Mac (Nginx local, respaldo, restauración, descarga a la Mac) y paquete con sumas.
- [x] C10. (7) Comprobaciones de `CLAUDE.md`, revisión independiente de la guía, revisión de que no entró nada
  privado, `AVANCE.md` y reporte.

## 3. En curso

**Etapa terminada** el 17 de diciembre de 2026 (versión 1.0.0). El reporte está en `AVANCE.md`, etapa 9. Nada
quedó a medias: compila, las pruebas pasan y el paquete del VPS se armó con sus sumas.

## 4. Siguiente paso

No hay otra etapa planeada. El propietario instala pruebas y producción con `docs/INSTALACION_VPS.md` y crea la
etiqueta `v1.0.0` al final (6.7). Si trae un problema de la instalación, empezar por lo que copió según la sección
12.5 de la guía y por la sección de la guía donde se detuvo; las decisiones de la etapa están en D-086 a D-090.

## 5. Comandos

```
scripts/dev-db.sh start                                   # base local (clúster propio, puerto 55720)
gofmt -l . && go build ./... && go vet ./... && go test ./...
KONTO_REQUIRE_DB=1 KONTO_REQUIRE_OCR=1 go test ./...      # incluye integración y OCR
cd web && npm run lint && npm run typecheck && npm test && npm run build
scripts/e2e.sh                                            # compila bin/konto y corre las pruebas de punta a punta
scripts/build.sh --vps amd64                              # paquete para el VPS en bin/
```

Si `web/node_modules` no existe: `cd web && npm ci`. No correr el frontend al mismo tiempo que `e2e.sh`.

## 6. Decisiones

D-001 a D-085 (etapas 1 a 8). Etapa 9: D-086 (plantillas únicas de `deploy/`), D-087 (diferencias de producción), D-088 (retención de 30 días y espacio), D-089 (material sintético para las comprobaciones), D-090 (guía única y llave privada solo en memoria). La siguiente es D-091.

## 7. Problemas abiertos

- La instalación en el VPS la hace el propietario; nada de la guía se ha corrido en Ubuntu todavía.
- Duda abierta desde la etapa 8: si el Editor puede actuar sobre importaciones y CFDI que subió otra persona (D-085).
