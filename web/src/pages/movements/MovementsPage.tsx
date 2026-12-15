import { useCallback, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { SearchForm } from "../../components/SearchForm";
import type { Column } from "../../components/Table";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useNarrowScreen } from "../../hooks/useNarrowScreen";
import { usePagedList } from "../../hooks/usePagedList";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { listTransactions } from "../../lib/ledgerEndpoints";
import { ledgerNames } from "../../lib/ledgerOptions";
import type { Transaction, TransactionFilter } from "../../lib/ledgerTypes";
import {
  activeFilters,
  EMPTY_FILTER,
  filterParams,
  type MovementListState,
  movementTitle,
  readFilter,
  signedAmount,
} from "../../lib/movements";
import { useSession } from "../../session/SessionContext";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { FilterSummary } from "./FilterSummary";
import { MovementCard } from "./MovementCard";
import { MovementFilterFields } from "./MovementFilterFields";
import { MovementFiltersDialog } from "./MovementFiltersDialog";
import { TransactionDialog } from "./TransactionDialog";
import { TransferDialog } from "./TransferDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog = "filters" | "capture" | "transfer" | null;

/**
 * Lista de movimientos del espacio (sección 15.3): de lo más reciente a lo más antiguo, con
 * búsqueda por texto o importe y filtros por fecha, cuenta, categoría, persona, tipo, negocio
 * o personal, origen y estado. Los filtros viven en la dirección de la página. En escritorio
 * es una tabla con los filtros en línea; en el celular, tarjetas que abren el detalle y los
 * filtros en un panel aparte, con su resumen encima de la lista (punto 17 del prompt).
 */
export function MovementsPage() {
  const space = useCurrentSpace();
  const { session } = useSession();
  const narrow = useNarrowScreen();
  const [params, setParams] = useSearchParams();
  const query = params.toString();
  const filter = useMemo(() => readFilter(new URLSearchParams(query)), [query]);
  const listState: MovementListState = { listSearch: query };
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const canCapture = space.role !== "viewer";

  const fetchPage = useCallback(
    (cursor: string) => listTransactions(space.id, filter, cursor),
    [space.id, filter],
  );
  const list = usePagedList(fetchPage);

  const names = useMemo(
    () => (options.data === null ? new Map<string, string>() : ledgerNames(options.data)),
    [options.data],
  );
  const ownPersonId =
    options.data?.people.find((person) => person.user_id === session.user?.id)?.id ?? "";
  const active = activeFilters(filter, names);

  /** Cambia los filtros en la dirección; la lista se vuelve a pedir desde la primera página. */
  const applyFilter = (next: TransactionFilter) => {
    setParams(filterParams(next), { replace: true });
  };

  /** Cierra el diálogo de captura, avisa y vuelve a leer la lista. */
  const handleSaved = (text: string) => {
    setDialog(null);
    setMessage(text);
    list.reload();
    options.reload();
  };

  const columns: ReadonlyArray<Column<Transaction>> = [
    {
      key: "date",
      header: "Fecha",
      render: (item) => <span className="nowrap">{formatDate(item.date)}</span>,
    },
    {
      key: "description",
      header: "Descripción",
      render: (item) => (
        <span className="cluster cluster--tight">
          <Link
            to={`/movimientos/${item.id}`}
            state={listState}
          >
            {movementTitle(item)}
          </Link>
          {item.status === "to_identify" && <Badge tone="warning">Por identificar</Badge>}
          {item.is_business && <Badge>Negocio</Badge>}
        </span>
      ),
    },
    {
      key: "category",
      header: "Categoría",
      render: (item) => (item.category_name === "" ? NO_VALUE : item.category_name),
    },
    { key: "account", header: "Cuenta", render: (item) => item.account_name },
    {
      key: "person",
      header: "Persona",
      render: (item) => (item.person_name === "" ? NO_VALUE : item.person_name),
    },
    {
      key: "amount",
      header: "Importe",
      align: "right",
      render: (item) => (
        <Money
          cents={signedAmount(item)}
          currency={item.account_currency}
          baseCurrency={space.base_currency}
          colored
        />
      ),
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title="Movimientos"
        lead={space.name}
        actions={
          canCapture ? (
            <>
              <Button onClick={() => setDialog("capture")}>Capturar</Button>
              <Button
                variant="secondary"
                onClick={() => setDialog("transfer")}
              >
                Transferencia
              </Button>
            </>
          ) : undefined
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {options.error !== null && (
        <ErrorState
          message={options.error.message}
          onRetry={options.reload}
        />
      )}
      <SearchForm
        key={filter.q}
        label="Buscar"
        placeholder="Comercio, nota o importe"
        initialText={filter.q}
        onSearch={(text) => applyFilter({ ...filter, q: text })}
      />
      {!narrow && options.data !== null && (
        <div className="filters">
          <MovementFilterFields
            filter={filter}
            options={options.data}
            onChange={(key, value) => applyFilter({ ...filter, [key]: value })}
          />
        </div>
      )}
      {narrow && (
        <div className="movement-filter-bar">
          <Button
            variant="secondary"
            disabled={options.data === null}
            onClick={() => setDialog("filters")}
          >
            {active.length === 0 ? "Filtros" : `Filtros (${active.length})`}
          </Button>
          <FilterSummary
            filters={active}
            onRemove={(key) => applyFilter({ ...filter, [key]: "" })}
            onClear={() => applyFilter({ ...EMPTY_FILTER, q: filter.q })}
          />
        </div>
      )}
      {list.error !== null ? (
        <ErrorState
          message={list.error.message}
          onRetry={list.reload}
        />
      ) : list.loading && list.items.length === 0 ? (
        <Loading />
      ) : (
        <DataList
          caption="Movimientos"
          columns={columns}
          rows={list.items}
          rowKey={(item) => item.id}
          empty={
            active.length > 0 || filter.q !== ""
              ? "No hay movimientos que coincidan con la búsqueda o los filtros."
              : "Todavía no hay movimientos en este espacio."
          }
          renderCard={(item) => (
            <MovementCard
              transaction={item}
              baseCurrency={space.base_currency}
              ownPersonId={ownPersonId}
            />
          )}
          cardLink={(item) => `/movimientos/${item.id}`}
          cardState={listState}
        />
      )}
      <LoadMore
        hasMore={list.hasMore}
        loadingMore={list.loadingMore}
        error={list.moreError?.message ?? null}
        onLoadMore={list.loadMore}
      />
      {dialog === "filters" && options.data !== null && (
        <MovementFiltersDialog
          filter={filter}
          options={options.data}
          onClose={() => setDialog(null)}
          onApply={(next) => {
            setDialog(null);
            applyFilter(next);
          }}
        />
      )}
      {dialog === "capture" && options.data !== null && (
        <TransactionDialog
          space={space}
          options={options.data}
          initialAccountId={filter.account_id}
          onClose={() => setDialog(null)}
          onSaved={() => handleSaved("El movimiento quedó guardado.")}
        />
      )}
      {dialog === "transfer" && options.data !== null && (
        <TransferDialog
          space={space}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={() => handleSaved("La transferencia quedó guardada.")}
        />
      )}
    </div>
  );
}
