/** Propiedades de PersonColor. */
interface PersonColorProps {
  /** Clave del color de la persona, como la entrega la API («blue», «green»…). */
  color: string;
}

/**
 * Punto con el color de una persona. Es decorativo: el nombre de la persona siempre va
 * escrito a su lado, así que el color nunca es la única señal. Los colores están en
 * theme.css; una clave desconocida se dibuja en gris.
 */
export function PersonColor({ color }: PersonColorProps) {
  return (
    <span
      className={`person-color person-color--${color}`}
      aria-hidden="true"
    />
  );
}
