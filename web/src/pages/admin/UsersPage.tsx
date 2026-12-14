import { useCallback, useState } from "react";

import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { SearchForm } from "../../components/SearchForm";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { usePagedList } from "../../hooks/usePagedList";
import * as endpoints from "../../lib/endpoints";
import type { AdminUser, UserFilter, UserStatus } from "../../lib/types";
import { UserDialog } from "./UserDialog";
import { UsersTable } from "./UsersTable";

/** Opciones del filtro por estado. */
const STATUS_OPTIONS: ReadonlyArray<SelectOption<UserStatus | "">> = [
  { value: "", label: "Todos" },
  { value: "active", label: "Activos" },
  { value: "invited", label: "Invitados" },
  { value: "disabled", label: "Desactivados" },
];

/**
 * Usuarios del panel (sección 16): búsqueda en toda la plataforma y, por cada usuario, las
 * operaciones de desactivar o reactivar, cerrar sesiones, restablecer la verificación en
 * dos pasos, reenviar la invitación y desbloquear.
 */
export function UsersPage() {
  const [filter, setFilter] = useState<UserFilter>({ q: "", status: "" });
  const fetchPage = useCallback((cursor: string) => endpoints.listUsers(filter, cursor), [filter]);
  const list = usePagedList(fetchPage);
  const [managed, setManaged] = useState<AdminUser | null>(null);

  /** Sustituye en la lista al usuario que cambió, sin volver a pedirla. */
  const handleUserChanged = (user: AdminUser) => {
    list.updateItems((items) =>
      items.map((existing) => (existing.id === user.id ? user : existing)),
    );
  };

  return (
    <div className="stack">
      <h2>Usuarios</h2>
      <SearchForm
        label="Buscar"
        placeholder="Nombre o correo"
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
        <UsersTable
          users={list.items}
          showClient
          empty="No hay usuarios que coincidan con la búsqueda."
          onManage={setManaged}
        />
      )}
      <LoadMore
        hasMore={list.hasMore}
        loadingMore={list.loadingMore}
        error={list.moreError?.message ?? null}
        onLoadMore={list.loadMore}
      />
      {managed !== null && (
        <UserDialog
          user={managed}
          onClose={() => setManaged(null)}
          onChanged={handleUserChanged}
        />
      )}
    </div>
  );
}
