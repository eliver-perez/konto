import { ButtonLink } from "../components/ButtonLink";
import { Card } from "../components/Card";
import { PageHeader } from "../components/PageHeader";
import { settingsSections } from "../navigation";
import { useSession } from "../session/SessionContext";
import { useSpaces } from "../spaces/SpaceContext";
import { CardPayments } from "./home/CardPayments";
import { Dashboard } from "./home/Dashboard";
import { FixedCard } from "./home/FixedCard";
import { WelcomeCard } from "./home/WelcomeCard";

/**
 * Inicio: el saludo con los accesos rápidos y, con un espacio abierto, el tablero principal
 * (sección 12.5). Arriba va lo que no depende de los filtros (los pagos de tarjeta por hacer y
 * los compromisos fijos del mes); debajo, los filtros globales y todo lo que filtran. Al final,
 * la configuración que le toca al usuario.
 */
export function HomePage() {
  const { session } = useSession();
  const { current } = useSpaces();
  const settings = settingsSections(session.user, current);

  return (
    <div className="page">
      <PageHeader
        title="Inicio"
        lead={session.client?.name}
      />
      <WelcomeCard />
      {current !== null && (
        <div className="dashboard__grid">
          <CardPayments
            key={`pagos-${current.id}`}
            space={current}
          />
          <FixedCard
            key={`fijos-${current.id}`}
            space={current}
          />
        </div>
      )}
      {current !== null && (
        <Dashboard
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
