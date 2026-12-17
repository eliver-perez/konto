import { Badge } from "../../components/Badge";
import { Money } from "../../components/Money";
import {
  CFDI_DIRECTION_LABELS,
  CFDI_STATUS_LABELS,
  CFDI_STATUS_TONES,
  cfdiAmount,
  cfdiCounterpart,
  cfdiDate,
  cfdiTitle,
} from "../../lib/cfdiLabels";
import type { CfdiDocument } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";

/** Propiedades de CfdiCard. */
interface CfdiCardProps {
  document: CfdiDocument;
  baseCurrency: string;
}

/**
 * Tarjeta de un CFDI en el celular: arriba la otra parte y el importe; abajo el estado, el sentido,
 * el tipo con su folio y la fecha. La lista la envuelve en un enlace al detalle.
 */
export function CfdiCard({ document, baseCurrency }: CfdiCardProps) {
  const amount = cfdiAmount(document);
  return (
    <>
      <div className="card-list__head">
        <span className="card-list__title">{cfdiCounterpart(document).name}</span>
        <span className="card-list__aside">
          <Money
            cents={amount.cents}
            currency={amount.currency}
            baseCurrency={baseCurrency}
          />
        </span>
      </div>
      <div className="card-list__meta">
        <Badge tone={CFDI_STATUS_TONES[document.status]}>
          {CFDI_STATUS_LABELS[document.status]}
        </Badge>
        {document.direction === null ? (
          <Badge tone="warning">Sin sentido</Badge>
        ) : (
          <span>{CFDI_DIRECTION_LABELS[document.direction]}</span>
        )}
        <span>{cfdiTitle(document)}</span>
        <span>{formatDate(cfdiDate(document))}</span>
      </div>
    </>
  );
}
