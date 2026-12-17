import { Button } from "../../components/Button";
import { Card } from "../../components/Card";

/** Propiedades de CfdiIgnoredCard. */
interface CfdiIgnoredCardProps {
  canCapture: boolean;
  busy: boolean;
  onRestore: () => void;
}

/**
 * La tarjeta de movimientos de un CFDI ignorado: no se liga ni cuenta; quien captura lo vuelve a
 * pendiente.
 */
export function CfdiIgnoredCard({ canCapture, busy, onRestore }: CfdiIgnoredCardProps) {
  return (
    <Card title="Movimientos">
      <div className="stack">
        <p>Este CFDI está ignorado: no se liga ni cuenta en los totales.</p>
        {canCapture && (
          <div className="cluster">
            <Button
              variant="secondary"
              busy={busy}
              onClick={onRestore}
            >
              Volver a pendiente
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
