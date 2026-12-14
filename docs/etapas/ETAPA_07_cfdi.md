# Etapa 7 — CFDI

Versión al terminar: 0.7.0

## Objetivo

Subir XML de CFDI (sueltos o en ZIP) para registrar ingresos y gastos facturados, ligarlos con movimientos existentes
y ver lo facturado por mes.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 7.8, 8.6, 11, 15.3 (CFDI y RFC en la configuración del espacio).

## Pasos

1. Migraciones: `cfdi_documents`, `space_tax_ids`.
2. RFC del espacio en su configuración (uno o varios).
3. Lector de CFDI 4.0 y 3.3 con `encoding/xml` (sin dependencias externas): timbre fiscal (UUID), comprobante,
   emisor, receptor, impuestos, complemento de pagos. Rechazo claro de archivos que no son CFDI.
4. Subida múltiple y ZIP (límite de 200 XML y 20 MB), con resultado por archivo (nuevo, repetido, con error).
5. Clasificación emitido o recibido por RFC; pregunta cuando no coincide.
6. Propuesta de liga con movimientos (importe igual, ±10 días) o creación del ingreso o gasto con marca de negocio;
   manejo de PPD y complementos de pago.
7. Vista de CFDI con filtros y totales del mes; enlace entre el CFDI y su movimiento en ambos sentidos.
8. XML generados para pruebas en `testdata/cfdi/` (con RFC y UUID inventados). Pruebas y comprobaciones.

## Criterios de aceptación

- Un ZIP con facturas emitidas y recibidas se clasifica bien y reporta los repetidos.
- Una factura PUE se liga con su depósito; una PPD queda pendiente hasta su complemento.
- Los totales del mes cuadran con la suma de los XML.

## Fuera de esta etapa

Validación contra el SAT, cálculo de impuestos.

## Reporte

Según `CLAUDE.md`. Commit sugerido: `Etapa 7: importación de CFDI`; etiqueta `v0.7.0`.
