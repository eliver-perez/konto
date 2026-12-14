import type { ApiError } from "../lib/api";
import { Notice } from "./Notice";

/** Propiedades de FormError. */
interface FormErrorProps {
  /** Error de la última operación; null si no hubo. */
  error: ApiError | null;
}

/**
 * Aviso con el error de un formulario o de una operación. El mensaje ya viene en español
 * desde el servidor. En las fallas internas agrega la referencia de la petición, que sirve
 * para buscarla en los registros del servidor.
 */
export function FormError({ error }: FormErrorProps) {
  if (error === null) {
    return null;
  }
  return (
    <Notice tone="error">
      <p>{error.message}</p>
      {error.requestId !== null && <p className="small">Referencia: {error.requestId}</p>}
    </Notice>
  );
}
