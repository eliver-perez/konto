// Aplica el tema elegido por el usuario antes de que cargue la aplicación, para que la
// página no parpadee con el tema equivocado. Va en un archivo aparte, y no dentro de
// index.html, porque la política de seguridad del sitio no permite scripts en línea.
//
// La llave y los valores deben coincidir con los de src/lib/theme.ts.
(function () {
  try {
    var stored = window.localStorage.getItem("konto.theme");
    if (stored === "light" || stored === "dark") {
      document.documentElement.setAttribute("data-theme", stored);
    }
  } catch {
    // Sin acceso al almacenamiento se usa el tema del sistema.
  }
})();
