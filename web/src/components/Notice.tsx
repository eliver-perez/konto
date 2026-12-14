import type { ReactNode } from "react";

import { classNames } from "../lib/classNames";

/** Tono de un aviso. */
export type NoticeTone = "info" | "success" | "warning" | "error";

/** Propiedades de Notice. */
interface NoticeProps {
  /** Tono: informativo, de éxito, de advertencia o de error. */
  tone?: NoticeTone;
  /** Título opcional, en negritas. */
  title?: string;
  children: ReactNode;
}

/**
 * Aviso dentro de la página. Los de error se anuncian de inmediato a los lectores de
 * pantalla (role="alert"); los demás, cuando el lector termina lo que estaba diciendo.
 */
export function Notice({ tone = "info", title, children }: NoticeProps) {
  return (
    <div
      className={classNames("notice", tone !== "info" && `notice--${tone}`)}
      role={tone === "error" ? "alert" : "status"}
    >
      {title && <p className="notice__title">{title}</p>}
      <div>{children}</div>
    </div>
  );
}
