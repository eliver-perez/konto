// Punto de entrada del frontend: carga los estilos, aplica el tema guardado, registra el
// service worker de la PWA y monta la aplicación con el enrutador y el proveedor de sesión.

import "./styles/fonts.css";
import "./styles/theme.css";
import "./styles/base.css";
import "./styles/components.css";
import "./styles/layout.css";

import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";

import { App } from "./App";
import { registerServiceWorker } from "./lib/serviceWorker";
import { applyThemePreference, readThemePreference } from "./lib/theme";
import { SessionProvider } from "./session/SessionProvider";

// public/theme-init.js ya puso el tema antes de pintar. Aquí se repite para ajustar además
// el color de la barra del navegador.
applyThemePreference(readThemePreference());
registerServiceWorker();

const container = document.getElementById("root");
if (container === null) {
  throw new Error("Falta el elemento #root en index.html");
}

createRoot(container).render(
  <StrictMode>
    <BrowserRouter>
      <SessionProvider>
        <App />
      </SessionProvider>
    </BrowserRouter>
  </StrictMode>,
);
