import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { PersonColor } from "../../components/PersonColor";
import { accountLabel } from "../../lib/ledgerOptions";
import type { Account } from "../../lib/ledgerTypes";

/** Propiedades de AccountName. */
interface AccountNameProps {
  account: Account;
  /** Destino del enlace; por omisión, el detalle de la cuenta. Las tarjetas abren su pantalla. */
  to?: string;
}

/**
 * Nombre de una cuenta en las listas: su punto de color, el nombre como enlace a su detalle,
 * debajo el banco y los últimos 4 dígitos, y la marca de archivada si lo está.
 */
export function AccountName({ account, to }: AccountNameProps) {
  const detail = accountLabel(account).slice(account.name.length).replace(/^ · /, "");
  return (
    <span className="cluster cluster--tight">
      <span className="person-name">
        <PersonColor color={account.color} />
        <Link
          to={to ?? `/cuentas/${account.id}`}
          className="table__primary"
        >
          {account.name}
        </Link>
      </span>
      {account.archived_at !== null && <Badge tone="warning">Archivada</Badge>}
      {detail !== "" && <span className="table__secondary">{detail}</span>}
    </span>
  );
}
