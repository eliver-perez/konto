import { useState } from "react";

import { Button } from "../../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../../components/Dialog";
import { Field } from "../../../components/Field";
import { Form } from "../../../components/Form";
import { FormError } from "../../../components/FormError";
import { SelectField } from "../../../components/SelectField";
import { useSubmit } from "../../../hooks/useSubmit";
import type { Bank } from "../../../lib/ledgerTypes";
import { createProfile } from "../../../lib/profileEndpoints";
import type { ProfileDetail, ProfileKind } from "../../../lib/profileTypes";
import { PROFILE_KIND_LABELS } from "./profileText";

/** Propiedades de ProfileCreateDialog. */
interface ProfileCreateDialogProps {
  banks: ReadonlyArray<Bank>;
  onClose: () => void;
  onCreated: (profile: ProfileDetail) => void;
}

/**
 * Alta de un perfil de lectura (sección 10.3): nombre, banco y clase de cuenta. Nace con un
 * borrador de reglas que ya se puede probar y sin publicar, así no lo usa ninguna importación
 * hasta que se ajuste en el probador.
 */
export function ProfileCreateDialog({ banks, onClose, onCreated }: ProfileCreateDialogProps) {
  const [name, setName] = useState("");
  const [bankId, setBankId] = useState("");
  const [kind, setKind] = useState<ProfileKind | "">("");
  const submit = useSubmit();

  /** Da de alta el perfil. */
  const handleSubmit = () => {
    void submit.run(async () => {
      onCreated(await createProfile({ name, bank_id: bankId, kind }));
    });
  };

  return (
    <Dialog
      title="Nuevo perfil de lectura"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <Field
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={120}
            autoComplete="off"
            hint="Por ejemplo «Tarjeta clásica 2026»."
            error={submit.fields.name}
          />
          <SelectField
            label="Banco"
            value={bankId}
            options={[
              { value: "", label: "Elige un banco" },
              ...banks
                .filter((bank) => bank.active)
                .map((bank) => ({ value: bank.id, label: bank.short_name })),
            ]}
            onValueChange={setBankId}
            error={submit.fields.bank_id}
          />
          <SelectField<ProfileKind | "">
            label="Lee estados de cuenta de"
            value={kind}
            options={[
              { value: "", label: "Elige la clase de cuenta" },
              { value: "credit_card", label: PROFILE_KIND_LABELS.credit_card },
              { value: "debit", label: PROFILE_KIND_LABELS.debit },
            ]}
            onValueChange={setKind}
            error={submit.fields.kind}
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
            Crear perfil
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
