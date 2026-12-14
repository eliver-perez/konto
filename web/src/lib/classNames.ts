/**
 * Junta nombres de clases CSS y descarta los que no aplican, para escribir clases
 * condicionales sin armar cadenas a mano: classNames("field", invalid && "field--invalid").
 */
export function classNames(...names: Array<string | false | null | undefined>): string {
  return names.filter((name): name is string => typeof name === "string" && name !== "").join(" ");
}
