import { useEffect } from "react";

/** Nombre de la aplicación en el título de la pestaña. */
const APP_NAME = "Konto";

/**
 * Pone el título de la pestaña del navegador mientras la pantalla está a la vista:
 * «Mi cuenta · Konto». Ayuda a ubicarse entre pestañas y a los lectores de pantalla.
 */
export function useDocumentTitle(title: string): void {
  useEffect(() => {
    document.title = title === "" ? APP_NAME : `${title} · ${APP_NAME}`;
  }, [title]);
}
