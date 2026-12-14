import type { ReactNode } from "react";
import { Link } from "react-router";

import { classNames } from "../lib/classNames";
import type { ButtonVariant } from "./Button";

/** Propiedades de ButtonLink. */
interface ButtonLinkProps {
  /** Ruta de la aplicación a la que lleva. */
  to: string;
  variant?: ButtonVariant;
  small?: boolean;
  block?: boolean;
  children: ReactNode;
}

/** Enlace a otra pantalla con el aspecto de un botón. */
export function ButtonLink({
  to,
  variant = "primary",
  small = false,
  block = false,
  children,
}: ButtonLinkProps) {
  return (
    <Link
      to={to}
      className={classNames(
        "button",
        `button--${variant}`,
        small && "button--small",
        block && "button--block",
      )}
    >
      {children}
    </Link>
  );
}
