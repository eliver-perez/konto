import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { PageHeader } from "../../components/PageHeader";
import { useLoad } from "../../hooks/useLoad";
import * as endpoints from "../../lib/endpoints";
import { useSession } from "../../session/SessionContext";
import { ClientSpacesCard } from "./ClientSpacesCard";
import { ClientUsersCard } from "./ClientUsersCard";
import { RequireTwoFactorCard } from "./RequireTwoFactorCard";

/**
 * Configuración del cliente (sección 15.3), para su titular: sus espacios, sus usuarios y
 * la opción de exigirles la verificación en dos pasos.
 */
export function ClientSettingsPage() {
  const { session } = useSession();
  const client = useLoad(endpoints.fetchOwnClient);

  return (
    <div className="page">
      <PageHeader
        title="Configuración del cliente"
        lead={client.data?.name ?? session.client?.name}
      />
      {client.error !== null && (
        <ErrorState
          message={client.error.message}
          onRetry={client.reload}
        />
      )}
      {client.data === null && client.loading && <Loading />}
      {client.data !== null && (
        <>
          <ClientSpacesCard defaultTimezone={client.data.timezone} />
          <ClientUsersCard
            client={client.data}
            onChanged={client.reload}
          />
          <RequireTwoFactorCard
            client={client.data}
            onChanged={client.replace}
          />
        </>
      )}
    </div>
  );
}
