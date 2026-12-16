# Etapa 5 — Periodos de tarjeta, pagos, meses sin intereses y avisos de pago

Versión al terminar: 0.5.0

Este prompt sustituye a `ETAPA_05_tarjetas_msi_avisos.md`. Empieza con tres ajustes pendientes de las etapas 3 y 4.

La instalación en el VPS se pospuso hasta terminar la etapa 8: todo se prueba en la Mac con datos sintéticos. Los
cambios que afecten al despliegue se reflejan en `deploy/` y en `docs/DEPLOY_TEST_UBUNTU_24_04.md`.

## Objetivo

Controlar cada tarjeta de crédito por periodo: fechas de corte y de pago, saldo al corte, pago mínimo, pago para no
generar intereses, lo pagado y su estado; registrar las compras a meses sin intereses y avisar por correo antes del
límite de pago.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 7.6, 7.9 (`notification_prefs`, `email_outbox`), 9 (completa), 13.2 (solo el aviso de
límite de pago, los de seguridad y la configuración de avisos), 15.3 (tarjetas), 17.3 (para el ajuste C).

Las rutas nuevas van en la tabla única de rutas, la autorización por espacio usa `spaces.InSpace` y las migraciones
ya publicadas no se editan.

## Pasos

### A. Revisión visual de las pestañas del panel (pendiente de la etapa 4)

1. Revisar en Chrome las pestañas "Correo" y "Sistema" del panel a 390 × 844 y a 1280 × 900, en modo claro y
   oscuro, con datos de prueba: cola vacía, con pendientes sin SMTP, con enviados y con fallidos; sistema con y sin
   herramientas de PDF y con y sin respaldo. Corregir lo que se vea mal y registrar lo revisado en `AVANCE.md`.

### B. Mover el inicio de una cuenta mientras alguien captura (riesgo aceptado en la etapa 3)

2. Si se cambia la fecha de inicio (`opening_date`) de una cuenta al mismo tiempo que alguien captura un movimiento
   en esa cuenta, el movimiento puede quedar antes del inicio. Cerrarlo: el cambio de inicio y la captura de
   movimientos de la misma cuenta se serializan (por ejemplo, bloqueando la fila de la cuenta en ambos casos), y el
   cambio de inicio se rechaza con un mensaje claro si ya hay movimientos antes de la fecha nueva. Prueba con
   peticiones simultáneas que falle sin la corrección.

### C. Respaldos cifrados

3. `deploy/konto-backup.sh` cifra con `age` todo lo que produce, antes de escribirlo en disco: el `pg_dump` y la
   copia de `data/uploads`. Nunca queda en disco un respaldo sin cifrar, ni siquiera de forma temporal (usar tuberías).
   - Se cifra con una llave pública (destinatario de `age`) configurada en el archivo de configuración del respaldo
     (por ejemplo `KONTO_BACKUP_AGE_RECIPIENT`). Puede haber más de un destinatario.
   - Sin destinatario configurado, el respaldo se niega a correr y lo dice con claridad. No existe modo sin cifrado.
   - La llave privada nunca vive en el servidor. `restore-test` y la restauración de emergencia la reciben con una
     opción (`--identity <archivo>`); la guía explica subirla de forma temporal, usarla y borrarla.
   - La marca de último respaldo correcto y la vista "Sistema" del panel indican que el respaldo está cifrado.
4. Actualizar la guía `docs/DEPLOY_TEST_UBUNTU_24_04.md`:
   - instalar `age` (paquete de Ubuntu 24.04);
   - generar el par de llaves en la Mac (no en el VPS), guardar la llave privada en el gestor de contraseñas junto a
     `KONTO_DATA_KEY` y copiar solo la pública al servidor;
   - restaurar con la llave privada;
   - la copia fuera del VPS sigue pendiente de decisión del propietario, pero ya sale cifrada.
5. En la Mac: instalar `age` con Homebrew requiere permiso del propietario (condición de detención de `CLAUDE.md`).
   Las pruebas generan un par de llaves de prueba en `.local/` o en un temporal. Probar `backup` y `restore-test`
   de punta a punta con el mismo script, y comprobar que el archivo de respaldo no contiene texto legible de los
   datos sintéticos.

### D. Tarjetas de crédito

6. **Migraciones**: `card_periods`, `installment_plans`, `notification_prefs`, y las columnas de enlace en
   `transactions` que falten.
7. **Generación de periodos** a partir del día de corte, con el caso de meses cortos (último día del mes) y
   recálculo si cambia el día de corte (solo periodos futuros).
8. **Datos del periodo**: captura y edición del saldo al corte, pago mínimo, pago para no generar intereses, e
   intereses y comisiones.
9. **Pagos y estado**: asociación de pagos a periodos (sección 9.2) y estado calculado. Pruebas con todos los
   estados y con pagos en varias partes.
10. **MSI** (sección 9.3): alta del plan, mensualidades generadas que no cuentan como gasto, gasto completo
    reconocido en el mes de la compra, terminación automática y cancelación. Vista de compromisos de MSI.
11. **Pantalla de tarjeta**: periodo actual, días para pagar, crédito disponible, historial de periodos y MSI.
    Lista de tarjetas con el estado de cada una, con el componente de lista de la etapa 3 (tarjetas en el celular).
12. **Avisos de límite de pago** (5 y 1 días antes, configurable) desde el worker, en la zona horaria del espacio,
    sin duplicar envíos y con la vigencia por tipo de la etapa 4. Plantillas de correo con la marca y versión en
    texto plano.
13. **"Mis avisos"** en Mi cuenta: activar o desactivar cada aviso por espacio y tipo.

### E. Cierre

14. Prueba de punta a punta: agregar los pasos de esta etapa (periodos, pagos, MSI, aviso de pago en la cola) y el
    respaldo cifrado con su restauración.
15. Pruebas y comprobaciones de `CLAUDE.md`.

## Criterios de aceptación

- Las pestañas "Correo" y "Sistema" se ven bien en celular y escritorio, en claro y oscuro.
- Mover el inicio de una cuenta mientras se captura no deja movimientos antes del inicio; hay una prueba que lo
  reproduce.
- Sin destinatario de `age`, el respaldo no corre. Con destinatario, el archivo resultante no contiene texto legible
  y `restore-test` lo restaura con la llave privada.
- Una tarjeta con corte el día 31 genera el corte de febrero el último día de febrero.
- Un periodo pagado en dos abonos que suman el pago para no generar intereses queda "Pagado sin intereses".
- Una compra de $12,000 a 12 MSI cuenta $12,000 de gasto en su mes y genera 12 cargos de $1,000 que no se vuelven a
  sumar como gasto.
- El aviso de pago se envía una sola vez por umbral.

## Fuera de esta etapa

Lectura automática del periodo desde el PDF (etapa 6). Instalación en el VPS (después de la etapa 8).

## Reporte

Según `CLAUDE.md`. El repositorio es público: confirmar que no entró nada de `.local/` ni datos reales, y que no se
subió ninguna llave de `age`, ni siquiera las de prueba. Commit sugerido:
`Etapa 5: periodos de tarjeta, MSI, avisos de pago y respaldos cifrados`; etiqueta `v0.5.0`.
