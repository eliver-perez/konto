import { Link } from "react-router";

import { Money } from "../../components/Money";
import type { CfdiTransaction } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";

/** Propiedades de CfdiTransactionLine. */
interface CfdiTransactionLineProps {
  transaction: CfdiTransaction;
  baseCurrency: string;
  /** Muestra lo que le queda libre al movimiento si no es todo su importe (en una propuesta). */
  showFree?: boolean;
}

/**
 * Un movimiento en el detalle de un CFDI: descripción con enlace, fecha, cuenta, días de diferencia
 * con el CFDI (en una propuesta) e importe con signo. Si ya paga otras facturas, dice cuánto le
 * queda libre.
 */
export function CfdiTransactionLine({
  transaction,
  baseCurrency,
  showFree = false,
}: CfdiTransactionLineProps) {
  const partlyTaken = showFree && transaction.free_cents < transaction.amount_cents;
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
        {partlyTaken && (
          <span className="muted">
            Libre:{" "}
            <Money
              cents={transaction.free_cents}
              currency={transaction.account_currency}
            />
          </span>
        )}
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
