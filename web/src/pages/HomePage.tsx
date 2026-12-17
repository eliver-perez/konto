import { ButtonLink } from "../components/ButtonLink";
import { Card } from "../components/Card";
import { ErrorState } from "../components/ErrorState";
import { NoSpace } from "../components/NoSpace";
import { PageHeader } from "../components/PageHeader";
import { CardPayments } from "./home/CardPayments";
import { MonthDashboard } from "./home/MonthDashboard";
import { spaceRoleLabel } from "../lib/labels";
import { settingsSections } from "../navigation";
import { useSession } from "../session/SessionContext";
import { useSpaces } from "../spaces/SpaceContext";

/**
 * Inicio: da la bienvenida, dice en qué espacio está el usuario y con qué rol, muestra los pagos
 * de tarjeta pendientes y el tablero provisional del mes (ingresos, gastos y gasto por
 * categoría) y deja a la mano la configuración que le toca. El tablero completo y las fugas llegan en la etapa 8.
 */
export function HomePage() {
  const { session } = useSession();
  const { current, loading, error, reload } = useSpaces();
  const user = session.user;
  const firstName = user?.name.split(" ")[0] ?? "";
  const settings = settingsSections(user, current);

  return (
    <div className="page">
      <PageHeader
        title="Inicio"
        lead={session.client?.name}
      />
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
      {current !== null && (
        <CardPayments
          key={`pagos-${current.id}`}
          space={current}
        />
      )}
      {current !== null && (
        <MonthDashboard
          key={current.id}
          space={current}
        />
      )}
      {settings.length > 0 && (
        <Card title="Configuración">
          <p className="muted">
            Desde aquí administras quién entra, con qué rol, y revisas lo que se ha cambiado.
          </p>
          <div className="cluster">
            {settings.map((section) => (
              <ButtonLink
                key={section.to}
                to={section.to}
                variant="secondary"
              >
                {section.label}
              </ButtonLink>
            ))}
          </div>
        </Card>
      )}
    </div>
  );
}
