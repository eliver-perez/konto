import { Badge } from "../../components/Badge";
import { Money } from "../../components/Money";
import { formatDate } from "../../lib/dates";
import type { Transaction } from "../../lib/ledgerTypes";
import { movementTitle, signedAmount } from "../../lib/movements";

/** Propiedades de MovementCard. */
interface MovementCardProps {
  transaction: Transaction;
  /** Moneda base del espacio. */
  baseCurrency: string;
  /** Persona de quien usa la aplicación: su nombre no se repite en cada tarjeta. */
  ownPersonId: string;
}

/**
 * Tarjeta de un movimiento en el celular (punto 17 del prompt): en la primera línea la
 * descripción y el importe, a la derecha, en rojo si salió y en verde si entró; en la segunda,
 * fecha, categoría, cuenta y la persona si no es quien usa la aplicación. «Por identificar» se
 * marca a la vista. La lista la envuelve en un enlace al detalle.
 */
export function MovementCard({ transaction, baseCurrency, ownPersonId }: MovementCardProps) {
  const meta = [
    formatDate(transaction.date),
    transaction.category_name,
    transaction.account_name,
    transaction.person_id !== null && transaction.person_id !== ownPersonId
      ? transaction.person_name
      : "",
  ].filter((part) => part !== "");
  return (
    <>
      <div className="card-list__head">
        <span className="card-list__title">{movementTitle(transaction)}</span>
        <span className="card-list__aside">
          <Money
            cents={signedAmount(transaction)}
            currency={transaction.account_currency}
            baseCurrency={baseCurrency}
            colored
          />
        </span>
      </div>
      <div className="card-list__meta">
        {transaction.status === "to_identify" && <Badge tone="warning">Por identificar</Badge>}
        {meta.map((part, index) => (
          <span key={index}>{part}</span>
        ))}
      </div>
    </>
  );
}
