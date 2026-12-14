import type { ButtonHTMLAttributes, ReactNode } from "react";

import { classNames } from "../lib/classNames";
import { Spinner } from "./Spinner";

/** Aspecto de un botón según su importancia. */
export type ButtonVariant = "primary" | "secondary" | "danger" | "ghost";

/** Propiedades de Button. Acepta además las de un <button> normal. */
interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  /** Aspecto: principal, secundario, de peligro (acciones que quitan algo) o discreto. */
  variant?: ButtonVariant;
  /** Versión compacta, para tablas y barras. */
  small?: boolean;
  /** Ocupa todo el ancho disponible. */
  block?: boolean;
  /** Hay una operación en curso: muestra el indicador y no se puede pulsar. */
  busy?: boolean;
  children: ReactNode;
}

/**
 * Botón base de la aplicación. Por omisión es de tipo «button», para que no envíe un
 * formulario por accidente; los que envían llevan type="submit".
 */
export function Button({
  variant = "primary",
  small = false,
  block = false,
  busy = false,
  type = "button",
  className,
  disabled,
  children,
  ...rest
}: ButtonProps) {
  return (
    <button
      {...rest}
      type={type}
      className={classNames(
        "button",
        `button--${variant}`,
        small && "button--small",
        block && "button--block",
        className,
      )}
      disabled={disabled === true || busy}
      aria-busy={busy ? true : undefined}
    >
      {busy && <Spinner />}
      {children}
    </button>
  );
}
