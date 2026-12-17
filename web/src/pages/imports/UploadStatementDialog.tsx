import { useCallback, useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { FileField } from "../../components/FileField";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { listImportProfiles, uploadStatement } from "../../lib/importEndpoints";
import type { StatementImport, StatementProfileOption } from "../../lib/importTypes";
import { accountOptions } from "../../lib/ledgerOptions";
import type { Account } from "../../lib/ledgerTypes";

/** Tamaño máximo del PDF (sección 5.6), el mismo que revisa el servidor. */
const MAX_PDF_BYTES = 15 * 1024 * 1024;

/** Propiedades de UploadStatementDialog. */
interface UploadStatementDialogProps {
  spaceId: string;
  /** Cuentas del espacio: se ofrecen las tarjetas y las de débito en uso. */
  accounts: ReadonlyArray<Account>;
  /** Cuenta elegida al abrir (por ejemplo, desde la pantalla de una tarjeta). */
  initialAccountId: string;
  onClose: () => void;
  onUploaded: (item: StatementImport) => void;
}

/** Texto de un perfil en la lista: su nombre con el banco y la versión publicada. */
function profileLabel(profile: StatementProfileOption): string {
  if (profile.generic) {
    return `${profile.name} (cualquier banco; revisa todo)`;
  }
  const bank = profile.bank_name === "" ? "" : ` · ${profile.bank_name}`;
  return `${profile.name}${bank} · v${profile.version}`;
}

/**
 * Subir el PDF de un estado de cuenta (sección 10.1, paso 1): la cuenta (tarjeta o débito), el
 * perfil de lectura (por omisión Konto lo elige según el banco de la cuenta) y el archivo. La
 * importación queda en cola y el worker la lee; se avisa por correo cuando está lista.
 */
export function UploadStatementDialog({
  spaceId,
  accounts,
  initialAccountId,
  onClose,
  onUploaded,
}: UploadStatementDialogProps) {
  const importable = (account: Account) =>
    account.kind === "credit_card" || account.kind === "debit";
  const choices = accountOptions(accounts, "", importable);
  const [accountId, setAccountId] = useState(() =>
    choices.some((option) => option.value === initialAccountId) ? initialAccountId : "",
  );
  const [profileId, setProfileId] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const loadProfiles = useCallback(
    () => listImportProfiles(spaceId, accountId),
    [spaceId, accountId],
  );
  const profiles = useLoad(loadProfiles);
  const submit = useSubmit();

  const profileChoices: SelectOption<string>[] = [
    { value: "", label: "Automático: el del banco de la cuenta o el genérico" },
    ...(profiles.data?.items ?? []).map((profile) => ({
      value: profile.id,
      label: profileLabel(profile),
    })),
  ];

  /** Revisa lo elegido y sube el archivo. */
  const handleSubmit = () => {
    const problems: Record<string, string> = {};
    if (accountId === "") {
      problems.account_id = "Elige la tarjeta o la cuenta de débito del estado de cuenta.";
    }
    if (file === null) {
      problems.file = "Elige el PDF del estado de cuenta.";
    } else if (file.size > MAX_PDF_BYTES) {
      problems.file = "El PDF pasa de 15 MB.";
    }
    if (Object.keys(problems).length > 0 || file === null) {
      submit.fail(problems);
      return;
    }
    void submit.run(async () => {
      onUploaded(await uploadStatement(spaceId, accountId, profileId, file));
    });
  };

  return (
    <Dialog
      title="Subir estado de cuenta"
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
            label="Cuenta"
            value={accountId}
            options={[{ value: "", label: "Elige una cuenta" }, ...choices]}
            onValueChange={(value) => {
              setAccountId(value);
              setProfileId("");
            }}
            error={submit.fields.account_id}
          />
          <SelectField
            label="Perfil de lectura"
            value={profileId}
            options={profileChoices}
            onValueChange={setProfileId}
            hint="Déjalo en automático salvo que Konto no reconozca tu estado de cuenta."
            error={submit.fields.profile_id}
          />
          <FileField
            label="Archivo PDF"
            accept="application/pdf,.pdf"
            onFileChange={setFile}
            hint="Hasta 15 MB y 30 páginas. Se guarda cifrado y se borra 30 días después de confirmar."
            error={submit.fields.file}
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
            Subir
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
