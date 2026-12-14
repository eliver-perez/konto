import type { ReactNode } from "react";

import { useDocumentTitle } from "../hooks/useDocumentTitle";
import { classNames } from "../lib/classNames";
import { Logo } from "./Logo";

/** Propiedades de AuthLayout. */
interface AuthLayoutProps {
  /** Título de la pantalla. También se pone en la pestaña del navegador. */
  title: string;
  /** Explicación breve debajo del título. */
  lead?: ReactNode;
  /** Tarjeta más ancha, para las pantallas con más contenido. */
  wide?: boolean;
  /** Enlaces al pie de la tarjeta («¿Olvidaste tu contraseña?»). */
  links?: ReactNode;
  children: ReactNode;
}

/**
 * Estructura de las pantallas de acceso (inicio de sesión, código de dos pasos, invitación,
 * contraseña): una tarjeta centrada con el logotipo, el título y el formulario.
 */
export function AuthLayout({ title, lead, wide = false, links, children }: AuthLayoutProps) {
  useDocumentTitle(title);
  return (
    <main className="auth">
      <div className={classNames("auth__card", wide && "auth__card--wide")}>
        <div className="auth__brand">
          <Logo size="large" />
        </div>
        <div className="auth__heading">
          <h1>{title}</h1>
          {lead !== undefined && <p className="muted">{lead}</p>}
        </div>
        {children}
        {links !== undefined && <div className="auth__links">{links}</div>}
      </div>
    </main>
  );
}
