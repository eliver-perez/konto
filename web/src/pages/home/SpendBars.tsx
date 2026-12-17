import { PersonColor } from "../../components/PersonColor";
import { formatMoney } from "../../lib/format";

/** Un renglón de gasto: una categoría, una persona o una cuenta. */
export interface SpendItem {
  /** Identificador estable del renglón. */
  key: string;
  name: string;
  /** Clave del color de la categoría o la persona; vacía si no tiene (las cuentas). */
  color: string;
  amount_cents: number;
  count: number;
}

/** Propiedades de SpendBars. */
interface SpendBarsProps {
  items: ReadonlyArray<SpendItem>;
  /** Moneda base del espacio, la de los importes. */
  currency: string;
  /** Nombre de la lista para los lectores de pantalla, por ejemplo «Gasto por categoría». */
  label: string;
}

/**
 * Parte del gasto total que representa un renglón, redondeada a entero. Una parte que no llega
 * al 1 % se escribe «<1%» para no decir «0%» de algo que sí tuvo gasto.
 */
function shareText(amountCents: number, totalCents: number): string {
  if (totalCents <= 0 || amountCents <= 0) {
    return "0%";
  }
  const share = (amountCents / totalCents) * 100;
  return share < 1 ? "<1%" : `${Math.round(share)}%`;
}

/** Texto de cuántos movimientos suma un renglón. */
function countText(count: number): string {
  return count === 1 ? "1 movimiento" : `${count} movimientos`;
}

/**
 * Gasto del periodo en barras horizontales ordenadas de mayor a menor, todas de un solo tono:
 * se comparan sobre la misma base (D-083). Cada renglón dice el nombre (con el color de la
 * categoría o la persona a su lado, si lo tiene), el importe y su parte del total, así que la
 * lista se lee también sin las barras. Un renglón con saldo a favor (más devoluciones que
 * gastos) no dibuja barra.
 */
export function SpendBars({ items, currency, label }: SpendBarsProps) {
  const total = items.reduce((sum, item) => sum + Math.max(item.amount_cents, 0), 0);
  const largest = Math.max(...items.map((item) => item.amount_cents), 1);
  return (
    <ul
      className="spend-bars"
      aria-label={label}
    >
      {items.map((item) => {
        const amount = formatMoney(item.amount_cents, currency, currency);
        const share = shareText(item.amount_cents, total);
        const width = item.amount_cents > 0 ? (item.amount_cents / largest) * 100 : 0;
        return (
          <li
            key={item.key}
            className="spend-bars__item"
            title={`${item.name}: ${amount} · ${share} del gasto · ${countText(item.count)}`}
          >
            <span className="spend-bars__head">
              <span className="person-name">
                {item.color !== "" && <PersonColor color={item.color} />}
                <span>{item.name}</span>
              </span>
              <span className="amount">
                {amount}
                <span className="muted"> · {share}</span>
              </span>
            </span>
            <span
              className="spend-bars__track"
              aria-hidden="true"
            >
              <span
                className="spend-bars__bar"
                style={{ width: `${width}%` }}
              />
            </span>
          </li>
        );
      })}
    </ul>
  );
}
