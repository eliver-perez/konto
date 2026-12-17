import { Badge } from "../../components/Badge";
import { PersonColor } from "../../components/PersonColor";
import type { Budget } from "../../lib/analysisTypes";
import { classNames } from "../../lib/classNames";
import { formatMoney } from "../../lib/format";

/** Propiedades de BudgetProgress. */
interface BudgetProgressProps {
  budget: Budget;
  currency: string;
}

/** En qué punto va un tope: bien, ya pasó el primer aviso o ya se pasó del tope. */
type BudgetState = "ok" | "warning" | "over";

/** Decide el punto de un tope a partir de lo gastado. */
function stateOf(budget: Budget): BudgetState {
  if (budget.spent_cents >= budget.monthly_limit_cents) {
    return "over";
  }
  return budget.percent >= budget.alert_at_percent ? "warning" : "ok";
}

/**
 * Avance de un tope (sección 13.1): la categoría, lo gastado contra el tope, lo que queda y una
 * barra que se llena. La barra cambia de color al pasar el primer aviso y al llegar al tope,
 * pero el estado siempre va escrito (etiqueta y cifras): el color solo lo acompaña.
 */
export function BudgetProgress({ budget, currency }: BudgetProgressProps) {
  const state = stateOf(budget);
  const spent = formatMoney(budget.spent_cents, currency, currency);
  const limit = formatMoney(budget.monthly_limit_cents, currency, currency);
  const width = Math.min(Math.max(budget.percent, 0), 100);
  return (
    <div className="budget-progress">
      <span className="budget-progress__head">
        <span className="person-name">
          <PersonColor color={budget.category_color} />
          <span>
            {budget.parent_name !== "" && <span className="muted">{budget.parent_name} › </span>}
            {budget.category_name}
          </span>
          {state === "over" && <Badge tone="negative">Pasó el tope</Badge>}
          {state === "warning" && <Badge tone="warning">Cerca del tope</Badge>}
        </span>
        <span className="amount">
          {spent}
          <span className="muted"> de {limit}</span>
        </span>
      </span>
      <span
        className="budget-progress__track"
        role="progressbar"
        aria-label={`${budget.category_name}: ${budget.percent} % del tope`}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={width}
      >
        <span
          className={classNames("budget-progress__bar", `budget-progress__bar--${state}`)}
          style={{ width: `${width}%` }}
        />
      </span>
      <span className="muted small">
        {budget.remaining_cents >= 0
          ? `Quedan ${formatMoney(budget.remaining_cents, currency, currency)} · ${budget.percent} %`
          : `Se pasó por ${formatMoney(-budget.remaining_cents, currency, currency)} · ${budget.percent} %`}
        {` · primer aviso al ${budget.alert_at_percent} %`}
      </span>
    </div>
  );
}
