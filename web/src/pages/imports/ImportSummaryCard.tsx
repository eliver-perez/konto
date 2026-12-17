import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { formatDate } from "../../lib/dates";
import { NO_VALUE, formatMoney } from "../../lib/format";
import type { ImportSummary } from "../../lib/importTypes";

/** Propiedades de ImportSummaryCard. */
interface ImportSummaryCardProps {
  summary: ImportSummary;
  /** La cuenta es tarjeta: se muestran mínimo y pago sin intereses. */
  card: boolean;
  /** Abre la corrección del resumen; sin ella, solo se muestra. */
  onEdit?: () => void;
}

/** Importe del resumen, o la raya si el perfil no lo encontró. */
function amount(cents: number | undefined): string {
  return cents === undefined ? NO_VALUE : formatMoney(cents);
}

/**
 * Datos del resumen que encontró el perfil (sección 10.7): periodo, corte, fecha límite, saldos y
 * pagos. Son los que pasarán al periodo de la tarjeta al confirmar; se corrigen con «Corregir».
 */
export function ImportSummaryCard({ summary, card, onEdit }: ImportSummaryCardProps) {
  return (
    <Card
      title="Resumen del estado de cuenta"
      actions={
        onEdit !== undefined && (
          <Button
            variant="secondary"
            small
            onClick={onEdit}
          >
            Corregir
          </Button>
        )
      }
    >
      <dl className="details">
        <dt>Periodo</dt>
        <dd>
          {formatDate(summary.period_start)} al {formatDate(summary.statement_date)}
        </dd>
        {card && (
          <>
            <dt>Fecha límite de pago</dt>
            <dd>{formatDate(summary.due_date)}</dd>
          </>
        )}
        <dt>Saldo anterior</dt>
        <dd>{amount(summary.opening_balance_cents)}</dd>
        <dt>{card ? "Saldo al corte" : "Saldo final"}</dt>
        <dd>{amount(summary.statement_balance_cents)}</dd>
        {card && (
          <>
            <dt>Pago para no generar intereses</dt>
            <dd>{amount(summary.no_interest_payment_cents)}</dd>
            <dt>Pago mínimo</dt>
            <dd>{amount(summary.minimum_payment_cents)}</dd>
          </>
        )}
        <dt>{card ? "Total de cargos" : "Total de retiros"}</dt>
        <dd>{amount(summary.total_charges_cents)}</dd>
        <dt>{card ? "Total de abonos" : "Total de depósitos"}</dt>
        <dd>{amount(summary.total_credits_cents)}</dd>
      </dl>
    </Card>
  );
}
