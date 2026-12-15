import { classNames } from "../lib/classNames";
import { DEFAULT_CURRENCY, formatMoney } from "../lib/format";

/** Propiedades de Money. */
interface MoneyProps {
  /** Importe en centavos. */
  cents: number;
  /** Moneda del importe. */
  currency?: string;
  /** Moneda del espacio: si el importe está en otra, se muestra cuál es. */
  baseCurrency?: string;
  /** Pinta de verde los importes a favor y de rojo los que van en contra. */
  colored?: boolean;
  /**
   * Con colored, un importe positivo va en contra: así se lee una deuda, como la diferencia
   * de una tarjeta cuando debe más de lo que Konto calculaba.
   */
  inverted?: boolean;
}

/**
 * Importe con formato es-MX y cifras del mismo ancho, para que las columnas queden
 * alineadas. El signo va escrito; el color, si se pide, solo lo acompaña.
 */
export function Money({
  cents,
  currency = DEFAULT_CURRENCY,
  baseCurrency = DEFAULT_CURRENCY,
  colored = false,
  inverted = false,
}: MoneyProps) {
  const favorable = inverted ? cents < 0 : cents > 0;
  const unfavorable = inverted ? cents > 0 : cents < 0;
  return (
    <span
      className={classNames(
        "amount",
        colored && favorable && "amount--positive",
        colored && unfavorable && "amount--negative",
      )}
    >
      {formatMoney(cents, currency, baseCurrency)}
    </span>
  );
}
