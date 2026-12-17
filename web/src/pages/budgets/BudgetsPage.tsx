import { useCallback, useMemo, useState } from "react";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { MonthNav } from "../../components/MonthNav";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { fetchBudgets, setBudgetActive } from "../../lib/analysisEndpoints";
import type { Budget } from "../../lib/analysisTypes";
import { monthOf, todayInZone } from "../../lib/dates";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { BudgetDialog, type BudgetDialogMode } from "./BudgetDialog";
import { BudgetList } from "./BudgetList";
import { BudgetTotals } from "./BudgetTotals";

/**
 * «Topes» (sección 13.1, paso 15 del prompt de la etapa 8): el tope mensual de cada categoría
 * de gasto con su avance del mes (lo gastado, lo que queda y una barra), y los apagados. El
 * Titular pone, cambia, apaga y vuelve a prender topes; los demás miembros solo los ven. Los
 * avisos por correo al primer porcentaje y al 100 % los manda el worker, una vez por mes.
 */
export function BudgetsPage() {
  const space = useCurrentSpace();
  const current = monthOf(todayInZone(space.timezone));
  const [month, setMonth] = useState(current);
  const load = useCallback(() => fetchBudgets(space.id, month), [space.id, month]);
  const view = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<BudgetDialogMode | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const isOwner = space.role === "owner";
  const items = view.data?.items;
  const taken = useMemo(() => new Set((items ?? []).map((item) => item.category_id)), [items]);

  /** Cierra el diálogo, avisa y vuelve a leer la vista. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    view.reload();
  };

  /** Apaga un tope o lo vuelve a prender. */
  const toggle = (budget: Budget) => {
    setMessage(null);
    void submit.run(async () => {
      const updated = await setBudgetActive(space.id, budget.id, !budget.active);
      handleDone(
        updated.active
          ? `El tope de ${updated.category_name} volvió a prenderse.`
          : `El tope de ${updated.category_name} quedó apagado.`,
      );
    });
  };

  const data = view.data;
  const active = data?.items.filter((item) => item.active) ?? [];
  const inactive = data?.items.filter((item) => !item.active) ?? [];

  return (
    <div className="page">
      <PageHeader
        title="Topes"
        lead={space.name}
        actions={
          <>
            <MonthNav
              month={month}
              latest={current}
              onChange={setMonth}
            />
            {isOwner && (
              <Button
                disabled={options.data === null || data === null}
                onClick={() => setDialog({ kind: "create" })}
              >
                Poner tope
              </Button>
            )}
          </>
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && <Notice tone="error">{submit.error.message}</Notice>}
      {data === null ? (
        view.error !== null ? (
          <ErrorState
            message={view.error.message}
            onRetry={view.reload}
          />
        ) : (
          <Loading />
        )
      ) : (
        <>
          <BudgetTotals list={data} />
          <Card title="Avance del mes">
            <BudgetList
              budgets={active}
              currency={data.currency}
              empty={
                isOwner
                  ? "Todavía no hay topes. Ponle uno a la categoría en la que más quieras cuidar el gasto."
                  : "Todavía no hay topes."
              }
              onEdit={isOwner ? (budget) => setDialog({ kind: "edit", budget }) : undefined}
              onToggle={isOwner ? toggle : undefined}
            />
          </Card>
          {inactive.length > 0 && (
            <Card title="Topes apagados">
              <BudgetList
                budgets={inactive}
                currency={data.currency}
                empty=""
                onToggle={isOwner ? toggle : undefined}
              />
            </Card>
          )}
        </>
      )}
      {dialog !== null && options.data !== null && data !== null && (
        <BudgetDialog
          spaceId={space.id}
          mode={dialog}
          options={options.data}
          taken={taken}
          currency={data.currency}
          onClose={() => setDialog(null)}
          onSaved={(budget) => handleDone(`El tope de ${budget.category_name} quedó guardado.`)}
        />
      )}
    </div>
  );
}
