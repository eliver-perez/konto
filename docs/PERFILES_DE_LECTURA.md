# Perfiles de lectura de estados de cuenta

Guía para el superadministrador: cómo crear, probar y publicar el perfil con el que Konto lee los estados de
cuenta en PDF de un banco. Se hace desde el panel, sin tocar código. Referencias: secciones 10.3 a 10.5 y 10.8 de
`docs/ESPECIFICACION.md`; decisiones D-066, D-068 y D-073 de `docs/DECISIONS.md`.

## 1. Qué es un perfil

- Un perfil dice cómo leer **un formato** de estado de cuenta: el de un banco y una clase de cuenta (tarjeta de
  crédito o débito). Un banco puede tener varios, si cambió de formato o tiene productos distintos.
- Es **global**: lo crea el superadministrador y lo usan todos los clientes.
- Tiene **versiones**. Las importaciones nuevas usan la versión publicada vigente; las anteriores conservan la
  versión con que se leyeron. El borrador solo lo ve el panel.
- Al leer, Konto prueba primero los perfiles activos y publicados del banco y la clase de la cuenta, en orden de
  nombre, y usa el primero cuyas marcas (`detect`) aparecen en el texto. Si ninguno, usa el **genérico**, que
  intenta leer cualquier formato y siempre pide revisar todos los movimientos.

## 2. Ejemplo paso a paso con un PDF sintético

El ejemplo usa «Banca Imaginaria», un banco inventado. Sus estados de cuenta los genera el propio proyecto, con
datos inventados. Nunca se usa un estado de cuenta real para documentar ni para probar.

### 2.1 Generar el PDF de prueba

```bash
go run ./scripts/gen-statements
```

Escribe en `.local/estados-sinteticos/` (carpeta que no se sube) los tres estados de cuenta sintéticos, en versión
de texto y escaneada. Para este ejemplo se usa `imaginaria-tarjeta-texto.pdf`. Con `-text-only` no hace falta
Poppler.

### 2.2 Dar de alta el banco y el perfil

1. **Panel → Catálogo → Agregar banco**: nombre «Banca Imaginaria», nombre corto «Imaginaria».
2. **Panel → Perfiles → Nuevo perfil**: nombre «Tarjeta Imaginaria», banco «Imaginaria», lee estados de cuenta de
   «Tarjeta de crédito».

El perfil nace **sin publicar**, con un borrador inicial que ya se puede probar. Ninguna importación lo usa todavía.

### 2.3 Subir el PDF al probador

En el detalle del perfil, en **Probador**, elige el PDF y pulsa **Leer el PDF**. El PDF no se guarda: el servidor
extrae el texto (con OCR si hace falta) y lo conserva solo en memoria, una hora como máximo. Aparece el texto con
su página y su número de renglón:

```
--- Página 1 (text) ---
  1  BANCA IMAGINARIA
  2  DOCUMENTO SINTETICO DE PRUEBA - DATOS INVENTADOS
  3  TARJETA DE CREDITO CLASICA IMAGINARIA          TERMINACION 3307
  ...
  6  PERIODO DEL:          05/10/2026    SALDO ANTERIOR:                        3,210.00
  7  FECHA DE CORTE:       04/11/2026    COMPRAS Y CARGOS:                      7,049.87
  8  FECHA LIMITE DE PAGO: 24/11/2026    PAGOS Y ABONOS:                        3,330.00
  9                                      SALDO TOTAL AL CORTE:                  6,929.87
 10                                      PAGO MINIMO:                             438.00
 11                                      PAGO PARA NO GENERAR INTERESES:        6,929.87
 12
 13  MOVIMIENTOS DEL PERIODO
 14  F. OPER   F. CARGO CONCEPTO                                           IMPORTE
 15  06/10/26 07/10/26 SUSCRIPCION NUBE GLOBAL INC                          295.02
 16                      USD 15.99 TC 18.4500
 17  08/10/26 08/10/26 PAGO RECIBIDO GRACIAS                            +3,210.00
 ...
 27  TOTAL CARGOS 7,049.87     TOTAL ABONOS 3,330.00
```

Con el borrador inicial, el resultado dice **Formato no reconocido**: sus reglas buscan «NOMBRE DEL BANCO».

### 2.4 Escribir las reglas

El editor tiene las reglas en JSON. Cada cambio se vuelve a leer en el servidor en menos de un segundo, sin
guardar nada: el texto se marca en verde (movimiento leído), azul (dato del resumen) y ámbar (renglón de la
sección de movimientos que no se reconoció). Conviene avanzar por partes.

1. **Marcas del formato** (`detect`): textos que siempre aparecen en este formato. Todos deben estar.
   `"detect": ["BANCA IMAGINARIA"]` → el resultado pasa a **Formato reconocido**.
2. **Fechas** (`date_formats`): el formato de Go de las fechas del documento (`02` día, `01` mes, `2006` o `06`
   año, `Jan` mes con nombre). Aquí el resumen usa `04/11/2026` y los movimientos `06/10/26`:
   `"date_formats": ["02/01/2006", "02/01/06"]`.
3. **Resumen** (`summary`): una expresión por dato, con el grupo `value`. Por ejemplo
   `"statement_date": "(?i)fecha de corte:\\s*(?P<value>\\d{2}/\\d{2}/\\d{4})"`. El resultado muestra cada dato y en
   qué renglón lo encontró.
4. **Sección de movimientos** (`movements.start` y `movements.end`): dónde empieza y dónde termina. Aquí
   `"(?i)^\\s*movimientos del periodo"` y `"(?i)^\\s*total cargos"`.
5. **Renglón de movimiento** (`movements.line`): grupos `date`, `description` y `amount`; opcionales `sign`,
   `balance` y `last4`, o `amount_in` y `amount_out` si cargos y abonos van en columnas. Aquí la fecha de
   operación, la de cargo (que se ignora), el concepto y el importe con un `+` en los abonos:
   `"^\\s*(?P<date>\\d{2}/\\d{2}/\\d{2})\\s+\\d{2}/\\d{2}/\\d{2}\\s+(?P<description>.+?)\\s+(?P<sign>\\+)?(?P<amount>[\\d,]+\\.\\d{2})\\s*$"`.
6. **Abonos** (`credit_when`): `{"sign": "+"}`. **Pago a la tarjeta** (`payment`): `"(?i)pago recibido"`.
7. **Continuaciones** (`continuation`): renglones con sangría que siguen la descripción, grupo `description`.
8. **Moneda extranjera** (`foreign_currency`): grupos `original_amount` y `original_currency`; lo reconocido se
   quita de la descripción. Aquí `"(?i)(?P<original_currency>USD|EUR)\\s+(?P<original_amount>[\\d,]+\\.\\d{2})\\s+TC\\s+[\\d.]+"`.
9. **Renglones que no son movimientos** (`ignore`): encabezados de columna, saldo anterior, pies de página. Aquí
   `["(?i)f\\.\\s*oper"]`.

Las reglas completas del ejemplo están en `testdata/profiles/imaginaria-tarjeta.json`. Con ellas el resultado dice
**Formato reconocido**, **Los totales cuadran**, 9 movimientos y 0 sin leer.

### 2.5 Guardar, publicar y comprobar

1. **Guardar borrador** cuando el resultado esté bien. Se puede salir y seguir después.
2. **Publicar**, con notas de qué cambió. Solo se publica un borrador sin problemas; queda como versión 1.
3. Prueba la versión escaneada (`imaginaria-tarjeta-escaneado.pdf`): el texto sale con OCR (letras confundidas,
   columnas un poco corridas). Si algo no se lee, ajusta las expresiones (por ejemplo `[ií]` en lugar de `í`,
   `\\s+` en lugar de espacios fijos) y publica otra versión.
4. Con un cliente de prueba, da de alta una tarjeta de «Imaginaria» con corte el día 4 y sube el PDF en
   **Importaciones**: la vista previa dice que se leyó con «Tarjeta Imaginaria».

## 3. Referencia de las reglas

| Campo | Qué es |
| --- | --- |
| `detect` | Textos que identifican el formato (hasta 20). Se comparan sin importar mayúsculas ni espacios de más. |
| `date_formats` | Formatos de fecha de Go (hasta 10). Vacío usa los más comunes. |
| `month_names` | `es` (por omisión) o `en`: idioma de los meses con nombre (`ENE`, `ABR`, `AGO`…). |
| `decimal_separator` | `.` o `,`. Documenta el formato; los importes se leen con los dos. |
| `summary` | `period_start`, `statement_date`, `due_date`, `opening_balance`, `statement_balance`, `minimum_payment`, `no_interest_payment`, `total_charges`, `total_credits`; cada una con el grupo `value`. |
| `movements.start`, `end` | Inicio y fin de la sección de movimientos. Sin `start`, todo el texto es la sección. Se puede abrir de nuevo en otra página. |
| `movements.line` | Renglón de movimiento: `date`, `description`, `amount` (o `amount_in` y `amount_out`); opcionales `sign`, `balance`, `last4`. |
| `movements.continuation` | Renglón que sigue la descripción anterior (`description`). |
| `movements.credit_when` | `sign` (el texto del grupo `sign` que marca abono) o `description_regex`. Si el renglón trae saldo o columnas de cargo y abono, esas mandan. |
| `movements.payment` | Entre los abonos de una tarjeta, los que son pago a la tarjeta. |
| `movements.ignore` | Renglones de la sección que no son movimientos (hasta 50). |
| `movements.foreign_currency` | Importe original en otra moneda: `original_amount` y `original_currency`. |
| `movements.installment` | Mensualidad de meses sin intereses: `number` y `months`. |
| `movements.plastic_section` | Encabezado de la sección de un plástico (`last4`): los movimientos siguientes son de ese plástico, y así de su persona. |

- Las expresiones usan la sintaxis de Go (RE2): sin referencias hacia atrás ni búsquedas hacia adelante. `(?i)`
  ignora mayúsculas. En JSON cada `\` se escribe `\\`.
- Si las fechas de los movimientos no traen año, se deduce de la fecha de corte; sin fecha de corte, de la fecha
  de la subida (con un aviso).
- Las reglas se validan al publicar: el JSON es estricto (un campo desconocido es error) y todas las expresiones
  deben compilar con sus grupos obligatorios. El editor muestra cada problema con su campo.

## 4. Versiones, exportar e importar

- **Versiones**: cada publicación es inmutable. **Llevar al editor** trae las reglas de una versión anterior; para
  volver a ella se guarda como borrador y se publica como versión nueva. **Descartar borrador** regresa el editor a
  la versión publicada.
- **Exportar**: baja un JSON con el nombre, el banco (por su nombre corto), la clase, las notas, la versión y las
  reglas. Sirve para respaldar o para pasar un perfil de pruebas a producción.
- **Importar** (en la lista de perfiles): si el banco ya tiene un perfil con ese nombre, las reglas del archivo
  pasan a ser su borrador; si no, se crea el perfil. Nunca se publica solo. El banco debe existir en el catálogo.
- **Desactivar** (en «Cambiar datos»): el perfil deja de ofrecerse y de probarse al importar. El genérico no se
  desactiva y solo admite `month_names`, `decimal_separator` y `date_formats`.

## 5. Pedir ayuda con un perfil

**Copiar el texto** pone en el portapapeles el texto numerado tal como lo ve el probador, para pedir ayuda sin
mandar el PDF. Ese texto **sí trae los datos del estado de cuenta**: antes de compartirlo, cambia nombres, números
de tarjeta y de cuenta, direcciones e importes por otros inventados, conservando el acomodo de las columnas.
