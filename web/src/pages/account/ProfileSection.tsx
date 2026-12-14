import { Card } from "../../components/Card";
import { useSession } from "../../session/SessionContext";

/**
 * Datos de la cuenta: nombre, correo y organización. En esta etapa son de solo lectura; el
 * nombre y el correo los fija quien invitó al usuario.
 */
export function ProfileSection() {
  const { session } = useSession();
  const user = session.user;
  if (user === null) {
    return null;
  }
  return (
    <Card title="Datos">
      <dl className="details">
        <dt>Nombre</dt>
        <dd>{user.name}</dd>
        <dt>Correo</dt>
        <dd>{user.email}</dd>
        {session.client !== null && (
          <>
            <dt>Organización</dt>
            <dd>{session.client.name}</dd>
          </>
        )}
        {user.is_superadmin && (
          <>
            <dt>Tipo de cuenta</dt>
            <dd>Superadministrador</dd>
          </>
        )}
      </dl>
    </Card>
  );
}
