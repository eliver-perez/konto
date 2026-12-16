import { useCallback, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { todayInZone } from "../../lib/dates";
import { formatMoney } from "../../lib/format";
import { fetchSuggestedIncomeSource, listQuickCategories } from "../../lib/ledgerEndpoints";
import type { Transaction } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { QuickExpenseForm } from "./QuickExpenseForm";
import { QuickIncomeForm } from "./QuickIncomeForm";

/** Lo que se captura: un gasto o un ingreso. */
type Mode = "expense" | "income";

/**
 * Captura rápida (sección 8.2, paso 14 del prompt), pensada para el celular y una mano: arriba
 * se elige gasto o ingreso y abajo van los pocos datos que hacen falta. `?modo=ingreso` abre
 * directamente el ingreso (lo usa la pantalla de ingresos). El ingreso arranca con la fuente que
 * propone el servidor, y al guardar uno se vuelve a pedir: la siguiente puede ser otra (D-046).
 * Quien solo puede ver no captura.
 */
export function QuickCapturePage() {
  const space = useCurrentSpace();
  const [params] = useSearchParams();
  const [mode, setMode] = useState<Mode>(params.get("modo") === "ingreso" ? "income" : "expense");
  const [saved, setSaved] = useState<Transaction | null>(null);
  const canCapture = space.role !== "viewer";
  const options = useLedgerOptions(space.id);
  const loadQuick = useCallback(
    () => (canCapture ? listQuickCategories(space.id) : Promise.resolve({ items: [] })),
    [space.id, canCapture],
  );
  const quick = useLoad(loadQuick);
  const loadSuggestion = useCallback(
    () =>
      canCapture
        ? fetchSuggestedIncomeSource(space.id)
        : Promise.resolve({ source_id: null, reason: "none" as const }),
    [space.id, canCapture],
  );
  const suggestion = useLoad(loadSuggestion);

  if (!canCapture) {
    return (
      <div className="page quick-capture">
        <PageHeader title="Captura rápida" />
        <Notice title="Tu rol en este espacio es Lector">
          Puedes ver los movimientos, pero no capturar. El Titular del espacio puede cambiar tu rol.
        </Notice>
      </div>
    );
  }
  if (options.data === null || quick.data === null || suggestion.data === null) {
    const error = options.error ?? quick.error ?? suggestion.error;
    return error !== null ? (
      <ErrorState
        message={error.message}
        onRetry={() => {
          options.reload();
          quick.reload();
          suggestion.reload();
        }}
      />
    ) : (
      <Loading />
    );
  }
  const cash =
    options.data.accounts.find((account) => account.kind === "cash" && account.archived_at === null)
      ?.id ?? "";

  /**
   * Avisa lo que se guardó, con un enlace a su detalle. Tras un ingreso pide otra vez la fuente
   * propuesta: si cambia, el formulario vuelve a empezar con ella.
   */
  const handleSaved = (transaction: Transaction) => {
    setSaved(transaction);
    if (transaction.type === "income") {
      suggestion.reload();
    }
  };
  const suggestedSourceId = suggestion.data.source_id ?? "";

  return (
    <div className="page quick-capture">
      <PageHeader
        title="Captura rápida"
        lead={space.name}
      />
      <div
        className="segmented"
        role="group"
        aria-label="Qué capturas"
      >
        <button
          type="button"
          className="segmented__button"
          aria-pressed={mode === "expense"}
          onClick={() => {
            setMode("expense");
            setSaved(null);
          }}
        >
          Gasto
        </button>
        <button
          type="button"
          className="segmented__button"
          aria-pressed={mode === "income"}
          onClick={() => {
            setMode("income");
            setSaved(null);
          }}
        >
          Ingreso
        </button>
      </div>
      {saved !== null && (
        <Notice tone="success">
          {saved.type === "income" ? "Ingreso" : "Gasto"} de{" "}
          {formatMoney(saved.amount_cents, saved.account_currency, space.base_currency)} guardado
          {saved.category_name !== "" && ` en ${saved.category_name}`}.{" "}
          <Link to={`/movimientos/${saved.id}`}>Ver el movimiento</Link>
        </Notice>
      )}
      {mode === "expense" ? (
        <QuickExpenseForm
          spaceId={space.id}
          options={options.data}
          categories={quick.data.items}
          defaultAccountId={cash}
          onSaved={handleSaved}
        />
      ) : (
        <QuickIncomeForm
          key={suggestedSourceId}
          spaceId={space.id}
          options={options.data}
          today={todayInZone(space.timezone)}
          suggestedSourceId={suggestedSourceId}
          defaultAccountId={cash}
          onSaved={handleSaved}
        />
      )}
    </div>
  );
}
