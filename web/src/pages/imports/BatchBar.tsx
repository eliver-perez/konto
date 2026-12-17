import { useState } from "react";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { SelectField } from "../../components/SelectField";
import { formatCount } from "../../lib/format";
import { DECISION_LABELS } from "../../lib/importLabels";
import type { ImportLinesBatch, LineDecision } from "../../lib/importTypes";
import { anyCategoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { Category } from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";

/** Propiedades de BatchBar. */
interface BatchBarProps {
  /** Líneas elegidas. */
  lineIds: ReadonlyArray<string>;
  categories: ReadonlyArray<Category>;
  people: ReadonlyArray<Person>;
  busy: boolean;
  onApply: (batch: ImportLinesBatch) => void;
  onClear: () => void;
}

/**
 * Acciones por lote de la vista previa (sección 10.7): asignar categoría, persona o decisión a
 * las líneas elegidas. Lo que se deja en «Sin cambio» no se toca; el servidor aplica cada cosa
 * solo a las líneas en que tiene sentido (por ejemplo, una categoría no va en un pago).
 */
export function BatchBar({ lineIds, categories, people, busy, onApply, onClear }: BatchBarProps) {
  const [categoryId, setCategoryId] = useState("");
  const [personId, setPersonId] = useState("");
  const [decision, setDecision] = useState<LineDecision | "">("");
  const nothing = categoryId === "" && personId === "" && decision === "";

  /** Manda solo lo que se eligió cambiar. */
  const apply = () => {
    const batch: ImportLinesBatch = { line_ids: [...lineIds] };
    if (categoryId !== "") {
      batch.category_id = categoryId;
    }
    if (personId !== "") {
      batch.person_id = personId;
    }
    if (decision !== "") {
      batch.decision = decision;
    }
    onApply(batch);
  };

  return (
    <Card title={`${formatCount(lineIds.length)} líneas elegidas`}>
      <div className="stack">
        <SelectField
          label="Categoría"
          value={categoryId}
          options={[{ value: "", label: "Sin cambio" }, ...anyCategoryOptions(categories)]}
          onValueChange={setCategoryId}
        />
        <SelectField
          label="Persona"
          value={personId}
          options={[{ value: "", label: "Sin cambio" }, ...personOptions(people)]}
          onValueChange={setPersonId}
        />
        <SelectField<LineDecision | "">
          label="Decisión"
          value={decision}
          options={[
            { value: "", label: "Sin cambio" },
            { value: "import", label: DECISION_LABELS.import },
            { value: "skip", label: DECISION_LABELS.skip },
            { value: "merge", label: DECISION_LABELS.merge },
          ]}
          onValueChange={setDecision}
        />
        <div className="cluster">
          <Button
            busy={busy}
            disabled={nothing}
            onClick={apply}
          >
            Aplicar a las elegidas
          </Button>
          <Button
            variant="secondary"
            disabled={busy}
            onClick={onClear}
          >
            Quitar la selección
          </Button>
        </div>
      </div>
    </Card>
  );
}
