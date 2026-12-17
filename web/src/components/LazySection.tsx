import { Suspense, type ReactNode } from "react";
import { useLocation } from "react-router";

import { Loading } from "./Loading";
import { SectionErrorBoundary } from "./SectionErrorBoundary";

/** Propiedades de LazySection. */
interface LazySectionProps {
  /** Las pantallas que se descargan por sección (src/lazyPages.ts). */
  children: ReactNode;
  /**
   * Acción de «Reintentar». Por omisión recarga la página: los navegadores recuerdan que la
   * descarga de un módulo falló y no la vuelven a intentar sin recargar, y al recargar llega el
   * index.html de la versión instalada con los nombres de archivo nuevos.
   */
  onRetry?: () => void;
}

/** Recarga la página. */
function reloadPage() {
  window.location.reload();
}

/**
 * Lugar donde se dibuja una sección que se descarga aparte (D-075): mientras baja se ve un
 * indicador de carga sencillo y, si la descarga falla (sin conexión o después de instalar una
 * versión nueva), un mensaje con «Reintentar». El resto de la pantalla (la navegación) no se
 * toca.
 */
export function LazySection({ children, onRetry = reloadPage }: LazySectionProps) {
  const location = useLocation();
  return (
    <SectionErrorBoundary
      resetKey={location.pathname}
      onRetry={onRetry}
    >
      <Suspense fallback={<Loading label="Cargando la sección…" />}>{children}</Suspense>
    </SectionErrorBoundary>
  );
}
