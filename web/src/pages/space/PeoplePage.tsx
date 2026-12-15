import { useCallback, useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PersonColor } from "../../components/PersonColor";
import type { SelectOption } from "../../components/SelectField";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { NO_VALUE } from "../../lib/format";
import type { Person, SpaceMember } from "../../lib/types";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { PersonDialog } from "./PersonDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "create" }
  | { kind: "edit"; person: Person }
  | { kind: "archive"; person: Person }
  | { kind: "restore"; person: Person }
  | null;

/**
 * Arma las opciones de «Usuario ligado» para una persona: los miembros del espacio que
 * todavía no tienen persona y, si la persona ya tiene usuario, ese.
 */
function linkableUsers(
  members: ReadonlyArray<SpaceMember>,
  person: Person | undefined,
): SelectOption<string>[] {
  const options = members
    .filter((member) => member.person_id === "" || member.user_id === person?.user_id)
    .map((member) => ({ value: member.user_id, label: member.name }));
  if (person !== undefined && person.user_id !== "") {
    // Si su usuario ya no es miembro del espacio, se conserva para no perderlo al guardar.
    if (!options.some((option) => option.value === person.user_id)) {
      options.unshift({ value: person.user_id, label: person.user_name });
    }
  }
  return options;
}

/**
 * Personas del espacio abierto (sección 15.3), para su Titular: a quién se le atribuye cada
 * movimiento. Una persona puede tener un usuario ligado o no, y lleva un color para
 * distinguirla en las listas. Archivarla la deja de ofrecer sin borrar nada.
 */
export function PeoplePage() {
  const space = useCurrentSpace();
  const loadPeople = useCallback(() => endpoints.listPeople(space.id), [space.id]);
  const people = useLoad(loadPeople);
  // Los miembros hacen falta para ofrecer a quién ligar. Si no se pueden leer, el campo
  // «Usuario ligado» solo ofrece el que la persona ya tiene.
  const loadMembers = useCallback(() => endpoints.listMembers(space.id), [space.id]);
  const members = useLoad(loadMembers);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer personas y miembros. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    people.reload();
    members.reload();
  };

  /** Archiva o restaura a la persona que se está confirmando. */
  const handleConfirm = (kind: "archive" | "restore", person: Person) => {
    void submit.run(async () => {
      if (kind === "archive") {
        await endpoints.archivePerson(space.id, person.id);
        handleDone(`${person.name} quedó archivada.`);
      } else {
        const restored = await endpoints.restorePerson(space.id, person.id);
        handleDone(`${restored.name} quedó restaurada.`);
      }
    });
  };

  /** Abre un diálogo de confirmación, sin el error de la confirmación anterior. */
  const openConfirm = (kind: "archive" | "restore", person: Person) => {
    submit.clear();
    setDialog({ kind, person });
  };

  const list = people.data;
  if (list === null) {
    return people.error !== null ? (
      <ErrorState
        message={people.error.message}
        onRetry={people.reload}
      />
    ) : (
      <Loading />
    );
  }

  const spaceMembers = members.data?.members ?? [];
  const columns: ReadonlyArray<Column<Person>> = [
    {
      key: "person",
      header: "Persona",
      render: (person) => (
        <span className="cluster cluster--tight">
          <span className="person-name">
            <PersonColor color={person.color} />
            <span className="table__primary">{person.name}</span>
          </span>
          {person.archived_at !== null && <Badge tone="warning">Archivada</Badge>}
        </span>
      ),
    },
    {
      key: "user",
      header: "Usuario ligado",
      render: (person) => (person.user_name === "" ? NO_VALUE : person.user_name),
    },
    {
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (person) =>
        person.archived_at === null ? (
          <span className="cluster cluster--tight cluster--end">
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "edit", person })}
            >
              Editar
            </Button>
            <Button
              variant="danger"
              small
              onClick={() => openConfirm("archive", person)}
            >
              Archivar
            </Button>
          </span>
        ) : (
          <Button
            variant="secondary"
            small
            onClick={() => openConfirm("restore", person)}
          >
            Restaurar
          </Button>
        ),
    },
  ];

  return (
    <div className="stack">
      <div className="cluster cluster--between">
        <h2>Personas</h2>
        <Button onClick={() => setDialog({ kind: "create" })}>Agregar persona</Button>
      </div>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {people.error !== null && (
        <ErrorState
          message={people.error.message}
          onRetry={people.reload}
        />
      )}
      <p className="muted">
        A cada movimiento se le puede poner de quién es. Agrega también a quien no usa Konto, como
        un hijo o un empleado: no necesita usuario.
      </p>
      <DataList
        caption="Personas del espacio"
        columns={columns}
        rows={list.items}
        rowKey={(person) => person.id}
        empty="Este espacio no tiene personas."
      />
      {dialog?.kind === "create" && (
        <PersonDialog
          spaceId={space.id}
          colors={list.colors}
          users={linkableUsers(spaceMembers, undefined)}
          onClose={() => setDialog(null)}
          onSaved={(person) => handleDone(`Se agregó a ${person.name}.`)}
        />
      )}
      {dialog?.kind === "edit" && (
        <PersonDialog
          spaceId={space.id}
          person={dialog.person}
          colors={list.colors}
          users={linkableUsers(spaceMembers, dialog.person)}
          onClose={() => setDialog(null)}
          onSaved={(person) => handleDone(`Los cambios de ${person.name} quedaron guardados.`)}
        />
      )}
      {dialog?.kind === "archive" && (
        <ConfirmDialog
          title={`Archivar a ${dialog.person.name}`}
          confirmLabel="Archivar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => handleConfirm("archive", dialog.person)}
          onCancel={() => setDialog(null)}
        >
          Dejará de ofrecerse al capturar. Lo que ya tiene a su nombre se conserva y puedes
          restaurarla cuando quieras.
        </ConfirmDialog>
      )}
      {dialog?.kind === "restore" && (
        <ConfirmDialog
          title={`Restaurar a ${dialog.person.name}`}
          confirmLabel="Restaurar"
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => handleConfirm("restore", dialog.person)}
          onCancel={() => setDialog(null)}
        >
          Volverá a ofrecerse al capturar, con el mismo nombre y color.
        </ConfirmDialog>
      )}
    </div>
  );
}
