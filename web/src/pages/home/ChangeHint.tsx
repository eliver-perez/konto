import { formatMoney } from "../../lib/format";

/** Propiedades de ChangeHint. */
interface ChangeHintProps {
  /** Importe del periodo elegido, en centavos. */
  current: number;
  /** Importe del periodo anterior, en centavos. */
  previous: number;
  /** Nombre del periodo anterior: «noviembre 2026» o un rango. */
  period: string;
  /** Moneda base, la de los importes. */
  currency: string;
  /**
   * Si subir es bueno (ingresos) o malo (gastos). Sin él no se dice el cambio en porcentaje ni
   * se colorea, como en la diferencia, que puede cambiar de signo.
   */
  upIsGood?: boolean;
}

/**
 * Comparación de una cifra del tablero con el periodo anterior: cuánto subió o bajó en
 * porcentaje y cuánto fue entonces. El color (verde si el cambio es bueno, rojo si es malo) se
 * acompaña siempre de las palabras «más» o «menos», así que no es la única señal.
 */
export function ChangeHint({ current, previous, period, currency, upIsGood }: ChangeHintProps) {
  const before = formatMoney(previous, currency, currency);
  if (upIsGood === undefined || previous === 0) {
    return (
      <span>
        {period}: {before}
      </span>
    );
  }
  if (current === previous) {
    return <span>Igual que en {period}</span>;
  }
  const up = current > previous;
  const percent = Math.round((Math.abs(current - previous) / Math.abs(previous)) * 100);
  const good = up === upIsGood;
  return (
    <span>
      <span className={good ? "change change--good" : "change change--bad"}>
        <span aria-hidden="true">{up ? "↑" : "↓"} </span>
        {percent} % {up ? "más" : "menos"}
      </span>{" "}
      que en {period} ({before})
    </span>
  );
}
