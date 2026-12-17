import { Link } from "react-router";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { CFDI_TRANSACTION_LABELS } from "../../lib/cfdiLabels";
import type { CfdiDetail, CfdiTransaction } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";

/** Acciones que la tarjeta pide a la pantalla. */
export interface CfdiLinkActions {
  link: (transaction: CfdiTransaction) => void;
  create: () => void;
  searchOther: () => void;
  unlink: () => void;
  ignore: () => void;
  restore: () => void;
}

/** Propiedades de CfdiLinkCard. */
interface CfdiLinkCardProps {
  document: CfdiDetail;
  baseCurrency: string;
  canCapture: boolean;
  busy: boolean;
  actions: CfdiLinkActions;
}

/** Un movimiento en la tarjeta: fecha, descripción, cuenta e importe. */
function TransactionLine({
  transaction,
  baseCurrency,
}: {
  transaction: CfdiTransaction;
  baseCurrency: string;
}) {
  return (
    <div className="cluster cluster--between">
      <span className="stack stack--tight">
        <Link to={`/movimientos/${transaction.id}`}>
          {transaction.description === "" ? "Movimiento" : transaction.description}
        </Link>
        <span className="muted">
          {formatDate(transaction.date)} · {transaction.account_name}
          {transaction.days_apart > 0 &&
            ` · ${transaction.days_apart} ${transaction.days_apart === 1 ? "día" : "días"} de diferencia`}
        </span>
      </span>
      <Money
        cents={
          transaction.direction === "out" ? -transaction.amount_cents : transaction.amount_cents
        }
        currency={transaction.account_currency}
        baseCurrency={baseCurrency}
        colored
      />
    </div>
  );
}

/**
 * La liga de un CFDI con su movimiento (paso 8 del prompt). Ligado: el movimiento, con enlace, y
 * «Soltar». Una PPD saldada por sus complementos queda ligada sin movimiento. Pendiente: los
 * movimientos con el mismo importe a 10 días o menos para ligar, crear el movimiento, buscar otro o
 * ignorar el CFDI. Ignorado: volver a pendiente.
 */
export function CfdiLinkCard({
  document,
  baseCurrency,
  canCapture,
  busy,
  actions,
}: CfdiLinkCardProps) {
  if (document.status === "ignored") {
    return (
      <Card title="Movimiento">
        <div className="stack">
          <p>Este CFDI está ignorado: no se liga ni cuenta en los totales.</p>
          {canCapture && (
            <div className="cluster">
              <Button
                variant="secondary"
                busy={busy}
                onClick={actions.restore}
              >
                Volver a pendiente
              </Button>
            </div>
          )}
        </div>
      </Card>
    );
  }

  if (document.transaction !== null) {
    return (
      <Card title="Movimiento ligado">
        <div className="stack">
          <TransactionLine
            transaction={document.transaction}
            baseCurrency={baseCurrency}
          />
          {canCapture && (
            <div className="cluster">
              <Button
                variant="secondary"
                busy={busy}
                onClick={actions.unlink}
              >
                Soltar
              </Button>
            </div>
          )}
        </div>
      </Card>
    );
  }

  const type = document.expected_type;
  const settled = document.status === "linked";
  return (
    <Card title="Movimiento">
      <div className="stack">
        {settled && (
          <p>
            Factura saldada por sus complementos de pago. El dinero se liga en cada complemento.
          </p>
        )}
        {!settled && document.payment_method === "PPD" && (
          <p className="muted">
            Factura PPD: queda pendiente hasta que lleguen sus complementos de pago. Liga el dinero
            en el complemento.
          </p>
        )}
        {!settled && type !== "" && (
          <>
            <h3>Movimientos que coinciden</h3>
            {document.candidates.length === 0 ? (
              <p className="muted">
                No hay movimientos con el mismo importe a 10 días o menos de la fecha del CFDI.
              </p>
            ) : (
              <ul className="upload-results">
                {document.candidates.map((candidate) => (
                  <li
                    key={candidate.id}
                    className="upload-results__item stack stack--tight"
                  >
                    <TransactionLine
                      transaction={candidate}
                      baseCurrency={baseCurrency}
                    />
                    {canCapture && (
                      <div className="cluster">
                        <Button
                          small
                          busy={busy}
                          onClick={() => actions.link(candidate)}
                        >
                          Ligar
                        </Button>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
        {canCapture && !settled && (
          <div className="cluster">
            {type !== "" && (
              <>
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={actions.create}
                >
                  Crear {CFDI_TRANSACTION_LABELS[type]}
                </Button>
                <Button
                  variant="secondary"
                  disabled={busy}
                  onClick={actions.searchOther}
                >
                  Buscar otro movimiento
                </Button>
              </>
            )}
            <Button
              variant="secondary"
              disabled={busy}
              onClick={actions.ignore}
            >
              Ignorar
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
