import { formatMonth } from "../../lib/dates";
import { formatMoney } from "../../lib/format";
import type { DashboardTrend } from "../../lib/ledgerTypes";

/** Propiedades de TrendTable. */
interface TrendTableProps {
  trend: DashboardTrend;
  /** Moneda base, la de los importes. */
  currency: string;
}

/**
 * Los datos de la evolución de 6 meses en una tabla plegada: un renglón para el gasto total y
 * uno por categoría, una columna por mes. Es la forma de leer cada cifra sin las gráficas, con
 * teclado o con lector de pantalla (D-083).
 */
export function TrendTable({ trend, currency }: TrendTableProps) {
  const rows = [
    { key: "total", name: "Todo el gasto", amounts: trend.total_cents },
    ...trend.series.map((series) => ({
      key: series.category_id,
      name: series.name,
      amounts: series.amounts_cents,
    })),
  ];
  return (
    <details className="chart-table">
      <summary>Ver las cifras en una tabla</summary>
      <div className="table-wrap">
        <table className="table">
          <caption className="visually-hidden">Gasto de cada mes</caption>
          <thead>
            <tr>
              <th scope="col">Gasto</th>
              {trend.months.map((month) => (
                <th
                  key={month}
                  scope="col"
                  className="table__cell--right"
                >
                  {formatMonth(month)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.key}>
                <th scope="row">{row.name}</th>
                {row.amounts.map((cents, index) => (
                  <td
                    key={trend.months[index] ?? index}
                    className="table__cell--right amount"
                  >
                    {formatMoney(cents, currency, currency)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}
