import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import type { CardDetail, CardPeriod } from "../../lib/ledgerTypes";
import { PaymentAmount } from "./PaymentAmount";
import { PeriodStatusBadge } from "./PeriodStatusBadge";

/** Propiedades de PeriodHistory. */
interface PeriodHistoryProps {
  card: CardDetail;
  baseCurrency: string;
  /** Quien ve la tarjeta puede capturar los datos del estado de cuenta. */
  canCapture: boolean;
  onEditPeriod: (period: CardPeriod) => void;
}

/**
 * Historial de periodos de una tarjeta (sección 9.2), del más reciente al más antiguo: fechas,
 * estado, cargos, la meta de pago (marcada «Estimado» si la calculó Konto) y lo pagado. Los
 * periodos ya cortados aceptan los datos de su estado de cuenta.
 */
export function PeriodHistory({
  card,
  baseCurrency,
  canCapture,
  onEditPeriod,
}: PeriodHistoryProps) {
  /** Dibuja un importe en la moneda de la tarjeta. */
  const money = (cents: number) => (
    <Money
      cents={cents}
      currency={card.currency}
      baseCurrency={baseCurrency}
    />
  );

  const columns: Column<CardPeriod>[] = [
    {
      key: "statement",
      header: "Corte",
      render: (period) => (
        <span className="stack stack--tight">
          <span className="table__primary nowrap">{formatDate(period.statement_date)}</span>
          <span className="table__secondary">Desde {formatDate(period.period_start)}</span>
        </span>
      ),
    },
    {
      key: "status",
      header: "Estado",
      card: "aside",
      render: (period) => <PeriodStatusBadge status={period.status} />,
    },
    {
      key: "due",
      header: "Límite",
      render: (period) => <span className="nowrap">{formatDate(period.due_date)}</span>,
    },
    {
      key: "charges",
      header: "Cargos",
      align: "right",
      // Las compras a MSI cuentan completas en su periodo, como en el saldo de la tarjeta; sus
      // mensualidades solo cambian la meta de pago.
      render: (period) => money(period.charges_cents),
    },
    {
      key: "target",
      header: "Meta de pago",
      align: "right",
      render: (period) =>
        period.status === "open" ? (
          "Aún no corta"
        ) : (
          <PaymentAmount
            cents={period.target_cents}
            source={period.no_interest_payment_source}
            currency={card.currency}
            baseCurrency={baseCurrency}
          />
        ),
    },
    {
      key: "paid",
      header: "Pagado",
      align: "right",
      render: (period) => (period.status === "open" ? NO_VALUE : money(period.paid_cents)),
    },
  ];
  if (canCapture && card.archived_at === null) {
    columns.push({
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (period) =>
        period.status === "open" ? null : (
          <Button
            variant="secondary"
            small
            onClick={() => onEditPeriod(period)}
          >
            Estado de cuenta
          </Button>
        ),
    });
  }

  return (
    <Card title="Historial de periodos">
      <DataList
        caption="Historial de periodos"
        columns={columns}
        rows={card.periods}
        rowKey={(period) => period.id}
        empty="Esta tarjeta todavía no tiene periodos."
      />
    </Card>
  );
}
