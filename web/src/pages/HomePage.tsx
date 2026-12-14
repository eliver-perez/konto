import { ButtonLink } from "../components/ButtonLink";
import { Card } from "../components/Card";
import { PageHeader } from "../components/PageHeader";
import { useSession } from "../session/SessionContext";

/**
 * Inicio. En esta etapa todavía no hay cuentas ni movimientos: la pantalla da la bienvenida
 * y dice qué ya se puede hacer. El tablero llega con las etapas financieras.
 */
export function HomePage() {
  const { session } = useSession();
  const user = session.user;
  const firstName = user?.name.split(" ")[0] ?? "";

  return (
    <div className="page">
      <PageHeader
        title="Inicio"
        lead={session.client?.name}
      />
      <Card title={firstName === "" ? "Te damos la bienvenida" : `Hola, ${firstName}`}>
        <p>
          Tu cuenta está lista. Aquí verás tu tablero con cuentas, tarjetas y fugas de dinero cuando
          esas secciones estén disponibles.
        </p>
        <p className="muted">
          Por ahora puedes cuidar tu acceso: cambia tu contraseña, activa la verificación en dos
          pasos y revisa tus sesiones abiertas.
        </p>
        <div className="cluster">
          <ButtonLink to="/cuenta">Ir a Mi cuenta</ButtonLink>
          {user?.is_superadmin && (
            <ButtonLink
              to="/admin"
              variant="secondary"
            >
              Panel de administración
            </ButtonLink>
          )}
        </div>
      </Card>
    </div>
  );
}
