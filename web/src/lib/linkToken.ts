// Los enlaces de invitación y de restablecimiento traen su token en el fragmento de la
// dirección (/invitacion#token=...). El fragmento nunca viaja al servidor ni aparece en sus
// registros: solo lo lee el frontend.

/** Lee el token del fragmento de una dirección. Sin token devuelve una cadena vacía. */
export function readLinkToken(hash: string): string {
  const parameters = new URLSearchParams(hash.replace(/^#/, ""));
  return parameters.get("token") ?? "";
}
