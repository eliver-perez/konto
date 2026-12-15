import { formatMonth, shiftMonth } from "../lib/dates";
import { Button } from "./Button";

/** Propiedades de MonthNav. */
interface MonthNavProps {
  /** Mes mostrado, «AAAA-MM». */
  month: string;
  /** Último mes al que se puede avanzar, «AAAA-MM». Sin él no hay límite. */
  latest?: string;
  onChange: (month: string) => void;
}

/**
 * Selector de mes con flechas: el mes anterior, el nombre del mes y el siguiente. Lo usan el
 * tablero y los ingresos, que se leen mes por mes.
 */
export function MonthNav({ month, latest, onChange }: MonthNavProps) {
  const next = shiftMonth(month, 1);
  return (
    <div
      className="month-nav"
      role="group"
      aria-label="Mes"
    >
      <Button
        variant="secondary"
        small
        aria-label="Mes anterior"
        onClick={() => onChange(shiftMonth(month, -1))}
      >
        ‹
      </Button>
      <span
        className="month-nav__label"
        aria-live="polite"
      >
        {formatMonth(month)}
      </span>
      <Button
        variant="secondary"
        small
        aria-label="Mes siguiente"
        disabled={latest !== undefined && next > latest}
        onClick={() => onChange(next)}
      >
        ›
      </Button>
    </div>
  );
}
