import { Money } from "../../components/Money";
import { StatTile } from "../../components/StatTile";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import type { CardSummary } from "../../lib/ledgerTypes";
import { statementText } from "./cardText";

/** Propiedades de CardOverview. */
interface CardOverviewProps {
  card: CardSummary;
  baseCurrency: string;
}

/**
 * Indicadores de una tarjeta (sección 9.2): la deuda a hoy, el crédito disponible, los cargos
 * acumulados del periodo en curso con su fecha de corte y lo que suman al mes sus MSI.
 */
export function CardOverview({ card, baseCurrency }: CardOverviewProps) {
  const current = card.current_period;

  /** Dibuja un importe en la moneda de la tarjeta. */
  const money = (cents: number) => (
    <Money
      cents={cents}
      currency={card.currency}
      baseCurrency={baseCurrency}
    />
  );

  return (
    <dl className="stat-row">
      <StatTile label="Deuda a hoy">{money(card.balance_cents)}</StatTile>
      <StatTile
        label="Crédito disponible"
        hint={
          card.credit_limit_cents === null ? (
            "Sin límite capturado"
          ) : (
            <>Límite {money(card.credit_limit_cents)}</>
          )
        }
      >
        {card.available_credit_cents === null ? NO_VALUE : money(card.available_credit_cents)}
      </StatTile>
      <StatTile
        label="Cargos del periodo en curso"
        hint={
          current === null
            ? undefined
            : `Corte ${formatDate(current.statement_date)} · ${statementText(current)}`
        }
      >
        {current === null ? NO_VALUE : money(current.charges_cents)}
      </StatTile>
      <StatTile
        label="MSI de este corte"
        hint="Mensualidades que se cargan en el corte en curso"
      >
        {money(card.installments_monthly_cents)}
      </StatTile>
    </dl>
  );
}
