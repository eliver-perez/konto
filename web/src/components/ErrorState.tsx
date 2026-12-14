import { Button } from "./Button";
import { Notice } from "./Notice";

/** Propiedades de ErrorState. */
interface ErrorStateProps {
  /** Mensaje del error. */
  message: string;
  /** Acción del botón «Reintentar». */
  onRetry?: () => void;
}

/** Aviso de que unos datos no se pudieron cargar, con un botón para volver a intentarlo. */
export function ErrorState({ message, onRetry }: ErrorStateProps) {
  return (
    <div className="stack">
      <Notice tone="error">{message}</Notice>
      {onRetry !== undefined && (
        <div>
          <Button
            variant="secondary"
            onClick={onRetry}
          >
            Reintentar
          </Button>
        </div>
      )}
    </div>
  );
}
