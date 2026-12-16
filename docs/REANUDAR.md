# Reanudar

## 1. Etapa vigente

**Etapa 5 — Periodos de tarjeta, pagos, meses sin intereses, avisos de pago y respaldos cifrados** (versión
0.5.0). Prompt: `docs/etapas/ETAPA_05_tarjetas_msi_avisos_v2.md` (sustituye a `ETAPA_05_tarjetas_msi_avisos.md`,
que el propietario borró del árbol de trabajo). El commit de la etapa 4 existe (`b14eb57`). La instalación en el
VPS se pospuso hasta terminar la etapa 8: todo se prueba en la Mac.

Especificación que aplica: 7.6, 7.9 (`notification_prefs`, `email_outbox`), 9, 13.2 (aviso de límite de pago,
seguridad y configuración de avisos), 15.3 (tarjetas), 17.3 (respaldos).

## 2. Plan de la etapa 5

Entre paréntesis, el número de paso del prompt.

Parte A — ajustes de las etapas 3 y 4:
- [x] A. (2) Cambio de inicio de cuenta y captura serializados: migración `0007` con disparadores (KT007 y KT008),
      `openingDateError` en `ledger`, `TestOpeningDateAndCaptureAreSerialized` (falla sin la migración) y
      `TestDatabaseKeepsMovementsAfterOpening` (D-058).
- [x] B. (1) Revisión visual de «Correo» y «Sistema» (D-059): una sola regla `.segmented`, `DateTimeText` y
      `table__email`; anotada en `AVANCE.md`. El arnés temporal se borró.

Parte B — respaldos cifrados (`age` 1.4 instalado con Homebrew, con permiso del propietario):
- [x] C. (3) `deploy/konto-backup.sh` cifra con `age` por tuberías (`pg_dump` y `uploads`); destinatarios en
      `KONTO_BACKUP_AGE_RECIPIENT` (uno o más); sin destinatario no corre; `--identity` en `restore-test`;
      la marca (`encryption`) y «Sistema» (`backup.encrypted`) dicen que va cifrado. `owner.env.example`,
      la unidad de systemd y `konto-test` lo explican (D-061).
- [x] D. (4) Guía `docs/DEPLOY_TEST_UBUNTU_24_04.md`: instalar `age` (3), llaves en la Mac (7.2), `owner.env` con
      2 variables (7.3), restaurar con `--identity` subiendo la llave y borrándola (13.2, 17), copia ya cifrada
      (13.3), «Actualizar desde la 0.4.0» (16) y problemas comunes (18). Versión 0.5.0 y migración 8.
- [x] E. (5) `TestBackupAndRestore` con llaves de prueba en `t.TempDir()` (`backup_age_test.go`): sin llave
      no corre, rechaza la privada, archivos sin texto legible, llave equivocada, llave de reserva, emergencia.

Parte C — tarjetas de crédito:
- [x] F. (6) Migración `0008` (D-060): `card_periods`, `installment_plans`, `notification_prefs`,
      `card_due_alerts_sent`, tipo `installment`, abono `card_payment` sin transferencia; funciones
      `konto_ensure_card_periods`, `konto_recalculate_card_periods(cuenta, hoy)`, `konto_payment_alert_recipients`.
      Pruebas en `internal/db/card_periods_test.go`.
- [x] G–J. (7–10) Servicio en Go: `internal/ledger/cards.go` (periodos con `konto_ensure_card_periods`, estado,
      pagos, abonos `CreateCardCredit`, datos del periodo `UpdateCardPeriod`; recálculo desde `UpdateAccount`) e
      `installments.go` (alta, cancelación, borrado y compromisos de MSI). El saldo y la lista excluyen
      `installment`; las mensualidades, los abonos y las compras con plan no se editan sueltos. Rutas `/cards…`,
      `/installment-plans…` e `/installment-commitments` en `routes.go` (`handlers_cards.go`). Pruebas:
      `internal/httpapi/cards_test.go` y `internal/ledger/cards_test.go`. Bitácora: `card_period.updated` e
      `installment_plan.*`.
- [x] K. (11) Pantallas en `web/src/pages/cards/`: `CardsPage` (`/tarjetas`: estado del último corte, deuda,
      disponible, próximo corte y compromisos de MSI) y `CardDetailPage` (`/tarjetas/:id`: indicadores, pago del
      corte, MSI, historial; diálogos de pago, estado de cuenta y compra a MSI). `AccountsPage` ya no muestra
      tarjetas. `SpaceRequired` abre el espacio de `?espacio=`. `PlanNotice` en el detalle de movimiento (la compra
      a MSI no se borra suelta). Pruebas en `cards.test.tsx` y `movements.test.tsx`.
- [x] L. (12) Avisos de límite de pago: `internal/alerts` (revisión cada hora dentro de `konto worker`;
      destinatarios con `konto_payment_alert_recipients()` y luego alcance de cada usuario),
      `ledger.ClaimPaymentAlerts` (`card_due_alerts_sent`), `notify.PaymentDue` (vigencia 48 h). Enlace
      `/tarjetas/{id}?espacio={espacio}`. Prueba `internal/httpapi/alerts_test.go`.
- [x] M. (13) «Mis avisos»: API (`spaces/notifications.go`, `GET /api/v1/account/notifications`,
      `PUT /api/v1/account/notifications/{space_id}/payment_due`) y `NotificationsSection` en Mi cuenta, con pruebas
      en `account.test.tsx`.

Parte D — cierre:
- [x] N. (14) Punta a punta: `scripts/e2e.sh` completo pasa (6 pruebas, binario 0.5.0), con `TestCardsAcceptance`
      y `TestBackupAndRestore` cifrado.
- [x] O. (15) Versión 0.5.0, `.gitignore` con `*.key` y `*.age`, revisión independiente incorporada (FIFO que
      no se crea, sección 17 por pasos, actualización desde la 0.4.0, llave en `/run/user`), Go, frontend y punta
      a punta en verde, `git add --dry-run` limpio y reporte en `AVANCE.md`.

## 3. En curso

**Etapa terminada.** Falta solo que el propietario revise, haga el commit y ponga la etiqueta `v0.5.0` (comandos
y mensaje en `AVANCE.md`, etapa 5, sección 4). Nota: `scripts/build.sh` corre `npm ci` si cambió
`package-lock.json`, así que no conviene correr el frontend al mismo tiempo que `e2e.sh`.

## 4. Siguiente paso

Etapa 6, importación de estados de cuenta en PDF: `docs/etapas/ETAPA_06_importacion_pdf.md`. La primera sesión
lee el prompt completo y rehace este archivo. Lo que queda de la etapa 5 para la 6: leer del PDF los datos del
periodo de tarjeta, que hoy se capturan a mano en «Datos del estado de cuenta» (`UpdateCardPeriod`).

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

Si `web/node_modules` no existe: `cd web && npm ci`.

## 6. Decisiones

D-001 a D-057 (etapas 1 a 4). Etapa 5: D-058 (inicio de cuenta y captura), D-059 (revisión visual), D-060 (modelo
de tarjetas, MSI y avisos), D-061 (respaldos cifrados con age). La siguiente es D-062.

## 7. Problemas abiertos

- Del propietario (después de la etapa 8): instalación en el VPS, incluido probar el respaldo cifrado con el
  `age` 1.1.1 de Ubuntu y bajo systemd. Dudas abiertas en `AVANCE.md`: llave de reserva para los respaldos, copia
  fuera del VPS, proveedor de correo, servicios como root y qué ve el superadministrador sin cliente.
- En la Mac quedaron una llave de prueba (`.local/respaldo-prueba.key`) y un respaldo cifrado en `.local/backups/`
  de la prueba a mano; `.local/` no se sube.
