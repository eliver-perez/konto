import { Button } from "./Button";
import { Notice } from "./Notice";

/** Propiedades de LoadMore. Coinciden con lo que entrega usePagedList. */
interface LoadMoreProps {
  /** Quedan más páginas por pedir. */
  hasMore: boolean;
  /** Se está cargando la página siguiente. */
  loadingMore: boolean;
  /** Mensaje de error si la página siguiente no se pudo cargar. */
  error: string | null;
  /** Pide la página siguiente. */
  onLoadMore: () => void;
}

/** Pie de una lista paginada: el botón «Cargar más» y el error de la última petición. */
export function LoadMore({ hasMore, loadingMore, error, onLoadMore }: LoadMoreProps) {
  if (!hasMore && error === null) {
    return null;
  }
  return (
    <div className="stack">
      {error !== null && <Notice tone="error">{error}</Notice>}
      {hasMore && (
        <div className="cluster cluster--center">
          <Button
            variant="secondary"
            busy={loadingMore}
            onClick={onLoadMore}
          >
            Cargar más
          </Button>
        </div>
      )}
    </div>
  );
}
