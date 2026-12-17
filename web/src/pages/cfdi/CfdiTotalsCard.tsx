import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { StatTile } from "../../components/StatTile";
import type { CfdiMonthTotals, CfdiTotals } from "../../lib/cfdiTypes";
import { formatMonth } from "../../lib/dates";
import { formatCount } from "../../lib/format";

/** Propiedades de CfdiTotalsCard. */
interface CfdiTotalsCardProps {
  totals: CfdiMonthTotals;
}

/** Aclaración de un sentido: cuántos CFDI, cuántos pendientes y el IVA y las retenciones. */
function totalsHint(totals: CfdiTotals) {
  const count = `${formatCount(totals.count)} CFDI`;
  const pending = totals.pending > 0 ? ` · ${formatCount(totals.pending)} sin ligar` : "";
  return (
    <>
      {count}
      {pending}
      <br />
      Impuestos{" "}
      <Money
        cents={totals.taxes_cents}
        currency="MXN"
      />
      {totals.withheld_cents !== 0 && (
        <>
          {" "}
          · retenidos{" "}
          <Money
            cents={totals.withheld_cents}
            currency="MXN"
          />
        </>
      )}
    </>
  );
}

/**
 * Totales del mes (paso 9 del prompt): lo facturado (emitido) y lo recibido, en pesos con el tipo
 * de cambio de cada CFDI. Las notas de crédito restan, los complementos de pago no suman y los
 * ignorados no cuentan; los CFDI sin sentido se avisan aparte porque no entran en ninguno.
 */
export function CfdiTotalsCard({ totals }: CfdiTotalsCardProps) {
  return (
    <Card title={`Totales de ${formatMonth(totals.month)}`}>
      <div className="stack">
        <dl className="stat-row">
          <StatTile
            label="Emitidos"
            hint={totalsHint(totals.issued)}
          >
            <Money
              cents={totals.issued.total_cents}
              currency="MXN"
            />
          </StatTile>
          <StatTile
            label="Recibidos"
            hint={totalsHint(totals.received)}
          >
            <Money
              cents={totals.received.total_cents}
              currency="MXN"
            />
          </StatTile>
        </dl>
        {totals.unknown > 0 && (
          <p className="muted">
            {totals.unknown === 1
              ? "Un CFDI del mes no tiene sentido y no cuenta en los totales: di si lo emitiste o lo recibiste."
              : `${formatCount(totals.unknown)} CFDI del mes no tienen sentido y no cuentan en los totales: di si los emitiste o los recibiste.`}
          </p>
        )}
      </div>
    </Card>
  );
}
