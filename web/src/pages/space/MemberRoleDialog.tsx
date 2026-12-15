import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { SpaceMember } from "../../lib/types";
import { RoleField } from "./RoleField";

/** Propiedades de MemberRoleDialog. */
interface MemberRoleDialogProps {
  /** Espacio del miembro. */
  spaceId: string;
  /** Miembro al que se le cambia el rol. */
  member: SpaceMember;
  /** Quien cambia el rol puede dar el rol Titular. */
  canGrantOwner: boolean;
  /** Se llama al cancelar, o al guardar sin haber cambiado nada. */
  onClose: () => void;
  /** Se llama con el miembro como quedó. */
  onChanged: (member: SpaceMember) => void;
}

/** Diálogo para cambiar el rol de un miembro del espacio. El cambio queda en la bitácora. */
export function MemberRoleDialog({
  spaceId,
  member,
  canGrantOwner,
  onClose,
  onChanged,
}: MemberRoleDialogProps) {
  const [role, setRole] = useState(member.role);
  const submit = useSubmit();

  /** Guarda el rol nuevo. Si no cambió, solo cierra. */
  const handleSubmit = () => {
    if (role === member.role) {
      onClose();
      return;
    }
    void submit.run(async () => {
      onChanged(await endpoints.setMember(spaceId, member.user_id, { role }));
    });
  };

  return (
    <Dialog
      title={`Cambiar el rol de ${member.name}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <RoleField
            value={role}
            onValueChange={setRole}
            canGrantOwner={canGrantOwner}
            error={submit.fields.role}
          />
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
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
