import { type ReactNode, useCallback } from "react";
import { Link } from "react-router";

import { useLoad } from "../hooks/useLoad";
import { NETWORK_ERROR } from "../lib/api";
import * as endpoints from "../lib/endpoints";
import type { LinkInfo, LinkKind } from "../lib/types";
import { AuthLayout } from "./AuthLayout";
import { Button } from "./Button";
import { Loading } from "./Loading";
import { Notice } from "./Notice";

/** Propiedades de LinkGate. */
interface LinkGateProps {
  /** Token del enlace. Vacío si la página se abrió sin él. */
  token: string;
  /** Tipo de enlace que espera la pantalla. */
  kind: LinkKind;
  /** Título de la pantalla mientras se revisa el enlace o si no sirve. */
  title: string;
  /** Dibuja la pantalla cuando el enlace es válido, con los datos de su dueño. */
  children: (link: LinkInfo) => ReactNode;
}

/** Qué hacer cuando la página se abrió sin el token del enlace. */
const MISSING_TOKEN =
  "Abre esta página con el enlace que recibiste por correo. Si la recargaste, vuelve a abrir el enlace.";

/**
 * Revisa con el servidor un enlace de correo (invitación o restablecimiento) antes de
 * mostrar su formulario. Si el enlace no trae token, ya venció o ya se usó, explica qué
 * hacer en lugar de mostrar un formulario que va a fallar.
 */
export function LinkGate({ token, kind, title, children }: LinkGateProps) {
  const load = useCallback(async (): Promise<LinkInfo | null> => {
    // Sin token no hay nada que preguntar al servidor.
    return token === "" ? null : endpoints.checkLink(token, kind);
  }, [token, kind]);
  const link = useLoad(load);

  if (link.loading) {
    return (
      <AuthLayout title={title}>
        <Loading label="Revisando el enlace…" />
      </AuthLayout>
    );
  }
  if (link.data !== null) {
    return <>{children(link.data)}</>;
  }
  return (
    <AuthLayout
      title={title}
      links={<Link to="/entrar">Ir al inicio de sesión</Link>}
    >
      <Notice tone="error">{link.error?.message ?? MISSING_TOKEN}</Notice>
      {link.error?.code === NETWORK_ERROR && (
        <Button
          variant="secondary"
          onClick={link.reload}
        >
          Reintentar
        </Button>
      )}
      {kind === "invitation" && link.error?.code === "invalid_link" && (
        <p>Pide a quien te invitó que te envíe la invitación de nuevo.</p>
      )}
      {kind === "password_reset" && (
        <p>
          <Link to="/recuperar">Pedir un enlace nuevo</Link>
        </p>
      )}
    </AuthLayout>
  );
}
