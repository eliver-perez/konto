import { Card } from "../../components/Card";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { StatTile } from "../../components/StatTile";
import { formatMonth } from "../../lib/dates";
import type { Dashboard } from "../../lib/ledgerTypes";
import { previousText, rangeText } from "./boardFilter";
import { ChangeHint } from "./ChangeHint";

/** Propiedades de SummaryCard. */
interface SummaryCardProps {
  board: Dashboard;
  /** Hay filtros de persona, cuenta o ámbito puestos. */
  filtered: boolean;
}

/**
 * Cifras principales del periodo (sección 12.5): ingresos, gastos y diferencia, cada una
 * comparada con el periodo anterior del mismo largo, y el dinero que salió sin registrar (los
 * ajustes de la verificación de saldo), que va aparte porque no es un gasto. Las transferencias y
 * los pagos de tarjeta no cuentan (D-043).
 */
export function SummaryCard({ board, filtered }: SummaryCardProps) {
  const currency = board.currency;
  const period = previousText(board.month, board.previous);
  const title =
    board.month !== ""
      ? `Resumen de ${formatMonth(board.month)}`
      : `Resumen ${rangeText(board.from, board.to)}`;

  return (
    <Card title={title}>
      <div className="stack">
        <dl className="stat-row">
          <StatTile
            label="Ingresos"
            hint={
              <ChangeHint
                current={board.income_cents}
                previous={board.previous.income_cents}
                period={period}
                currency={currency}
                upIsGood
              />
            }
          >
            <Money
              cents={board.income_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
          <StatTile
            label="Gastos"
            hint={
              <ChangeHint
                current={board.expense_cents}
                previous={board.previous.expense_cents}
                period={period}
                currency={currency}
                upIsGood={false}
              />
            }
          >
            <Money
              cents={board.expense_cents}
              currency={currency}
              baseCurrency={currency}
            />
          </StatTile>
          <StatTile
            label="Diferencia"
            hint={
              <ChangeHint
                current={board.difference_cents}
                previous={board.previous.difference_cents}
                period={period}
                currency={currency}
              />
            }
          >
            <Money
              cents={board.difference_cents}
              currency={currency}
              baseCurrency={currency}
              colored
            />
          </StatTile>
          {board.unrecorded_cents !== 0 && (
            <StatTile
              label="Sin registrar"
              hint="Diferencias al verificar saldos"
            >
              <Money
                cents={board.unrecorded_cents}
                currency={currency}
                baseCurrency={currency}
              />
            </StatTile>
          )}
        </dl>
        <p className="muted">
          Los gastos ya descuentan las devoluciones; las transferencias y los pagos de tarjeta no
          cuentan.{filtered && " Las cifras son solo de los filtros elegidos."}
        </p>
        {board.unconverted > 0 && (
          <Notice tone="warning">
            {board.unconverted === 1
              ? "Un movimiento en otra moneda no se sumó: falta su tipo de cambio."
              : `${board.unconverted} movimientos en otra moneda no se sumaron: falta su tipo de cambio.`}
          </Notice>
        )}
      </div>
    </Card>
  );
}
