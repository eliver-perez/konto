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
}: MoneyProps) {
  return (
    <span
      className={classNames(
        "amount",
        colored && cents > 0 && "amount--positive",
        colored && cents < 0 && "amount--negative",
      )}
    >
      {formatMoney(cents, currency, baseCurrency)}
    </span>
  );
}
