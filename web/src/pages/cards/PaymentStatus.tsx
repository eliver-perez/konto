import { Money } from "../../components/Money";
import { formatDate } from "../../lib/dates";
import type { CardPeriod } from "../../lib/ledgerTypes";
import { dueText } from "./cardText";
import { PeriodStatusBadge } from "./PeriodStatusBadge";

/** Propiedades de PaymentStatus. */
interface PaymentStatusProps {
  /** Último periodo cortado de la tarjeta; null si todavía no corta ninguno. */
  period: CardPeriod | null;
  currency: string;
  baseCurrency: string;
}

/**
 * Estado del pago de una tarjeta en la lista: la marca del último periodo cortado, lo que falta
 * para no generar intereses y cuándo vence. Si ya está pagado, solo la marca y el límite.
 */
export function PaymentStatus({ period, currency, baseCurrency }: PaymentStatusProps) {
  if (period === null) {
    return <span className="table__secondary">Sin cortes todavía</span>;
  }
  const owes = period.status !== "paid" && period.remaining_cents > 0;
  return (
    <span className="stack stack--tight">
      <span className="cluster cluster--tight">
        <PeriodStatusBadge status={period.status} />
        {owes && (
          <Money
            cents={period.remaining_cents}
            currency={currency}
            baseCurrency={baseCurrency}
          />
        )}
      </span>
      <span className="table__secondary">
        Límite {formatDate(period.due_date)}
        {period.status === "pending" ? ` · ${dueText(period)}` : ""}
      </span>
    </span>
  );
}
