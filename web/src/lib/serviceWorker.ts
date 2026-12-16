// Registro del service worker de la PWA (D-054).

/**
 * Registra /sw.js, que guarda solo la estructura de la app para abrirla sin conexión y nunca
 * datos. Solo en la compilación de producción: en desarrollo Vite sirve los archivos y un
 * service worker estorbaría. Si el navegador no lo admite o el registro falla, Konto funciona
 * igual, solo que sin abrir sin conexión.
 */
export function registerServiceWorker(): void {
  if (!import.meta.env.PROD || !("serviceWorker" in navigator)) {
    return;
  }
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js", { scope: "/" }).catch(() => {
      // Sin service worker la app sigue funcionando en línea.
    });
  });
}
