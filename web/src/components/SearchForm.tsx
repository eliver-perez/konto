import { type ReactNode, useState } from "react";

import { Button } from "./Button";
import { Field } from "./Field";
import { Form } from "./Form";

/** Propiedades de SearchForm. */
interface SearchFormProps {
  /** Etiqueta del campo de búsqueda. */
  label: string;
  /** Ejemplo de lo que se puede buscar. */
  placeholder?: string;
  /** Texto con el que arranca el campo, por ejemplo la búsqueda que ya trae la dirección. */
  initialText?: string;
  /** Se llama con el texto, ya recortado, al pulsar «Buscar» o Enter. */
  onSearch: (text: string) => void;
  /** Otros filtros de la lista, que se muestran junto al campo de búsqueda. */
  children?: ReactNode;
}

/**
 * Barra de filtros de una lista: un campo de búsqueda y, si hacen falta, otros filtros. La
 * búsqueda se manda al enviar el formulario, no con cada tecla, para no pedir la lista una
 * vez por letra.
 */
export function SearchForm({
  label,
  placeholder,
  initialText = "",
  onSearch,
  children,
}: SearchFormProps) {
  const [text, setText] = useState(initialText);
  return (
    <Form
      className="toolbar"
      onSubmit={() => onSearch(text.trim())}
    >
      <Field
        label={label}
        type="search"
        value={text}
        onValueChange={setText}
        placeholder={placeholder}
        maxLength={100}
      />
      {children}
      <Button
        type="submit"
        variant="secondary"
      >
        Buscar
      </Button>
    </Form>
  );
}
