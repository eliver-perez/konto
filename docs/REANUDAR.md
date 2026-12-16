# Reanudar

## 1. Etapa vigente

**Etapa terminada: Etapa 4 — Despliegue de pruebas en el VPS, respaldos, PWA y estado del sistema** (versión
0.4.0). Prompt: `docs/etapas/ETAPA_04_despliegue_pruebas_v2.md`. Falta que el propietario haga el commit, la
etiqueta `v0.4.0` y la instalación en el VPS con `docs/DEPLOY_TEST_UBUNTU_24_04.md` (lista en `AVANCE.md`).

**Siguiente etapa:** `docs/etapas/ETAPA_05_tarjetas_msi_avisos.md` (periodos de tarjeta, pagos, meses sin
intereses y avisos de pago; versión 0.5.0). La siguiente sesión empieza leyendo ese prompt completo y reescribe
este archivo para la etapa 5.

## 2. Plan de la etapa 4

Entre paréntesis, el número de paso del prompt.

Parte A — ajustes a la etapa 3:
- [x] A. (1) Fuente propuesta en la captura rápida de ingreso: la más cercana a hoy sin ingreso en el mes; si
      no hay, la última que usó el usuario; si no, ninguna (D-046). `GET …/income-sources/suggested`.
- [x] B. (2) Prueba que reproduce la carrera de la doble verificación de saldo; comprobar que falla sin el
      candado de D-045 y pasa con él (D-047).

Parte B — correo sin SMTP:
- [x] C. (3) Worker sin `KONTO_SMTP_*`: no envía, los pendientes no gastan reintentos ni fallan, aviso único
      al arrancar; vigencia por tipo y `notify.Expire` en worker y mantenimiento (D-048).
- [x] D. (4) "Reenviar invitación" en el panel muestra el enlace una vez sin SMTP (solo superadministrador,
      bitácora, anula el anterior); el titular no tiene esta opción (D-049).
- [x] E. (5) `konto admin send-test-email --to`; SMTP local sin cifrar solo en dev (D-050).

Parte C — panel:
- [x] F. (6) Cola de correo: pendientes, enviados recientes y fallidos sin descifrar nada; "Reintentar" en
      fallidos vigentes; aviso sin SMTP. API y pantalla (D-051).
- [x] G. (7) Estado del sistema: versión, última migración, entorno, SMTP, `pdftotext`/`pdftoppm`/`tesseract`
      con versión, espacio libre, último respaldo (`KONTO_DATA_DIR/backup-status.json`); `internal/system` (D-051).

Parte D — despliegue:
- [x] H. (11) `deploy/konto-backup.sh` (`backup` y `restore-test`), probado en la Mac y en la prueba de punta
      a punta `internal/e2e/backup_acceptance_test.go` (D-052).
- [x] I. (12) `konto maintenance` también borra `invitation_sends` de más de 7 días (`platform.PurgeInvitationSends`);
      lo demás de las etapas 2 y 3 no vence. Unidad y timer en `deploy/systemd/` (D-053).
- [x] J. (13) PWA: `web/public/manifest.webmanifest`, íconos con `scripts/pwa-icons.sh`, service worker de
      `web/serviceWorker/sw.js` escrito por `web/build/serviceWorker.ts` al compilar (D-054).
- [x] K. (8) `deploy/systemd/` (api, worker, mantenimiento y respaldo con timers), `deploy/nginx/`, ejemplos con
      SMTP vacío (prueba `TestDeployExamplesLoad`) y envoltura `deploy/konto-test` (D-053).
- [x] L. (9, 10) `docs/DEPLOY_TEST_UBUNTU_24_04.md` y `scripts/build.sh --vps amd64|arm64` (D-055).
- [x] M. (14) Revisión para internet: todo confirmado; aviso nuevo si falta `KONTO_TRUSTED_PROXIES` detrás de
      un proxy (`Config.ProxyWithoutTrust`) (D-056).

Parte E — cierre:
- [x] N. (15) `internal/e2e/mail_acceptance_test.go` (sin SMTP → cola, estado, enlace; worker reiniciado con
      `notifytest.StartSMTP` envía; `send-test-email`). `scripts/e2e.sh` pasa completo (5 pruebas).
- [x] O. (16) Comprobaciones, revisión independiente, versión 0.4.0, `AVANCE.md` y reporte (con la lista de
      pasos del propietario en el VPS y la confirmación de que no entró nada de `.local/` ni secretos).

## 3. En curso

Nada. La etapa 4 quedó completa: batería de Go con base, frontend, `scripts/e2e.sh` (5 de 5 con 0.4.0) y paquete
del VPS en verde después de la revisión independiente (D-057).

## 4. Siguiente paso

Empezar la etapa 5: leer completo `docs/etapas/ETAPA_05_tarjetas_msi_avisos.md`, comprobar que el commit de la
etapa 4 existe (`git log --oneline -1`) y rehacer este archivo con el plan de la etapa 5.

## 5. Comandos

```
scripts/dev-db.sh start                                   # base local (clúster propio, puerto 55720)
gofmt -l . && go build ./... && go vet ./... && go test ./...
KONTO_REQUIRE_DB=1 go test ./...                          # incluye las pruebas de integración
cd web && npm run lint && npm run typecheck && npm test && npm run build
scripts/e2e.sh                                            # compila bin/konto y corre las pruebas de punta a punta
go run ./cmd/konto migrate                                # aplica migraciones a konto_dev
go run ./cmd/konto api                                    # API y frontend en http://127.0.0.1:8720
deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env backup        # respaldo en .local/backups
deploy/konto-backup.sh --env-file .local/config.env --env-file .local/owner.env restore-test  # restaura en base temporal
```

Si `web/node_modules` no existe: `cd web && npm ci`.

## 6. Decisiones

D-001 a D-028 (etapa 1), D-029 a D-035 (etapa 2), D-036 a D-045 (etapa 3). Etapa 4: D-046 (fuente propuesta), D-047
(carrera de la verificación de saldo), D-048 (correo sin SMTP y vigencia), D-049 (enlace en el panel),
D-050 (`send-test-email` y SMTP local en dev), D-051 (cola y estado en el panel), D-052 (respaldo y
restauración), D-053 (archivos de despliegue), D-054 (PWA), D-055 (paquete y guía), D-056 (revisión para internet), D-057 (revisión independiente). La
siguiente es D-058.

## 7. Problemas abiertos

- Del propietario: instalación en el VPS; ahí se comprueban `systemd-analyze`, `flock` y `mv -T` del respaldo,
  HTTPS y la PWA en los teléfonos. Dudas abiertas en `AVANCE.md` (copia fuera del VPS, proveedor de correo,
  servicios como root).
- Riesgo aceptado (D-045): capturar en el instante en que el Titular mueve el inicio de una cuenta; se revisa
  con los periodos de tarjeta (etapa 5).
