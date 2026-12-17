import { Link } from "react-router";

import { DataList } from "../../components/DataList";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import type { FixedInstallment } from "../../lib/analysisTypes";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";

/** Propiedades de PlansTable. */
interface PlansTableProps {
  plans: ReadonlyArray<FixedInstallment>;
  /** Moneda base del espacio. */
  baseCurrency: string;
}

/**
 * Planes de MSI vigentes en «Gastos fijos»: la compra, su tarjeta (con enlace), la siguiente
 * mensualidad y cuántas faltan. Se cancelan o se borran desde la tarjeta.
 */
export function PlansTable({ plans, baseCurrency }: PlansTableProps) {
  const columns: ReadonlyArray<Column<FixedInstallment>> = [
    {
      key: "description",
      header: "Compra",
      card: "title",
      render: (plan) => (
        <span className="stack stack--tight">
          <span className="table__primary">{plan.description}</span>
          <Link
            className="table__secondary"
            to={`/tarjetas/${encodeURIComponent(plan.account_id)}`}
          >
            {plan.account_name}
          </Link>
        </span>
      ),
    },
    {
      key: "monthly",
      header: "Mensualidad",
      align: "right",
      card: "aside",
      render: (plan) => (
        <Money
          cents={plan.monthly_cents}
          currency={plan.currency}
          baseCurrency={baseCurrency}
        />
      ),
    },
    {
      key: "next",
      header: "Siguiente corte",
      render: (plan) => (plan.next_date === null ? NO_VALUE : formatDate(plan.next_date)),
    },
    {
      key: "remaining",
      header: "Faltan",
      render: (plan) =>
        plan.remaining_count === 1 ? "1 mensualidad" : `${plan.remaining_count} mensualidades`,
    },
  ];
  return (
    <DataList
      caption="Meses sin intereses vigentes"
      columns={columns}
      rows={plans}
      rowKey={(plan) => plan.plan_id}
      empty="No hay compras a meses sin intereses vigentes."
    />
  );
}
