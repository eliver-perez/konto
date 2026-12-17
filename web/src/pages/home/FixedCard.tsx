import { useCallback } from "react";

import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { useLoad } from "../../hooks/useLoad";
import { fetchFixedExpenses } from "../../lib/analysisEndpoints";
import type { Space } from "../../lib/types";
import { FixedTotals } from "../fixed/FixedTotals";

/** Propiedades de FixedCard. */
interface FixedCardProps {
  space: Space;
}

/**
 * Compromisos fijos del mes en curso (sección 12.5): los cargos recurrentes confirmados y las
 * mensualidades de meses sin intereses, con su peso frente al ingreso esperado. Son los mismos
 * totales de «Gastos fijos» y no cambian con los filtros del tablero: siempre son los de hoy.
 */
export function FixedCard({ space }: FixedCardProps) {
  const load = useCallback(() => fetchFixedExpenses(space.id), [space.id]);
  const fixed = useLoad(load);
  const view = fixed.data;
  const empty = view !== null && view.series.length === 0 && view.plans.length === 0;

  return (
    <Card
      title="Compromisos fijos del mes"
      actions={
        <ButtonLink
          to="/gastos-fijos"
          variant="secondary"
        >
          Ver gastos fijos
        </ButtonLink>
      }
    >
      {view === null ? (
        fixed.error !== null ? (
          <ErrorState
            message={fixed.error.message}
            onRetry={fixed.reload}
          />
        ) : (
          <Loading />
        )
      ) : empty ? (
        <p className="muted">
          Aún no hay cargos recurrentes confirmados ni compras a meses sin intereses.
        </p>
      ) : (
        <FixedTotals view={view} />
      )}
    </Card>
  );
}
