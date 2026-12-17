# Etapa 6 — Importación de estados de cuenta en PDF

Versión al terminar: 0.6.0

Este prompt sustituye a `ETAPA_06_importacion_pdf.md`. Empieza con ajustes pendientes de la etapa 5.

La instalación en el VPS sigue pospuesta hasta terminar la etapa 8: todo se prueba en la Mac con datos sintéticos.
Los cambios que afecten al despliegue se reflejan en `deploy/` y en `docs/DEPLOY_TEST_UBUNTU_24_04.md`.

## Objetivo

Que el usuario suba el estado de cuenta en PDF (generado por el banco o escaneado), revise una vista previa y
confirme, y que Konto cree los movimientos, actualice el periodo de la tarjeta, evite duplicados y deje lo que falte
en "Por identificar". El superadministrador crea y prueba los perfiles de lectura desde el panel.

Claude Code no conoce los bancos del propietario ni necesita PDF reales: construye el motor, el perfil genérico,
el editor y el probador, y lo prueba con estados de cuenta sintéticos que genera el propio proyecto.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 5.5 (archivos y procesos externos), 5.6, 7.7, 8.5, 9.2, 9.3 (líneas de MSI), 10 (completa),
13.2 (aviso de importación lista o fallida), 15.3 (importar, por identificar), 16 (perfiles, probador, cola de
importaciones), 18 (PDF sintéticos).

Las rutas nuevas van en la tabla única de rutas, la autorización por espacio usa `spaces.InSpace` y las migraciones
ya publicadas no se editan.

## Pasos

### A. Ajustes de la etapa 5

1. **Pago mínimo y pago para no generar intereses estimados.** Los dos pueden faltar y Konto los estima.
   - Cada uno guarda su origen: `estimated` (lo calculó Konto), `manual` (lo capturó el usuario) o `statement`
     (lo leyó del estado de cuenta).
   - Cuando el origen es `estimated`, la pantalla lo muestra siempre con la etiqueta "Estimado", con un estilo
     distinto al de un dato confirmado, en la tarjeta, en el periodo y en el tablero.
   - Los dos se pueden corregir en cualquier momento desde el periodo. Al corregirlos pasan a `manual`; un estado
     de cuenta importado los pasa a `statement`. Un dato `manual` o `statement` nunca se reemplaza por un estimado.
   - La estimación es conservadora: ante la duda, redondea hacia arriba, para no invitar a pagar de menos.
     Documentar en `DECISIONS.md` cómo se calcula cada uno.
   - El aviso de límite de pago dice cuando un monto es estimado y pide confirmarlo con el estado de cuenta.
   - Pruebas: estimado, corregido a mano, reemplazado por la importación y nunca regresado a estimado.
2. **Superadministrador sin cliente**: ve solo el panel `/admin`. La barra lateral y la navegación inferior no
   muestran opciones de espacio ni finanzas, y esas rutas lo llevan al panel. Un superadministrador que también es
   titular de un cliente sigue viendo todo.
3. **Registrar en `DECISIONS.md`** dos decisiones del propietario, para no volver a preguntarlas:
   - El mantenimiento y el respaldo corren como root con restricciones (D-053): aceptado desde la etapa 4.
   - Por ahora no se usa una segunda llave de `age` para los respaldos. El script admite varias si se decide después.

### B. Importación de estados de cuenta

4. **Migraciones**: `statement_profiles`, `statement_imports`, `statement_import_lines`, `stored_files`.
5. **Almacenamiento cifrado de archivos** (`internal/files`, con `internal/seal`) con borrado programado
   (`delete_after`), atendido por `konto maintenance`.
6. **Extracción de texto** (sección 10.2): envoltura segura de `pdftotext`, `pdftoppm` y `tesseract` con tiempo
   límite, directorio temporal y sin shell; detección de páginas escaneadas; confianza por línea en OCR. Instalar
   Poppler y Tesseract en la Mac con Homebrew requiere permiso del propietario: pedirlo antes (condición de detención).
7. **Generador de PDF sintéticos** (`scripts/gen-statements`): al menos tres formatos de "bancos de prueba"
   inventados (tarjeta con adicionales y MSI, tarjeta con compras en dólares, cuenta de débito), cada uno en versión
   de texto y en versión rasterizada para OCR. Sus perfiles van en `testdata/profiles/`.
8. **Motor de perfiles** (secciones 10.3 y 10.4): validación del JSON y de las expresiones; lectura del resumen, de
   la sección de movimientos, de líneas de continuación, abonos, moneda extranjera, MSI y secciones por plástico.
9. **Perfil genérico** (sección 10.5) incluido como dato inicial.
10. **Cola de importaciones** en el worker (máximo 2 a la vez), con sus estados y aviso por correo al terminar.
    Agregarla a la pestaña "Sistema" del panel: en proceso y fallidas, solo con el error, sin datos financieros.
11. **Conciliación y duplicados** (sección 10.6), incluido el reconocimiento de pagos a la tarjeta.
12. **Vista previa** (sección 10.7): validación de totales, edición en línea y por lote, decisión por línea,
    guardar para después, confirmar en una sola transacción y descartar. Al confirmar:
    - se crean los movimientos;
    - el periodo de la tarjeta toma los datos del resumen (fechas, saldo al corte, mínimo y pago para no generar
      intereses con origen `statement`, intereses y comisiones);
    - las mensualidades se relacionan con planes MSI existentes, o se propone crearlos.
13. **Bandeja "Por identificar"** para todo el espacio, con edición rápida y por lote, y el ofrecimiento de crear una
    regla al corregir. Usa el componente de lista de la etapa 3 (tarjetas en el celular).
14. **Panel `/admin`**: perfiles (lista, versiones, borrador y publicado, exportar e importar JSON) y probador
    (sección 10.8) con el texto extraído numerado, resultado en vivo, líneas no reconocidas y botón para copiar el
    texto. El PDF del probador no se guarda.

### C. Cierre

15. **Prueba de punta a punta**: agregar los pasos de esta etapa (subir un PDF sintético, vista previa, confirmar,
    periodo actualizado con origen `statement`, reimportar el mismo archivo rechazado).
16. **Pruebas**: cada PDF sintético en sus dos versiones produce los movimientos y el resumen esperados; reimportar
    el mismo archivo se rechaza; periodos encimados no duplican; un gasto capturado a mano se une con su línea.
    Comprobaciones de `CLAUDE.md`.

## Criterios de aceptación

- Un pago mínimo o un pago para no generar intereses estimado se ve como "Estimado" en todas las pantallas y en el
  aviso de pago, se puede corregir, y la importación lo reemplaza por el del estado de cuenta.
- Un superadministrador sin cliente ve solo el panel.
- Los tres formatos sintéticos se leen completos y con los totales cuadrados, en texto y en OCR (en OCR se aceptan
  líneas de baja confianza siempre que queden resaltadas).
- El perfil genérico lee al menos los movimientos de los PDF sintéticos de texto, con su aviso de revisión.
- Desde el probador del panel se puede crear un perfil nuevo para un formato sintético sin tocar código.
- Un movimiento importado sin categoría queda en "Por identificar" con origen "Estado de cuenta".
- Ningún PDF real se agregó al repositorio.

## Fuera de esta etapa

Lectura con IA (se evaluará después). Perfiles de bancos reales: los crea el propietario desde el panel con sus
propios estados de cuenta. Instalación en el VPS (después de la etapa 8).

## Reporte

Según `CLAUDE.md`, más una guía corta en `docs/PERFILES_DE_LECTURA.md` para que el propietario cree un perfil con
el probador, con un ejemplo paso a paso usando un PDF sintético. El repositorio es público: confirmar que no entró
nada de `.local/`, ningún PDF real ni ninguna llave. Commit sugerido:
`Etapa 6: importación de estados de cuenta con perfiles y OCR`; etiqueta `v0.6.0`.
