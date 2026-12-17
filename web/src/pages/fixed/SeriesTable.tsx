import type { ReactNode } from "react";

import { Badge } from "../../components/Badge";
import { DataList } from "../../components/DataList";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import { RECURRING_FREQUENCY_LABELS, seriesName } from "../../lib/analysisLabels";
import type { RecurringSeries } from "../../lib/analysisTypes";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";

/** Propiedades de SeriesTable. */
interface SeriesTableProps {
  /** Nombre de la tabla para los lectores de pantalla. */
  caption: string;
  series: ReadonlyArray<RecurringSeries>;
  /** Moneda base del espacio. */
  baseCurrency: string;
  /** Texto cuando no hay series. */
  empty: string;
  /** Botones de cada serie; sin ellos no hay columna de acciones. */
  actions?: (series: RecurringSeries) => ReactNode;
}

/** Avisos de una serie: atrasada, más cara o que dejó de cobrar. Siempre con texto. */
function SeriesBadges({ series }: { series: RecurringSeries }) {
  return (
    <span className="cluster cluster--tight">
      {series.overdue && <Badge tone="warning">No llegó el cargo</Badge>}
      {series.price_up && <Badge tone="negative">Subió de precio</Badge>}
      {series.lapsed && !series.overdue && <Badge>Sin cargos recientes</Badge>}
    </span>
  );
}

/**
 * Lista de series recurrentes (sección 12.2): nombre, cuenta y categoría, frecuencia, importe
 * típico, lo que comprometen al mes y el siguiente cargo esperado, con sus avisos. Las acciones
 * las pone la pantalla según el grupo (confirmar, cambiar, terminar, volver a abrir).
 */
export function SeriesTable({ caption, series, baseCurrency, empty, actions }: SeriesTableProps) {
  const columns: Column<RecurringSeries>[] = [
    {
      key: "name",
      header: "Gasto",
      card: "title",
      render: (item) => (
        <span className="stack stack--tight">
          <span className="table__primary">{seriesName(item)}</span>
          <span className="table__secondary">
            {[
              item.account_name,
              item.category_name,
              item.source === "manual" ? "Dado de alta a mano" : "",
            ]
              .filter((part) => part !== "")
              .join(" · ")}
          </span>
          <SeriesBadges series={item} />
        </span>
      ),
    },
    {
      key: "frequency",
      header: "Frecuencia",
      render: (item) => RECURRING_FREQUENCY_LABELS[item.frequency],
    },
    {
      key: "amount",
      header: "Importe",
      align: "right",
      card: "aside",
      render: (item) => (
        <Money
          cents={item.typical_amount_cents}
          currency={item.currency}
          baseCurrency={baseCurrency}
        />
      ),
    },
    {
      key: "monthly",
      header: "Al mes",
      align: "right",
      render: (item) => (
        <Money
          cents={item.monthly_cents}
          currency={item.currency}
          baseCurrency={baseCurrency}
        />
      ),
    },
    {
      key: "next",
      header: "Siguiente cargo",
      render: (item) =>
        item.next_expected_date === null ? NO_VALUE : formatDate(item.next_expected_date),
    },
  ];
  if (actions !== undefined) {
    columns.push({
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (item) => (
        <span className="cluster cluster--tight cluster--end">{actions(item)}</span>
      ),
    });
  }
  return (
    <DataList
      caption={caption}
      columns={columns}
      rows={series}
      rowKey={(item) => item.id}
      empty={empty}
    />
  );
}
