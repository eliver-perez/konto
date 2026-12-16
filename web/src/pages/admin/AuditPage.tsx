import { useCallback, useState } from "react";

import { AuditChanges } from "../../components/AuditChanges";
import { ErrorState } from "../../components/ErrorState";
import { Field } from "../../components/Field";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { Notice } from "../../components/Notice";
import { SearchForm } from "../../components/SearchForm";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { usePagedList } from "../../hooks/usePagedList";
import { formatDateTime, startOfLocalDay } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import { NO_VALUE } from "../../lib/format";
import { AUDIT_CATEGORY_LABELS, auditActionLabel } from "../../lib/labels";
import type { AuditCategory, AuditItem } from "../../lib/types";

/** Grupos de acciones por los que se puede filtrar, en el orden de la lista. */
const CATEGORIES: ReadonlyArray<AuditCategory> = [
  "",
  "auth",
  "client",
  "user",
  "superadmin",
  "catalog",
  "mail",
];

/** Opciones del filtro por tipo de acción. */
const CATEGORY_OPTIONS: ReadonlyArray<SelectOption<AuditCategory>> = CATEGORIES.map((value) => ({
  value,
  label: AUDIT_CATEGORY_LABELS[value],
}));

/** Columnas de la tabla de la bitácora. */
const COLUMNS: ReadonlyArray<Column<AuditItem>> = [
  {
    key: "when",
    card: "aside",
    header: "Fecha",
    render: (item) => <span className="nowrap">{formatDateTime(item.created_at)}</span>,
  },
  {
    key: "action",
    card: "title",
    header: "Acción",
    render: (item) => (
      <div className="stack stack--tight">
        <span className="table__primary">{auditActionLabel(item.action)}</span>
        <code className="table__secondary">{item.action}</code>
      </div>
    ),
  },
  {
    key: "actor",
    header: "Quién",
    render: (item) =>
      item.actor_id === "" ? (
        NO_VALUE
      ) : (
        <div className="stack stack--tight table__person">
          <span>{item.actor_name}</span>
          <span className="table__secondary">{item.actor_email}</span>
        </div>
      ),
  },
  {
    key: "target",
    header: "Sobre",
    render: (item) => (
      <div className="stack stack--tight">
        <span>{item.target === "" ? NO_VALUE : item.target}</span>
        {item.client_name !== "" && <span className="table__secondary">{item.client_name}</span>}
      </div>
    ),
  },
  {
    key: "ip",
    header: "Dirección IP",
    render: (item) => (item.ip === "" ? NO_VALUE : item.ip),
  },
  {
    key: "detail",
    header: "Detalle",
    render: (item) => (
      <AuditChanges
        before={item.before}
        after={item.after}
      />
    ),
  },
];

/**
 * Bitácora de plataforma (secciones 14 y 16): accesos, cambios a clientes, usuarios y al
 * catálogo y acciones de los superadministradores, de lo más reciente a lo más antiguo. No incluye la
 * bitácora financiera de los clientes.
 *
 * Los días del filtro se interpretan en la zona horaria del navegador y se mandan al
 * servidor como instantes.
 */
export function AuditPage() {
  const [category, setCategory] = useState<AuditCategory>("");
  const [search, setSearch] = useState("");
  const [fromDay, setFromDay] = useState("");
  const [toDay, setToDay] = useState("");

  const fetchPage = useCallback(
    (cursor: string) =>
      endpoints.listAudit(
        {
          category,
          q: search,
          from: startOfLocalDay(fromDay),
          // El límite final se excluye: es el inicio del día siguiente al elegido.
          to: startOfLocalDay(toDay, 1),
        },
        cursor,
      ),
    [category, search, fromDay, toDay],
  );
  const list = usePagedList(fetchPage);
  const reversed = fromDay !== "" && toDay !== "" && fromDay > toDay;

  return (
    <div className="stack">
      <h2>Bitácora de plataforma</h2>
      <SearchForm
        label="Buscar"
        placeholder="Nombre, correo o cliente"
        onSearch={setSearch}
      >
        <SelectField
          label="Tipo"
          value={category}
          options={CATEGORY_OPTIONS}
          onValueChange={setCategory}
        />
        <Field
          label="Desde"
          type="date"
          value={fromDay}
          onValueChange={setFromDay}
        />
        <Field
          label="Hasta"
          type="date"
          value={toDay}
          onValueChange={setToDay}
        />
      </SearchForm>
      {reversed && (
        <Notice tone="warning">
          La fecha inicial es posterior a la final: no habrá resultados.
        </Notice>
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
          caption="Bitácora de plataforma"
          columns={COLUMNS}
          rows={list.items}
          rowKey={(item) => item.id}
          empty="No hay registros que coincidan con los filtros."
        />
      )}
      <LoadMore
        hasMore={list.hasMore}
        loadingMore={list.loadingMore}
        error={list.moreError?.message ?? null}
        onLoadMore={list.loadMore}
      />
    </div>
  );
}
