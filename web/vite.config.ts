// Configuración de Vite (compilación y servidor de desarrollo) y de Vitest (pruebas).

import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// Con la extensión: así lo pide el cargador nativo de configuración de Vite.
import { kontoServiceWorker } from "./build/serviceWorker.ts";

// Dirección de la API en desarrollo. La define scripts/dev.sh; si no, es la de costumbre.
const apiUrl = process.env.KONTO_DEV_API_URL ?? "http://127.0.0.1:8720";

export default defineConfig({
  // kontoServiceWorker escribe dist/sw.js al compilar (PWA, D-054).
  plugins: [react(), kontoServiceWorker()],
  server: {
    port: 5173,
    strictPort: true,
    // En desarrollo el frontend lo sirve Vite y las llamadas a /api pasan a la API de Go. El
    // navegador ve un solo origen, igual que en producción.
    proxy: {
      "/api": {
        target: apiUrl,
        changeOrigin: false,
      },
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    // Sin mapas de código: el binario lleva incrustado todo lo que haya en dist.
    sourcemap: false,
  },
  test: {
    environment: "jsdom",
    setupFiles: ["src/test/setup.ts"],
    restoreMocks: true,
    unstubGlobals: true,
  },
});
