import { Link } from "react-router";

import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import type { CfdiDetail, CfdiPaymentLine } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";

/** Propiedades de CfdiPaymentsCard. */
interface CfdiPaymentsCardProps {
  document: CfdiDetail;
}

/** Saldo que deja un pago, si el complemento lo dice. */
function balanceText(line: CfdiPaymentLine) {
  if (line.balance_cents === null) {
    return null;
  }
  return (
    <>
      {" "}
      · saldo{" "}
      <Money
        cents={line.balance_cents}
        currency={line.currency}
      />
    </>
  );
}

/**
 * Pagos de un CFDI (paso 8 del prompt). En un complemento de pago, cada factura que salda, con
 * enlace si está en el espacio; en una factura, cada complemento que la paga. Así se sigue una PPD
 * hasta que queda saldada. Un complemento ignorado se sigue viendo, marcado: no cuenta.
 */
export function CfdiPaymentsCard({ document }: CfdiPaymentsCardProps) {
  const isPayment = document.kind === "P";
  if (document.payments.length === 0) {
    return isPayment || document.payment_method === "PPD" ? (
      <Card title={isPayment ? "Facturas que paga" : "Pagos"}>
        <p className="muted">
          {isPayment
            ? "El complemento no trae facturas relacionadas."
            : "Todavía no llega ningún complemento de pago de esta factura."}
        </p>
      </Card>
    ) : null;
  }
  return (
    <Card title={isPayment ? "Facturas que paga" : "Pagos"}>
      <ul className="upload-results">
        {document.payments.map((line) => (
          <li
            key={`${line.payment_document_id}-${line.related_uuid}-${line.installment ?? 0}`}
            className="upload-results__item"
          >
            <div className="cluster cluster--between">
              {isPayment ? (
                line.related_document_id !== null ? (
                  <Link to={`/cfdi/${line.related_document_id}`}>
                    Factura {line.related_label || line.related_uuid}
                  </Link>
                ) : (
                  <span>
                    Factura <span className="code">{line.related_uuid}</span> (no está en el
                    espacio)
                  </span>
                )
              ) : (
                <Link to={`/cfdi/${line.payment_document_id}`}>
                  Pago del {formatDate(line.payment_date)}
                </Link>
              )}
              <Money
                cents={line.paid_cents}
                currency={line.currency}
              />
            </div>
            <p className="muted">
              {!isPayment &&
                line.payment_status === "ignored" &&
                "Complemento ignorado: no cuenta para saldarla. "}
              {line.installment !== null && `Parcialidad ${line.installment}`}
              {balanceText(line)}
            </p>
          </li>
        ))}
      </ul>
    </Card>
  );
}
