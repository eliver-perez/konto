import { useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router";

import { readLinkToken } from "../lib/linkToken";

/**
 * Toma el token del enlace con el que se abrió la página (#token=...) y lo quita de la
 * barra de direcciones, para que no quede a la vista ni en el historial del navegador.
 *
 * El token se conserva solo en memoria: si la página se recarga hay que abrir otra vez el
 * enlace del correo.
 */
export function useLinkToken(): string {
  const location = useLocation();
  const navigate = useNavigate();
  const [token] = useState(() => readLinkToken(location.hash));

  useEffect(() => {
    if (location.hash !== "") {
      navigate({ pathname: location.pathname, search: location.search }, { replace: true });
    }
  }, [location.hash, location.pathname, location.search, navigate]);

  return token;
}
