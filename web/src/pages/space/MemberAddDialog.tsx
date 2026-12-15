import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { MemberCandidate, Person, SpaceMember, SpaceRole } from "../../lib/types";
import { RoleField } from "./RoleField";

/** Propiedades de MemberAddDialog. */
interface MemberAddDialogProps {
  /** Espacio al que se agrega el miembro. */
  spaceId: string;
  /** Usuarios del cliente que todavía no tienen rol en el espacio. No puede venir vacía. */
  candidates: ReadonlyArray<MemberCandidate>;
  /** Personas del espacio que no tienen usuario: se puede ligar una al miembro nuevo. */
  unlinkedPeople: ReadonlyArray<Person>;
  /** Quien agrega puede dar el rol Titular. */
  canGrantOwner: boolean;
  /** Se llama al cancelar. */
  onClose: () => void;
  /** Se llama con el miembro recién agregado. */
  onAdded: (member: SpaceMember) => void;
}

/**
 * Diálogo para dar a un usuario del cliente un rol en el espacio. Al agregarlo, el servidor
 * crea su persona en el espacio; si esa persona ya existía sin usuario (se registró antes de
 * invitarlo), aquí se puede elegir para no duplicarla.
 */
export function MemberAddDialog({
  spaceId,
  candidates,
  unlinkedPeople,
  canGrantOwner,
  onClose,
  onAdded,
}: MemberAddDialogProps) {
  const [userId, setUserId] = useState(candidates[0]?.user_id ?? "");
  // Por omisión, el rol que menos puede: quien agrega lo sube si hace falta.
  const [role, setRole] = useState<SpaceRole>("viewer");
  const [personId, setPersonId] = useState("");
  const submit = useSubmit();

  /** Agrega al usuario elegido con el rol elegido. */
  const handleSubmit = () => {
    void submit.run(async () => {
      const input = personId === "" ? { role } : { role, person_id: personId };
      onAdded(await endpoints.setMember(spaceId, userId, input));
    });
  };

  return (
    <Dialog
      title="Agregar miembro"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <SelectField
            label="Usuario"
            value={userId}
            options={candidates.map((candidate) => ({
              value: candidate.user_id,
              label:
                candidate.status === "invited"
                  ? `${candidate.name} (invitado) · ${candidate.email}`
                  : `${candidate.name} · ${candidate.email}`,
            }))}
            onValueChange={setUserId}
            error={submit.fields.user_id}
          />
          <RoleField
            value={role}
            onValueChange={setRole}
            canGrantOwner={canGrantOwner}
            error={submit.fields.role}
          />
          {unlinkedPeople.length > 0 && (
            <SelectField
              label="Persona"
              value={personId}
              options={[
                { value: "", label: "Crear una persona con su nombre" },
                ...unlinkedPeople.map((person) => ({ value: person.id, label: person.name })),
              ]}
              onValueChange={setPersonId}
              hint="A quién se le atribuyen sus movimientos. Si ya la habías registrado, elígela."
              error={submit.fields.person_id}
            />
          )}
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            disabled={submit.busy}
            onClick={onClose}
          >
            Cancelar
          </Button>
          <Button
            type="submit"
            busy={submit.busy}
          >
            Agregar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
