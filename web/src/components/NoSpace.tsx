import { useSession } from "../session/SessionContext";
import { ButtonLink } from "./ButtonLink";
import { Notice } from "./Notice";

/**
 * Aviso para quien no tiene ningún espacio abierto. Al titular del cliente le dice dónde
 * crear el primero; a los demás, que el acceso se los da el titular de su cliente.
 */
export function NoSpace() {
  const { session } = useSession();
  if (session.client === null) {
    return (
      <Notice title="Tu cuenta no tiene espacios">
        Los espacios pertenecen a un cliente y tu cuenta no es de ninguno.
      </Notice>
    );
  }
  if (session.user?.is_client_owner === true) {
    return (
      <Notice title="Tu cliente todavía no tiene espacios en uso">
        <div className="stack stack--tight">
          <p>
            Un espacio reúne las cuentas y los movimientos de una casa o de un negocio. Crea el
            primero para empezar.
          </p>
          <div>
            <ButtonLink
              to="/cliente"
              small
            >
              Ir a la configuración del cliente
            </ButtonLink>
          </div>
        </div>
      </Notice>
    );
  }
  return (
    <Notice title="Todavía no tienes acceso a ningún espacio">
      El titular de tu cliente puede darte un rol en uno de sus espacios.
    </Notice>
  );
}
