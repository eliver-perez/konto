import { useState } from "react";

import { Button } from "./Button";
import { Notice } from "./Notice";

/** Propiedades de RecoveryCodesList. */
interface RecoveryCodesListProps {
  /** Códigos recién generados. */
  codes: ReadonlyArray<string>;
}

/** Resultado del intento de copiar los códigos. */
type CopyResult = "idle" | "copied" | "failed";

/**
 * Muestra los códigos de recuperación recién generados, con un botón para copiarlos. El
 * servidor solo los entrega esta vez: después ya no se pueden volver a ver.
 */
export function RecoveryCodesList({ codes }: RecoveryCodesListProps) {
  const [copy, setCopy] = useState<CopyResult>("idle");

  /** Copia los códigos al portapapeles, uno por renglón. */
  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(codes.join("\n"));
      setCopy("copied");
    } catch {
      // El navegador puede negar el portapapeles: los códigos siguen a la vista para
      // copiarlos a mano.
      setCopy("failed");
    }
  };

  return (
    <div className="stack">
      <Notice
        tone="warning"
        title="Guarda estos códigos en un lugar seguro"
      >
        Cada código sirve una sola vez para entrar si no tienes tu teléfono. No se vuelven a
        mostrar.
      </Notice>
      <ul
        className="recovery-codes"
        aria-label="Códigos de recuperación"
      >
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className="cluster">
        <Button
          variant="secondary"
          onClick={handleCopy}
        >
          Copiar códigos
        </Button>
        {copy === "copied" && (
          <span
            className="small"
            role="status"
          >
            Códigos copiados.
          </span>
        )}
        {copy === "failed" && (
          <span
            className="small"
            role="status"
          >
            No se pudieron copiar: selecciónalos y cópialos a mano.
          </span>
        )}
      </div>
    </div>
  );
}
