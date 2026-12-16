import { useCallback } from "react";

import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { formatMonth, monthOf } from "../../lib/dates";
import { fetchCommitments } from "../../lib/ledgerEndpoints";
import type { Commitments, CurrencyAmount } from "../../lib/ledgerTypes";

/** Meses que se muestran en «Mes a mes»; los demás se resumen en una línea. */
const SHOWN_MONTHS = 12;

/** Compromiso de una tarjeta, como viene en la vista de compromisos. */
type CardCommitment = Commitments["cards"][number];

/** Propiedades de CommitmentsCard. */
interface CommitmentsCardProps {
  spaceId: string;
  baseCurrency: string;
}

/** Suma por moneda lo que las tarjetas pagan al mes en MSI. */
function monthlyTotals(cards: ReadonlyArray<CardCommitment>): CurrencyAmount[] {
  const totals = new Map<string, number>();
  for (const card of cards) {
    totals.set(card.currency, (totals.get(card.currency) ?? 0) + card.monthly_cents);
  }
  return [...totals].map(([currency, cents]) => ({ currency, cents }));
}

/**
 * Vista de compromisos de MSI (sección 9.3): cuánto se paga al mes por tarjeta y en total, en
 * qué mes termina cada tarjeta y cuánto baja el compromiso mes a mes. Para volver a leerla, la
 * pantalla le cambia la `key`.
 */
export function CommitmentsCard({ spaceId, baseCurrency }: CommitmentsCardProps) {
  const load = useCallback(() => fetchCommitments(spaceId), [spaceId]);
  const commitments = useLoad(load);

  /** Escribe importes en una o varias monedas, separados por « + ». */
  const amounts = (items: ReadonlyArray<CurrencyAmount>) =>
    items.map((item, index) => (
      <span key={item.currency}>
        {index > 0 && " + "}
        <Money
          cents={item.cents}
          currency={item.currency}
          baseCurrency={baseCurrency}
        />
      </span>
    ));

  const columns: ReadonlyArray<Column<CardCommitment>> = [
    { key: "card", header: "Tarjeta", render: (card) => card.account_name },
    {
      key: "monthly",
      header: "Al mes",
      align: "right",
      card: "aside",
      render: (card) => amounts([{ currency: card.currency, cents: card.monthly_cents }]),
    },
    { key: "plans", header: "Planes", align: "right", render: (card) => card.plans_count },
    {
      key: "ends",
      header: "Termina",
      render: (card) => formatMonth(monthOf(card.ends_on)),
    },
  ];

  if (commitments.data === null) {
    return (
      <Card title="Meses sin intereses vigentes">
        {commitments.error !== null ? (
          <ErrorState
            message={commitments.error.message}
            onRetry={commitments.reload}
          />
        ) : (
          <Loading />
        )}
      </Card>
    );
  }
  const data = commitments.data;
  if (data.plans.length === 0) {
    return (
      <Card title="Meses sin intereses vigentes">
        <p className="muted">No hay compras a meses sin intereses vigentes.</p>
      </Card>
    );
  }
  const months = data.months.slice(0, SHOWN_MONTHS);
  const hidden = data.months.length - months.length;

  return (
    <Card title="Meses sin intereses vigentes">
      <p>
        Total al mes: <strong>{amounts(monthlyTotals(data.cards))}</strong>
      </p>
      <DataList
        caption="Compromisos de MSI por tarjeta"
        columns={columns}
        rows={data.cards}
        rowKey={(card) => card.account_id}
        empty="No hay compras a meses sin intereses vigentes."
      />
      <h3>Mes a mes</h3>
      <dl className="facts">
        {months.map((month) => (
          <div key={month.month}>
            <dt>{formatMonth(month.month)}</dt>
            <dd>{amounts(month.amounts)}</dd>
          </div>
        ))}
      </dl>
      {hidden > 0 && (
        <p className="muted">
          {hidden === 1 ? "Y 1 mes más." : `Y ${hidden} meses más.`} El último termina en{" "}
          {formatMonth(data.months[data.months.length - 1]?.month ?? "")}.
        </p>
      )}
    </Card>
  );
}
