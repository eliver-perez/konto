import { useCallback, useMemo, useState } from "react";

import { AuditChanges } from "../../components/AuditChanges";
import { ErrorState } from "../../components/ErrorState";
import { Field } from "../../components/Field";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { usePagedList } from "../../hooks/usePagedList";
import { formatDateTime, startOfDayInZone } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import { NO_VALUE } from "../../lib/format";
import { auditActionLabel, SPACE_AUDIT_ACTIONS, SPACE_AUDIT_ENTITIES } from "../../lib/labels";
import { timezoneLabel } from "../../lib/timezones";
import type { AuditItem } from "../../lib/types";
import { useCurrentSpace } from "../../spaces/SpaceContext";

/** Opciones del filtro por tipo de entidad. */
const ENTITY_OPTIONS: ReadonlyArray<SelectOption<string>> = [
  { value: "", label: "Todos" },
  ...SPACE_AUDIT_ENTITIES,
];

/**
 * Opciones del filtro por acción. Con un tipo de entidad elegido solo se ofrecen sus
 * acciones (las acciones se llaman «entidad.acción»).
 */
function actionOptions(entity: string): SelectOption<string>[] {
  const actions = SPACE_AUDIT_ACTIONS.filter(
    (action) => entity === "" || action.startsWith(`${entity}.`),
  );
  return [
    { value: "", label: "Todas" },
    ...actions.map((action) => ({ value: action, label: auditActionLabel(action) })),
  ];
}

/**
 * Bitácora del espacio abierto (sección 14), para su Titular: quién cambió qué, con el antes
 * y el después, de lo más reciente a lo más antiguo. Se filtra por fecha, usuario, tipo de
 * entidad y acción.
 *
 * Las fechas se muestran en la zona horaria del espacio, y los días del filtro son días de
 * esa zona, no del navegador (sección 3.5): así dos personas en ciudades distintas ven lo
 * mismo.
 */
export function SpaceAuditPage() {
  const space = useCurrentSpace();
  const [fromDay, setFromDay] = useState("");
  const [toDay, setToDay] = useState("");
  const [userId, setUserId] = useState("");
  const [entity, setEntity] = useState("");
  const [action, setAction] = useState("");

  // Los usuarios del cliente, para el filtro «Usuario» y para escribir sus nombres en el
  // detalle. Si no se pueden leer, la bitácora se muestra igual, sin ese filtro.
  const loadUsers = useCallback(() => endpoints.listMembers(space.id), [space.id]);
  const users = useLoad(loadUsers);
  const userNames = useMemo(() => {
    const names = new Map<string, string>();
    for (const user of [...(users.data?.members ?? []), ...(users.data?.candidates ?? [])]) {
      names.set(user.user_id, user.name);
    }
    return names;
  }, [users.data]);
  const userOptions = useMemo<SelectOption<string>[]>(() => {
    const options = Array.from(userNames, ([value, label]) => ({ value, label }));
    options.sort((a, b) => a.label.localeCompare(b.label, "es"));
    return [{ value: "", label: "Todos" }, ...options];
  }, [userNames]);

  const fetchPage = useCallback(
    (cursor: string) =>
      endpoints.listSpaceAudit(
        space.id,
        {
          from: startOfDayInZone(fromDay, space.timezone),
          // El límite final se excluye: es el inicio del día siguiente al elegido.
          to: startOfDayInZone(toDay, space.timezone, 1),
          user_id: userId,
          entity,
          action,
        },
        cursor,
      ),
    [space.id, space.timezone, fromDay, toDay, userId, entity, action],
  );
  const list = usePagedList(fetchPage);
  const reversed = fromDay !== "" && toDay !== "" && fromDay > toDay;

  /** Cambia el tipo de entidad y quita la acción elegida si no es de ese tipo. */
  const handleEntity = (value: string) => {
    setEntity(value);
    if (value !== "" && !action.startsWith(`${value}.`)) {
      setAction("");
    }
  };

  const columns: ReadonlyArray<Column<AuditItem>> = [
    {
      key: "when",
      card: "aside",
      header: "Fecha",
      render: (item) => (
        <span className="nowrap">{formatDateTime(item.created_at, space.timezone)}</span>
      ),
    },
    {
      key: "action",
      card: "title",
      header: "Acción",
      render: (item) => <span className="table__primary">{auditActionLabel(item.action)}</span>,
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
      render: (item) => (item.target === "" ? NO_VALUE : item.target),
    },
    {
      key: "detail",
      header: "Antes → después",
      render: (item) => (
        <AuditChanges
          before={item.before}
          after={item.after}
          timeZone={space.timezone}
          userNames={userNames}
        />
      ),
    },
    {
      key: "ip",
      header: "Dirección IP",
      render: (item) => (item.ip === "" ? NO_VALUE : item.ip),
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title="Bitácora"
        lead={`${space.name} · fechas en la zona horaria del espacio: ${timezoneLabel(space.timezone)}`}
      />
      <div className="filters">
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
        <SelectField
          label="Usuario"
          value={userId}
          options={userOptions}
          onValueChange={setUserId}
        />
        <SelectField
          label="Tipo"
          value={entity}
          options={ENTITY_OPTIONS}
          onValueChange={handleEntity}
        />
        <SelectField
          label="Acción"
          value={action}
          options={actionOptions(entity)}
          onValueChange={setAction}
        />
      </div>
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
          caption="Bitácora del espacio"
          columns={columns}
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
