# Etapa 6 — Importación de estados de cuenta en PDF

Versión al terminar: 0.6.0

## Objetivo

Que el usuario suba el estado de cuenta en PDF (generado por el banco o escaneado), revise una vista previa y
confirme, y que Konto cree los movimientos, actualice el periodo de la tarjeta, evite duplicados y deje lo que falte
en "Por identificar". El superadministrador crea y prueba los perfiles de lectura desde el panel.

Claude Code no conoce los bancos del propietario ni necesita PDF reales: construye el motor, el perfil genérico,
el editor y el probador, y lo prueba con estados de cuenta sintéticos que genera el propio proyecto.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 5.5 (archivos y procesos externos), 5.6, 7.7, 8.5, 9.3 (líneas de MSI), 10 (completa),
13.2 (aviso de importación lista o fallida), 15.3 (importar, por identificar), 16 (perfiles, probador, cola de
importaciones), 18 (PDF sintéticos).

## Pasos

1. Migraciones: `statement_profiles`, `statement_imports`, `statement_import_lines`, `stored_files`.
2. Almacenamiento cifrado de archivos (`internal/files`) con borrado programado (`delete_after`).
3. Extracción de texto (sección 10.2): envoltura segura de `pdftotext`, `pdftoppm` y `tesseract` con tiempo límite,
   directorio temporal y sin shell; detección de páginas escaneadas; confianza por línea en OCR. Instalar Poppler y
   Tesseract en la Mac con Homebrew requiere permiso del propietario: pedirlo antes (condición de detención).
4. Generador de PDF sintéticos (`scripts/gen-statements`): al menos tres formatos inventados de "bancos de prueba"
   (tarjeta con adicionales y MSI, tarjeta con compras en dólares, cuenta de débito), cada uno en versión de texto y
   versión rasterizada para OCR. Sus perfiles en `testdata/profiles/`.
5. Motor de perfiles (secciones 10.3 y 10.4): validación del JSON y de las expresiones, lectura del resumen, de la
   sección de movimientos, líneas de continuación, abonos, moneda extranjera, MSI y secciones por plástico.
6. Perfil genérico (sección 10.5) incluido como dato inicial.
7. Cola de importaciones en el worker (máximo 2 a la vez), estados y aviso por correo al terminar.
8. Conciliación y duplicados (sección 10.6), incluido el reconocimiento de pagos a la tarjeta.
9. Vista previa (sección 10.7) con validación de totales, edición en línea y por lote, decisiones por línea,
   guardar para después, confirmar en una sola transacción y descartar. Al confirmar: movimientos, periodo de la
   tarjeta con los datos del resumen y relación de mensualidades con planes MSI (o propuesta de crearlos).
10. Bandeja "Por identificar" para todo el espacio, con edición rápida y por lote, y el ofrecimiento de crear regla
    al corregir.
11. Panel `/admin`: perfiles (lista, versiones, borrador y publicado, exportar e importar JSON) y probador
    (sección 10.8) con texto extraído numerado, resultado en vivo, líneas no reconocidas y botón para copiar el texto.
12. Pruebas: cada PDF sintético en ambas versiones produce los movimientos y el resumen esperados; reimportar el
    mismo archivo se rechaza; periodos encimados no duplican; un gasto capturado a mano se une con su línea.
    Comprobaciones.

## Criterios de aceptación

- Los tres formatos sintéticos se leen completos y con los totales cuadrados, en texto y en OCR (en OCR se aceptan
  líneas con baja confianza siempre que queden resaltadas).
- El perfil genérico lee al menos los movimientos de los PDF sintéticos de texto, con su aviso de revisión.
- Desde el probador del panel se puede crear un perfil nuevo para un formato sintético sin tocar código.
- Un movimiento importado sin categoría queda en "Por identificar" con origen "Estado de cuenta".
- Ningún PDF real se agregó al repositorio.

## Fuera de esta etapa

Lectura con IA (se evaluará después). Perfiles de bancos reales: los crea el propietario desde el panel con sus
propios estados de cuenta.

## Reporte

Según `CLAUDE.md`, más una guía corta en `docs/PERFILES_DE_LECTURA.md` para que el propietario cree un perfil con
el probador (con un ejemplo paso a paso usando un PDF sintético).
Commit sugerido: `Etapa 6: importación de estados de cuenta con perfiles y OCR`; etiqueta `v0.6.0`.
