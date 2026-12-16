// Service worker de Konto (sección 15.2, D-054).
//
// Guarda SOLO la estructura de la aplicación: index.html, el JavaScript, los estilos, las
// fuentes y los íconos de esta compilación. Nunca guarda nada de /api/ ni ninguna respuesta
// con datos: sin conexión, Konto abre su pantalla y dice que no puede conectarse, pero no
// muestra ni un solo dato financiero.
//
// Esta es una plantilla. Al compilar (npm run build), build/serviceWorker.ts escribe
// dist/sw.js con la lista real de archivos y una versión que cambia con ellos. Cada
// compilación nueva instala su propio caché y borra el de la anterior.

/** Versión de la estructura: cambia cuando cambia cualquier archivo de la lista. */
const SHELL_VERSION = "__KONTO_VERSION__";

/** Archivos de la estructura de la app, con su ruta desde la raíz del sitio. */
const SHELL_FILES = ["__KONTO_SHELL__"];

/** Prefijo de los cachés de Konto; el nombre completo lleva la versión. */
const CACHE_PREFIX = "konto-shell-";
const CACHE_NAME = CACHE_PREFIX + SHELL_VERSION;

/** Página que se abre sin conexión: la app, que avisa que no puede conectarse. */
const OFFLINE_PAGE = "/index.html";

// Instalación: descarga la estructura de esta versión. «reload» evita que algún archivo
// salga de la caché HTTP del navegador en lugar del servidor.
self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then((cache) =>
        cache.addAll(SHELL_FILES.map((file) => new Request(file, { cache: "reload" }))),
      )
      .then(() => self.skipWaiting()),
  );
});

// Activación: borra los cachés de versiones anteriores y toma el control de las pestañas
// abiertas.
self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) =>
        Promise.all(
          names
            .filter((name) => name.startsWith(CACHE_PREFIX) && name !== CACHE_NAME)
            .map((name) => caches.delete(name)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

// Peticiones. Lo que no se atiende aquí va directo a la red, como si no hubiera service worker.
self.addEventListener("fetch", (event) => {
  const request = event.request;
  if (request.method !== "GET") {
    return;
  }
  const url = new URL(request.url);
  if (url.origin !== self.location.origin) {
    return;
  }
  // La API nunca pasa por el caché: ahí están los datos.
  if (url.pathname.startsWith("/api/")) {
    return;
  }
  // Una página (abrir Konto o cambiar de pantalla con recarga): siempre de la red, para tener
  // la versión más nueva; sin conexión, la estructura guardada.
  if (request.mode === "navigate") {
    event.respondWith(fromNetworkOrOfflinePage(request));
    return;
  }
  // Un archivo de la estructura: del caché, que corresponde a esta versión.
  if (SHELL_FILES.includes(url.pathname)) {
    event.respondWith(fromCacheOrNetwork(request));
  }
});

/**
 * Pide la página a la red y, si no hay conexión, devuelve la estructura guardada.
 * @param {Request} request
 * @returns {Promise<Response>}
 */
async function fromNetworkOrOfflinePage(request) {
  try {
    return await fetch(request);
  } catch {
    const cached = await caches.match(OFFLINE_PAGE, { cacheName: CACHE_NAME });
    return cached ?? Response.error();
  }
}

/**
 * Devuelve un archivo de la estructura desde el caché y, si no está, lo pide a la red sin
 * guardarlo.
 * @param {Request} request
 * @returns {Promise<Response>}
 */
async function fromCacheOrNetwork(request) {
  const cached = await caches.match(request, { cacheName: CACHE_NAME });
  return cached ?? fetch(request);
}
