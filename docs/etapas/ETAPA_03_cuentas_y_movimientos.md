# Etapa 3 — Catálogos, cuentas, tarjetas, categorías, movimientos e ingresos

Versión al terminar: 0.3.0

## Objetivo

Que Konto ya sirva para registrar el dinero a mano: cuentas de débito, efectivo y tarjetas de crédito con sus
plásticos, categorías, movimientos (gastos, ingresos, devoluciones, transferencias), fuentes de ingreso, captura
rápida para el celular, monedas y verificación de saldo.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 3.5, 7.3, 7.4, 7.5, 7.10, 8 (completa), 9.1, 9.4, 12.1, 15.3 (movimientos, cuentas,
tarjetas en su parte básica, ingresos, configuración de categorías y reglas), 16 (catálogo de bancos y monedas).

## Pasos

1. Migraciones: `banks`, `currencies` (con datos iniciales), `accounts`, `card_plastics`, `balance_checks`,
   `categories`, `transactions`, `transfers`, `categorization_rules`, `exchange_rates`, `income_sources`.
   Índices para consultas por espacio y fecha, por cuenta y fecha, y por `merchant_key`.
2. Al crear un espacio: categorías iniciales (sección 7.10) y una cuenta "Efectivo" en la moneda base.
   Para los espacios ya creados en la etapa 2, migración o comando que les agregue lo mismo.
3. Catálogo de bancos y monedas editable en el panel `/admin`.
4. Cuentas y tarjetas (alta, edición, archivo) con plásticos titular y adicionales ligados a personas.
5. Movimientos: captura completa, edición, borrado lógico, lista con filtros (fecha, cuenta, categoría, persona,
   tipo, negocio/personal, origen, estado) y búsqueda por texto, detalle con historial de la bitácora.
   Permisos de la sección 6.2 (el Editor solo edita lo suyo).
6. Transferencias, pagos de tarjeta y retiros de efectivo como dos movimientos ligados, creados y borrados juntos.
7. Monedas (sección 8.3): moneda de la operación, importe original, importe en la cuenta, tipo de cambio
   calculado; tipos de cambio manuales por espacio.
8. Normalización de comercio (`merchant_key`, sección 12.1) desde ahora, con pruebas, porque la usan las reglas.
9. Reglas de categorización (sección 8.5): administración, prueba contra movimientos recientes, aplicación al
   guardar y "¿aplicar a futuros?" al corregir. Palabras clave de intereses y comisiones.
10. Fuentes de ingreso y captura de ingresos; vista de ingreso esperado contra recibido por mes.
11. Captura rápida (sección 8.2) como pantalla propia, con las 8 categorías más usadas del usuario.
12. Saldos calculados y verificación de saldo con ajuste "Sin registrar" (sección 8.4).
13. Tablero provisional: ingresos, gastos y diferencia del mes, y gasto por categoría (el completo es de la etapa 8).
14. Pruebas: saldos (débito, efectivo, crédito), transferencias que no cuentan como gasto, devoluciones que restan de
    su categoría, monedas, permisos del Editor, reglas. Comprobaciones.

## Criterios de aceptación

- Dar de alta una tarjeta con una adicional ligada a otra persona, una cuenta de débito y el efectivo.
- Capturar gastos, un ingreso, un pago de tarjeta desde débito y un retiro de efectivo: los saldos de las tres cuentas
  cuadran y el tablero no cuenta las transferencias como gasto.
- Una compra en dólares con tarjeta en pesos guarda ambos importes y el tipo de cambio.
- Verificar el saldo del efectivo con una diferencia crea el ajuste "Sin registrar".
- La captura rápida funciona cómoda en un celular (probar con el modo responsivo del navegador).

## Fuera de esta etapa

Periodos de tarjeta, MSI, importación de PDF, CFDI, recurrentes y topes.

## Reporte

Según `CLAUDE.md`. Commit sugerido: `Etapa 3: cuentas, tarjetas, movimientos e ingresos`; etiqueta `v0.3.0`.
