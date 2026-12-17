import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { StatTile } from "../../components/StatTile";
import type { FixedExpenses } from "../../lib/analysisTypes";

/**
 * Totales de «Gastos fijos»: lo comprometido al mes (gastos fijos más MSI) en la moneda base y
 * qué parte del ingreso esperado del mes se lleva. Si falta un tipo de cambio, lo avisa.
 */
export function FixedTotals({ view }: { view: FixedExpenses }) {
  return (
    <div className="stack">
      <dl className="stat-row">
        <StatTile
          label="Comprometido al mes"
          hint={
            view.share_percent === null
              ? "Registra tus fuentes de ingreso para ver su peso."
              : `${view.share_percent} % del ingreso esperado`
          }
        >
          <Money
            cents={view.monthly_total_cents}
            currency={view.currency}
            baseCurrency={view.currency}
          />
        </StatTile>
        <StatTile label="Gastos fijos">
          <Money
            cents={view.series_monthly_cents}
            currency={view.currency}
            baseCurrency={view.currency}
          />
        </StatTile>
        <StatTile label="Meses sin intereses">
          <Money
            cents={view.installments_monthly_cents}
            currency={view.currency}
            baseCurrency={view.currency}
          />
        </StatTile>
        {view.expected_income_cents !== null && (
          <StatTile label="Ingreso esperado">
            <Money
              cents={view.expected_income_cents}
              currency={view.currency}
              baseCurrency={view.currency}
            />
          </StatTile>
        )}
      </dl>
      {view.unconverted > 0 && (
        <Notice tone="warning">
          {view.unconverted === 1
            ? "Un compromiso en otra moneda no se sumó: falta su tipo de cambio."
            : `${view.unconverted} compromisos en otra moneda no se sumaron: falta su tipo de cambio.`}
        </Notice>
      )}
    </div>
  );
}
