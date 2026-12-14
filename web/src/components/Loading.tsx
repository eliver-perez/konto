import { Spinner } from "./Spinner";

/** Propiedades de Loading. */
interface LoadingProps {
  /** Texto que acompaña al indicador. */
  label?: string;
}

/** Indicador de carga con texto, para una sección o una lista que espera datos. */
export function Loading({ label = "Cargando…" }: LoadingProps) {
  return (
    <div
      className="loading"
      role="status"
    >
      <Spinner />
      <span>{label}</span>
    </div>
  );
}
