import { afterEach, describe, expect, it } from "vitest";

// El script que aplica el tema antes de cargar la aplicación, como texto.
import themeInit from "../../public/theme-init.js?raw";
import {
  applyThemePreference,
  readThemePreference,
  saveThemePreference,
  THEME_STORAGE_KEY,
} from "./theme";

/** Agrega al documento las dos etiquetas de color de barra que trae index.html. */
function addThemeColorMetas(): HTMLMetaElement[] {
  return (["light", "dark"] as const).map((scheme) => {
    const meta = document.createElement("meta");
    meta.name = "theme-color";
    meta.dataset.scheme = scheme;
    document.head.append(meta);
    return meta;
  });
}

afterEach(() => {
  document.head.querySelectorAll('meta[name="theme-color"]').forEach((meta) => meta.remove());
});

describe("tema", () => {
  it("sin una elección guardada sigue al sistema", () => {
    expect(readThemePreference()).toBe("system");
  });

  it("guarda y aplica el tema elegido", () => {
    saveThemePreference("dark");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(readThemePreference()).toBe("dark");

    saveThemePreference("light");
    expect(document.documentElement.dataset.theme).toBe("light");
    expect(readThemePreference()).toBe("light");
  });

  it("al volver al sistema quita la elección", () => {
    saveThemePreference("dark");
    saveThemePreference("system");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBeNull();
    expect(document.documentElement.dataset.theme).toBeUndefined();
  });

  it("ignora un valor guardado que no conoce", () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, "rosa");
    expect(readThemePreference()).toBe("system");
  });

  it("ajusta el color de la barra del navegador", () => {
    const [light, dark] = addThemeColorMetas();

    applyThemePreference("dark");
    expect(light?.content).toBe("#17304f");
    expect(dark?.content).toBe("#17304f");

    applyThemePreference("system");
    expect(light?.content).toBe("#ffffff");
    expect(dark?.content).toBe("#17304f");
  });

  it("public/theme-init.js aplica el mismo tema guardado antes de cargar la aplicación", () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, "dark");
    new Function(themeInit)();
    expect(document.documentElement.dataset.theme).toBe("dark");
  });

  it("public/theme-init.js no toca nada si no hay elección guardada", () => {
    new Function(themeInit)();
    expect(document.documentElement.dataset.theme).toBeUndefined();
  });
});
