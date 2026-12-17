import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { DataList } from "../../components/DataList";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import { formatDate } from "../../lib/dates";
import { formatMoney } from "../../lib/format";
import { DECISION_LABELS, LINE_KIND_LABELS } from "../../lib/importLabels";
import { type ImportLine, LOW_CONFIDENCE } from "../../lib/importTypes";
import { matchText } from "./LineDialog";

/** Propiedades de ImportLinesList. */
interface ImportLinesListProps {
  lines: ReadonlyArray<ImportLine>;
  /** Líneas elegidas para una acción por lote; sin onToggle no se puede elegir ni editar. */
  selected: ReadonlySet<string>;
  onToggle?: (lineId: string, checked: boolean) => void;
  onEdit?: (line: ImportLine) => void;
}

/** Detalle de la descripción: clase, mensualidad, moneda original y confianza baja. */
function LineDetail({ line }: { line: ImportLine }) {
  const parts: string[] = [];
  if (line.kind !== "movement") {
    parts.push(LINE_KIND_LABELS[line.kind]);
  }
  if (line.installment_number !== null && line.installment_months !== null) {
    parts.push(`${line.installment_number} de ${line.installment_months}`);
  }
  if (line.original_currency !== null && line.original_amount_cents !== null) {
    parts.push(formatMoney(line.original_amount_cents, line.original_currency, "MXN"));
  }
  return (
    <span className="stack stack--tight">
      <span className="table__primary">{line.description}</span>
      {parts.length > 0 && <span className="small">{parts.join(" · ")}</span>}
      {line.confidence < LOW_CONFIDENCE && (
        <span>
          <Badge tone="warning">Revisar: lectura dudosa</Badge>
        </span>
      )}
    </span>
  );
}

/**
 * Líneas de la vista previa (sección 10.7): fecha, descripción, importe, persona (con el
 * plástico), categoría propuesta, decisión y, si se parece a un movimiento que ya existe, cuál.
 * Las de lectura dudosa (OCR con confianza menor a 0.8) llevan una marca. Quien captura elige
 * líneas para las acciones por lote y abre cada una para corregirla.
 */
export function ImportLinesList({ lines, selected, onToggle, onEdit }: ImportLinesListProps) {
  const columns: Column<ImportLine>[] = [
    {
      key: "date",
      header: "Fecha",
      render: (line) => formatDate(line.date),
    },
    {
      key: "description",
      header: "Descripción",
      card: "title",
      render: (line) => <LineDetail line={line} />,
    },
    {
      key: "amount",
      header: "Importe",
      align: "right",
      card: "aside",
      render: (line) => (
        <Money
          cents={line.direction === "in" ? line.amount_cents : -line.amount_cents}
          colored
        />
      ),
    },
    {
      key: "person",
      header: "Persona",
      render: (line) => (
        <span>
          {line.person_name ?? "Sin persona"}
          {line.plastic_last4 !== null && (
            <span className="small"> · plástico {line.plastic_last4}</span>
          )}
        </span>
      ),
    },
    {
      key: "category",
      header: "Categoría",
      render: (line) =>
        line.kind === "payment" ? "No lleva" : (line.category_name ?? "Sin categoría"),
    },
    {
      key: "decision",
      header: "Decisión",
      render: (line) => (
        <span className="stack stack--tight">
          <span>
            <Badge tone={line.decision === "merge" ? "positive" : "neutral"}>
              {DECISION_LABELS[line.decision]}
            </Badge>
          </span>
          {line.match !== null && <span className="small">{matchText(line)}</span>}
        </span>
      ),
    },
  ];
  if (onToggle !== undefined && onEdit !== undefined) {
    columns.push({
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (line) => (
        <span className="cluster cluster--tight">
          <Checkbox
            checked={selected.has(line.id)}
            onCheckedChange={(checked) => onToggle(line.id, checked)}
          >
            Elegir la línea {line.line_no}
          </Checkbox>
          <Button
            variant="secondary"
            small
            onClick={() => onEdit(line)}
          >
            Corregir
          </Button>
        </span>
      ),
    });
  }
  return (
    <DataList
      caption="Líneas del estado de cuenta"
      columns={columns}
      rows={lines}
      rowKey={(line) => line.id}
      empty="El perfil no encontró movimientos en este estado de cuenta."
    />
  );
}
