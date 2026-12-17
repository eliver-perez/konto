import { Link } from "react-router";

import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import type { CfdiDetail, CfdiPaymentLine } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";
import { formatRate } from "../../lib/format";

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

/** Por qué un pago no cuenta para el saldo de su factura, o vacío si cuenta. */
function notCountingText(line: CfdiPaymentLine): string {
  if (line.payment_status === "ignored") {
    return "Complemento ignorado: no cuenta para saldarla. ";
  }
  if (line.payment_error !== null) {
    return "Los importes del complemento no cuadran: no cuenta. ";
  }
  return "";
}

/** La equivalencia de un documento pagado en otra moneda («1 USD = 17.7331 MXN»). */
function equivalenceText(line: CfdiPaymentLine): string {
  if (line.equivalence === null || line.currency === line.payment_currency) {
    return "";
  }
  return ` · 1 ${line.payment_currency} = ${formatRate(line.equivalence)} ${line.currency}`;
}

/**
 * Pagos de un CFDI según los complementos (pasos 4 y 5 del prompt de la etapa 8). En un
 * complemento, cada factura que salda, con enlace si está en el espacio y su equivalencia si se
 * pagó en otra moneda; en una factura, cada complemento que la paga con su parcialidad y el saldo
 * que deja. Si el saldo anterior que dice el complemento no es el que Konto esperaba, lo marca.
 * Un complemento ignorado o con error se sigue viendo, marcado: no cuenta.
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
  const numbered =
    isPayment && new Set(document.payments.map((line) => line.payment_number)).size > 1;
  return (
    <Card title={isPayment ? "Facturas que paga" : "Pagos"}>
      <ul className="upload-results">
        {document.payments.map((line) => (
          <li
            key={line.id}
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
              {notCountingText(line)}
              {numbered && `Pago ${line.payment_number} · `}
              {line.installment !== null && `Parcialidad ${line.installment}`}
              {balanceText(line)}
              {equivalenceText(line)}
            </p>
            {line.expected_previous_cents !== null &&
              line.previous_balance_cents !== null &&
              line.expected_previous_cents !== line.previous_balance_cents && (
                <p className="field__error">
                  El complemento dice que antes debía{" "}
                  <Money
                    cents={line.previous_balance_cents}
                    currency={line.currency}
                  />{" "}
                  y Konto esperaba{" "}
                  <Money
                    cents={line.expected_previous_cents}
                    currency={line.currency}
                  />
                  .
                </p>
              )}
          </li>
        ))}
      </ul>
    </Card>
  );
}
