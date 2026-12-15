// Zonas horarias que se ofrecen al dar de alta o editar un cliente o un espacio: las de
// México. El servidor acepta cualquier zona conocida; esta lista solo es lo que muestran
// los formularios.

/** Zona horaria de un cliente nuevo. Coincide con la del servidor (platform.DefaultTimezone). */
export const DEFAULT_TIMEZONE = "America/Monterrey";

/** Una zona horaria de la lista. */
export interface TimezoneOption {
  /** Nombre de la zona en la base de datos de zonas horarias (IANA). */
  value: string;
  /** Nombre que se muestra. */
  label: string;
}

/** Zonas horarias de México, del centro hacia las orillas. */
const MEXICO_TIMEZONES: ReadonlyArray<TimezoneOption> = [
  { value: "America/Monterrey", label: "Monterrey (centro)" },
  { value: "America/Mexico_City", label: "Ciudad de México (centro)" },
  { value: "America/Merida", label: "Mérida (centro)" },
  { value: "America/Bahia_Banderas", label: "Bahía de Banderas (centro)" },
  { value: "America/Matamoros", label: "Matamoros (frontera, centro)" },
  { value: "America/Cancun", label: "Cancún (sureste)" },
  { value: "America/Chihuahua", label: "Chihuahua" },
  { value: "America/Ciudad_Juarez", label: "Ciudad Juárez (frontera)" },
  { value: "America/Ojinaga", label: "Ojinaga (frontera)" },
  { value: "America/Mazatlan", label: "Mazatlán (Pacífico)" },
  { value: "America/Hermosillo", label: "Hermosillo (Sonora)" },
  { value: "America/Tijuana", label: "Tijuana (noroeste)" },
];

/**
 * Devuelve las opciones para la lista de zonas horarias. Si el cliente o el espacio ya tiene
 * una zona que no está en la lista, se agrega para no perderla al editar.
 */
export function timezoneOptions(current: string): ReadonlyArray<TimezoneOption> {
  if (current === "" || MEXICO_TIMEZONES.some((zone) => zone.value === current)) {
    return MEXICO_TIMEZONES;
  }
  return [{ value: current, label: current }, ...MEXICO_TIMEZONES];
}

/**
 * Nombre con el que se muestra una zona horaria. Si no es una de las de la lista, devuelve
 * su nombre en la base de datos de zonas horarias.
 */
export function timezoneLabel(zone: string): string {
  return MEXICO_TIMEZONES.find((option) => option.value === zone)?.label ?? zone;
}
