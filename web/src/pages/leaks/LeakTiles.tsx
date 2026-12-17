import { Money } from "../../components/Money";
import { StatTile } from "../../components/StatTile";
import type { Leaks } from "../../lib/analysisTypes";
import { formatCount, formatMoney } from "../../lib/format";

/** Propiedades de LeakTiles. */
interface LeakTilesProps {
  leaks: Leaks;
}

/** «1 ajuste» o «3 ajustes»: un número con su palabra en singular o plural. */
function counted(count: number, singular: string, plural: string): string {
  return `${formatCount(count)} ${count === 1 ? singular : plural}`;
}

/**
 * Fila de indicadores de «Fugas del mes» (sección 12.4): lo que salió sin registrar, los
 * intereses y comisiones, el gasto hormiga, lo que comprometen al mes los recurrentes
 * confirmados y lo que sigue «Por identificar». Cada cifra lleva debajo de qué se compone.
 */
export function LeakTiles({ leaks }: LeakTilesProps) {
  const currency = leaks.currency;
  const threshold = formatMoney(leaks.ant.threshold_cents, currency, currency);
  return (
    <dl className="stat-row">
      <StatTile
        label="Sin registrar"
        hint={
          leaks.unrecorded_count === 0
            ? "Sin ajustes al verificar saldos"
            : `${counted(leaks.unrecorded_count, "ajuste", "ajustes")} al verificar saldos`
        }
      >
        <Money
          cents={leaks.unrecorded_cents}
          currency={currency}
          baseCurrency={currency}
        />
      </StatTile>
      <StatTile
        label="Intereses y comisiones"
        hint={counted(leaks.interest_fees_count, "cargo", "cargos")}
      >
        <Money
          cents={leaks.interest_fees_cents}
          currency={currency}
          baseCurrency={currency}
        />
      </StatTile>
      <StatTile
        label="Gasto hormiga"
        hint={`${counted(leaks.ant.count, "compra", "compras")} de menos de ${threshold}`}
      >
        <Money
          cents={leaks.ant.total_cents}
          currency={currency}
          baseCurrency={currency}
        />
      </StatTile>
      <StatTile
        label="Recurrentes al mes"
        hint={
          leaks.recurring.suggested_count === 0
            ? counted(leaks.recurring.confirmed_count, "confirmado", "confirmados")
            : `${counted(leaks.recurring.confirmed_count, "confirmado", "confirmados")} · ${formatCount(leaks.recurring.suggested_count)} por confirmar`
        }
      >
        <Money
          cents={leaks.recurring.monthly_cents}
          currency={currency}
          baseCurrency={currency}
        />
      </StatTile>
      <StatTile
        label="Por identificar"
        hint={`${formatMoney(leaks.to_identify.out_cents, currency, currency)} en salidas, de cualquier mes`}
      >
        {formatCount(leaks.to_identify.count)}
      </StatTile>
    </dl>
  );
}
