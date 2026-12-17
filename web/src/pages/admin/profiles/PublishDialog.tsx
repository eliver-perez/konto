import { useState } from "react";

import { Button } from "../../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../../components/Dialog";
import { Form } from "../../../components/Form";
import { FormError } from "../../../components/FormError";
import { TextAreaField } from "../../../components/TextAreaField";
import type { ApiError } from "../../../lib/api";

/** Propiedades de PublishDialog. */
interface PublishDialogProps {
  /** Versión que se va a publicar. */
  version: number;
  busy: boolean;
  error: ApiError | null;
  fields: Record<string, string>;
  onClose: () => void;
  onPublish: (notes: string) => void;
}

/**
 * Pide las notas de la versión antes de publicar el borrador. Desde ese momento las importaciones
 * nuevas se leen con ella; las anteriores conservan la versión con que se leyeron.
 */
export function PublishDialog({
  version,
  busy,
  error,
  fields,
  onClose,
  onPublish,
}: PublishDialogProps) {
  const [notes, setNotes] = useState("");
  return (
    <Dialog
      title={`Publicar la versión ${version}`}
      onClose={onClose}
      busy={busy}
    >
      <Form
        className="dialog__form"
        onSubmit={() => onPublish(notes)}
      >
        <DialogBody>
          <FormError error={error} />
          {fields.rules !== undefined && <p role="alert">{fields.rules}</p>}
          <p>Las importaciones nuevas de este banco se leerán con estas reglas.</p>
          <TextAreaField
            label="Notas de la versión"
            value={notes}
            onValueChange={setNotes}
            rows={3}
            maxLength={2000}
            hint="Qué cambió, para quien lo revise después."
            error={fields.notes}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={onClose}
          >
            Cancelar
          </Button>
          <Button
            type="submit"
            busy={busy}
          >
            Publicar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
