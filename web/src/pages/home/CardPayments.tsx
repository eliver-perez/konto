import { useCallback } from "react";
import { Link } from "react-router";

import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { useLoad } from "../../hooks/useLoad";
import { formatDate } from "../../lib/dates";
import { listCards } from "../../lib/ledgerEndpoints";
import type { CardSummary } from "../../lib/ledgerTypes";
import type { Space } from "../../lib/types";
import { dueText } from "../cards/cardText";
import { PaymentAmount } from "../cards/PaymentAmount";
import { PeriodStatusBadge } from "../cards/PeriodStatusBadge";

/** Propiedades de CardPayments. */
interface CardPaymentsProps {
  space: Space;
}

/** Dice si una tarjeta tiene un pago por hacer en su último corte. */
function owes(card: CardSummary): boolean {
  const period = card.payment_period;
  return (
    card.archived_at === null &&
    period !== null &&
    period.status !== "paid" &&
    period.remaining_cents > 0
  );
}

/**
 * Pagos de tarjeta del tablero (sección 9.2): las tarjetas en uso cuyo último corte falta por
 * pagar, ordenadas por fecha límite, con lo que falta para no generar intereses. Si ese monto lo
 * estimó Konto, va marcado como «Estimado» (D-062). Sin tarjetas por pagar no se muestra.
 */
export function CardPayments({ space }: CardPaymentsProps) {
  const load = useCallback(() => listCards(space.id), [space.id]);
  const cards = useLoad(load);

  if (cards.data === null) {
    return cards.error !== null ? (
      <Card title="Pagos de tarjeta">
        <ErrorState
          message={cards.error.message}
          onRetry={cards.reload}
        />
      </Card>
    ) : (
      <Loading />
    );
  }
  const pending = cards.data.items
    .filter(owes)
    .sort((a, b) =>
      (a.payment_period?.due_date ?? "").localeCompare(b.payment_period?.due_date ?? ""),
    );
  if (pending.length === 0) {
    return null;
  }
  return (
    <Card title="Pagos de tarjeta">
      <ul className="stack">
        {pending.map((card) => (
          <CardPaymentItem
            key={card.id}
            card={card}
            baseCurrency={space.base_currency}
          />
        ))}
      </ul>
    </Card>
  );
}

/** Propiedades de CardPaymentItem. */
interface CardPaymentItemProps {
  card: CardSummary;
  baseCurrency: string;
}

/** Un pago pendiente: la tarjeta, su estado, la fecha límite y lo que falta. */
function CardPaymentItem({ card, baseCurrency }: CardPaymentItemProps) {
  const period = card.payment_period;
  if (period === null) {
    return null;
  }
  return (
    <li className="cluster cluster--between">
      <span className="stack stack--tight">
        <Link to={`/tarjetas/${card.id}`}>{card.name}</Link>
        <span className="cluster cluster--tight">
          <PeriodStatusBadge status={period.status} />
          <span className="table__secondary">
            Límite {formatDate(period.due_date)}
            {period.status === "pending" ? ` · ${dueText(period)}` : ""}
          </span>
        </span>
      </span>
      <PaymentAmount
        cents={period.remaining_cents}
        source={period.no_interest_payment_source}
        currency={card.currency}
        baseCurrency={baseCurrency}
      />
    </li>
  );
}
