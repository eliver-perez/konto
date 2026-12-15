import { SelectField, type SelectOption } from "../../components/SelectField";
import { SPACE_ROLE_HINTS, SPACE_ROLE_LABELS, SPACE_ROLES } from "../../lib/labels";
import type { SpaceRole } from "../../lib/types";

/** Propiedades de RoleField. */
interface RoleFieldProps {
  /** Rol elegido. */
  value: SpaceRole;
  /** Se llama con el rol nuevo. */
  onValueChange: (role: SpaceRole) => void;
  /** Se ofrece el rol Titular: solo el titular del cliente puede darlo (sección 6.2). */
  canGrantOwner: boolean;
  /** Mensaje de error del campo. */
  error?: string;
}

/**
 * Lista para elegir el rol de un usuario en un espacio. Debajo explica en una línea qué
 * puede hacer el rol elegido.
 */
export function RoleField({ value, onValueChange, canGrantOwner, error }: RoleFieldProps) {
  const options: ReadonlyArray<SelectOption<SpaceRole>> = SPACE_ROLES.filter(
    (role) => canGrantOwner || role !== "owner",
  ).map((role) => ({ value: role, label: SPACE_ROLE_LABELS[role] }));
  return (
    <SelectField
      label="Rol"
      value={value}
      options={options}
      onValueChange={onValueChange}
      hint={SPACE_ROLE_HINTS[value]}
      error={error}
    />
  );
}
