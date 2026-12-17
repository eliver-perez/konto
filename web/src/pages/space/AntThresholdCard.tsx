import { useCallback } from "react";

import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { useLoad } from "../../hooks/useLoad";
import { fetchAnalysisSettings } from "../../lib/analysisEndpoints";
import { AntThresholdForm } from "./AntThresholdForm";

/** Propiedades de AntThresholdCard. */
interface AntThresholdCardProps {
  spaceId: string;
  /** Moneda base del espacio, la del umbral. */
  currency: string;
}

/**
 * Umbral de gasto hormiga del espacio (sección 12.3): los gastos de menos de este importe, en
 * la moneda base, cuentan como compras chicas en «Fugas del mes». Por omisión es de $200; va de
 * $1 a $10,000. Solo lo cambia el Titular, que es quien ve la configuración del espacio.
 */
export function AntThresholdCard({ spaceId, currency }: AntThresholdCardProps) {
  const load = useCallback(() => fetchAnalysisSettings(spaceId), [spaceId]);
  const settings = useLoad(load);
  return (
    <Card title="Gasto hormiga">
      {settings.data === null ? (
        settings.error !== null ? (
          <ErrorState
            message={settings.error.message}
            onRetry={settings.reload}
          />
        ) : (
          <Loading />
        )
      ) : (
        <AntThresholdForm
          spaceId={spaceId}
          currency={currency}
          savedCents={settings.data.ant_expense_threshold_cents}
          onSaved={settings.replace}
        />
      )}
    </Card>
  );
}
