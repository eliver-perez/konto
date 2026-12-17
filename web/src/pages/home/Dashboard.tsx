import "./dashboard.css";

import { useCallback, useState } from "react";

import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import type { ApiError } from "../../lib/api";
import { listPeople } from "../../lib/endpoints";
import { monthOf, todayInZone } from "../../lib/dates";
import { fetchDashboard, listAccounts } from "../../lib/ledgerEndpoints";
import type { Account, Dashboard as Board } from "../../lib/ledgerTypes";
import type { Person, Space } from "../../lib/types";
import { BusinessCard } from "./BusinessCard";
import { type BoardFilter, boardQuery, initialFilter, rangeProblem } from "./boardFilter";
import { DashboardFilters } from "./DashboardFilters";
import { InvoicedCard } from "./InvoicedCard";
import { SpendBars } from "./SpendBars";
import { SummaryCard } from "./SummaryCard";
import { TrendCard } from "./TrendCard";

/** Propiedades de Dashboard. */
interface DashboardProps {
  space: Space;
}

/** Personas y cuentas del espacio, para las listas de los filtros. */
interface FilterOptions {
  people: Person[];
  accounts: Account[];
}

/** Pide al mismo tiempo las personas y las cuentas del espacio. */
async function loadFilterOptions(spaceId: string): Promise<FilterOptions> {
  const [people, accounts] = await Promise.all([listPeople(spaceId), listAccounts(spaceId)]);
  return { people: people.items, accounts: accounts.items };
}

/** Mensaje de un error del tablero: los de validación dicen qué filtro corregir. */
function errorText(error: ApiError): string {
  const fields = Object.values(error.fields);
  return fields.length > 0 ? fields.join(" ") : error.message;
}

/**
 * Tablero principal del espacio (sección 12.5): los filtros globales y, debajo, todo lo que
 * filtran: el resumen con la comparación contra el periodo anterior, el gasto por categoría y su
 * evolución de 6 meses, el gasto por persona y por cuenta, negocio contra personal y las facturas
 * emitidas. Al cambiar un filtro se queda lo que ya se veía, más tenue, hasta que llegan los datos
 * nuevos: así la pantalla no brinca.
 */
export function Dashboard({ space }: DashboardProps) {
  const latest = monthOf(todayInZone(space.timezone));
  const [filter, setFilter] = useState(() => initialFilter(latest));
  const [query, setQuery] = useState(() => boardQuery(initialFilter(latest)));
  const problem = rangeProblem(filter);

  const load = useCallback(() => fetchDashboard(space.id, query), [space.id, query]);
  const board = useLoad(load);
  const loadOptions = useCallback(() => loadFilterOptions(space.id), [space.id]);
  const options = useLoad(loadOptions);

  // Lo último que llegó se conserva mientras se piden datos con otros filtros (se ajusta durante
  // el render, como recomienda React para guardar información de renders anteriores).
  const [shown, setShown] = useState<Board | null>(null);
  if (board.data !== null && board.data !== shown) {
    setShown(board.data);
  }
  const data = board.data ?? shown;

  /** Guarda los filtros y pide el tablero solo si el periodo está completo. */
  function change(next: BoardFilter) {
    setFilter(next);
    if (rangeProblem(next) === null) {
      setQuery(boardQuery(next));
    }
  }

  const filters = (
    <DashboardFilters
      filter={filter}
      latest={latest}
      people={options.data?.people ?? []}
      accounts={options.data?.accounts ?? []}
      problem={problem}
      onChange={change}
    />
  );
  if (data === null) {
    return (
      <>
        {filters}
        {board.error !== null ? (
          <ErrorState
            message={errorText(board.error)}
            onRetry={board.reload}
          />
        ) : (
          <Loading label="Cargando el tablero…" />
        )}
      </>
    );
  }

  const currency = data.currency;
  const filtered = data.person_id !== "" || data.account_id !== "" || data.scope !== "";
  return (
    <>
      {filters}
      {board.error !== null && <Notice tone="error">{errorText(board.error)}</Notice>}
      <div
        className={board.loading ? "dashboard dashboard--busy" : "dashboard"}
        aria-busy={board.loading}
      >
        <SummaryCard
          board={data}
          filtered={filtered}
        />
        <div className="dashboard__grid">
          <Card title="Gasto por categoría">
            {data.by_category.length === 0 ? (
              <p className="muted">No hay gastos en este periodo.</p>
            ) : (
              <SpendBars
                label="Gasto por categoría"
                items={data.by_category.map((item) => ({ ...item, key: item.category_id }))}
                currency={currency}
              />
            )}
          </Card>
          <div className="dashboard__column">
            <Card title="Gasto por persona">
              {data.by_person.length === 0 ? (
                <p className="muted">No hay gastos en este periodo.</p>
              ) : (
                <SpendBars
                  label="Gasto por persona"
                  items={data.by_person.map((item) => ({ ...item, key: item.id }))}
                  currency={currency}
                />
              )}
            </Card>
            <Card title="Gasto por cuenta">
              {data.by_account.length === 0 ? (
                <p className="muted">No hay gastos en este periodo.</p>
              ) : (
                <SpendBars
                  label="Gasto por cuenta"
                  items={data.by_account.map((item) => ({ ...item, key: item.id }))}
                  currency={currency}
                />
              )}
            </Card>
          </div>
        </div>
        <TrendCard
          trend={data.trend}
          currency={currency}
        />
        <div className="dashboard__grid">
          <BusinessCard
            business={data.business}
            currency={currency}
          />
          <InvoicedCard
            invoiced={data.invoiced}
            currency={currency}
            filtered={filtered}
          />
        </div>
      </div>
    </>
  );
}
