import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import type { CardPeriod, CardSummary } from "../../lib/ledgerTypes";
import { dueText } from "./cardText";
import { PeriodStatusBadge } from "./PeriodStatusBadge";

/** Propiedades de PaymentPeriodCard. */
interface PaymentPeriodCardProps {
  card: CardSummary;
  baseCurrency: string;
  /** Quien ve la tarjeta puede capturar pagos y datos del estado de cuenta. */
  canCapture: boolean;
  onPay: () => void;
  onEditPeriod: (period: CardPeriod) => void;
}

/**
 * Pago del último periodo cortado (sección 9.2): su estado, la fecha límite, los datos del
 * estado de cuenta, lo pagado y lo que falta para no generar intereses. Si no se capturó el
 * estado de cuenta, la meta es la estimación de Konto y se pide capturarlo.
 */
export function PaymentPeriodCard({
  card,
  baseCurrency,
  canCapture,
  onPay,
  onEditPeriod,
}: PaymentPeriodCardProps) {
  const period = card.payment_period;
  const active = card.archived_at === null;

  /** Dibuja un importe en la moneda de la tarjeta, o un guion si no se capturó. */
  const money = (cents: number | null) =>
    cents === null ? (
      NO_VALUE
    ) : (
      <Money
        cents={cents}
        currency={card.currency}
        baseCurrency={baseCurrency}
      />
    );

  if (period === null) {
    return (
      <Card title="Pago">
        <p className="muted">Esta tarjeta todavía no tiene cortes.</p>
      </Card>
    );
  }
  return (
    <Card
      title={`Pago del corte del ${formatDate(period.statement_date)}`}
      actions={
        canCapture && active ? (
          <span className="cluster cluster--tight">
            <Button
              variant="secondary"
              small
              onClick={() => onEditPeriod(period)}
            >
              Datos del estado de cuenta
            </Button>
            <Button
              small
              onClick={onPay}
            >
              Registrar pago
            </Button>
          </span>
        ) : undefined
      }
    >
      <p className="cluster cluster--tight">
        <PeriodStatusBadge status={period.status} />
        <span>
          Límite de pago: {formatDate(period.due_date)}
          {period.status === "pending" ? ` · ${dueText(period)}` : ""}
        </span>
      </p>
      <dl className="facts">
        <div>
          <dt>{period.target_estimated ? "Pago estimado" : "Pago para no generar intereses"}</dt>
          <dd>{money(period.target_cents)}</dd>
        </div>
        <div>
          <dt>Pagado</dt>
          <dd>{money(period.paid_cents)}</dd>
        </div>
        <div>
          <dt>Falta</dt>
          <dd>{money(period.remaining_cents)}</dd>
        </div>
        <div>
          <dt>Pago mínimo</dt>
          <dd>{money(period.minimum_payment_cents)}</dd>
        </div>
        <div>
          <dt>
            {period.statement_balance_cents === null
              ? "Saldo al corte según Konto"
              : "Saldo al corte"}
          </dt>
          <dd>{money(period.statement_balance_cents ?? period.debt_at_statement_cents)}</dd>
        </div>
        <div>
          <dt>Cargos del periodo</dt>
          <dd>{money(period.charges_cents)}</dd>
        </div>
        {period.installments_cents > 0 && (
          <div>
            <dt>Mensualidades de MSI del corte</dt>
            <dd>{money(period.installments_cents)}</dd>
          </div>
        )}
      </dl>
      {period.paid_before_statement_cents > 0 && (
        <p className="muted">
          Además se abonaron {money(period.paid_before_statement_cents)} antes del corte; ya bajaron
          el saldo al corte.
        </p>
      )}
      {period.target_estimated && period.status !== "paid" && (
        <Notice title="Falta el estado de cuenta">
          Konto estimó el pago con los movimientos capturados. Escribe el pago para no generar
          intereses de tu estado de cuenta para que el estado del periodo sea exacto.
        </Notice>
      )}
    </Card>
  );
}
