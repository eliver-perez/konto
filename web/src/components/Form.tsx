import type { ReactNode } from "react";

/** Propiedades de Form. */
interface FormProps {
  /** Se llama cuando el usuario envía el formulario (con el botón o con Enter). */
  onSubmit: () => void;
  /** Clase CSS. Por omisión, la que apila los campos en vertical. */
  className?: string;
  children: ReactNode;
}

/**
 * Formulario base. Evita que el navegador recargue la página al enviarlo y apaga los
 * globos de validación del navegador: los mensajes los ponen las pantallas, en español y
 * junto a cada campo.
 */
export function Form({ onSubmit, className = "form", children }: FormProps) {
  return (
    <form
      className={className}
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
    >
      {children}
    </form>
  );
}
