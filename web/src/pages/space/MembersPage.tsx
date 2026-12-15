import { useCallback, useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { NO_VALUE } from "../../lib/format";
import { spaceRoleLabel } from "../../lib/labels";
import type { MemberList, SpaceMember } from "../../lib/types";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { MemberAddDialog } from "./MemberAddDialog";
import { MemberRoleDialog } from "./MemberRoleDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "add" }
  | { kind: "role"; member: SpaceMember }
  | { kind: "remove"; member: SpaceMember }
  | null;

/**
 * Dice si a un miembro se le puede cambiar o quitar el rol desde esta pantalla. Al titular
 * del cliente no (siempre es Titular), y a quien tiene el rol Titular solo se lo cambia el
 * titular del cliente (sección 6.2).
 */
function canChange(member: SpaceMember, list: MemberList): boolean {
  if (member.is_client_owner) {
    return false;
  }
  return list.can_grant_owner || member.role !== "owner";
}

/**
 * Miembros y roles del espacio abierto (secciones 6.2 y 15.3), para su Titular: quién tiene
 * rol, con cuál y qué persona del espacio le corresponde. Aquí se agrega a los usuarios del
 * cliente, se les cambia el rol y se les quita.
 */
export function MembersPage() {
  const space = useCurrentSpace();
  const loadMembers = useCallback(() => endpoints.listMembers(space.id), [space.id]);
  const members = useLoad(loadMembers);
  // Las personas solo hacen falta para ofrecer, al agregar a alguien, las que no tienen
  // usuario. Si no se pueden leer, esa opción simplemente no se ofrece.
  const loadPeople = useCallback(() => endpoints.listPeople(space.id), [space.id]);
  const people = useLoad(loadPeople);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const removal = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer miembros y personas. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    members.reload();
    people.reload();
  };

  /** Quita del espacio al miembro que se está confirmando. */
  const handleRemove = (member: SpaceMember) => {
    void removal.run(async () => {
      await endpoints.removeMember(space.id, member.user_id);
      handleDone(`${member.name} ya no tiene acceso a este espacio.`);
    });
  };

  const list = members.data;
  if (list === null) {
    return members.error !== null ? (
      <ErrorState
        message={members.error.message}
        onRetry={members.reload}
      />
    ) : (
      <Loading />
    );
  }

  // A quien tiene el acceso revocado no se le puede dar un rol.
  const candidates = list.candidates.filter((candidate) => candidate.status !== "disabled");
  const unlinkedPeople = (people.data?.items ?? []).filter(
    (person) => person.user_id === "" && person.archived_at === null,
  );

  const columns: ReadonlyArray<Column<SpaceMember>> = [
    {
      key: "user",
      header: "Usuario",
      render: (member) => (
        <div className="stack stack--tight table__person">
          <span className="cluster cluster--tight">
            <span className="table__primary">{member.name}</span>
            {member.status === "invited" && <Badge tone="warning">Invitado</Badge>}
            {member.status === "disabled" && <Badge tone="negative">Acceso revocado</Badge>}
          </span>
          <span className="table__secondary">{member.email}</span>
        </div>
      ),
    },
    {
      key: "role",
      header: "Rol",
      render: (member) => (
        <div className="stack stack--tight">
          <span>{spaceRoleLabel(member.role)}</span>
          {member.is_client_owner && <span className="table__secondary">Titular del cliente</span>}
        </div>
      ),
    },
    {
      key: "person",
      header: "Persona",
      render: (member) => (member.person_name === "" ? NO_VALUE : member.person_name),
    },
    {
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (member) =>
        canChange(member, list) && (
          <span className="cluster cluster--tight cluster--end">
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "role", member })}
            >
              Cambiar rol
            </Button>
            <Button
              variant="danger"
              small
              onClick={() => {
                removal.clear();
                setDialog({ kind: "remove", member });
              }}
            >
              Quitar
            </Button>
          </span>
        ),
    },
  ];

  return (
    <div className="stack">
      <div className="cluster cluster--between">
        <h2>Miembros y roles</h2>
        {candidates.length > 0 && (
          <Button onClick={() => setDialog({ kind: "add" })}>Agregar miembro</Button>
        )}
      </div>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {members.error !== null && (
        <ErrorState
          message={members.error.message}
          onRetry={members.reload}
        />
      )}
      {candidates.length === 0 && (
        <p className="muted">
          Todos los usuarios de tu cliente que pueden entrar ya tienen rol en este espacio. El
          titular del cliente puede invitar a más en la configuración del cliente.
        </p>
      )}
      <DataList
        caption="Miembros del espacio"
        columns={columns}
        rows={list.members}
        rowKey={(member) => member.user_id}
        empty="Este espacio no tiene miembros."
      />
      {!list.can_grant_owner && (
        <p className="muted small">El rol Titular solo lo da y lo quita el titular del cliente.</p>
      )}
      {dialog?.kind === "add" && (
        <MemberAddDialog
          spaceId={space.id}
          candidates={candidates}
          unlinkedPeople={unlinkedPeople}
          canGrantOwner={list.can_grant_owner}
          onClose={() => setDialog(null)}
          onAdded={(member) =>
            handleDone(`${member.name} ahora es ${spaceRoleLabel(member.role)} de este espacio.`)
          }
        />
      )}
      {dialog?.kind === "role" && (
        <MemberRoleDialog
          spaceId={space.id}
          member={dialog.member}
          canGrantOwner={list.can_grant_owner}
          onClose={() => setDialog(null)}
          onChanged={(member) =>
            handleDone(`${member.name} ahora es ${spaceRoleLabel(member.role)} de este espacio.`)
          }
        />
      )}
      {dialog?.kind === "remove" && (
        <ConfirmDialog
          title={`Quitar a ${dialog.member.name} del espacio`}
          confirmLabel="Quitar"
          danger
          busy={removal.busy}
          error={removal.error?.message}
          onConfirm={() => handleRemove(dialog.member)}
          onCancel={() => setDialog(null)}
        >
          Dejará de ver este espacio. Su persona y lo que haya capturado se conservan, y sigue
          teniendo su cuenta y sus otros espacios.
        </ConfirmDialog>
      )}
    </div>
  );
}
