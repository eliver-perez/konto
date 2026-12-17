import { Component, type ReactNode } from "react";

import { ErrorState } from "./ErrorState";

/** Propiedades de SectionErrorBoundary. */
interface SectionErrorBoundaryProps {
  /** La sección que se protege. */
  children: ReactNode;
  /**
   * Cambia al navegar. Con un valor nuevo se olvida el error, para que al ir a otra pantalla no
   * se quede el mensaje de la anterior.
   */
  resetKey: string;
  /** Acción de «Reintentar». */
  onRetry: () => void;
}

/** Estado de SectionErrorBoundary: el error atrapado, o null si no hay. */
interface SectionErrorBoundaryState {
  error: unknown;
}

/** Mensaje cuando no se pudo descargar el archivo de la sección. */
export const SECTION_DOWNLOAD_ERROR =
  "No se pudo descargar esta sección. Revisa tu conexión; si se instaló una versión nueva de Konto, al reintentar se carga.";

/** Mensaje cuando la sección falló al dibujarse por otra razón. */
export const SECTION_RENDER_ERROR = "Algo falló al mostrar esta pantalla. Intenta de nuevo.";

/**
 * Dice si un error es de la descarga de un archivo de código: sin conexión o porque, tras
 * instalar una versión nueva, el archivo de la versión anterior ya no existe. Cada navegador lo
 * dice distinto; Vite agrega el de los estilos de la sección.
 */
export function isDownloadError(error: unknown): boolean {
  if (!(error instanceof Error)) {
    return false;
  }
  return /dynamically imported module|importing a module script failed|unable to preload css/i.test(
    error.message,
  );
}

/**
 * Atrapa los errores de una sección (casi siempre, que su archivo no se pudo descargar) y en su
 * lugar muestra un mensaje con «Reintentar», sin tumbar el marco de la app: la navegación sigue a
 * la mano. Es una clase porque React solo atrapa errores de dibujo con componentes de clase.
 */
export class SectionErrorBoundary extends Component<
  SectionErrorBoundaryProps,
  SectionErrorBoundaryState
> {
  state: SectionErrorBoundaryState = { error: null };

  /**
   * Guarda el error para mostrar el mensaje en lugar de la sección. React ya lo deja en la
   * consola del navegador; no se manda a ningún lado.
   */
  static getDerivedStateFromError(error: unknown): SectionErrorBoundaryState {
    return { error };
  }

  /**
   * Al navegar a otra dirección se olvida el error. Solo si el mensaje ya se veía antes del
   * cambio: si la navegación misma llevó a la pantalla que falló, el error es de esa dirección y
   * se queda.
   */
  componentDidUpdate(
    previous: SectionErrorBoundaryProps,
    previousState: SectionErrorBoundaryState,
  ): void {
    if (
      this.state.error !== null &&
      previousState.error !== null &&
      previous.resetKey !== this.props.resetKey
    ) {
      this.setState({ error: null });
    }
  }

  /** Dibuja la sección o, si falló, el mensaje con «Reintentar». */
  render(): ReactNode {
    if (this.state.error === null) {
      return this.props.children;
    }
    return (
      <div className="page">
        <ErrorState
          message={
            isDownloadError(this.state.error) ? SECTION_DOWNLOAD_ERROR : SECTION_RENDER_ERROR
          }
          onRetry={this.props.onRetry}
        />
      </div>
    );
  }
}
