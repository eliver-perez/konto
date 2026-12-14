import type { ReactNode } from "react";

/** Definición de una columna de la tabla. */
export interface Column<Row> {
  /** Identificador de la columna. */
  key: string;
  /** Texto del encabezado. */
  header: string;
  /** Alinea el contenido a la derecha: importes y acciones. */
  align?: "right";
  /** Dibuja la celda de una fila. */
  render: (row: Row) => ReactNode;
}

/** Propiedades de Table. */
interface TableProps<Row> {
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
