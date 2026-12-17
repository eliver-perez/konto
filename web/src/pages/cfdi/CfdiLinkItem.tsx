import { Link } from "react-router";

import { Button } from "../../components/Button";
import { Money } from "../../components/Money";
import type { CfdiLinkView } from "../../lib/cfdiTypes";
import { CfdiTransactionLine } from "./CfdiTransactionLine";

/** Propiedades de CfdiLinkItem. */
interface CfdiLinkItemProps {
  link: CfdiLinkView;
  baseCurrency: string;
  canCapture: boolean;
  busy: boolean;
  /** Pide soltar esta liga (solo las manuales se sueltan desde la factura). */
  onUnlink: (link: CfdiLinkView) => void;
}

/**
 * Una liga de una factura con un movimiento (D-079): el movimiento, lo aplicado a la factura y, si
 * la cuenta está en otra moneda, lo que toma del movimiento. Una liga a mano se suelta aquí; la de
 * un complemento se suelta desde el complemento, al que enlaza.
 */
export function CfdiLinkItem({
  link,
  baseCurrency,
  canCapture,
  busy,
  onUnlink,
}: CfdiLinkItemProps) {
  const otherCurrency = link.document_currency !== link.transaction.account_currency;
  return (
    <li className="upload-results__item stack stack--tight">
      <CfdiTransactionLine
        transaction={link.transaction}
        baseCurrency={baseCurrency}
      />
      <div className="cluster cluster--between">
        <span className="muted">
          Aplica{" "}
          <Money
            cents={link.applied_cents}
            currency={link.document_currency}
          />
          {otherCurrency && (
            <>
              {" "}
              con{" "}
              <Money
                cents={link.transaction_cents}
                currency={link.transaction.account_currency}
              />
            </>
          )}
          {link.source === "complement" && link.payment_document_id !== null && (
            <>
              {" · "}
              <Link to={`/cfdi/${link.payment_document_id}`}>
                por el complemento de pago
                {link.payment_number !== null &&
                  link.payment_number > 1 &&
                  ` (pago ${link.payment_number})`}
              </Link>
            </>
          )}
        </span>
        {canCapture && link.source === "manual" && (
          <Button
            small
            variant="secondary"
            disabled={busy}
            onClick={() => onUnlink(link)}
          >
            Soltar
          </Button>
        )}
      </div>
    </li>
  );
}
