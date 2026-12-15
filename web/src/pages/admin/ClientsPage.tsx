import { useCallback, useState } from "react";
import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { Notice } from "../../components/Notice";
import { SearchForm } from "../../components/SearchForm";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { usePagedList } from "../../hooks/usePagedList";
import { formatInstantDay } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import type { Client, ClientFilter, ClientStatus } from "../../lib/types";
import { ClientCreateDialog } from "./ClientCreateDialog";
import { ClientStatusBadge } from "./ClientStatusBadge";

/** Opciones del filtro por estado. */
const STATUS_OPTIONS: ReadonlyArray<SelectOption<ClientStatus | "">> = [
  { value: "", label: "Todos" },
  { value: "active", label: "Activos" },
  { value: "suspended", label: "Suspendidos" },
];

/** Columnas de la tabla de clientes. */
const COLUMNS: ReadonlyArray<Column<Client>> = [
  {
    key: "name",
    header: "Cliente",
    render: (client) => (
      <Link
        className="table__primary"
        to={`/admin/clientes/${client.id}`}
      >
        {client.name}
      </Link>
    ),
  },
  {
    key: "owner",
    header: "Titular",
    render: (client) => (
      <div className="stack stack--tight">
        <span>{client.owner_name}</span>
        <span className="table__secondary">{client.owner_email}</span>
        {client.owner_status === "invited" && (
          <span>
            <Badge tone="warning">Invitación pendiente</Badge>
          </span>
        )}
      </div>
    ),
  },
  {
    key: "users",
    header: "Usuarios",
    align: "right",
    render: (client) => <span className="amount">{client.user_count}</span>,
  },
  {
    key: "limit",
    header: "Adicionales permitidos",
    align: "right",
    render: (client) => <span className="amount">{client.max_extra_users}</span>,
  },
  {
    key: "status",
    header: "Estado",
    render: (client) => <ClientStatusBadge status={client.status} />,
  },
  {
    key: "created",
    header: "Alta",
    render: (client) => <span className="nowrap">{formatInstantDay(client.created_at)}</span>,
  },
];

/**
 * Clientes del panel (sección 16): la lista con búsqueda y filtro por estado, y el alta de
 * un cliente con su titular. El nombre de cada cliente lleva a su detalle.
 */
export function ClientsPage() {
  const [filter, setFilter] = useState<ClientFilter>({ q: "", status: "" });
  const fetchPage = useCallback(
    (cursor: string) => endpoints.listClients(filter, cursor),
    [filter],
  );
  const list = usePagedList(fetchPage);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<Client | null>(null);

  /** Cierra el diálogo de alta, avisa del resultado y vuelve a cargar la lista. */
  const handleCreated = (client: Client) => {
    setCreating(false);
    setCreated(client);
    list.reload();
  };

  return (
    <div className="stack">
      <div className="cluster cluster--between">
        <h2>Clientes</h2>
        <Button onClick={() => setCreating(true)}>Nuevo cliente</Button>
      </div>
      {created !== null && (
        <Notice tone="success">
          Se creó el cliente «{created.name}» y se envió la invitación a {created.owner_email}.
        </Notice>
      )}
      <SearchForm
        label="Buscar"
        placeholder="Cliente, titular o correo"
        onSearch={(q) => setFilter((current) => ({ ...current, q }))}
      >
        <SelectField
          label="Estado"
          value={filter.status}
          options={STATUS_OPTIONS}
          onValueChange={(status) => setFilter((current) => ({ ...current, status }))}
        />
      </SearchForm>
      {list.error !== null ? (
        <ErrorState
          message={list.error.message}
          onRetry={list.reload}
        />
      ) : list.loading && list.items.length === 0 ? (
        <Loading />
      ) : (
        <DataList
          caption="Clientes"
          columns={COLUMNS}
          rows={list.items}
          rowKey={(client) => client.id}
          empty="No hay clientes que coincidan con la búsqueda."
        />
      )}
      <LoadMore
        hasMore={list.hasMore}
        loadingMore={list.loadingMore}
        error={list.moreError?.message ?? null}
        onLoadMore={list.loadMore}
      />
      {creating && (
        <ClientCreateDialog
          onClose={() => setCreating(false)}
          onCreated={handleCreated}
        />
      )}
    </div>
  );
}
