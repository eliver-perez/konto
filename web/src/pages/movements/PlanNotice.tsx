import { Link } from "react-router";

import { Notice } from "../../components/Notice";
import type { Transaction } from "../../lib/ledgerTypes";

/** Propiedades de PlanNotice. */
interface PlanNoticeProps {
  /** Compra a MSI o una de sus mensualidades. */
  transaction: Transaction;
  cardName: string;
}

/**
 * Aviso en el detalle de un movimiento que forma parte de un plan de meses sin intereses: la
 * compra cuenta completa como gasto en su mes; la mensualidad solo mueve la deuda de la tarjeta.
 * Ninguna se borra suelta: el plan se cancela o se borra desde la pantalla de la tarjeta.
 */
export function PlanNotice({ transaction, cardName }: PlanNoticeProps) {
  const cardLink = <Link to={`/tarjetas/${transaction.account_id}`}>{cardName}</Link>;
  if (transaction.type === "installment") {
    return (
      <Notice title={`Mensualidad ${transaction.installment_number ?? ""} de un plan de MSI`}>
        Es un cargo de la tarjeta que no cuenta como gasto: la compra ya contó completa en su mes.
        El plan se cancela o se borra en {cardLink}.
      </Notice>
    );
  }
  return (
    <Notice title="Compra a meses sin intereses">
      Cuenta completa como gasto en su mes y sus mensualidades se cargan en los cortes de la
      tarjeta. Su importe, fecha y tarjeta no cambian: si se capturó mal, borra el plan en{" "}
      {cardLink} y captúralo de nuevo.
    </Notice>
  );
}
