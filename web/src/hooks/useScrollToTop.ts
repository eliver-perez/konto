import { useEffect } from "react";
import { useLocation, useNavigationType } from "react-router";

/**
 * Al cambiar de pantalla, regresa la página al inicio. El navegador lo hace solo cuando
 * carga una página nueva, pero aquí las pantallas cambian sin recargar: sin esto, quien
 * bajó en una lista larga vería la siguiente pantalla empezada a la mitad.
 *
 * Con los botones de atrás y adelante no se toca nada: ahí el navegador devuelve la página
 * a donde el usuario la había dejado.
 */
export function useScrollToTop(): void {
  const { pathname } = useLocation();
  const navigationType = useNavigationType();
  useEffect(() => {
    if (navigationType !== "POP") {
      window.scrollTo(0, 0);
    }
  }, [navigationType, pathname]);
}
