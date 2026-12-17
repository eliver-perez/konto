import { Badge, type BadgeTone } from "../../components/Badge";
import { IMPORT_STATUS_LABELS } from "../../lib/labels";
import type { ImportStatus } from "../../lib/types";

/** Color de cada estado: por revisar llama la atención; fallida, en rojo; confirmada, en verde. */
const TONES: Record<ImportStatus, BadgeTone> = {
  queued: "neutral",
  processing: "neutral",
  review: "warning",
  confirmed: "positive",
  failed: "negative",
  discarded: "neutral",
};

/** Propiedades de ImportStatusBadge. */
interface ImportStatusBadgeProps {
  status: ImportStatus;
}

/** Etiqueta del estado de una importación de estado de cuenta. */
export function ImportStatusBadge({ status }: ImportStatusBadgeProps) {
  return <Badge tone={TONES[status]}>{IMPORT_STATUS_LABELS[status]}</Badge>;
}
