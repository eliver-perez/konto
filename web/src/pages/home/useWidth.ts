import { useEffect, useState } from "react";

/**
 * Mide el ancho de un elemento y lo vuelve a medir cuando cambia, para dibujar las gráficas en
 * píxeles reales: así el texto de los ejes no se estira ni se encoge con la pantalla. Devuelve la
 * referencia que se pone en el elemento y el ancho. Donde no hay ResizeObserver (las pruebas) se
 * queda con el ancho de respaldo.
 */
export function useWidth<Element extends HTMLElement>(
  fallback: number,
): [(node: Element | null) => void, number] {
  const [node, setNode] = useState<Element | null>(null);
  const [width, setWidth] = useState(fallback);

  useEffect(() => {
    if (node === null || typeof ResizeObserver === "undefined") {
      return;
    }
    const observer = new ResizeObserver((entries) => {
      const measured = entries[0]?.contentRect.width ?? 0;
      if (measured > 0) {
        setWidth(Math.round(measured));
      }
    });
    observer.observe(node);
    return () => {
      observer.disconnect();
    };
  }, [node]);

  return [setNode, width];
}
