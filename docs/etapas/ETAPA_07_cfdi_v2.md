# Etapa 7 — CFDI

Versión al terminar: 0.7.0

Este prompt sustituye a `ETAPA_07_cfdi.md`. Empieza con dos ajustes pendientes de la etapa 6.

La instalación en el VPS sigue pospuesta hasta terminar la etapa 8: todo se prueba en la Mac con datos sintéticos.

## Objetivo

Subir XML de CFDI (sueltos o en ZIP) para registrar ingresos y gastos facturados, ligarlos con movimientos existentes
y ver lo facturado por mes. Antes, cubrir con pruebas dos correcciones de la etapa 6 y partir el frontend por
secciones.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 7.8, 8.6, 11, 15.3 (CFDI y RFC en la configuración del espacio).

Las rutas nuevas van en la tabla única de rutas, la autorización por espacio usa `spaces.InSpace` y las migraciones
ya publicadas no se editan.

## Pasos

### A. Ajustes de la etapa 6

1. **Pruebas que faltan** (D-074). Dos correcciones de la revisión independiente quedaron sin prueba propia:
   - La revisión de la cola de importaciones cada minuto, que libera una importación atorada "En proceso" después de
     un reinicio rápido del worker.
   - El mensaje cuando alguien pierde el permiso sobre el espacio a media lectura de un estado de cuenta.

   Escribir una prueba para cada una. Comprobar que falla al quitar la corrección de forma temporal y que pasa con
   ella, como se hizo con las demás correcciones de la etapa 6.
2. **Partir el frontend por secciones.** El JavaScript ya pasa de 500 kB y Vite lo avisa.
   - Cargar cada sección con `React.lazy` y `Suspense` desde el enrutador: el paquete inicial lleva solo el acceso
     (entrar, dos pasos, invitación, restablecer), el marco de la app y lo común.
   - Secciones que van por separado como mínimo: panel `/admin` (con perfiles y probador), movimientos, tarjetas,
     importación y "Por identificar", configuración del cliente y del espacio, Mi cuenta, captura rápida, y CFDI.
   - Indicador de carga sencillo mientras baja una sección, y un mensaje con "Reintentar" si la descarga falla
     (por ejemplo, sin conexión o después de instalar una versión nueva).
   - El service worker de la PWA (etapa 4) debe seguir funcionando con los archivos partidos y no guardar datos.
   - Las gráficas de la etapa 8 deberán cargarse solo dentro del tablero: dejar preparada la sección.
   - Registrar en `AVANCE.md` el tamaño comprimido del paquete inicial antes y después, y el de cada sección. Vite
     no debe dar el aviso de tamaño.

### B. CFDI

3. **Migraciones**: `cfdi_documents` y `space_tax_ids`.
4. **RFC del espacio** en su configuración (uno o varios).
5. **Lector de CFDI 4.0 y 3.3** con `encoding/xml`, sin dependencias externas: timbre fiscal (UUID), comprobante,
   emisor, receptor, impuestos y complemento de pagos. Rechazo claro de los archivos que no son CFDI.
6. **Subida múltiple y ZIP** (máximo 200 XML y 20 MB), con resultado por archivo (nuevo, repetido o con error).
   Los XML se guardan cifrados con `internal/files` y no se borran (sección 5.6).
7. **Clasificación** en emitido o recibido por RFC; pregunta cuando no coincide.
8. **Liga con movimientos**: propuesta por importe igual y fecha a ±10 días, o creación del ingreso o gasto con la
   marca de negocio. Manejo de facturas PPD y complementos de pago.
9. **Vista de CFDI** con filtros y totales del mes, con el componente de lista de la etapa 3 (tarjetas en el
   celular), y enlace entre el CFDI y su movimiento en ambos sentidos.
10. **XML de prueba** generados en `testdata/cfdi/`, con RFC y UUID inventados.

### C. Cierre

11. **Prueba de punta a punta**: agregar los pasos de esta etapa (subir un ZIP con emitidas, recibidas y una
    repetida; ligar una PUE; PPD pendiente hasta su complemento) y comprobar que el acceso carga sin las secciones
    pesadas.
12. **Pruebas y comprobaciones** de `CLAUDE.md`. Revisar en Chrome a 390 × 844 y 1280 × 900 que todas las secciones
    cargan bien al navegar y al entrar directo por su dirección.

## Criterios de aceptación

- Las dos correcciones de la etapa 6 tienen prueba propia que falla sin la corrección.
- El paquete inicial es claramente más chico que antes, Vite no avisa y ninguna sección se rompe al abrirla directo,
  al recargar ni al navegar.
- Un ZIP con facturas emitidas y recibidas se clasifica bien y reporta las repetidas.
- Una factura PUE se liga con su depósito; una PPD queda pendiente hasta su complemento.
- Los totales del mes cuadran con la suma de los XML.

## Fuera de esta etapa

Validación contra el SAT y cálculo de impuestos.

## Reporte

Según `CLAUDE.md`. El repositorio es público: confirmar que no entró nada de `.local/`, ningún XML ni PDF real y
ninguna llave. Commit sugerido: `Etapa 7: CFDI y frontend por secciones`; etiqueta `v0.7.0`.
