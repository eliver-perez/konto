import { Notice } from "../../components/Notice";
import type { MailDelivery } from "../../lib/types";

/** Propiedades de MailDeliveryNotice. */
interface MailDeliveryNoticeProps {
  delivery: MailDelivery;
}

/**
 * Aviso del panel sobre la entrega del correo (D-048, D-051). Sin servidor de correo explica
 * que los correos esperan en la cola, cuánto valen y cómo dar de alta a alguien mientras tanto;
 * en desarrollo recuerda que se escriben en una carpeta. Con SMTP no muestra nada.
 */
export function MailDeliveryNotice({ delivery }: MailDeliveryNoticeProps) {
  if (delivery === "smtp") {
    return null;
  }
  if (delivery === "folder") {
    return (
      <Notice title="Modo de desarrollo">
        Los correos no se envían: se escriben en la carpeta de KONTO_MAIL_DIR.
      </Notice>
    );
  }
  return (
    <Notice
      tone="warning"
      title="No hay servidor de correo configurado"
    >
      Los correos esperan en la cola sin gastar intentos y salen cuando se llenan las variables
      KONTO_SMTP_* de config.env y se reinician la API y el worker. Una invitación vale 48 horas, un
      restablecimiento de contraseña 30 minutos y los demás avisos 7 días; después ya no salen.
      Mientras tanto, para dar acceso a alguien usa «Reenviar invitación» en Usuarios: el enlace se
      muestra para copiarlo.
    </Notice>
  );
}
