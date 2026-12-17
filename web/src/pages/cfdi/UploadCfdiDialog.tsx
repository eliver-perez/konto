import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { FileField } from "../../components/FileField";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { uploadCfdi } from "../../lib/cfdiEndpoints";
import type { CfdiUploadSummary } from "../../lib/cfdiTypes";
import { CfdiUploadResults } from "./CfdiUploadResults";

/** Archivos que caben en una subida (sección 11), lo mismo que revisa el servidor. */
const MAX_FILES = 200;

/** Tamaño máximo de una subida: 20 MB entre todos los archivos. */
const MAX_UPLOAD_BYTES = 20 * 1024 * 1024;

/** Propiedades de UploadCfdiDialog. */
interface UploadCfdiDialogProps {
  spaceId: string;
  onClose: () => void;
  /** Se llama al cerrar después de una subida, con su resultado. */
  onDone: (summary: CfdiUploadSummary) => void;
}

/**
 * Subir CFDI (paso 6 del prompt de la etapa 7): uno o varios XML, o un ZIP, hasta 200 XML y 20 MB.
 * Después de subir, el mismo diálogo muestra el resultado de cada archivo; al cerrarlo, la lista se
 * vuelve a leer. Los XML se guardan cifrados y no se borran.
 */
export function UploadCfdiDialog({ spaceId, onClose, onDone }: UploadCfdiDialogProps) {
  const [files, setFiles] = useState<File[]>([]);
  const [summary, setSummary] = useState<CfdiUploadSummary | null>(null);
  const submit = useSubmit();

  /** Revisa lo elegido y lo sube. */
  const handleSubmit = () => {
    const size = files.reduce((total, file) => total + file.size, 0);
    if (files.length === 0) {
      submit.fail({ files: "Elige uno o varios XML, o un ZIP." });
      return;
    }
    if (files.length > MAX_FILES) {
      submit.fail({ files: `Sube como máximo ${MAX_FILES} archivos a la vez.` });
      return;
    }
    if (size > MAX_UPLOAD_BYTES) {
      submit.fail({ files: "Los archivos pasan de 20 MB. Súbelos en partes." });
      return;
    }
    void submit.run(async () => {
      setSummary(await uploadCfdi(spaceId, files));
    });
  };

  if (summary !== null) {
    return (
      <Dialog
        title="Resultado de la subida"
        onClose={() => onDone(summary)}
      >
        <DialogBody>
          <CfdiUploadResults summary={summary} />
        </DialogBody>
        <DialogFooter>
          <Button onClick={() => onDone(summary)}>Listo</Button>
        </DialogFooter>
      </Dialog>
    );
  }

  return (
    <Dialog
      title="Subir CFDI"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <FileField
            label="XML o ZIP"
            accept=".xml,.zip,application/xml,text/xml,application/zip"
            multiple
            onFilesChange={setFiles}
            hint="Hasta 200 XML y 20 MB por subida. Se guardan cifrados y no se borran: tienen valor fiscal."
            error={submit.fields.files}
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
