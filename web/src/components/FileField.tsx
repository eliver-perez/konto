import { useId } from "react";

import { describedBy, FieldShell } from "./FieldShell";

/** Propiedades de FileField. */
interface FileFieldProps {
  /** Texto de la etiqueta. */
  label: string;
  /** Tipos que acepta, como en el atributo accept («application/pdf»). */
  accept: string;
  /** Se llama con el archivo elegido (el primero, si son varios), o null si se quitó. */
  onFileChange?: (file: File | null) => void;
  /** Permite elegir varios archivos a la vez. */
  multiple?: boolean;
  /** Se llama con todos los archivos elegidos (lista vacía si se quitaron). */
  onFilesChange?: (files: File[]) => void;
  hint?: string;
  error?: string;
  disabled?: boolean;
}

/**
 * Campo para elegir un archivo (o varios, con multiple), con la misma etiqueta, ayuda y error que
 * los demás campos. El navegador dibuja el botón y el nombre de lo elegido.
 */
export function FileField({
  label,
  accept,
  onFileChange,
  multiple = false,
  onFilesChange,
  hint,
  error,
  disabled,
}: FileFieldProps) {
  const id = useId();

  /** Avisa lo elegido a quien lo pidió: el primer archivo, todos, o los dos. */
  const handleChange = (list: FileList | null) => {
    const files = list === null ? [] : Array.from(list);
    onFileChange?.(files[0] ?? null);
    onFilesChange?.(files);
  };

  return (
    <FieldShell
      id={id}
      label={label}
      hint={hint}
      error={error}
    >
      <input
        id={id}
        type="file"
        className="field__input field__input--file"
        accept={accept}
        multiple={multiple}
        disabled={disabled}
        onChange={(event) => handleChange(event.target.files)}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy(id, hint, error)}
      />
    </FieldShell>
  );
}
