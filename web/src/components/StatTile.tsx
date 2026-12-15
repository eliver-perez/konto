import type { ReactNode } from "react";

/** Propiedades de StatTile. */
interface StatTileProps {
  /** Qué mide la cifra. */
  label: string;
  /** La cifra, normalmente un importe ya formateado. */
  children: ReactNode;
  /** Aclaración breve debajo de la cifra. */
  hint?: ReactNode;
}

/**
 * Indicador del tablero: una cifra grande con su nombre arriba y, si hace falta, una
 * aclaración debajo. Varios forman la fila de indicadores del mes.
 */
export function StatTile({ label, children, hint }: StatTileProps) {
  return (
    <div className="stat-tile">
      <dt className="stat-tile__label">{label}</dt>
      <dd className="stat-tile__value">{children}</dd>
      {hint !== undefined && <dd className="stat-tile__hint">{hint}</dd>}
    </div>
  );
}
