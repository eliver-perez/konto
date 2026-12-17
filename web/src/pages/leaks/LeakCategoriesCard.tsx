import { Badge } from "../../components/Badge";
import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { PersonColor } from "../../components/PersonColor";
import type { LeakCategory } from "../../lib/analysisTypes";
import { formatMoney } from "../../lib/format";

/** Propiedades de LeakCategoriesCard. */
interface LeakCategoriesCardProps {
  categories: ReadonlyArray<LeakCategory>;
  currency: string;
}

/** Explica por qué una categoría aparece: cuánto va arriba de su promedio y si pasó su tope. */
function reasons(category: LeakCategory, currency: string): string[] {
  const texts: string[] = [];
  if (category.reasons.includes("average") && category.change_percent !== null) {
    const average = formatMoney(category.average_cents, currency, currency);
    texts.push(`${category.change_percent} % arriba de su promedio de tres meses (${average})`);
  }
  if (category.reasons.includes("budget") && category.limit_cents !== null) {
    texts.push(`Pasó su tope de ${formatMoney(category.limit_cents, currency, currency)}`);
  }
  return texts;
}

/**
 * Categorías que van arriba de lo normal (sección 12.4): más de 20 % sobre su promedio de los
 * tres meses anteriores o arriba de su tope. Cada una dice lo gastado y el motivo, escrito: la
 * etiqueta de color solo lo acompaña.
 */
export function LeakCategoriesCard({ categories, currency }: LeakCategoriesCardProps) {
  return (
    <Card
      title="Categorías arriba de lo normal"
      actions={
        <ButtonLink
          to="/topes"
          variant="secondary"
          small
        >
          Ver topes
        </ButtonLink>
      }
    >
      {categories.length === 0 ? (
        <p className="muted">Ninguna categoría va arriba de su promedio ni de su tope.</p>
      ) : (
        <ul className="stack">
          {categories.map((category) => (
            <li
              key={category.category_id}
              className="stack stack--tight"
            >
              <span className="cluster cluster--between">
                <span className="person-name">
                  <PersonColor color={category.color} />
                  <span>{category.name}</span>
                  {category.reasons.includes("budget") && (
                    <Badge tone="negative">Pasó su tope</Badge>
                  )}
                </span>
                <span className="amount">
                  {formatMoney(category.spent_cents, currency, currency)}
                </span>
              </span>
              <span className="muted small">{reasons(category, currency).join(" · ")}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
