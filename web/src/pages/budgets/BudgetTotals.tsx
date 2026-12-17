import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { StatTile } from "../../components/StatTile";
import type { BudgetList } from "../../lib/analysisTypes";

/** Propiedades de BudgetTotals. */
interface BudgetTotalsProps {
  list: BudgetList;
}

/**
 * Totales de los topes prendidos en el mes: la suma de los topes, lo gastado en sus categorías
 * y lo que queda. Avisa si algún gasto en otra moneda no se sumó por falta de tipo de cambio.
 */
export function BudgetTotals({ list }: BudgetTotalsProps) {
  const currency = list.currency;
  return (
    <>
      <dl className="stat-row">
        <StatTile label="Suma de los topes">
          <Money
            cents={list.limit_cents}
            currency={currency}
            baseCurrency={currency}
          />
        </StatTile>
        <StatTile label="Gastado">
          <Money
            cents={list.spent_cents}
            currency={currency}
            baseCurrency={currency}
          />
        </StatTile>
        <StatTile label="Queda">
          <Money
            cents={list.limit_cents - list.spent_cents}
            currency={currency}
            baseCurrency={currency}
            colored
          />
        </StatTile>
      </dl>
      {list.unconverted > 0 && (
        <Notice tone="warning">
          {list.unconverted === 1
            ? "Un gasto en otra moneda no se sumó: falta su tipo de cambio."
            : `${list.unconverted} gastos en otra moneda no se sumaron: falta su tipo de cambio.`}
        </Notice>
      )}
    </>
  );
}
