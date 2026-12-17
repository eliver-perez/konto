import { Button } from "../../components/Button";
import { Money } from "../../components/Money";
import { CFDI_TRANSACTION_LABELS } from "../../lib/cfdiLabels";
import type { CfdiPaymentGroup, CfdiTransaction, CfdiTransactionType } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";
import { formatRate } from "../../lib/format";
import { CfdiTransactionLine } from "./CfdiTransactionLine";

/** Acciones sobre un pago de un complemento. */
export interface CfdiPaymentActions {
  link: (payment: CfdiPaymentGroup, transaction: CfdiTransaction) => void;
  create: (payment: CfdiPaymentGroup) => void;
  searchOther: (payment: CfdiPaymentGroup) => void;
  unlink: (payment: CfdiPaymentGroup) => void;
}

/** Propiedades de CfdiPaymentGroupItem. */
interface CfdiPaymentGroupItemProps {
  payment: CfdiPaymentGroup;
  /** Si el complemento trae más de un pago: entonces cada uno lleva su número. */
  numbered: boolean;
  /** Tipo de movimiento que le toca al complemento. */
  type: CfdiTransactionType;
  baseCurrency: string;
  canCapture: boolean;
  busy: boolean;
  actions: CfdiPaymentActions;
}

/**
 * Un pago (nodo Pago) de un complemento (paso 4 del prompt de la etapa 8): su fecha, monto y moneda
 * y el movimiento con que se ligó, que se suelta aquí. Sin movimiento, los que tienen ese monto
 * libre a 10 días o menos para ligar todas sus facturas en un paso, crear el movimiento o buscar
 * otro. Un pago que no se puede ligar dice por qué.
 */
export function CfdiPaymentGroupItem({
  payment,
  numbered,
  type,
  baseCurrency,
  canCapture,
  busy,
  actions,
}: CfdiPaymentGroupItemProps) {
  return (
    <li className="upload-results__item stack stack--tight">
      <div className="cluster cluster--between">
        <strong>
          {numbered ? `Pago ${payment.number} del ` : "Pago del "}
          {formatDate(payment.date)}
        </strong>
        <span>
          <Money
            cents={payment.amount_cents}
            currency={payment.currency}
          />
          {payment.currency !== "MXN" && payment.exchange_rate !== null && (
            <span className="muted">
              {" "}
              · 1 {payment.currency} = {formatRate(payment.exchange_rate)} MXN
            </span>
          )}
        </span>
      </div>
      {payment.transaction !== null ? (
        <>
          <CfdiTransactionLine
            transaction={payment.transaction}
            baseCurrency={baseCurrency}
          />
          {canCapture && (
            <div className="cluster">
              <Button
                small
                variant="secondary"
                disabled={busy}
                onClick={() => actions.unlink(payment)}
              >
                Soltar
              </Button>
            </div>
          )}
        </>
      ) : !payment.linkable ? (
        <p className="muted">
          Este pago no se puede ligar: el complemento está ignorado, sus importes no cuadran o se
          leyó antes de la versión 0.8.0 sin su equivalencia. Liga sus facturas a mano.
        </p>
      ) : (
        <>
          {payment.candidates.length === 0 ? (
            <p className="muted">
              No hay movimientos con este monto libre a 10 días o menos de la fecha del pago.
            </p>
          ) : (
            <ul className="upload-results">
              {payment.candidates.map((candidate) => (
                <li
                  key={candidate.id}
                  className="upload-results__item stack stack--tight"
                >
                  <CfdiTransactionLine
                    transaction={candidate}
                    baseCurrency={baseCurrency}
                    showFree
                  />
                  {canCapture && (
                    <div className="cluster">
                      <Button
                        small
                        busy={busy}
                        onClick={() => actions.link(payment, candidate)}
                      >
                        Ligar
                      </Button>
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
          {canCapture && (
            <div className="cluster">
              <Button
                small
                variant="secondary"
                disabled={busy}
                onClick={() => actions.create(payment)}
              >
                Crear {CFDI_TRANSACTION_LABELS[type]}
              </Button>
              <Button
                small
                variant="secondary"
                disabled={busy}
                onClick={() => actions.searchOther(payment)}
              >
                Buscar otro movimiento
              </Button>
            </div>
          )}
        </>
      )}
    </li>
  );
}
