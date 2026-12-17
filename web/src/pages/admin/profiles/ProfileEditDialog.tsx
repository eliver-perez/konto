import { useState } from "react";

import { Button } from "../../../components/Button";
import { Checkbox } from "../../../components/Checkbox";
import { Dialog, DialogBody, DialogFooter } from "../../../components/Dialog";
import { Field } from "../../../components/Field";
import { Form } from "../../../components/Form";
import { FormError } from "../../../components/FormError";
import { SelectField } from "../../../components/SelectField";
import { TextAreaField } from "../../../components/TextAreaField";
import { useSubmit } from "../../../hooks/useSubmit";
import type { Bank } from "../../../lib/ledgerTypes";
import { updateProfile } from "../../../lib/profileEndpoints";
import type { ProfileDetail, ProfileKind, ProfileUpdate } from "../../../lib/profileTypes";
import { PROFILE_KIND_LABELS } from "./profileText";

/** Propiedades de ProfileEditDialog. */
interface ProfileEditDialogProps {
  profile: ProfileDetail;
  banks: ReadonlyArray<Bank>;
  onClose: () => void;
  onSaved: (profile: ProfileDetail) => void;
}

/**
 * Cambia los datos de un perfil: nombre, banco, clase de cuenta, notas y si está activo. Uno
 * inactivo no se ofrece ni se prueba al importar. El genérico solo cambia sus notas: no tiene
 * banco ni clase y siempre está activo.
 */
export function ProfileEditDialog({ profile, banks, onClose, onSaved }: ProfileEditDialogProps) {
  const [name, setName] = useState(profile.name);
  const [bankId, setBankId] = useState(profile.bank_id ?? "");
  const [kind, setKind] = useState<ProfileKind>(profile.kind ?? "credit_card");
  const [notes, setNotes] = useState(profile.notes);
  const [active, setActive] = useState(profile.active);
  const submit = useSubmit();

  /** Manda solo lo que se puede cambiar de este perfil. */
  const handleSubmit = () => {
    const changes: ProfileUpdate = profile.generic
      ? { notes }
      : { name, bank_id: bankId, kind, notes, active };
    void submit.run(async () => {
      onSaved(await updateProfile(profile.id, changes));
    });
  };

  return (
    <Dialog
      title="Datos del perfil"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          {!profile.generic && (
            <>
              <Field
                label="Nombre"
                value={name}
                onValueChange={setName}
                maxLength={120}
                autoComplete="off"
                error={submit.fields.name}
              />
              <SelectField
                label="Banco"
                value={bankId}
                options={banks.map((bank) => ({ value: bank.id, label: bank.short_name }))}
                onValueChange={setBankId}
                error={submit.fields.bank_id}
              />
              <SelectField<ProfileKind>
                label="Lee estados de cuenta de"
                value={kind}
                options={[
                  { value: "credit_card", label: PROFILE_KIND_LABELS.credit_card },
                  { value: "debit", label: PROFILE_KIND_LABELS.debit },
                ]}
                onValueChange={setKind}
                error={submit.fields.kind}
              />
            </>
          )}
          <TextAreaField
            label="Notas"
            value={notes}
            onValueChange={setNotes}
            rows={4}
            maxLength={2000}
            error={submit.fields.notes}
          />
          {!profile.generic && (
            <Checkbox
              checked={active}
              onCheckedChange={setActive}
            >
              Activo: se ofrece y se prueba al importar
            </Checkbox>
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
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
