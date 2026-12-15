import { Link } from "react-router";

import { Button } from "../../components/Button";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { formatDateTime } from "../../lib/dates";
import type { AdminUser } from "../../lib/types";
import { UserStatusBadges } from "./UserStatusBadges";

/** Propiedades de UsersTable. */
interface UsersTableProps {
  /** Usuarios a mostrar. */
  users: ReadonlyArray<AdminUser>;
  /** Muestra la columna del cliente. No hace falta en el detalle de un cliente. */
  showClient: boolean;
  /** Texto cuando no hay usuarios. */
  empty: string;
  /** Se llama al pulsar «Administrar» en un usuario. */
  onManage: (user: AdminUser) => void;
}

/**
 * Tabla de usuarios del panel: quién es, su estado, si tiene verificación en dos pasos, su
 * último acceso y sus sesiones abiertas. La usan la lista general y el detalle de un cliente.
 */
export function UsersTable({ users, showClient, empty, onManage }: UsersTableProps) {
  const columns: Column<AdminUser>[] = [
    {
      key: "user",
      header: "Usuario",
      render: (user) => (
        <div className="stack stack--tight">
          <span className="table__primary">{user.name}</span>
          <span className="table__secondary">{user.email}</span>
        </div>
      ),
    },
  ];
  if (showClient) {
    columns.push({
      key: "client",
      header: "Cliente",
      render: (user) => <Link to={`/admin/clientes/${user.client_id}`}>{user.client_name}</Link>,
    });
  }
  columns.push(
    {
      key: "status",
      header: "Estado",
      render: (user) => <UserStatusBadges user={user} />,
    },
    {
      key: "two_factor",
      header: "Dos pasos",
      render: (user) => (user.two_factor_enabled ? "Activada" : "No"),
    },
    {
      key: "last_login",
      header: "Último acceso",
      render: (user) => (
        <span className="nowrap">
          {user.last_login_at === null ? "Nunca" : formatDateTime(user.last_login_at)}
        </span>
      ),
    },
    {
      key: "sessions",
      header: "Sesiones",
      align: "right",
      render: (user) => <span className="amount">{user.active_sessions}</span>,
    },
    {
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (user) => (
        <Button
          variant="secondary"
          small
          onClick={() => onManage(user)}
        >
          Administrar
        </Button>
      ),
    },
  );

  return (
    <DataList
      caption="Usuarios"
      columns={columns}
      rows={users}
      rowKey={(user) => user.id}
      empty={empty}
    />
  );
}
