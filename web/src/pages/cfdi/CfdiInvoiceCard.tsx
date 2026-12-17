import { Link } from "react-router";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { CFDI_TRANSACTION_LABELS } from "../../lib/cfdiLabels";
import type { CfdiDetail, CfdiLinkView, CfdiTransaction } from "../../lib/cfdiTypes";
import { CfdiIgnoredCard } from "./CfdiIgnoredCard";
import { CfdiLinkItem } from "./CfdiLinkItem";
import { CfdiTransactionLine } from "./CfdiTransactionLine";

/** Acciones que la tarjeta pide a la pantalla. */
export interface CfdiInvoiceActions {
  link: (transaction: CfdiTransaction) => void;
  create: () => void;
  searchOther: () => void;
  unlink: (link: CfdiLinkView) => void;
  ignore: () => void;
  restore: () => void;
}

/** Propiedades de CfdiInvoiceCard. */
interface CfdiInvoiceCardProps {
  document: CfdiDetail;
  baseCurrency: string;
  canCapture: boolean;
  busy: boolean;
  actions: CfdiInvoiceActions;
}

/**
 * Los movimientos de una factura o nota de crédito (pasos 2, 3 y 5 del prompt de la etapa 8): cuánto
 * lleva aplicado y cuánto le falta, cada movimiento ligado (a mano o por un complemento de pago) y,
 * mientras tenga saldo, los movimientos con ese importe libre cerca de su fecha para ligar, crear
 * el movimiento por lo que falta o buscar otro. Una factura se puede pagar con varios movimientos.
 */
export function CfdiInvoiceCard({
  document,
  baseCurrency,
  canCapture,
  busy,
  actions,
}: CfdiInvoiceCardProps) {
  if (document.status === "ignored") {
    return (
      <CfdiIgnoredCard
        canCapture={canCapture}
        busy={busy}
        onRestore={actions.restore}
      />
    );
  }
  const type = document.expected_type;
  const open = document.balance_cents > 0;
  const untouched = document.applied_cents === 0 && document.links.length === 0;
  return (
    <Card title="Movimientos">
      <div className="stack">
        <p>
          {open ? (
            <>
              Le faltan{" "}
              <Money
                cents={document.balance_cents}
                currency={document.currency}
              />{" "}
              de{" "}
              <Money
                cents={document.total_cents}
                currency={document.currency}
              />
              .
            </>
          ) : (
            "Pagada: no le falta nada por aplicar."
          )}
        </p>
        {document.links.length > 0 && (
          <ul
            className="upload-results"
            aria-label="Movimientos ligados"
          >
            {document.links.map((link) => (
              <CfdiLinkItem
                key={link.id}
                link={link}
                baseCurrency={baseCurrency}
                canCapture={canCapture}
                busy={busy}
                onUnlink={actions.unlink}
              />
            ))}
          </ul>
        )}
        {untouched && document.payment_method === "PPD" && (
          <p className="muted">
            Factura PPD: se paga con complementos de pago. Si el complemento no llega, también
            puedes ligar aquí el movimiento.
          </p>
        )}
        {open && type !== "" && (
          <>
            <h3>Movimientos que coinciden</h3>
            {document.candidates.length === 0 ? (
              <p className="muted">
                No hay movimientos con lo que le falta, libre, a 10 días o menos de la fecha del
                CFDI.
              </p>
            ) : (
              <ul className="upload-results">
                {document.candidates.map((candidate) => (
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
                          onClick={() => actions.link(candidate)}
                        >
                          Ligar
                        </Button>
                        <Link to={`/movimientos/${candidate.id}?repartir=${document.id}`}>
                          Repartir con otras facturas
                        </Link>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
        {canCapture && (open || untouched) && (
          <div className="cluster">
            {open && type !== "" && (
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
            {untouched && (
              <Button
                variant="secondary"
                disabled={busy}
                onClick={actions.ignore}
              >
                Ignorar
              </Button>
            )}
          </div>
        )}
      </div>
    </Card>
  );
}
