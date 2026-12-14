import type { ReactNode } from "react";

import { classNames } from "../lib/classNames";

/** Tono de una etiqueta. */
export type BadgeTone = "neutral" | "positive" | "negative" | "warning";

/** Propiedades de Badge. */
interface BadgeProps {
  tone?: BadgeTone;
  children: ReactNode;
}

/**
 * Etiqueta pequeña para estados («Activo», «Suspendido»). El estado siempre va escrito: el
 * color solo acompaña, no es la única señal.
 */
export function Badge({ tone = "neutral", children }: BadgeProps) {
  return (
    <span className={classNames("badge", tone !== "neutral" && `badge--${tone}`)}>{children}</span>
  );
}
