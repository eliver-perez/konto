import { useState } from "react";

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
import { useSubmit } from "../../hooks/useSubmit";
import { setAccountArchived } from "../../lib/ledgerEndpoints";
import { ACCOUNT_KIND_LABELS } from "../../lib/ledgerLabels";
import type { Account } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { AccountDialog } from "./AccountDialog";
import { AccountName } from "./AccountName";
import { BalanceCheckDialog } from "./BalanceCheckDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "create" }
  | { kind: "edit"; account: Account }
  | { kind: "archive"; account: Account }
  | { kind: "check"; account: Account }
  | null;

/** Propiedades de AccountsPage. */
interface AccountsPageProps {
  /** Muestra las tarjetas de crédito; si no, las cuentas de débito y el efectivo. */
  cards?: boolean;
}

/**
 * Cuentas del espacio con su saldo a hoy (sección 15.3): las de débito y el efectivo en
 * «Cuentas», y las tarjetas de crédito, con su deuda, en «Tarjetas» (en su parte básica: los
 * periodos y los MSI llegan en la etapa 5). El Titular las da de alta, edita y archiva; quien
 * captura puede verificar el saldo.
 */
export function AccountsPage({ cards = false }: AccountsPageProps) {
  const space = useCurrentSpace();
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const isOwner = space.role === "owner";
  const canCapture = space.role !== "viewer";
  const title = cards ? "Tarjetas" : "Cuentas";

  /** Cierra el diálogo, avisa del resultado y vuelve a leer las cuentas. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    options.reload();
  };

  /** Archiva o restaura una cuenta. */
  const toggleArchived = (account: Account) => {
    const archive = account.archived_at === null;
    void submit.run(async () => {
      await setAccountArchived(space.id, account.id, archive);
      handleDone(
        archive ? `${account.name} quedó archivada.` : `${account.name} quedó restaurada.`,
      );
    });
  };

  if (options.data === null) {
    return options.error !== null ? (
      <ErrorState
        message={options.error.message}
        onRetry={options.reload}
      />
    ) : (
      <Loading />
    );
  }
  const data = options.data;
  const accounts = data.accounts.filter((account) =>
    cards ? account.kind === "credit_card" : account.kind !== "credit_card",
  );
  const total = accounts
    .filter((account) => account.archived_at === null && account.currency === space.base_currency)
    .reduce((sum, account) => sum + account.balance_cents, 0);

  const columns: ReadonlyArray<Column<Account>> = [
    {
      key: "name",
      header: cards ? "Tarjeta" : "Cuenta",
      render: (account) => <AccountName account={account} />,
    },
    {
      key: "kind",
      header: "Clase",
      card: "hidden",
      render: (account) => ACCOUNT_KIND_LABELS[account.kind],
    },
    {
      key: "balance",
      header: cards ? "Deuda" : "Saldo",
      align: "right",
      card: "aside",
      render: (account) => (
        <Money
          cents={account.balance_cents}
          currency={account.currency}
          baseCurrency={space.base_currency}
          colored={!cards}
        />
      ),
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (account) => (
        <span className="cluster cluster--tight cluster--end">
          {canCapture && account.archived_at === null && (
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "check", account })}
            >
              Verificar saldo
            </Button>
          )}
          {isOwner && account.archived_at === null && (
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "edit", account })}
            >
              Editar
            </Button>
          )}
          {isOwner && (
            <Button
              variant={account.archived_at === null ? "danger" : "secondary"}
              small
              onClick={() =>
                account.archived_at === null
                  ? setDialog({ kind: "archive", account })
                  : toggleArchived(account)
              }
            >
              {account.archived_at === null ? "Archivar" : "Restaurar"}
            </Button>
          )}
        </span>
      ),
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title={title}
        lead={
          <>
            {cards ? "Deuda total: " : "Saldo total: "}
            <Money
              cents={total}
              currency={space.base_currency}
              baseCurrency={space.base_currency}
            />
          </>
        }
        actions={
          isOwner ? (
            <Button onClick={() => setDialog({ kind: "create" })}>
              {cards ? "Agregar tarjeta" : "Agregar cuenta"}
            </Button>
          ) : undefined
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <DataList
        caption={title}
        columns={columns}
        rows={accounts}
        rowKey={(account) => account.id}
        empty={cards ? "Este espacio no tiene tarjetas." : "Este espacio no tiene cuentas."}
      />
      {(dialog?.kind === "create" || dialog?.kind === "edit") && (
        <AccountDialog
          spaceId={space.id}
          baseCurrency={space.base_currency}
          account={dialog.kind === "edit" ? dialog.account : undefined}
          kinds={cards ? ["credit_card"] : ["debit", "cash"]}
          banks={data.banks}
          currencies={data.currencies}
          people={data.people}
          onClose={() => setDialog(null)}
          onSaved={(account) => handleDone(`${account.name} quedó guardada.`)}
        />
      )}
      {dialog?.kind === "check" && (
        <BalanceCheckDialog
          spaceId={space.id}
          timeZone={space.timezone}
          baseCurrency={space.base_currency}
          account={dialog.account}
          onClose={() => setDialog(null)}
          onSaved={(check) =>
            handleDone(
              check.adjustment_transaction_id !== null
                ? `Saldo de ${dialog.account.name} verificado y ajustado.`
                : `Saldo de ${dialog.account.name} verificado.`,
            )
          }
        />
      )}
      {dialog?.kind === "archive" && (
        <ConfirmDialog
          title={`Archivar ${dialog.account.name}`}
          confirmLabel="Archivar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => toggleArchived(dialog.account)}
          onCancel={() => setDialog(null)}
        >
          Dejará de ofrecerse al capturar. Sus movimientos se conservan y puedes restaurarla cuando
          quieras.
        </ConfirmDialog>
      )}
    </div>
  );
}
