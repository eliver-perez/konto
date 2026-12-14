import { ButtonLink } from "../components/ButtonLink";
import { useDocumentTitle } from "../hooks/useDocumentTitle";

/** Pantalla para las direcciones que no existen o que el usuario no puede ver. */
export function NotFoundPage() {
  useDocumentTitle("Página no encontrada");
  return (
    <div className="message-page">
      <h1>Página no encontrada</h1>
      <p className="muted">La dirección no existe o ya no está disponible.</p>
      <ButtonLink to="/">Ir al inicio</ButtonLink>
    </div>
  );
}
