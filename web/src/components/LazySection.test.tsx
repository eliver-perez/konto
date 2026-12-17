// Pruebas del lugar donde se dibujan las secciones que se descargan aparte (D-075): el indicador
// mientras baja, el mensaje con «Reintentar» si la descarga falla y que el mensaje se olvida al
// navegar a otra pantalla.

import { act, fireEvent, render, screen } from "@testing-library/react";
import { lazy, type ComponentType } from "react";
import { Link, MemoryRouter, Route, Routes } from "react-router";
import { describe, expect, it, vi } from "vitest";

import { LazySection } from "./LazySection";
import {
  isDownloadError,
  SECTION_DOWNLOAD_ERROR,
  SECTION_RENDER_ERROR,
} from "./SectionErrorBoundary";

/** Una carga perezosa que la prueba resuelve o rechaza cuando quiere. */
function controlledPage() {
  let resolve: (page: { default: ComponentType }) => void = () => undefined;
  let reject: (error: unknown) => void = () => undefined;
  const Page = lazy(
    () =>
      new Promise<{ default: ComponentType }>((onResolve, onReject) => {
        resolve = onResolve;
        reject = onReject;
      }),
  );
  return {
    Page,
    resolve: (page: ComponentType) => resolve({ default: page }),
    reject: (error: unknown) => reject(error),
  };
}

/** Una pantalla cualquiera de otra sección, ya descargada. */
function OtherPage() {
  return <h1>Otra pantalla</h1>;
}

/** Una pantalla que falla al dibujarse. */
function BrokenPage(): never {
  throw new Error("se rompió al dibujar");
}

/** Dibuja la sección en /seccion y, aparte, un enlace a otra pantalla, como hace AppShell. */
function renderSection(Page: ComponentType, onRetry = vi.fn()) {
  render(
    <MemoryRouter initialEntries={["/seccion"]}>
      <Link to="/otra">Ir a otra</Link>
      <LazySection onRetry={onRetry}>
        <Routes>
          <Route
            path="/seccion"
            element={<Page />}
          />
          <Route
            path="/otra"
            element={<OtherPage />}
          />
        </Routes>
      </LazySection>
    </MemoryRouter>,
  );
  return onRetry;
}

describe("LazySection", () => {
  it("muestra el indicador mientras baja la sección y después la sección", async () => {
    const section = controlledPage();
    renderSection(section.Page);

    expect(screen.getByRole("status").textContent).toContain("Cargando la sección…");
    await act(async () => {
      section.resolve(() => <h1>Movimientos</h1>);
    });
    expect(await screen.findByRole("heading", { name: "Movimientos" })).toBeTruthy();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("si la descarga falla, avisa y ofrece «Reintentar»; al navegar se olvida el error", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    const section = controlledPage();
    const onRetry = renderSection(section.Page);

    await act(async () => {
      section.reject(
        new TypeError("Failed to fetch dynamically imported module: /assets/movements-x.js"),
      );
    });
    expect(await screen.findByText(SECTION_DOWNLOAD_ERROR)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Reintentar" }));
    expect(onRetry).toHaveBeenCalledTimes(1);

    // La navegación sigue a la mano y la otra pantalla se ve sin el mensaje.
    fireEvent.click(screen.getByRole("link", { name: "Ir a otra" }));
    expect(await screen.findByRole("heading", { name: "Otra pantalla" })).toBeTruthy();
    expect(screen.queryByText(SECTION_DOWNLOAD_ERROR)).toBeNull();
  });

  it("si la sección falla al dibujarse, lo dice sin hablar de la descarga", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    renderSection(BrokenPage);

    expect(await screen.findByText(SECTION_RENDER_ERROR)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Reintentar" })).toBeTruthy();
  });
});

describe("isDownloadError", () => {
  it("reconoce cómo dice cada navegador que no pudo bajar un módulo", () => {
    expect(
      isDownloadError(new TypeError("Failed to fetch dynamically imported module: /a.js")),
    ).toBe(true);
    expect(isDownloadError(new TypeError("error loading dynamically imported module: /a.js"))).toBe(
      true,
    );
    expect(isDownloadError(new TypeError("Importing a module script failed."))).toBe(true);
    expect(isDownloadError(new Error("Unable to preload CSS for /assets/a.css"))).toBe(true);
    expect(isDownloadError(new Error("se rompió al dibujar"))).toBe(false);
    expect(isDownloadError("texto")).toBe(false);
  });
});
