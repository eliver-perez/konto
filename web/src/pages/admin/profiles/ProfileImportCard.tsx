import { useState } from "react";

import { Button } from "../../../components/Button";
import { Card } from "../../../components/Card";
import { FileField } from "../../../components/FileField";
import { useSubmit } from "../../../hooks/useSubmit";
import { importProfile } from "../../../lib/profileEndpoints";
import type { ProfileImportResult } from "../../../lib/profileTypes";

/** Propiedades de ProfileImportCard. */
interface ProfileImportCardProps {
  onImported: (result: ProfileImportResult) => void;
}

/**
 * Importa el archivo JSON de un perfil (exportado de otro entorno o guardado aparte). Si el banco
 * ya tiene un perfil con ese nombre, sus reglas pasan a ser el borrador; si no, se crea. Nunca se
 * publica solo: hay que probarlo y publicarlo.
 */
export function ProfileImportCard({ onImported }: ProfileImportCardProps) {
  const [file, setFile] = useState<File | null>(null);
  const submit = useSubmit();

  /** Lee el archivo y lo manda al servidor. */
  const handleImport = () => {
    if (file === null) {
      submit.fail({ file: "Elige el archivo JSON del perfil." });
      return;
    }
    void submit.run(async () => {
      let content: unknown;
      try {
        content = JSON.parse(await file.text());
      } catch {
        submit.fail({ file: "El archivo no es un JSON válido." });
        return;
      }
      onImported(await importProfile(content));
    });
  };

  const fieldError =
    submit.fields.file ??
    submit.fields.bank ??
    submit.fields.rules ??
    submit.fields.name ??
    submit.fields.kind;

  return (
    <Card title="Importar un perfil">
      <div className="stack">
        <FileField
          label="Archivo JSON del perfil"
          accept="application/json,.json"
          onFileChange={setFile}
          hint="Queda como borrador: pruébalo y publícalo."
          error={fieldError ?? (submit.error !== null ? submit.error.message : undefined)}
        />
        <div className="cluster">
          <Button
            variant="secondary"
            busy={submit.busy}
            onClick={handleImport}
          >
            Importar
          </Button>
        </div>
      </div>
    </Card>
  );
}
