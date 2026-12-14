/** Propiedades de Spinner. */
interface SpinnerProps {
  /** Tamaño grande para las pantallas de espera. */
  large?: boolean;
}

/**
 * Círculo que gira mientras algo carga. Es solo decorativo: el texto que lo acompaña es el
 * que avisa a los lectores de pantalla.
 */
export function Spinner({ large = false }: SpinnerProps) {
  return (
    <span
      className={large ? "spinner spinner--large" : "spinner"}
      aria-hidden="true"
    />
  );
}
