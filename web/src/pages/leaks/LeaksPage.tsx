import { useCallback, useState } from "react";

import { ButtonLink } from "../../components/ButtonLink";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { MonthNav } from "../../components/MonthNav";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLoad } from "../../hooks/useLoad";
import { fetchLeaks } from "../../lib/analysisEndpoints";
import { monthOf, todayInZone } from "../../lib/dates";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { AntCard } from "./AntCard";
import { LeakCategoriesCard } from "./LeakCategoriesCard";
import { LeakTiles } from "./LeakTiles";
import { NewRecurringCard } from "./NewRecurringCard";

/**
 * «Fugas del mes» (sección 12.4, paso 13 del prompt de la etapa 8): por dónde se va el dinero
 * sin que se note. Lo que salió sin registrar, los intereses y comisiones, el gasto hormiga, los
 * recurrentes (lo que comprometen y los nuevos), las categorías arriba de su promedio o de su
 * tope y lo que falta identificar. Se lee mes por mes; la ve cualquier miembro del espacio.
 */
export function LeaksPage() {
  const space = useCurrentSpace();
  const current = monthOf(todayInZone(space.timezone));
  const [month, setMonth] = useState(current);
  const load = useCallback(() => fetchLeaks(space.id, month), [space.id, month]);
  const leaks = useLoad(load);
  const data = leaks.data;
  const unconverted = data === null ? 0 : data.unconverted + data.ant.unconverted;

  return (
    <div className="page">
      <PageHeader
        title="Fugas del mes"
        lead={space.name}
        actions={
          <MonthNav
            month={month}
            latest={current}
            onChange={setMonth}
          />
        }
      />
      {data === null ? (
        leaks.error !== null ? (
          <ErrorState
            message={leaks.error.message}
            onRetry={leaks.reload}
          />
        ) : (
          <Loading />
        )
      ) : (
        <>
          <LeakTiles leaks={data} />
          {unconverted > 0 && (
            <Notice tone="warning">
              {unconverted === 1
                ? "Un movimiento en otra moneda no se sumó: falta su tipo de cambio."
                : `${unconverted} movimientos en otra moneda no se sumaron: falta su tipo de cambio.`}
            </Notice>
          )}
          {data.to_identify.count > 0 && (
            <div className="cluster">
              <ButtonLink
                to="/por-identificar"
                variant="secondary"
              >
                Identificar movimientos
              </ButtonLink>
            </div>
          )}
          <AntCard ant={data.ant} />
          <LeakCategoriesCard
            categories={data.categories}
            currency={data.currency}
          />
          <NewRecurringCard
            series={data.recurring.new}
            currency={data.currency}
          />
        </>
      )}
    </div>
  );
}
