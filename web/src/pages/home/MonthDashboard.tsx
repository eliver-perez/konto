import { useCallback, useState } from "react";

import { ButtonLink } from "../../components/ButtonLink";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { MonthNav } from "../../components/MonthNav";
import { Notice } from "../../components/Notice";
import { StatTile } from "../../components/StatTile";
import { useLoad } from "../../hooks/useLoad";
import { monthOf, todayInZone } from "../../lib/dates";
import { fetchDashboard } from "../../lib/ledgerEndpoints";
import type { Space } from "../../lib/types";
import { CategoryBars } from "./CategoryBars";

/** Propiedades de MonthDashboard. */
interface MonthDashboardProps {
  space: Space;
}

/**
 * Tablero provisional del espacio (paso 16 del prompt; el completo es de la etapa 8): ingresos,
 * gastos y diferencia del mes en la moneda base, el dinero que salió sin registrar (los ajustes
 * de la verificación de saldo) y el gasto por categoría. Las transferencias y los pagos de
 * tarjeta no cuentan (D-043).
 */
export function MonthDashboard({ space }: MonthDashboardProps) {
  const current = monthOf(todayInZone(space.timezone));
  const [month, setMonth] = useState(current);
  const load = useCallback(() => fetchDashboard(space.id, month), [space.id, month]);
  const board = useLoad(load);
  const data = board.data;

  return (
    <Card
      title="Tu mes"
      actions={
        <MonthNav
          month={month}
          latest={current}
          onChange={setMonth}
        />
      }
    >
      {data === null ? (
        board.error !== null ? (
          <ErrorState
            message={board.error.message}
            onRetry={board.reload}
          />
        ) : (
          <Loading />
        )
      ) : (
        <div className="stack">
          <dl className="stat-row">
            <StatTile label="Ingresos">
              <Money
                cents={data.income_cents}
                currency={data.currency}
                baseCurrency={data.currency}
              />
            </StatTile>
            <StatTile
              label="Gastos"
              hint="Menos devoluciones"
            >
              <Money
                cents={data.expense_cents}
                currency={data.currency}
                baseCurrency={data.currency}
              />
            </StatTile>
            <StatTile label="Diferencia">
              <Money
                cents={data.difference_cents}
                currency={data.currency}
                baseCurrency={data.currency}
                colored
              />
            </StatTile>
            {data.unrecorded_cents !== 0 && (
              <StatTile
                label="Sin registrar"
                hint="Diferencias al verificar saldos"
              >
                <Money
                  cents={data.unrecorded_cents}
                  currency={data.currency}
                  baseCurrency={data.currency}
                />
              </StatTile>
            )}
          </dl>
          {data.unconverted > 0 && (
            <Notice tone="warning">
              {data.unconverted === 1
                ? "Un movimiento en otra moneda no se sumó: falta su tipo de cambio."
                : `${data.unconverted} movimientos en otra moneda no se sumaron: falta su tipo de cambio.`}
            </Notice>
          )}
          <h3>Gasto por categoría</h3>
          {data.by_category.length === 0 ? (
            <p className="muted">No hay gastos en este mes.</p>
          ) : (
            <CategoryBars
              categories={data.by_category}
              currency={data.currency}
            />
          )}
          <div className="cluster">
            <ButtonLink to="/capturar">Capturar</ButtonLink>
            <ButtonLink
              to="/movimientos"
              variant="secondary"
            >
              Ver movimientos
            </ButtonLink>
          </div>
        </div>
      )}
    </Card>
  );
}
