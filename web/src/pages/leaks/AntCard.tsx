import { Card } from "../../components/Card";
import { merchantLabel } from "../../lib/analysisLabels";
import type { AntExpenses } from "../../lib/analysisTypes";
import { formatCount, formatMoney } from "../../lib/format";
import { AntGroupList } from "./AntGroupList";

/** Propiedades de AntCard. */
interface AntCardProps {
  ant: AntExpenses;
}

/**
 * Frase que compara el gasto hormiga con el promedio de los tres meses anteriores. Sin promedio
 * (no hubo compras chicas antes) no hay con qué comparar.
 */
function comparison(ant: AntExpenses): string {
  const average = formatMoney(ant.previous_average_cents, ant.currency, ant.currency);
  if (ant.change_percent === null) {
    return "En los tres meses anteriores no hubo compras chicas para comparar.";
  }
  if (ant.change_percent === 0) {
    return `Igual que el promedio de los tres meses anteriores (${average}).`;
  }
  const direction = ant.change_percent > 0 ? "más" : "menos";
  return `${Math.abs(ant.change_percent)} % ${direction} que el promedio de los tres meses anteriores (${average}).`;
}

/**
 * Gasto hormiga del mes (sección 12.3): cuánto sumaron las compras chicas, cómo va contra el
 * promedio de los tres meses anteriores y dónde se hicieron más (comercios y categorías). El
 * umbral lo pone el Titular en la configuración del espacio.
 */
export function AntCard({ ant }: AntCardProps) {
  const threshold = formatMoney(ant.threshold_cents, ant.currency, ant.currency);
  return (
    <Card title="Gasto hormiga">
      <div className="stack">
        <p>
          {ant.count === 0
            ? `No hubo compras de menos de ${threshold} en el mes.`
            : `${formatCount(ant.count)} ${ant.count === 1 ? "compra" : "compras"} de menos de ${threshold} sumaron ${formatMoney(ant.total_cents, ant.currency, ant.currency)}.`}
          <br />
          <span className="muted">{comparison(ant)}</span>
        </p>
        {ant.count > 0 && (
          <div className="grid-cards">
            <AntGroupList
              title="Dónde más"
              groups={ant.merchants}
              currency={ant.currency}
              label={(group) => (group.key === "" ? "Sin comercio" : merchantLabel(group.key))}
            />
            <AntGroupList
              title="En qué categorías"
              groups={ant.categories}
              currency={ant.currency}
              label={(group) => group.name}
            />
          </div>
        )}
      </div>
    </Card>
  );
}
