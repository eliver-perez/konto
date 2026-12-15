import { useId } from "react";

import { personColorLabel } from "../lib/labels";
import { PersonColor } from "./PersonColor";

/** Propiedades de ColorField. */
interface ColorFieldProps {
  /** Texto de la etiqueta del grupo. */
  label: string;
  /** Clave del color elegido. Vacía es «Automático», si se ofrece. */
  value: string;
  /** Claves de los colores que se pueden elegir, como las entrega la API. */
  colors: ReadonlyArray<string>;
  /** Se llama con la clave del color elegido. */
  onValueChange: (color: string) => void;
  /** Ofrece «Automático»: el servidor elige el color menos usado. */
  allowAutomatic?: boolean;
  /** Mensaje de error del campo. */
  error?: string;
}

/**
 * Selector del color de una persona: una opción por color, con su punto y su nombre
 * escrito, para que no dependa de distinguir los colores. Es un grupo de botones de radio,
 * así que se recorre con las flechas del teclado.
 */
export function ColorField({
  label,
  value,
  colors,
  onValueChange,
  allowAutomatic = false,
  error,
}: ColorFieldProps) {
  const name = useId();
  const options = allowAutomatic ? ["", ...colors] : colors;
  return (
    <fieldset className="field color-field">
      <legend className="field__label">{label}</legend>
      <div className="color-field__options">
        {options.map((color) => (
          <label
            key={color}
            className="color-field__option"
          >
            <input
              type="radio"
              className="color-field__input"
              name={name}
              value={color}
              checked={value === color}
              onChange={() => onValueChange(color)}
            />
            {color !== "" && <PersonColor color={color} />}
            <span>{color === "" ? "Automático" : personColorLabel(color)}</span>
          </label>
        ))}
      </div>
      {error && <p className="field__error">{error}</p>}
    </fieldset>
  );
}
