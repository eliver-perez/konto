import { Button } from "../../components/Button";
import type { Budget } from "../../lib/analysisTypes";
import { BudgetProgress } from "./BudgetProgress";

/** Propiedades de BudgetList. */
interface BudgetListProps {
  budgets: ReadonlyArray<Budget>;
  currency: string;
  /** Texto si no hay topes. */
  empty: string;
  /** Abre el cambio de un tope; sin él (quien no es Titular) no hay botón. */
  onEdit?: (budget: Budget) => void;
  /** Apaga o prende un tope; sin él no hay botón. */
  onToggle?: (budget: Budget) => void;
}

/**
 * Lista de topes, cada uno con su avance y, para el Titular, los botones de cambiarlo y de
 * apagarlo o volver a prenderlo.
 */
export function BudgetList({ budgets, currency, empty, onEdit, onToggle }: BudgetListProps) {
  if (budgets.length === 0) {
    return <p className="muted">{empty}</p>;
  }
  return (
    <ul className="stack stack--loose">
      {budgets.map((budget) => (
        <li
          key={budget.id}
          className="stack stack--tight"
        >
          <BudgetProgress
            budget={budget}
            currency={currency}
          />
          {(onEdit !== undefined || onToggle !== undefined) && (
            <div className="cluster cluster--tight">
              {onEdit !== undefined && (
                <Button
                  variant="secondary"
                  small
                  onClick={() => onEdit(budget)}
                >
                  Cambiar
                </Button>
              )}
              {onToggle !== undefined && (
                <Button
                  variant="secondary"
                  small
                  onClick={() => onToggle(budget)}
                >
                  {budget.active ? "Apagar" : "Volver a prender"}
                </Button>
              )}
            </div>
          )}
        </li>
      ))}
    </ul>
  );
}
