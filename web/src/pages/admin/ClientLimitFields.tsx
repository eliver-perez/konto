import { Field } from "../../components/Field";
import { SelectField } from "../../components/SelectField";
import { timezoneOptions } from "../../lib/timezones";

/** Máximo de usuarios adicionales de un cliente. Coincide con el del servidor. */
export const MAX_EXTRA_USERS_LIMIT = 50;

/**
 * Convierte el texto del campo de usuarios adicionales en número. Devuelve null si no es
 * un entero dentro del rango permitido.
 */
export function parseExtraUsers(text: string): number | null {
  if (!/^\d{1,3}$/.test(text.trim())) {
    return null;
  }
  const value = Number(text.trim());
  return value <= MAX_EXTRA_USERS_LIMIT ? value : null;
}

/** Mensaje cuando el campo de usuarios adicionales no trae un número válido. */
export const EXTRA_USERS_PROBLEM = `Escribe un número de 0 a ${MAX_EXTRA_USERS_LIMIT}.`;

/** Propiedades de ClientLimitFields. */
interface ClientLimitFieldsProps {
  /** Texto del campo de usuarios adicionales. */
  extraUsers: string;
  onExtraUsersChange: (value: string) => void;
  /** Zona horaria elegida. */
  timezone: string;
  onTimezoneChange: (value: string) => void;
  /** Mensajes de error por campo, con los nombres que usa la API. */
  errors: Record<string, string>;
}

/**
 * Campos que comparten el alta y la edición de un cliente: el límite de usuarios
 * adicionales y la zona horaria.
 */
export function ClientLimitFields({
  extraUsers,
  onExtraUsersChange,
  timezone,
  onTimezoneChange,
  errors,
}: ClientLimitFieldsProps) {
  return (
    <>
      <Field
        label="Usuarios adicionales permitidos"
        type="number"
        value={extraUsers}
        onValueChange={onExtraUsersChange}
        min={0}
        max={MAX_EXTRA_USERS_LIMIT}
        step={1}
        inputMode="numeric"
        hint="Cuántos usuarios puede invitar el titular, además de él."
        error={errors.max_extra_users}
      />
      <SelectField
        label="Zona horaria"
        value={timezone}
        options={timezoneOptions(timezone)}
        onValueChange={onTimezoneChange}
        hint="Con ella se calculan los meses, los cortes y los avisos del cliente."
        error={errors.timezone}
      />
    </>
  );
}
