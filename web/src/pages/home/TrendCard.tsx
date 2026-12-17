import { Card } from "../../components/Card";
import { PersonColor } from "../../components/PersonColor";
import { formatMonth } from "../../lib/dates";
import { formatMoney } from "../../lib/format";
import type { DashboardTrend } from "../../lib/ledgerTypes";
import { LineChart } from "./LineChart";
import { TrendTable } from "./TrendTable";

/** Propiedades de TrendCard. */
interface TrendCardProps {
  trend: DashboardTrend;
  /** Moneda base, la de los importes. */
  currency: string;
}

/**
 * Evolución del gasto en los seis meses que terminan en el del periodo (sección 12.5). Arriba el
 * gasto total; debajo, una gráfica pequeña por cada categoría con más gasto, todas con el mismo
 * eje para compararlas entre sí (D-083). Cada gráfica es de un solo tono: el nombre de la
 * categoría, con su color al lado, dice de cuál se trata. La cifra junto a cada nombre es la del
 * último mes. Las mismas cifras están en la tabla plegada del final.
 */
export function TrendCard({ trend, currency }: TrendCardProps) {
  const months = trend.months;
  const lastMonth = months[months.length - 1] ?? "";
  const lastOf = (amounts: ReadonlyArray<number>) =>
    formatMoney(amounts[amounts.length - 1] ?? 0, currency, currency);
  const seriesHigh = Math.max(0, ...trend.series.flatMap((series) => series.amounts_cents));
  const totalHigh = Math.max(0, ...trend.total_cents);

  return (
    <Card title="Evolución de 6 meses">
      <div className="stack">
        <p className="muted">
          De {formatMonth(months[0] ?? "")} a {formatMonth(lastMonth)}. La cifra junto a cada nombre
          es la de {formatMonth(lastMonth)}.
        </p>
        <figure className="trend-panel">
          <figcaption className="trend-panel__head">
            <span>Todo el gasto</span>
            <span className="amount">{lastOf(trend.total_cents)}</span>
          </figcaption>
          <LineChart
            label="Todo el gasto de cada mes"
            months={months}
            values={trend.total_cents}
            high={totalHigh}
            currency={currency}
            height={140}
          />
        </figure>
        {trend.series.length > 0 && (
          <div className="trend-grid">
            {trend.series.map((series) => (
              <figure
                key={series.category_id}
                className="trend-panel"
              >
                <figcaption className="trend-panel__head">
                  <span className="person-name">
                    <PersonColor color={series.color} />
                    <span>{series.name}</span>
                  </span>
                  <span className="amount">{lastOf(series.amounts_cents)}</span>
                </figcaption>
                <LineChart
                  label={`Gasto de cada mes en ${series.name}`}
                  months={months}
                  values={series.amounts_cents}
                  high={seriesHigh}
                  currency={currency}
                  height={90}
                />
              </figure>
            ))}
          </div>
        )}
        <TrendTable
          trend={trend}
          currency={currency}
        />
      </div>
    </Card>
  );
}
