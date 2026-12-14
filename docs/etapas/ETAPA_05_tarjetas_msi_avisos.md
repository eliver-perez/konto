# Etapa 5 — Periodos de tarjeta, pagos, meses sin intereses y avisos de pago

Versión al terminar: 0.5.0

## Objetivo

Controlar cada tarjeta de crédito por periodo: fechas de corte y de pago, saldo al corte, pago mínimo, pago para no
generar intereses, lo pagado y su estado; registrar las compras a meses sin intereses y avisar por correo antes del
límite de pago.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 7.6, 7.9 (`notification_prefs`, `email_outbox`), 9 (completa), 13.2 (solo el aviso de
límite de pago, los de seguridad y la configuración de avisos), 15.3 (tarjetas).

## Pasos

1. Migraciones: `card_periods`, `installment_plans`, `notification_prefs`; columnas de enlace en `transactions` si
   faltan.
2. Generación de periodos a partir del día de corte, con el caso de meses cortos (último día del mes); recálculo si
   cambia el día de corte (solo periodos futuros).
3. Captura y edición de los datos del periodo (saldo al corte, mínimo, pago para no generar intereses, intereses y
   comisiones).
4. Asociación de pagos a periodos (sección 9.2) y estado calculado. Pruebas con todos los estados y con pagos en
   varias partes.
5. MSI (sección 9.3): alta del plan, mensualidades generadas que no cuentan como gasto, gasto completo reconocido en
   el mes de la compra, terminación automática, cancelación. Vista de compromisos de MSI.
6. Pantalla de tarjeta: periodo actual, días para pagar, crédito disponible, historial de periodos y MSI.
   Lista de tarjetas con el estado de cada una.
7. Avisos de límite de pago (5 y 1 días antes, configurable) desde el worker, en la zona horaria del espacio, sin
   duplicar envíos. Plantillas de correo con la marca y versión en texto plano.
8. Pantalla "Mis avisos" en Mi cuenta (activar o desactivar por espacio y tipo).
9. Pruebas y comprobaciones.

## Criterios de aceptación

- Una tarjeta con corte el día 31 genera el corte de febrero el último día de febrero.
- Un periodo pagado en dos abonos que suman el pago para no generar intereses queda "Pagado sin intereses".
- Una compra de $12,000 a 12 MSI cuenta $12,000 de gasto en su mes y genera 12 cargos de $1,000 que no se suman
  otra vez como gasto.
- El aviso de pago llega una sola vez por umbral.

## Fuera de esta etapa

Lectura automática del periodo desde el PDF (etapa 6).

## Reporte

Según `CLAUDE.md`. Commit sugerido: `Etapa 5: periodos de tarjeta, MSI y avisos de pago`; etiqueta `v0.5.0`.
