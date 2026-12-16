import { useState } from "react";

import { readThemePreference, saveThemePreference, type ThemePreference } from "../lib/theme";

/** Opciones del selector, en el orden en que se muestran. */
const OPTIONS: ReadonlyArray<{ value: ThemePreference; label: string }> = [
  { value: "system", label: "Sistema" },
  { value: "light", label: "Claro" },
  { value: "dark", label: "Oscuro" },
];

/**
 * Selector manual del tema (sección 15.1): seguir al sistema, claro u oscuro. La elección
 * se aplica al momento y se guarda en este navegador.
 */
export function ThemeSelect() {
  const [preference, setPreference] = useState<ThemePreference>(readThemePreference);

  /** Guarda y aplica el tema elegido. */
  const choose = (value: ThemePreference) => {
    saveThemePreference(value);
    setPreference(value);
  };

  return (
    <div
      className="segmented segmented--inline"
      role="group"
      aria-label="Tema"
    >
      {OPTIONS.map((option) => (
        <button
          key={option.value}
          type="button"
          className="segmented__option"
          aria-pressed={preference === option.value}
          onClick={() => choose(option.value)}
        >
          {option.label}
        </button>
      ))}
    </div>
  );
}
