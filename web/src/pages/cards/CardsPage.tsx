import { useCallback, useState } from "react";

import { Button } from "../../components/Button";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import type { Column } from "../../components/Table";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { listCards, setAccountArchived } from "../../lib/ledgerEndpoints";
import type { CardSummary } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { AccountDialog } from "../accounts/AccountDialog";
import { AccountName } from "../accounts/AccountName";
import { statementText } from "./cardText";
import { CommitmentsCard } from "./CommitmentsCard";
import { PaymentStatus } from "./PaymentStatus";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "create" }
  | { kind: "edit"; card: CardSummary }
  | { kind: "archive"; card: CardSummary }
  | null;

/**
 * Tarjetas del espacio (sección 15.3): cada una con el estado del último periodo cortado (lo
 * que falta pagar y cuándo vence), la deuda a hoy, el crédito disponible y el próximo corte;
 * debajo, los compromisos de meses sin intereses. El Titular las da de alta, edita y archiva.
 */
export function CardsPage() {
  const space = useCurrentSpace();
  const loadCards = useCallback(() => listCards(space.id), [space.id]);
  const cards = useLoad(loadCards);
  // El alta y la edición necesitan los bancos, las monedas y las personas.
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const [version, setVersion] = useState(0);
  const submit = useSubmit();
  const isOwner = space.role === "owner";

  /** Cierra el diálogo, avisa del resultado y vuelve a leer las tarjetas. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    cards.reload();
    options.reload();
    setVersion((current) => current + 1);
  };

  /** Archiva o restaura una tarjeta. */
  const toggleArchived = (card: CardSummary) => {
    const archive = card.archived_at === null;
    void submit.run(async () => {
      await setAccountArchived(space.id, card.id, archive);
      handleDone(archive ? `${card.name} quedó archivada.` : `${card.name} quedó restaurada.`);
    });
  };

  if (cards.data === null) {
    return cards.error !== null ? (
      <ErrorState
        message={cards.error.message}
        onRetry={cards.reload}
      />
    ) : (
      <Loading />
    );
  }
  const rows = cards.data.items;
  const total = rows
    .filter((card) => card.archived_at === null && card.currency === space.base_currency)
    .reduce((sum, card) => sum + card.balance_cents, 0);

  const columns: Column<CardSummary>[] = [
    {
      key: "name",
      header: "Tarjeta",
      render: (card) => (
        <AccountName
          account={card}
          to={`/tarjetas/${card.id}`}
        />
      ),
    },
    {
      key: "payment",
      header: "Pago del último corte",
      render: (card) => (
        <PaymentStatus
          period={card.payment_period}
          currency={card.currency}
          baseCurrency={space.base_currency}
        />
      ),
    },
    {
      key: "statement",
      header: "Próximo corte",
      render: (card) =>
        card.current_period === null ? (
          NO_VALUE
        ) : (
          <span className="stack stack--tight">
            <span className="nowrap">{formatDate(card.current_period.statement_date)}</span>
            <span className="table__secondary">{statementText(card.current_period)}</span>
          </span>
        ),
    },
    {
      key: "available",
      header: "Disponible",
      align: "right",
      render: (card) =>
        card.available_credit_cents === null ? (
          NO_VALUE
        ) : (
          <Money
            cents={card.available_credit_cents}
            currency={card.currency}
            baseCurrency={space.base_currency}
          />
        ),
    },
    {
      key: "balance",
      header: "Deuda",
      align: "right",
      card: "aside",
      render: (card) => (
        <Money
          cents={card.balance_cents}
          currency={card.currency}
          baseCurrency={space.base_currency}
        />
      ),
    },
  ];
  if (isOwner) {
    columns.push({
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (card) => (
        <span className="cluster cluster--tight cluster--end">
          {card.archived_at === null && (
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "edit", card })}
            >
              Editar
            </Button>
          )}
          <Button
            variant={card.archived_at === null ? "danger" : "secondary"}
            small
            onClick={() =>
              card.archived_at === null
                ? setDialog({ kind: "archive", card })
                : toggleArchived(card)
            }
          >
            {card.archived_at === null ? "Archivar" : "Restaurar"}
          </Button>
        </span>
      ),
    });
  }

  return (
    <div className="page">
      <PageHeader
        title="Tarjetas"
        lead={
          <>
            Deuda total:{" "}
            <Money
              cents={total}
              currency={space.base_currency}
              baseCurrency={space.base_currency}
            />
          </>
        }
        actions={
          isOwner ? (
            <Button
              disabled={options.data === null}
              onClick={() => setDialog({ kind: "create" })}
            >
              Agregar tarjeta
            </Button>
          ) : undefined
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <DataList
        caption="Tarjetas"
        columns={columns}
        rows={rows}
        rowKey={(card) => card.id}
        cardLink={(card) => `/tarjetas/${card.id}`}
        empty="Este espacio no tiene tarjetas."
      />
      <CommitmentsCard
        key={version}
        spaceId={space.id}
        baseCurrency={space.base_currency}
      />
      {(dialog?.kind === "create" || dialog?.kind === "edit") && options.data !== null && (
        <AccountDialog
          spaceId={space.id}
          baseCurrency={space.base_currency}
          account={dialog.kind === "edit" ? dialog.card : undefined}
          kinds={["credit_card"]}
          banks={options.data.banks}
          currencies={options.data.currencies}
          people={options.data.people}
          onClose={() => setDialog(null)}
          onSaved={(account) => handleDone(`${account.name} quedó guardada.`)}
        />
      )}
      {dialog?.kind === "archive" && (
        <ConfirmDialog
          title={`Archivar ${dialog.card.name}`}
          confirmLabel="Archivar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => toggleArchived(dialog.card)}
          onCancel={() => setDialog(null)}
        >
          Dejará de ofrecerse al capturar. Sus movimientos, periodos y planes de MSI se conservan y
          puedes restaurarla cuando quieras.
        </ConfirmDialog>
      )}
    </div>
  );
}
