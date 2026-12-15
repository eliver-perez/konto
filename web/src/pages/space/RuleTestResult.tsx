import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { formatDate } from "../../lib/dates";
import type { RuleTest } from "../../lib/ledgerTypes";

/** Cuántos movimientos de la prueba se muestran. */
const SHOWN = 10;

/** Propiedades de RuleTestResult. */
interface RuleTestResultProps {
  result: RuleTest;
}

/**
 * Resultado de probar una regla: cuántos de los movimientos recientes coinciden y los primeros
 * de ellos, para que el Titular vea si la regla atrapa lo que espera antes de guardarla.
 */
export function RuleTestResult({ result }: RuleTestResultProps) {
  const found = result.items.length;
  const title =
    found === 0
      ? `Ninguno de los ${result.scanned} movimientos recientes coincide.`
      : `Coinciden ${found} de los ${result.scanned} movimientos recientes.`;
  return (
    <Notice
      tone={found === 0 ? "warning" : "info"}
      title={title}
    >
      {found > 0 && (
        <ul className="stack stack--tight">
          {result.items.slice(0, SHOWN).map((item) => (
            <li
              key={item.id}
              className="cluster cluster--between"
            >
              <span>
                {formatDate(item.date)} · {item.description}
              </span>
              <Money
                cents={item.direction === "out" ? -item.amount_cents : item.amount_cents}
                currency={item.account_currency}
              />
            </li>
          ))}
        </ul>
      )}
      {found > SHOWN && <p>Y {found - SHOWN} más.</p>}
    </Notice>
  );
}
