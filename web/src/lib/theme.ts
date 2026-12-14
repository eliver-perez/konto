// Tema claro u oscuro (sección 15.1): por omisión se sigue la preferencia del sistema y el
// usuario puede elegir uno a mano. La elección se guarda en este navegador.
//
// El tema se aplica con el atributo data-theme de <html>, que usan los estilos de theme.css.
// public/theme-init.js hace lo mismo antes de que cargue la aplicación, para que la página
// no parpadee con el tema equivocado: la llave y los valores deben coincidir con los de aquí.

/** Preferencia de tema: la del sistema o una elegida a mano. */
export type ThemePreference = "system" | "light" | "dark";

/** Llave de localStorage donde se guarda la preferencia. */
export const THEME_STORAGE_KEY = "konto.theme";

/** Color de la barra del navegador en cada tema: el de la barra superior de la aplicación. */
const THEME_COLORS = {
  light: "#ffffff",
  dark: "#17304f",
} as const;

/** Lee la preferencia guardada. Si no hay, o el almacenamiento no está disponible, es «system». */
export function readThemePreference(): ThemePreference {
  try {
    const stored = window.localStorage.getItem(THEME_STORAGE_KEY);
    if (stored === "light" || stored === "dark") {
      return stored;
    }
  } catch {
    // El navegador puede negar el almacenamiento (modo privado): se sigue con el del sistema.
  }
  return "system";
}

/**
 * Aplica una preferencia a la página: pone o quita data-theme en <html> y ajusta el color
 * de la barra del navegador. Cada etiqueta <meta name="theme-color"> de index.html dice con
 * data-scheme a qué tema del sistema corresponde.
 */
export function applyThemePreference(preference: ThemePreference): void {
  const root = document.documentElement;
  if (preference === "system") {
    delete root.dataset.theme;
  } else {
    root.dataset.theme = preference;
  }
  const metas = document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]');
  for (const meta of metas) {
    const scheme = preference === "system" ? meta.dataset.scheme : preference;
    meta.content = scheme === "dark" ? THEME_COLORS.dark : THEME_COLORS.light;
  }
}

/** Guarda la preferencia en este navegador y la aplica. */
export function saveThemePreference(preference: ThemePreference): void {
  try {
    if (preference === "system") {
      window.localStorage.removeItem(THEME_STORAGE_KEY);
    } else {
      window.localStorage.setItem(THEME_STORAGE_KEY, preference);
    }
  } catch {
    // Sin almacenamiento la elección solo dura hasta recargar la página.
  }
  applyThemePreference(preference);
}
