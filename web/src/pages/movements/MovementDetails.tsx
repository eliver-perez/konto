import { Link } from "react-router";

import { Money } from "../../components/Money";
import { formatDate, formatDateTime } from "../../lib/dates";
import { formatRate, NO_VALUE } from "../../lib/format";
import { TRANSACTION_SOURCE_LABELS } from "../../lib/ledgerLabels";
import type { Account, Transaction } from "../../lib/ledgerTypes";

/** Propiedades de MovementDetails. */
interface MovementDetailsProps {
  transaction: Transaction;
  /** Cuenta del movimiento, para nombrar su plástico. */
  account: Account | undefined;
  baseCurrency: string;
  timeZone: string;
}

/** Un renglón de la lista de datos: etiqueta y valor. */
function Item({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  );
}

/**
 * Datos de un movimiento en su detalle: fecha, cuenta, categoría, persona, plástico, fuente,
 * negocio o personal, moneda original y tipo de cambio, comercio, origen, notas y quién lo
 * capturó. Sus facturas van aparte, en MovementCfdiCard. En una transferencia se omiten la categoría, la persona, el negocio y el comercio,
 * porque no aplican: solo mueve dinero entre cuentas propias.
 */
export function MovementDetails({
  transaction,
  account,
  baseCurrency,
  timeZone,
}: MovementDetailsProps) {
  const plastic = account?.plastics?.find((item) => item.id === transaction.plastic_id);
  const isTransfer = transaction.transfer_id !== null;
  return (
    <dl className="facts">
      <Item label="Fecha">{formatDate(transaction.date)}</Item>
      <Item label="Cuenta">
        <Link to={`/cuentas/${transaction.account_id}`}>{transaction.account_name}</Link>
      </Item>
      {transaction.counterpart_account_id !== null && (
        <Item label={transaction.direction === "out" ? "Hacia" : "Desde"}>
          <Link to={`/cuentas/${transaction.counterpart_account_id}`}>
            {transaction.counterpart_account_name}
          </Link>
        </Item>
      )}
      {!isTransfer && (
        <Item label="Categoría">
          {transaction.category_name === "" ? NO_VALUE : transaction.category_name}
        </Item>
      )}
      {!isTransfer && (
        <Item label="Persona">
          {transaction.person_name === "" ? NO_VALUE : transaction.person_name}
        </Item>
      )}
      {plastic !== undefined && (
        <Item label="Plástico">
          {plastic.person_name}
          {plastic.last4 !== null && ` · ${plastic.last4}`}
          {plastic.is_additional ? " (adicional)" : " (titular)"}
        </Item>
      )}
      {transaction.income_source_name !== "" && (
        <Item label="Fuente de ingreso">{transaction.income_source_name}</Item>
      )}
      {!isTransfer && (
        <Item label="Negocio o personal">{transaction.is_business ? "Negocio" : "Personal"}</Item>
      )}
      {transaction.original_currency !== null && transaction.original_amount_cents !== null && (
        <Item label="Importe original">
          <Money
            cents={transaction.original_amount_cents}
            currency={transaction.original_currency}
            baseCurrency={baseCurrency}
          />
          {transaction.exchange_rate !== null &&
            ` · 1 ${transaction.original_currency} = ${formatRate(transaction.exchange_rate)} ${transaction.account_currency}`}
        </Item>
      )}
      {!isTransfer && transaction.merchant_key !== "" && (
        <Item label="Comercio reconocido">{transaction.merchant_key}</Item>
      )}
      <Item label="Origen">
        {TRANSACTION_SOURCE_LABELS[transaction.source] ?? transaction.source}
      </Item>
      <Item label="Estado">
        {transaction.status === "to_identify" ? "Por identificar" : "Confirmado"}
      </Item>
      {transaction.notes !== "" && <Item label="Notas">{transaction.notes}</Item>}
      <Item label="Capturó">
        {transaction.created_by_name === "" ? "Konto" : transaction.created_by_name} ·{" "}
        {formatDateTime(transaction.created_at, timeZone)}
      </Item>
    </dl>
  );
}
