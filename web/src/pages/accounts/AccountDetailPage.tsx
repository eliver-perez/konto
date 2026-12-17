import { useCallback, useState } from "react";
import { useParams } from "react-router";

import { Button } from "../../components/Button";
import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import type { Column } from "../../components/Table";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { formatDate, formatDateTime } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { fetchAccount, listBalanceChecks } from "../../lib/ledgerEndpoints";
import { ACCOUNT_KIND_LABELS } from "../../lib/ledgerLabels";
import type { Account, BalanceCheck } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { AccountDialog } from "./AccountDialog";
import { BalanceCheckDialog } from "./BalanceCheckDialog";
import { PlasticsCard } from "./PlasticsCard";

/** Describe cómo se calcula el límite de pago de una tarjeta. */
function dueRuleText(account: Account): string {
  if (account.payment_due_rule === "days_after_statement") {
    return `${account.payment_due_days ?? NO_VALUE} días después del corte`;
  }
  if (account.payment_due_rule === "fixed_day") {
    return `Día ${account.payment_due_day ?? NO_VALUE} de cada mes`;
  }
  return NO_VALUE;
}

/**
 * Detalle de una cuenta o tarjeta (sección 15.3): saldo a hoy, datos, plásticos (en tarjetas)
 * y verificaciones de saldo, con acceso a sus movimientos. El Titular la edita; quien captura
 * verifica el saldo.
 */
export function AccountDetailPage() {
  const { id = "" } = useParams();
  const space = useCurrentSpace();
  const loadAccount = useCallback(() => fetchAccount(space.id, id), [space.id, id]);
  const account = useLoad(loadAccount);
  const loadChecks = useCallback(() => listBalanceChecks(space.id, id), [space.id, id]);
  const checks = useLoad(loadChecks);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<"edit" | "check" | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  /** Cierra el diálogo, avisa del resultado y vuelve a leer la cuenta y sus verificaciones. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    account.reload();
    checks.reload();
    options.reload();
  };

  if (account.data === null) {
    return account.error !== null ? (
      <ErrorState
        message={account.error.message}
        onRetry={account.reload}
      />
    ) : (
      <Loading />
    );
  }
  const current = account.data;
  const isCard = current.kind === "credit_card";
  const isOwner = space.role === "owner";
  const active = current.archived_at === null;

  const checkColumns: ReadonlyArray<Column<BalanceCheck>> = [
    {
      key: "date",
      header: "Día",
      render: (check) => formatDate(check.check_date),
    },
    {
      key: "difference",
      header: "Diferencia",
      align: "right",
      card: "aside",
      render: (check) => (
        <Money
          cents={check.difference_cents}
          currency={current.currency}
          baseCurrency={space.base_currency}
          colored
          inverted={isCard}
        />
      ),
    },
    {
      key: "real",
      header: isCard ? "Deuda real" : "Saldo real",
      align: "right",
      render: (check) => (
        <Money
          cents={check.real_balance_cents}
          currency={current.currency}
          baseCurrency={space.base_currency}
        />
      ),
    },
    {
      key: "computed",
      header: "Según Konto",
      align: "right",
      render: (check) => (
        <Money
          cents={check.computed_balance_cents}
          currency={current.currency}
          baseCurrency={space.base_currency}
        />
      ),
    },
    {
      key: "adjusted",
      header: "Ajuste",
      render: (check) => (check.adjustment_transaction_id !== null ? "Sí" : "No"),
    },
    {
      key: "who",
      header: "Quién",
      render: (check) =>
        `${check.created_by_name} · ${formatDateTime(check.created_at, space.timezone)}`,
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title={current.name}
        lead={`${ACCOUNT_KIND_LABELS[current.kind]}${active ? "" : " · archivada"}`}
        actions={
          <span className="cluster cluster--tight">
            {space.role !== "viewer" && active && (
              <Button
                variant="secondary"
                onClick={() => setDialog("check")}
              >
                Verificar saldo
              </Button>
            )}
            {space.role !== "viewer" && active && (current.kind === "debit" || isCard) && (
              <ButtonLink
                to={`/importaciones?cuenta=${current.id}`}
                variant="secondary"
              >
                Importar estado de cuenta
              </ButtonLink>
            )}
            {isOwner && active && <Button onClick={() => setDialog("edit")}>Editar</Button>}
          </span>
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {options.error !== null && (
        <ErrorState
          message={options.error.message}
          onRetry={options.reload}
        />
      )}
      <Card
        title={isCard ? "Deuda a hoy" : "Saldo a hoy"}
        actions={
          <ButtonLink
            to={`/movimientos?account_id=${current.id}`}
            variant="secondary"
            small
          >
            Ver movimientos
          </ButtonLink>
        }
      >
        <p className="amount-large">
          <Money
            cents={current.balance_cents}
            currency={current.currency}
            baseCurrency={space.base_currency}
          />
        </p>
        <dl className="facts">
          {/* El efectivo no tiene banco ni número: se omiten en vez de mostrar guiones. */}
          {current.kind !== "cash" && (
            <>
              <div>
                <dt>Banco</dt>
                <dd>{current.bank_name === "" ? NO_VALUE : current.bank_name}</dd>
              </div>
              <div>
                <dt>Últimos 4</dt>
                <dd>{current.last4 ?? NO_VALUE}</dd>
              </div>
            </>
          )}
          <div>
            <dt>Moneda</dt>
            <dd>{current.currency}</dd>
          </div>
          <div>
            <dt>{isCard ? "Deuda inicial" : "Saldo inicial"}</dt>
            <dd>
              <Money
                cents={current.opening_balance_cents}
                currency={current.currency}
                baseCurrency={space.base_currency}
              />{" "}
              el {formatDate(current.opening_date)}
            </dd>
          </div>
          {isCard && (
            <>
              <div>
                <dt>Límite de crédito</dt>
                <dd>
                  {current.credit_limit_cents === null ? (
                    NO_VALUE
                  ) : (
                    <Money
                      cents={current.credit_limit_cents}
                      currency={current.currency}
                      baseCurrency={space.base_currency}
                    />
                  )}
                </dd>
              </div>
              <div>
                <dt>Corte</dt>
                <dd>Día {current.statement_day ?? NO_VALUE}</dd>
              </div>
              <div>
                <dt>Límite de pago</dt>
                <dd>{dueRuleText(current)}</dd>
              </div>
            </>
          )}
        </dl>
      </Card>
      {isCard && (
        <PlasticsCard
          spaceId={space.id}
          card={current}
          people={options.data?.people ?? []}
          canManage={isOwner}
          onChanged={handleDone}
        />
      )}
      <Card title="Verificaciones de saldo">
        {checks.error !== null && (
          <ErrorState
            message={checks.error.message}
            onRetry={checks.reload}
          />
        )}
        <DataList
          caption="Verificaciones de saldo"
          columns={checkColumns}
          rows={checks.data?.items ?? []}
          rowKey={(check) => check.id}
          empty="Todavía no se ha verificado el saldo de esta cuenta."
        />
      </Card>
      {dialog === "edit" && options.data !== null && (
        <AccountDialog
          spaceId={space.id}
          baseCurrency={space.base_currency}
          account={current}
          kinds={[current.kind]}
          banks={options.data.banks}
          currencies={options.data.currencies}
          people={options.data.people}
          onClose={() => setDialog(null)}
          onSaved={(saved) => handleDone(`${saved.name} quedó guardada.`)}
        />
      )}
      {dialog === "check" && (
        <BalanceCheckDialog
          spaceId={space.id}
          timeZone={space.timezone}
          baseCurrency={space.base_currency}
          account={current}
          onClose={() => setDialog(null)}
          onSaved={(check) =>
            handleDone(
              check.adjustment_transaction_id !== null
                ? "Saldo verificado y ajustado."
                : "Saldo verificado.",
            )
          }
        />
      )}
    </div>
  );
}
