import { Link } from "react-router";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import type { CfdiLinkView, TransactionCfdi } from "../../lib/cfdiTypes";

/** Propiedades de MovementCfdiCard. */
interface MovementCfdiCardProps {
  cfdi: TransactionCfdi | null;
  /** Moneda de la cuenta del movimiento. */
  currency: string;
  amountCents: number;
  /** Quien ve puede repartir el movimiento entre facturas (captura y el movimiento sirve). */
  canAllocate: boolean;
  onAllocate: () => void;
}

/** Nombre de la factura de una liga: su serie y folio o, si no tiene, su UUID. */
function invoiceName(link: CfdiLinkView): string {
  return `Factura ${link.document_label === "" ? link.document_uuid : link.document_label}`;
}

/** Una factura ligada al movimiento: cuál es, a quién y cuánto se le aplica. */
function LinkedInvoice({ link }: { link: CfdiLinkView }) {
  const otherCurrency = link.document_currency !== link.transaction.account_currency;
  return (
    <li className="upload-results__item stack stack--tight">
      <div className="cluster cluster--between">
        {link.document_id === null ? (
          <span>{invoiceName(link)} (aún no está en Konto)</span>
        ) : (
          <Link to={`/cfdi/${link.document_id}`}>{invoiceName(link)}</Link>
        )}
        <Money
          cents={link.transaction_cents}
          currency={link.transaction.account_currency}
        />
      </div>
      <span className="muted">
        {link.counterpart !== "" && `${link.counterpart} · `}
        {otherCurrency && (
          <>
            aplica{" "}
            <Money
              cents={link.applied_cents}
              currency={link.document_currency}
            />
            {" · "}
          </>
        )}
        {link.source === "complement" ? "por su complemento de pago" : "ligada a mano"}
      </span>
    </li>
  );
}

/**
 * Las facturas de un movimiento (paso 5 del prompt de la etapa 8): cada una con lo que se le aplica,
 * lo que el movimiento lleva aplicado y lo que le queda sin factura. Quien captura reparte el
 * movimiento entre varias facturas.
 */
export function MovementCfdiCard({
  cfdi,
  currency,
  amountCents,
  canAllocate,
  onAllocate,
}: MovementCfdiCardProps) {
  return (
    <Card title="Facturas">
      <div className="stack">
        {cfdi === null ? (
          <p className="muted">Este movimiento no está ligado a ninguna factura.</p>
        ) : (
          <>
            <ul
              className="upload-results"
              aria-label="Facturas del movimiento"
            >
              {cfdi.links.map((link) => (
                <LinkedInvoice
                  key={link.id}
                  link={link}
                />
              ))}
            </ul>
            <p>
              Aplicado a facturas:{" "}
              <Money
                cents={cfdi.assigned_cents}
                currency={currency}
              />{" "}
              de{" "}
              <Money
                cents={amountCents}
                currency={currency}
              />{" "}
              · Sin factura:{" "}
              <Money
                cents={cfdi.unassigned_cents}
                currency={currency}
              />
            </p>
          </>
        )}
        {canAllocate && (
          <div className="cluster">
            <Button
              variant="secondary"
              onClick={onAllocate}
            >
              Repartir entre facturas
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
