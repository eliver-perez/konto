import { Badge } from "../../components/Badge";
import { PERIOD_STATUS } from "../../lib/ledgerLabels";
import type { CardPeriodStatus } from "../../lib/ledgerTypes";

/** Marca con el estado de un periodo de tarjeta: «Pendiente», «Pagado sin intereses», etc. */
export function PeriodStatusBadge({ status }: { status: CardPeriodStatus }) {
  const { label, tone } = PERIOD_STATUS[status];
  return <Badge tone={tone}>{label}</Badge>;
}
