// Complemento de Vite que escribe dist/sw.js, el service worker de la PWA (D-054).
//
// Parte de la plantilla serviceWorker/sw.js y le pone la lista de archivos de la estructura de
// esta compilación (index.html, el JavaScript, los estilos, las fuentes y los íconos) y una
// versión que cambia cuando cambia cualquiera de ellos. Así cada despliegue instala su propio
// caché y borra el anterior, sin depender de paquetes externos.

import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

import type { Plugin, ResolvedConfig } from "vite";

/** Archivos de public/ que forman parte de la estructura de la app. */
export const PUBLIC_SHELL_FILES = [
  "/apple-touch-icon.png",
  "/favicon.ico",
  "/favicon.svg",
  "/icon-192.png",
  "/icon-512.png",
  "/icon-maskable-192.png",
  "/icon-maskable-512.png",
  "/manifest.webmanifest",
  "/theme-init.js",
];

/** Extensiones de los archivos compilados que se guardan: código, estilos, fuentes e imágenes. */
const SHELL_EXTENSIONS = [".js", ".css", ".woff2", ".woff", ".svg", ".png", ".ico", ".webp"];

/** Marcas de la plantilla que se sustituyen al compilar. */
const VERSION_PLACEHOLDER = '"__KONTO_VERSION__"';
const SHELL_PLACEHOLDER = '["__KONTO_SHELL__"]';

/**
 * Arma la lista de archivos de la estructura a partir de los nombres que produjo la
 * compilación (rutas relativas a dist, como «assets/index-abc.js»). Siempre incluye
 * index.html y los archivos de public/; nunca el propio sw.js ni los mapas de código.
 */
export function shellFiles(compiled: string[]): string[] {
  const files = new Set<string>(["/index.html", ...PUBLIC_SHELL_FILES]);
  for (const name of compiled) {
    if (name === "sw.js") {
      continue;
    }
    if (SHELL_EXTENSIONS.some((extension) => name.endsWith(extension))) {
      files.add("/" + name);
    }
  }
  return [...files].sort();
}

/**
 * Escribe el service worker a partir de la plantilla. La versión sale de la lista de
 * archivos (sus nombres ya llevan una huella de su contenido) y de fingerprint, la huella de
 * lo que no la lleva en el nombre: index.html y los archivos de public/.
 */
export function renderServiceWorker(
  template: string,
  files: string[],
  fingerprint: string,
): string {
  if (!template.includes(VERSION_PLACEHOLDER) || !template.includes(SHELL_PLACEHOLDER)) {
    throw new Error("serviceWorker/sw.js no tiene las marcas __KONTO_VERSION__ y __KONTO_SHELL__");
  }
  const version = createHash("sha256")
    .update(files.join("\n"))
    .update(fingerprint)
    .digest("hex")
    .slice(0, 16);
  return template
    .replace(VERSION_PLACEHOLDER, JSON.stringify(version))
    .replace(SHELL_PLACEHOLDER, JSON.stringify(files));
}

/**
 * El complemento: al terminar de escribir la compilación, agrega dist/sw.js. Solo actúa en
 * «vite build»; en desarrollo no hay service worker.
 */
export function kontoServiceWorker(): Plugin {
  let config: ResolvedConfig | undefined;
  return {
    name: "konto-service-worker",
    apply: "build",
    configResolved(resolved) {
      config = resolved;
    },
    writeBundle(options, bundle) {
      if (config === undefined) {
        throw new Error("konto-service-worker: falta la configuración de Vite");
      }
      const outDir = options.dir ?? resolve(config.root, config.build.outDir);
      const files = shellFiles(Object.keys(bundle));

      const fingerprint = createHash("sha256");
      fingerprint.update(readFileSync(join(outDir, "index.html")));
      for (const file of PUBLIC_SHELL_FILES) {
        fingerprint.update(readFileSync(join(config.publicDir, file)));
      }

      const template = readFileSync(resolve(config.root, "serviceWorker/sw.js"), "utf8");
      writeFileSync(
        join(outDir, "sw.js"),
        renderServiceWorker(template, files, fingerprint.digest("hex")),
      );
    },
  };
}
