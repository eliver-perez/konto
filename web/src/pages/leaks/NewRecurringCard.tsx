import { Badge } from "../../components/Badge";
import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import {
  RECURRING_FREQUENCY_LABELS,
  RECURRING_STATUS_LABELS,
  seriesName,
} from "../../lib/analysisLabels";
import type { RecurringSeries } from "../../lib/analysisTypes";
import { formatDate } from "../../lib/dates";
import { formatMoney } from "../../lib/format";

/** Propiedades de NewRecurringCard. */
interface NewRecurringCardProps {
  series: ReadonlyArray<RecurringSeries>;
  /** Moneda base del espacio. */
  currency: string;
}

/**
 * Recurrentes nuevos (sección 12.4): las suscripciones y cargos que empezaron en el mes o en los
 * dos anteriores, confirmados o por confirmar. Una suscripción nueva es una fuga típica: se
 * contrata a prueba y se queda cobrando. Se confirman o ignoran en «Gastos fijos».
 */
export function NewRecurringCard({ series, currency }: NewRecurringCardProps) {
  return (
    <Card
      title="Recurrentes nuevos"
      actions={
        <ButtonLink
          to="/gastos-fijos"
          variant="secondary"
          small
        >
          Ver gastos fijos
        </ButtonLink>
      }
    >
      {series.length === 0 ? (
        <p className="muted">No empezó ningún cargo recurrente en los últimos tres meses.</p>
      ) : (
        <ul className="stack">
          {series.map((item) => (
            <li
              key={item.id}
              className="stack stack--tight"
            >
              <span className="cluster cluster--between">
                <span className="cluster cluster--tight">
                  <span>{seriesName(item)}</span>
                  <Badge tone={item.status === "suggested" ? "warning" : "neutral"}>
                    {RECURRING_STATUS_LABELS[item.status]}
                  </Badge>
                </span>
                <span className="amount">
                  {formatMoney(item.typical_amount_cents, item.currency, currency)}
                </span>
              </span>
              <span className="muted small">
                {RECURRING_FREQUENCY_LABELS[item.frequency]} · desde el{" "}
                {formatDate(item.first_date)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
