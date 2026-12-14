// Preparación común de las pruebas del frontend (Vitest con jsdom).

import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

import { setCsrfToken } from "../lib/api";

// Testing Library solo limpia sola cuando las funciones de prueba son globales. Aquí se
// importan de forma explícita, así que la limpieza se registra a mano.
afterEach(() => {
  cleanup();
  setCsrfToken("");
  window.localStorage.clear();
  delete document.documentElement.dataset.theme;
});

// jsdom no desplaza la página: su scrollTo solo escribe «no implementado» en cada cambio de
// pantalla. Las pruebas que lo necesitan lo espían.
window.scrollTo = (() => undefined) as typeof window.scrollTo;

// jsdom todavía no implementa showModal() ni close() de <dialog>. Estas versiones mínimas
// bastan para probar los diálogos: abren, cierran y avisan del cierre.
if (typeof HTMLDialogElement.prototype.showModal !== "function") {
  HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
}
if (typeof HTMLDialogElement.prototype.close !== "function") {
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    this.removeAttribute("open");
    this.dispatchEvent(new Event("close"));
  };
}
