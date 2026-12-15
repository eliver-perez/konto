import { PersonColor } from "../../components/PersonColor";
import { formatMoney } from "../../lib/format";
import type { CategorySpend } from "../../lib/ledgerTypes";

/** Propiedades de CategoryBars. */
interface CategoryBarsProps {
  categories: ReadonlyArray<CategorySpend>;
  /** Moneda base del espacio, la de los importes. */
  currency: string;
}

/**
 * Parte del gasto total que representa una categoría, redondeada a entero. Una parte que no
 * llega al 1 % se escribe «<1%» para no decir «0%» de algo que sí tuvo gasto.
 */
function shareText(amountCents: number, totalCents: number): string {
  if (totalCents <= 0 || amountCents <= 0) {
    return "0%";
  }
  const share = (amountCents / totalCents) * 100;
  return share < 1 ? "<1%" : `${Math.round(share)}%`;
}

/**
 * Gasto del mes por categoría principal como barras horizontales ordenadas de mayor a menor,
 * todas de un solo tono: se comparan sobre la misma base. Cada renglón dice el nombre (con el
 * color de la categoría a su lado), el importe y su parte del total, así que la lista se lee
 * también sin las barras. Una categoría con saldo a favor (más devoluciones que gastos) no
 * dibuja barra.
 */
export function CategoryBars({ categories, currency }: CategoryBarsProps) {
  const total = categories.reduce((sum, item) => sum + Math.max(item.amount_cents, 0), 0);
  const largest = Math.max(...categories.map((item) => item.amount_cents), 1);
  return (
    <ul
      className="category-bars"
      aria-label="Gasto por categoría"
    >
      {categories.map((item) => {
        const amount = formatMoney(item.amount_cents, currency, currency);
        const share = shareText(item.amount_cents, total);
        const width = item.amount_cents > 0 ? (item.amount_cents / largest) * 100 : 0;
        return (
          <li
            key={item.category_id}
            className="category-bars__item"
            title={`${item.name}: ${amount} · ${share} del gasto · ${item.count} movimientos`}
          >
            <span className="category-bars__head">
              <span className="person-name">
                <PersonColor color={item.color} />
                <span>{item.name}</span>
              </span>
              <span className="amount">
                {amount}
                <span className="muted"> · {share}</span>
              </span>
            </span>
            <span
              className="category-bars__track"
              aria-hidden="true"
            >
              <span
                className="category-bars__bar"
                style={{ width: `${width}%` }}
              />
            </span>
          </li>
        );
      })}
    </ul>
  );
}
