import { useState } from "react";

import { Button } from "../../components/Button";
import { Notice } from "../../components/Notice";

/** Propiedades de InvitationLinkNotice. */
interface InvitationLinkNoticeProps {
  /** Enlace de invitación recién generado. */
  link: string;
  /** Nombre de quien recibe la invitación. */
  name: string;
}

/** Resultado del intento de copiar el enlace. */
type CopyResult = "idle" | "copied" | "failed";

/**
 * Muestra el enlace de una invitación reenviada cuando no hay servidor de correo (D-049), con
 * un botón para copiarlo. El servidor solo lo entrega esta vez: la base guarda su huella, no el
 * enlace. Si se pierde, se reenvía la invitación y sale otro.
 */
export function InvitationLinkNotice({ link, name }: InvitationLinkNoticeProps) {
  const [copy, setCopy] = useState<CopyResult>("idle");

  /** Copia el enlace al portapapeles. */
  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(link);
      setCopy("copied");
    } catch {
      // El navegador puede negar el portapapeles: el enlace sigue a la vista para copiarlo a mano.
      setCopy("failed");
    }
  };

  return (
    <div className="stack">
      <Notice
        tone="warning"
        title="No hay servidor de correo: copia el enlace"
      >
        Házselo llegar a {name} por un medio seguro. Sirve una sola vez y vence en 48 horas. No se
        vuelve a mostrar: si se pierde, reenvía la invitación y se generará otro.
      </Notice>
      <code
        className="invitation-link"
        aria-label="Enlace de invitación"
      >
        {link}
      </code>
      <div className="cluster">
        <Button
          variant="secondary"
          onClick={handleCopy}
        >
          Copiar enlace
        </Button>
        {copy === "copied" && (
          <span
            className="small"
            role="status"
          >
            Enlace copiado.
          </span>
        )}
        {copy === "failed" && (
          <span
            className="small"
            role="status"
          >
            No se pudo copiar: selecciónalo y cópialo a mano.
          </span>
        )}
      </div>
    </div>
  );
}
