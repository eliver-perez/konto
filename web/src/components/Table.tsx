import type { ReactNode } from "react";

/**
 * Lugar de una columna en la tarjeta que reemplaza a la fila en el celular (DataList):
 *  - "title": el texto principal, arriba (por omisión, la primera columna sin otro lugar).
 *  - "aside": a la derecha del título, como un importe.
 *  - "actions": los botones, al pie de la tarjeta.
 *  - "hidden": no se muestra en la tarjeta.
 *  Sin valor, la columna va como un renglón con su encabezado.
 */
export type CardPlace = "title" | "aside" | "actions" | "hidden";

/** Definición de una columna de la tabla. */
export interface Column<Row> {
  /** Identificador de la columna. */
  key: string;
  /** Texto del encabezado. */
  header: string;
  /** Alinea el contenido a la derecha: importes y acciones. */
  align?: "right";
  /** Lugar de la columna en la tarjeta del celular. */
  card?: CardPlace;
  /** Dibuja la celda de una fila. */
  render: (row: Row) => ReactNode;
}

/** Propiedades de Table. */
export interface TableProps<Row> {
  /** Nombre de la tabla para los lectores de pantalla. */
  caption: string;
  /** Columnas, en el orden en que se muestran. */
  columns: ReadonlyArray<Column<Row>>;
  /** Filas a mostrar. */
  rows: ReadonlyArray<Row>;
  /** Devuelve un identificador único de la fila. */
  rowKey: (row: Row) => string;
  /** Texto que se muestra cuando no hay filas. */
  empty: string;
}

/**
 * Tabla de datos. En pantallas angostas se desplaza de lado dentro de su propio marco, sin
 * mover el resto de la página; el marco se puede enfocar para desplazarlo con el teclado.
 *
 * Sin filas solo muestra el texto que lo explica, sin encabezados: así el mensaje se lee
 * completo también en un celular, donde la tabla es más ancha que la pantalla.
 */
export function Table<Row>({ caption, columns, rows, rowKey, empty }: TableProps<Row>) {
  if (rows.length === 0) {
    return (
      <div
        className="table-wrap"
        role="region"
        aria-label={caption}
      >
        <p className="table__empty">{empty}</p>
      </div>
    );
  }
  return (
    <div
      className="table-wrap"
      role="region"
      aria-label={caption}
      tabIndex={0}
    >
      <table className="table">
        <thead>
          <tr>
            {columns.map((column) => (
              <th
                key={column.key}
                scope="col"
                className={column.align === "right" ? "table__cell--right" : undefined}
              >
                {column.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={rowKey(row)}>
              {columns.map((column) => (
                <td
                  key={column.key}
                  className={column.align === "right" ? "table__cell--right" : undefined}
                >
                  {column.render(row)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
