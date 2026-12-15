import { Fragment, type ReactNode } from "react";
import { Link } from "react-router";

import type { Column } from "./Table";

/** Propiedades de CardList. */
export interface CardListProps<Row> {
  /** Nombre de la lista para los lectores de pantalla. */
  caption: string;
  /** Columnas de la tabla de escritorio; su lugar en la tarjeta lo dice `card`. */
  columns: ReadonlyArray<Column<Row>>;
  /** Filas a mostrar, una tarjeta por fila. */
  rows: ReadonlyArray<Row>;
  /** Devuelve un identificador único de la fila. */
  rowKey: (row: Row) => string;
  /** Texto que se muestra cuando no hay filas. */
  empty: string;
  /** Dibuja la tarjeta a la medida, en lugar de armarla con las columnas. */
  renderCard?: (row: Row) => ReactNode;
  /**
   * Dirección que abre la tarjeta al tocarla (por ejemplo, el detalle de un movimiento). Una
   * tarjeta con enlace no debe llevar botones: no se pueden anidar en un enlace.
   */
  cardLink?: (row: Row) => string;
  /** Estado que lleva el enlace de la tarjeta, como el de un enlace de la tabla. */
  cardState?: unknown;
}

/**
 * Arma la tarjeta de una fila con sus columnas: el título y lo que va a su lado arriba, los
 * demás datos como renglones con su encabezado, y los botones al pie.
 */
function ColumnsCard<Row>({ columns, row }: { columns: ReadonlyArray<Column<Row>>; row: Row }) {
  const title =
    columns.find((column) => column.card === "title") ??
    columns.find((column) => column.card === undefined);
  const asides = columns.filter((column) => column.card === "aside");
  const fields = columns.filter((column) => column.card === undefined && column !== title);
  const actions = columns.filter((column) => column.card === "actions");
  return (
    <>
      <div className="card-list__head">
        {title !== undefined && <div className="card-list__title">{title.render(row)}</div>}
        {asides.map((column) => (
          <div
            key={column.key}
            className="card-list__aside"
          >
            {column.render(row)}
          </div>
        ))}
      </div>
      {fields.length > 0 && (
        <dl className="card-list__fields">
          {fields.map((column) => (
            <div
              key={column.key}
              className="card-list__field"
            >
              <dt>{column.header}</dt>
              <dd>{column.render(row)}</dd>
            </div>
          ))}
        </dl>
      )}
      {actions.length > 0 && (
        <div className="card-list__actions">
          {actions.map((column) => (
            <Fragment key={column.key}>{column.render(row)}</Fragment>
          ))}
        </div>
      )}
    </>
  );
}

/**
 * Lista de tarjetas: la forma que toma DataList en pantallas angostas, sin desplazamiento
 * lateral. Cada fila es una tarjeta; si la fila se abre, toda la tarjeta es el enlace.
 */
export function CardList<Row>({
  caption,
  columns,
  rows,
  rowKey,
  empty,
  renderCard,
  cardLink,
  cardState,
}: CardListProps<Row>) {
  if (rows.length === 0) {
    return (
      <div
        className="card-list-wrap"
        role="region"
        aria-label={caption}
      >
        <p className="table__empty">{empty}</p>
      </div>
    );
  }
  return (
    <ul
      className="card-list-wrap card-list"
      aria-label={caption}
    >
      {rows.map((row) => {
        const content =
          renderCard !== undefined ? (
            renderCard(row)
          ) : (
            <ColumnsCard
              columns={columns}
              row={row}
            />
          );
        return (
          <li
            key={rowKey(row)}
            className="card-list__item"
          >
            {cardLink !== undefined ? (
              <Link
                to={cardLink(row)}
                state={cardState}
                className="card-list__body card-list__link"
              >
                {content}
              </Link>
            ) : (
              <div className="card-list__body">{content}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
