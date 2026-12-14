// Revisión de una contraseña nueva en el formulario, antes de mandarla. Es una ayuda para
// el usuario: las reglas las aplica el servidor (internal/auth/password.go), que además
// rechaza las contraseñas más usadas.

/** Mínimo de caracteres de una contraseña. Debe coincidir con el del servidor. */
export const MIN_PASSWORD_LENGTH = 10;

/** Texto de ayuda para los campos de contraseña nueva. */
export const PASSWORD_HINT = `Al menos ${MIN_PASSWORD_LENGTH} caracteres. Una frase larga es mejor que una palabra con símbolos.`;

/**
 * Revisa una contraseña nueva y su confirmación. Devuelve los mensajes por campo; vacío si
 * todo está bien.
 *
 * @param password contraseña nueva.
 * @param confirmation la contraseña escrita por segunda vez.
 * @param passwordField nombre del campo de la contraseña nueva en el formulario.
 */
export function checkNewPassword(
  password: string,
  confirmation: string,
  passwordField = "password",
): Record<string, string> {
  const problems: Record<string, string> = {};
  // Se cuentan caracteres y no unidades UTF-16, igual que en el servidor.
  if (Array.from(password).length < MIN_PASSWORD_LENGTH) {
    problems[passwordField] =
      `La contraseña debe tener al menos ${MIN_PASSWORD_LENGTH} caracteres.`;
  }
  if (confirmation !== password) {
    problems.confirmation = "Las contraseñas no coinciden.";
  }
  return problems;
}
