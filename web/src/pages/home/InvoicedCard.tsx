import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { StatTile } from "../../components/StatTile";
import type { InvoicedSummary } from "../../lib/ledgerTypes";

/** Propiedades de InvoicedCard. */
interface InvoicedCardProps {
  invoiced: InvoicedSummary;
  /** Moneda base, la de los importes. */
  currency: string;
  /** Hay filtros de persona, cuenta o ámbito puestos: las facturas no dependen de ellos. */
  filtered: boolean;
}

/** Texto de cuántas facturas son. */
function invoicesText(count: number): string {
  return count === 1 ? "1 factura" : `${count} facturas`;
}

/**
 * Facturas del tablero (etapa 8): lo facturado en el periodo y lo que falta por cobrar de las
 * facturas emitidas, de cualquier fecha. Un espacio sin facturas emitidas no la muestra, para no
 * llenar de ceros el tablero de una casa (D-083).
 */
export function InvoicedCard({ invoiced, currency, filtered }: InvoicedCardProps) {
  if (invoiced.issued_count === 0 && invoiced.pending_count === 0) {
    return null;
  }
  return (
    <Card
      title="Facturas emitidas"
      actions={
        <ButtonLink
          to="/cfdi"
          variant="secondary"
        >
          Ver CFDI
        </ButtonLink>
      }
    >
      <div className="stack">
        <dl className="stat-row">
          <StatTile
            label="Facturado en el periodo"
            hint={invoicesText(invoiced.issued_count)}
          >
            <Money
              cents={invoiced.issued_total_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
          <StatTile
            label="Por cobrar"
            hint={`${invoicesText(invoiced.pending_count)} con saldo, de cualquier fecha`}
          >
            <Money
              cents={invoiced.pending_balance_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
        </dl>
        {filtered && (
          <p className="muted">Las facturas no cambian con la persona, la cuenta ni el ámbito.</p>
        )}
      </div>
    </Card>
  );
}
