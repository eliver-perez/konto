# Etapa 8 — Facturas con varios pagos, recurrentes, gasto hormiga, fugas, tablero completo, topes y avisos

Versión al terminar: 0.8.0

Este prompt sustituye a `ETAPA_08_analisis_y_topes.md`. Empieza con ajustes a los CFDI de la etapa 7 y con el
barrido de archivos huérfanos.

La instalación en el VPS sigue pospuesta hasta terminar esta etapa: todo se prueba en la Mac con datos sintéticos.

## Objetivo

Primero, que los CFDI se liguen como se pagan en la realidad: un depósito que salda varias facturas, una factura
pagada en parcialidades y pagos en una moneda distinta a la de la factura. Después, responder las preguntas para las
que existe Konto: en qué se va el dinero, qué gastos fijos hay y dónde están las fugas, con topes mensuales por
categoría y los avisos por correo que faltan.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 7.8, 7.9, 11, 12 (completa), 13 (completa), 15.3 (tablero, fugas, gastos fijos, topes,
CFDI).

Decisiones que este prompt cambia: D-076 (un movimiento con un solo CFDI) y D-077 (complemento en otra moneda).
Registrar las decisiones nuevas que las sustituyen. Las rutas nuevas van en la tabla única de rutas, la autorización
por espacio usa `spaces.InSpace` y las migraciones ya publicadas no se editan.

## Pasos

### A. CFDI: varios pagos, varias facturas y otra moneda

Reglas del SAT que Konto debe respetar (guía de llenado del complemento para recepción de pagos 2.0):
- `MonedaDR` es la moneda de la factura. `ImpSaldoAnt`, `ImpPagado` e `ImpSaldoInsoluto` están en esa moneda.
- `MonedaP` es la moneda en que se recibió el pago, y `Monto` está en esa moneda.
- Si las monedas son distintas, `EquivalenciaDR` dice cuántas unidades de la moneda de la factura equivalen a una
  unidad de la moneda del pago. Si son iguales, vale 1.
- Un solo pago puede saldar varias facturas: cada una es un `DoctoRelacionado` dentro del mismo `Pago`.
- Una factura puede pagarse en parcialidades: cada complemento trae `NumParcialidad`, el saldo anterior, lo pagado
  y el saldo insoluto (saldo anterior menos lo pagado).

1. **Relación de muchos a muchos** entre CFDI y movimientos, en una migración nueva:
   - Tabla de ligas con el CFDI, el movimiento, el importe aplicado en la moneda de la factura, el importe en la
     moneda del movimiento, la equivalencia usada y el origen de la liga (`manual` o `complement`, con el CFDI de
     pago que la respalda).
   - Migrar las ligas que hoy existen (una por movimiento) sin perder ninguna, y retirar la relación anterior.
   - Seguridad por fila igual que las demás tablas del espacio.
2. **Saldo de cada factura**: total menos lo aplicado en sus ligas, en la moneda de la factura. Estados:
   pendiente, pagada en parte, pagada e ignorada. Una factura PUE se puede ligar a más de un movimiento (por
   ejemplo, dos transferencias el mismo día). Nunca se aplica más que el saldo de la factura, ni más que el importe
   del movimiento.
3. **Ligar un movimiento con varias facturas**: desde el movimiento o desde la vista de CFDI, elegir varias facturas
   y repartir el importe. Konto propone el reparto por saldo pendiente y fecha, y el usuario lo corrige. Lo que no
   se reparte queda como importe del movimiento sin factura.
4. **Complementos de pago**:
   - Cada `DoctoRelacionado` aplica `ImpPagado` a su factura (si ya está en Konto), en la moneda de la factura.
   - Konto propone el movimiento que corresponde al `Pago` (importe `Monto` en `MonedaP` y fecha a ±10 días) y crea
     las ligas de todas las facturas del pago en un solo paso.
   - Si las monedas son distintas, el importe en la moneda del movimiento se calcula con `EquivalenciaDR`. Si el
     movimiento está en otra moneda que la del pago, se usa su tipo de cambio registrado y se avisa la diferencia.
   - Si el saldo que calcula Konto no coincide con el `ImpSaldoAnt` del complemento, se muestra un aviso (puede
     faltar un complemento anterior). No se bloquea.
   - Validar `EquivalenciaDR` y los redondeos con la tolerancia de la guía; un complemento inconsistente se marca
     con error y no aplica importes.
5. **Pantallas**: detalle de factura con su saldo, sus parcialidades y los movimientos ligados; detalle de
   movimiento con todas sus facturas y el importe aplicado a cada una; filtros de la vista de CFDI por estado
   (incluido "pagada en parte").
6. **XML de prueba** nuevos en `testdata/cfdi/`: un pago que salda tres facturas, una factura en tres parcialidades,
   una factura en pesos pagada en dólares y una en dólares pagada en pesos (con los valores de equivalencia de los
   ejemplos de la guía del SAT), y un complemento con saldo anterior que no cuadra.
7. Lo informal no cambia: un movimiento sin factura puede estar en cualquier moneda, sin reglas del SAT.

### B. Barrido de archivos huérfanos (D-078)

8. Si el proceso se cae a media subida, el archivo cifrado queda en disco sin registro en la base. `konto maintenance`
   busca en `KONTO_DATA_DIR/uploads` los archivos que no tienen registro en `stored_files` y que tienen más de 24
   horas (para no tocar subidas en curso), y los borra. Aplica a PDF y XML. Registra cuántos borró en la bitácora de
   plataforma y en el estado del sistema. Prueba que no borre archivos recientes ni registrados.

### C. Análisis, tablero y topes

9. **Migraciones**: `recurring_series`, `budgets`, `budget_alerts_sent`.
10. **Detección de recurrentes** (sección 12.2) en el worker, diaria por espacio, con pruebas para cada frecuencia,
    variación de importe y casos que no deben detectarse. Confirmar, ignorar, terminar y alta manual.
11. **Vista "Gastos fijos"**: series confirmadas y MSI, total mensual comprometido y peso frente al ingreso esperado.
12. **Gasto hormiga** (sección 12.3) con umbral configurable por espacio.
13. **Tablero "Fugas del mes"** (sección 12.4).
14. **Tablero principal completo** (sección 12.5) con filtros globales y gráficas. Recharts (u otra biblioteca, con
    su motivo en `DECISIONS.md`) se carga solo dentro de la sección del tablero, que ya quedó preparada en la etapa 7:
    el paquete inicial no debe crecer. Colores de la marca, legibles en modo claro y oscuro. Reemplaza el tablero
    provisional de la etapa 3. Incluir en el tablero lo facturado del mes y las facturas pendientes de cobro.
15. **Topes** (sección 13.1) con su vista de avance y avisos al 80 % y al 100 %, una vez por mes y umbral.
16. **Avisos restantes** (sección 13.2): recurrente nuevo, que subió de precio o que no llegó; resumen semanal.
17. **Rendimiento**: con un espacio de prueba de 3 años de movimientos sintéticos (unos 15,000), las consultas del
    tablero deben responder en menos de 500 ms en la Mac. Agregar índices o vistas materializadas si hace falta y
    registrarlo en `DECISIONS.md`.

### D. Cierre

18. **Prueba de punta a punta**: agregar los pasos de esta etapa (pago de tres facturas, parcialidades, pago en otra
    moneda, recurrentes detectados, tope al 80 %).
19. **Pruebas y comprobaciones** de `CLAUDE.md`. Revisión en Chrome a 390 × 844 y 1280 × 900, claro y oscuro, de las
    pantallas nuevas y del tablero.
20. **Revisión final con un agente independiente** sobre permisos y seguridad por fila de todas las rutas de la
    aplicación, no solo las de esta etapa, antes de la instalación en el VPS.

## Criterios de aceptación

- Un depósito se liga con tres facturas repartiendo su importe, y cada factura muestra su saldo.
- Una factura pagada en tres parcialidades llega a saldo cero y su detalle muestra los tres pagos.
- Un complemento de una factura en pesos pagada en dólares salda la factura en pesos con la equivalencia del
  complemento.
- Un complemento con saldo anterior que no cuadra muestra un aviso.
- Las ligas que existían antes de esta etapa se conservan.
- El mantenimiento borra los archivos huérfanos de más de 24 horas y respeta los demás.
- Con datos sintéticos de un año se detectan las suscripciones mensuales y la anual, y no se marca como recurrente un
  comercio con compras irregulares.
- El tablero de fugas muestra sin registrar, intereses y comisiones, hormiga, recurrentes nuevos y categorías arriba
  de su promedio.
- Un tope al 80 % envía un solo aviso en el mes.
- El resumen semanal llega el lunes en la zona horaria del espacio.
- El paquete inicial del frontend no creció por las gráficas.

## Fuera de esta etapa

Instalación en el VPS, producción en `konto.sicrat.com` y versión 1.0.0: van en una etapa de cierre que se escribe
al terminar esta.

## Reporte

Según `CLAUDE.md`. El repositorio es público: confirmar que no entró nada de `.local/`, ningún XML ni PDF real y
ninguna llave. Commit sugerido: `Etapa 8: facturas con varios pagos, fugas, tablero y topes`; etiqueta `v0.8.0`.
