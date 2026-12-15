# Etapa 3 — Catálogos, cuentas, tarjetas, categorías, movimientos e ingresos

Versión al terminar: 0.3.0

Este prompt sustituye a `ETAPA_03_cuentas_y_movimientos.md`. Empieza con tres ajustes a la etapa 2 que decidió
el propietario y agrega el diseño de listas para el celular.

## Objetivo

Que Konto ya sirva para registrar el dinero a mano: cuentas de débito, efectivo y tarjetas de crédito con sus
plásticos, categorías, movimientos (gastos, ingresos, devoluciones, transferencias), fuentes de ingreso, captura
rápida para el celular, monedas y verificación de saldo.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 3.5, 6.3, 7.3, 7.4, 7.5, 7.10, 8 (completa), 9.1, 9.4, 12.1, 15.2 (diseño responsivo),
15.3 (movimientos, cuentas, tarjetas en su parte básica, ingresos, configuración de categorías y reglas),
16 (catálogo de bancos y monedas).

Todas las rutas nuevas se registran en la tabla única de rutas (`internal/httpapi/routes.go`) para que pasen por
la guardia de dos pasos, y la autorización por espacio usa `spaces.InSpace`. Los cambios de esquema van en
migraciones nuevas: las ya publicadas en una etiqueta no se editan.

## Pasos

### A. Ajustes a la etapa 2

1. **Exigir dos pasos**: el titular solo puede activar `require_2fa` si él ya tiene los dos pasos activos. Si no
   los tiene, la opción explica por qué está desactivada y enlaza a Mi cuenta. La regla se valida también en el
   servidor.
2. **Límite de usuarios visible**: en la configuración del cliente se muestra "N de M usuarios" (contando las
   invitaciones pendientes). Al llegar al límite, el botón "Invitar usuario" se desactiva con ese texto a la vista.
   El servidor sigue rechazando la invitación si se rebasa.
3. **Invitaciones**:
   - El titular puede cancelar una invitación pendiente. El enlace deja de servir, el lugar se libera y el correo
     queda libre para invitarlo de nuevo o para otro cliente.
   - Tope de 10 invitaciones por cliente al día (contando reenvíos), en la zona horaria del cliente. Al
     rebasarlo, mensaje claro con la hora en que se libera.
   - Ambas acciones quedan en la bitácora. Pruebas de integración para los tres ajustes.

### B. Cuentas y movimientos

4. **Migraciones**: `banks`, `currencies` (con datos iniciales), `accounts`, `card_plastics`, `balance_checks`,
   `categories`, `transactions`, `transfers`, `categorization_rules`, `exchange_rates`, `income_sources`.
   Índices para consultas por espacio y fecha, por cuenta y fecha, y por `merchant_key`. Seguridad por fila por
   cliente y espacio, igual que las tablas de la etapa 2.
5. **Datos iniciales del espacio**: al crear un espacio se crean sus categorías (sección 7.10) y una cuenta
   "Efectivo" en la moneda base. Los espacios creados antes de esta etapa reciben lo mismo con una migración o un
   comando.
6. **Catálogo de bancos y monedas** editable en el panel `/admin`.
7. **Cuentas y tarjetas**: alta, edición y archivo, con plásticos titular y adicionales ligados a personas.
8. **Movimientos**: captura completa, edición, borrado lógico, lista con filtros (fecha, cuenta, categoría,
   persona, tipo, negocio o personal, origen, estado) y búsqueda por texto, y detalle con su historial de la
   bitácora. Permisos de la sección 6.2: el Editor solo edita lo que él capturó.
9. **Transferencias**, pagos de tarjeta y retiros de efectivo como dos movimientos ligados, que se crean y se
   borran juntos.
10. **Monedas** (sección 8.3): moneda de la operación, importe original, importe en la cuenta, tipo de cambio
    calculado y tipos de cambio manuales por espacio.
11. **Comercio normalizado** (`merchant_key`, sección 12.1) desde ahora, con pruebas, porque lo usan las reglas.
12. **Reglas de categorización** (sección 8.5): administración, prueba contra movimientos recientes, aplicación al
    guardar y "¿aplicar a futuros?" al corregir. Palabras clave de intereses y comisiones.
13. **Fuentes de ingreso** y captura de ingresos; vista de ingreso esperado contra recibido por mes.
14. **Captura rápida** (sección 8.2) como pantalla propia, con las 8 categorías que más usa cada usuario.
15. **Saldos y verificación de saldo** con ajuste "Sin registrar" (sección 8.4).
16. **Tablero provisional**: ingresos, gastos y diferencia del mes, y gasto por categoría. El tablero completo es de
    la etapa 8.

### C. Listas en el celular

17. En pantallas angostas (menos de 640 px), las listas no se muestran como tabla desplazable sino como tarjetas.
    Un componente de lista reutilizable decide el formato por el ancho, para que todas las pantallas lo usen igual:
    - Movimientos: descripción o comercio y el importe en la primera línea (el importe alineado a la derecha, en
      rojo o verde según sea salida o entrada), y en la segunda línea fecha, categoría, cuenta y la persona si no es
      el usuario. Una marca visible para "Por identificar". Tocar la tarjeta abre el detalle.
    - Cuentas y tarjetas: nombre, banco y últimos 4 dígitos, y el saldo.
    - Las listas de la etapa 2 (usuarios, miembros, personas, bitácora) y del panel pasan al mismo componente.
    - En escritorio se conservan las tablas.
    - Los filtros de la lista de movimientos en el celular se abren en un panel aparte, con un resumen de los
      filtros activos encima de la lista.
    - Revisar en Chrome a 390 × 844 y a 1280 × 900, en modo claro y oscuro.

### D. Cierre

18. **Prueba de punta a punta**: agregar a `internal/e2e` los pasos de esta etapa (los tres ajustes de la parte A
    y el recorrido de los criterios de aceptación).
19. **Pruebas**: saldos (débito, efectivo y crédito), transferencias que no cuentan como gasto, devoluciones que
    restan de su categoría, monedas, permisos del Editor, reglas, seguridad por fila de las tablas nuevas.
    Comprobaciones de `CLAUDE.md`.

## Criterios de aceptación

- Un titular sin dos pasos no puede exigirlos a su cliente.
- Al llegar al límite, "Invitar usuario" está desactivado con "2 de 2 usuarios"; al cancelar una invitación
  pendiente se vuelve a activar y el correo se puede invitar otra vez.
- La invitación número 11 del día se rechaza con un mensaje claro.
- Se da de alta una tarjeta con una adicional ligada a otra persona, una cuenta de débito y el efectivo.
- Se capturan gastos, un ingreso, un pago de tarjeta desde débito y un retiro de efectivo: los saldos de las tres
  cuentas cuadran y el tablero no cuenta las transferencias como gasto.
- Una compra en dólares con tarjeta en pesos guarda ambos importes y el tipo de cambio.
- Verificar el saldo del efectivo con una diferencia crea el ajuste "Sin registrar".
- En el celular, la lista de movimientos se ve como tarjetas, sin desplazamiento lateral, y la captura rápida se
  usa cómoda con una mano.

## Fuera de esta etapa

Periodos de tarjeta, MSI, importación de PDF, CFDI, recurrentes y topes. La vista de la cola de correo y el estado
del sistema del panel son de la etapa 4.

## Reporte

Según `CLAUDE.md`. El repositorio es público: confirmar en el reporte que no entró nada de `.local/` ni datos
reales. Commit sugerido: `Etapa 3: cuentas, tarjetas, movimientos e ingresos`; etiqueta `v0.3.0`.
