import type { ReactNode } from "react";

import { useNarrowScreen } from "../hooks/useNarrowScreen";
import { CardList } from "./CardList";
import { Table, type TableProps } from "./Table";

/** Propiedades de DataList: las de la tabla más las de las tarjetas del celular. */
interface DataListProps<Row> extends TableProps<Row> {
  /** Dibuja la tarjeta del celular a la medida, en lugar de armarla con las columnas. */
  renderCard?: (row: Row) => ReactNode;
  /** Dirección que abre la tarjeta del celular al tocarla. */
  cardLink?: (row: Row) => string;
  /** Estado que lleva el enlace de la tarjeta (por ejemplo, los filtros de la lista). */
  cardState?: unknown;
}

/**
 * Lista de datos de todas las pantallas (paso 17 del prompt de la etapa 3): en escritorio es
 * una tabla; en pantallas de menos de 640 px, una lista de tarjetas sin desplazamiento
 * lateral. Las columnas dicen con `card` dónde va cada dato en la tarjeta, y una pantalla
 * puede dibujar su propia tarjeta con `renderCard`.
 */
export function DataList<Row>({ renderCard, cardLink, cardState, ...table }: DataListProps<Row>) {
  const narrow = useNarrowScreen();
  if (narrow) {
    return (
      <CardList
        {...table}
        renderCard={renderCard}
        cardLink={cardLink}
        cardState={cardState}
      />
    );
  }
  return <Table {...table} />;
}
