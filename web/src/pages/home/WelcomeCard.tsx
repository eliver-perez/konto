import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { NoSpace } from "../../components/NoSpace";
import { spaceRoleLabel } from "../../lib/labels";
import { useSession } from "../../session/SessionContext";
import { useSpaces } from "../../spaces/SpaceContext";

/**
 * Saludo de Inicio. Con un espacio abierto dice cuál es y con qué rol, y deja a la mano los
 * accesos rápidos del tablero (sección 12.5): capturar un gasto, subir un estado de cuenta y la
 * bandeja «Por identificar»; quien solo consulta no los ve, porque no puede usarlos. Sin espacio
 * explica qué puede hacer mientras tanto.
 */
export function WelcomeCard() {
  const { session } = useSession();
  const { current, loading, error, reload } = useSpaces();
  const user = session.user;
  const firstName = user?.name.split(" ")[0] ?? "";
  const quickLinks = current !== null && current.role !== "viewer";
  // Sin ningún enlace no se dibuja la franja: sería un punto de referencia vacío.
  const anyLink = quickLinks || current === null || user?.is_superadmin === true;

  return (
    <Card title={firstName === "" ? "Te damos la bienvenida" : `Hola, ${firstName}`}>
      {current !== null && (
        <p>
          Estás en el espacio <strong>{current.name}</strong>, con el rol de{" "}
          <strong>{spaceRoleLabel(current.role)}</strong>.
        </p>
      )}
      {current === null && error !== null && (
        <ErrorState
          message={error.message}
          onRetry={reload}
        />
      )}
      {current === null && error === null && !loading && session.client !== null && <NoSpace />}
      {current === null && (
        <p className="muted">
          Mientras tanto puedes cuidar tu acceso: cambia tu contraseña, activa la verificación en
          dos pasos y revisa tus sesiones abiertas.
        </p>
      )}
      {anyLink && (
        <nav
          className="cluster"
          aria-label="Accesos rápidos"
        >
          {quickLinks && (
            <>
              <ButtonLink to="/capturar">Capturar gasto</ButtonLink>
              <ButtonLink
                to="/importaciones"
                variant="secondary"
              >
                Subir estado de cuenta
              </ButtonLink>
              <ButtonLink
                to="/por-identificar"
                variant="secondary"
              >
                Por identificar
              </ButtonLink>
            </>
          )}
          {current === null && <ButtonLink to="/cuenta">Ir a Mi cuenta</ButtonLink>}
          {user?.is_superadmin && (
            <ButtonLink
              to="/admin"
              variant="secondary"
            >
              Panel de administración
            </ButtonLink>
          )}
        </nav>
      )}
    </Card>
  );
}
