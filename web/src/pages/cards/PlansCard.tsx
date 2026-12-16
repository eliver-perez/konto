import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { PLAN_STATUS } from "../../lib/ledgerLabels";
import type { CardDetail, InstallmentPlan } from "../../lib/ledgerTypes";

/** Propiedades de PlansCard. */
interface PlansCardProps {
  card: CardDetail;
  baseCurrency: string;
  /** Quien ve la tarjeta puede capturar compras a MSI. */
  canCapture: boolean;
  onCreate: () => void;
  onCancel: (plan: InstallmentPlan) => void;
  onDelete: (plan: InstallmentPlan) => void;
}

/**
 * Compras a meses sin intereses de una tarjeta (sección 9.3): el total, la mensualidad, cuántas
 * van cargadas y la siguiente. La compra cuenta como gasto completo en su mes; las mensualidades
 * solo mueven la deuda. Quien capturó el plan (o el Titular) lo cancela o lo borra.
 */
export function PlansCard({
  card,
  baseCurrency,
  canCapture,
  onCreate,
  onCancel,
  onDelete,
}: PlansCardProps) {
  /** Dibuja un importe en la moneda de la tarjeta. */
  const money = (cents: number) => (
    <Money
      cents={cents}
      currency={card.currency}
      baseCurrency={baseCurrency}
    />
  );

  const columns: Column<InstallmentPlan>[] = [
    {
      key: "purchase",
      header: "Compra",
      render: (plan) => (
        <span className="stack stack--tight">
          <Link
            to={`/movimientos/${plan.purchase_id}`}
            className="table__primary"
          >
            {plan.description === "" ? "Compra sin descripción" : plan.description}
          </Link>
          <span className="table__secondary">
            {[formatDate(plan.purchase_date), plan.category_name, plan.person_name]
              .filter((part) => part !== "")
              .join(" · ")}
          </span>
        </span>
      ),
    },
    {
      key: "total",
      header: "Total",
      align: "right",
      card: "aside",
      render: (plan) => money(plan.total_cents),
    },
    {
      key: "monthly",
      header: "Mensualidad",
      align: "right",
      render: (plan) => (
        <>
          {plan.months} × {money(plan.monthly_cents)}
        </>
      ),
    },
    {
      key: "progress",
      header: "Avance",
      render: (plan) => (
        <span className="stack stack--tight">
          <span className="cluster cluster--tight">
            <Badge tone={PLAN_STATUS[plan.status].tone}>{PLAN_STATUS[plan.status].label}</Badge>
            <span>
              {plan.charged_count} de {plan.months}
            </span>
          </span>
          {plan.status === "active" && (
            <span className="table__secondary">
              Siguiente: {plan.next_date === null ? NO_VALUE : formatDate(plan.next_date)} · Falta{" "}
              {money(plan.remaining_cents)}
            </span>
          )}
        </span>
      ),
    },
  ];
  if (canCapture && card.archived_at === null) {
    columns.push({
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (plan) =>
        plan.can_edit ? (
          <span className="cluster cluster--tight cluster--end">
            {plan.status === "active" && (
              <Button
                variant="secondary"
                small
                onClick={() => onCancel(plan)}
              >
                Cancelar
              </Button>
            )}
            <Button
              variant="danger"
              small
              onClick={() => onDelete(plan)}
            >
              Borrar
            </Button>
          </span>
        ) : null,
    });
  }

  return (
    <Card
      title="Meses sin intereses"
      actions={
        canCapture && card.archived_at === null ? (
          <Button
            variant="secondary"
            small
            onClick={onCreate}
          >
            Compra a MSI
          </Button>
        ) : undefined
      }
    >
      <DataList
        caption="Compras a meses sin intereses"
        columns={columns}
        rows={card.plans}
        rowKey={(plan) => plan.id}
        empty="Esta tarjeta no tiene compras a meses sin intereses."
      />
    </Card>
  );
}
