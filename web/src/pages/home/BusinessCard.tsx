import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { StatTile } from "../../components/StatTile";
import type { BusinessSplit } from "../../lib/ledgerTypes";

/** Propiedades de BusinessCard. */
interface BusinessCardProps {
  business: BusinessSplit;
  /** Moneda base, la de los importes. */
  currency: string;
}

/** Parte de un total que es un importe, en palabras: «35 % del gasto». */
function shareOf(part: number, other: number, noun: string): string {
  const total = part + other;
  if (total <= 0 || part <= 0) {
    return `0 % ${noun}`;
  }
  return `${Math.round((part / total) * 100)} % ${noun}`;
}

/**
 * Negocio contra personal (sección 12.5): los gastos y los ingresos marcados como de negocio
 * frente a los demás. Son dos partes de un total, así que se muestran como cifras con su
 * porcentaje y no como gráfica de pastel (D-083). Si nada del periodo está marcado como de
 * negocio, solo se dice eso.
 */
export function BusinessCard({ business, currency }: BusinessCardProps) {
  const none = business.business_expense_cents === 0 && business.business_income_cents === 0;
  return (
    <Card title="Negocio y personal">
      {none ? (
        <p className="muted">Nada de este periodo está marcado como de negocio.</p>
      ) : (
        <dl className="stat-row">
          <StatTile
            label="Gastos de negocio"
            hint={shareOf(
              business.business_expense_cents,
              business.personal_expense_cents,
              "del gasto",
            )}
          >
            <Money
              cents={business.business_expense_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
          <StatTile
            label="Gastos personales"
            hint={shareOf(
              business.personal_expense_cents,
              business.business_expense_cents,
              "del gasto",
            )}
          >
            <Money
              cents={business.personal_expense_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
          <StatTile
            label="Ingresos de negocio"
            hint={shareOf(
              business.business_income_cents,
              business.personal_income_cents,
              "del ingreso",
            )}
          >
            <Money
              cents={business.business_income_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
          <StatTile
            label="Ingresos personales"
            hint={shareOf(
              business.personal_income_cents,
              business.business_income_cents,
              "del ingreso",
            )}
          >
            <Money
              cents={business.personal_income_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
        </dl>
      )}
    </Card>
  );
}
