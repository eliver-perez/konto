import { Link } from "react-router";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";

/** Propiedades de CfdiDirectionCard. */
interface CfdiDirectionCardProps {
  /** Quien ve el CFDI puede capturar (Titular o Editor). */
  canCapture: boolean;
  /** Es Titular del espacio: puede agregar el RFC. */
  isOwner: boolean;
  busy: boolean;
  onAnswer: (direction: "issued" | "received") => void;
}

/**
 * La pregunta de un CFDI sin sentido (paso 7 del prompt): ningún RFC del espacio coincide con el
 * emisor ni con el receptor (o coinciden los dos), así que Konto pregunta si se emitió o se recibió.
 * Agregar el RFC del espacio evita la pregunta en las siguientes subidas.
 */
export function CfdiDirectionCard({ canCapture, isOwner, busy, onAnswer }: CfdiDirectionCardProps) {
  return (
    <Card title="¿Lo emitiste o lo recibiste?">
      <div className="stack">
        <p>
          Ningún RFC del espacio coincide con este CFDI. Hasta saber su sentido no cuenta en los
          totales ni se puede ligar.
        </p>
        {canCapture ? (
          <div className="cluster">
            <Button
              busy={busy}
              onClick={() => onAnswer("issued")}
            >
              Lo emití
            </Button>
            <Button
              variant="secondary"
              busy={busy}
              onClick={() => onAnswer("received")}
            >
              Lo recibí
            </Button>
          </div>
        ) : (
          <p className="muted">Lo contesta quien captura en el espacio.</p>
        )}
        {isOwner && (
          <p className="muted">
            Para que Konto lo sepa solo, agrega tu RFC en{" "}
            <Link to="/espacio/rfc">la configuración del espacio</Link>.
          </p>
        )}
      </div>
    </Card>
  );
}
