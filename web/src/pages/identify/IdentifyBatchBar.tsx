import { useState } from "react";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { SelectField } from "../../components/SelectField";
import { formatCount } from "../../lib/format";
import { anyCategoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { Category, IdentifyBatch } from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";

/** Propiedades de IdentifyBatchBar. */
interface IdentifyBatchBarProps {
  /** Movimientos elegidos. */
  transactionIds: ReadonlyArray<string>;
  categories: ReadonlyArray<Category>;
  people: ReadonlyArray<Person>;
  busy: boolean;
  onApply: (batch: IdentifyBatch) => void;
  onClear: () => void;
}

/**
 * Identificación por lote de la bandeja «Por identificar» (sección 15.3): la misma categoría o
 * persona para los movimientos elegidos. Lo que se deja en «Sin cambio» no se toca; el servidor
 * aplica la categoría solo a los movimientos de su clase y cuenta los demás como omitidos.
 */
export function IdentifyBatchBar({
  transactionIds,
  categories,
  people,
  busy,
  onApply,
  onClear,
}: IdentifyBatchBarProps) {
  const [categoryId, setCategoryId] = useState("");
  const [personId, setPersonId] = useState("");
  const nothing = categoryId === "" && personId === "";

  /** Manda solo lo que se eligió cambiar. */
  const apply = () => {
    const batch: IdentifyBatch = { transaction_ids: [...transactionIds] };
    if (categoryId !== "") {
      batch.category_id = categoryId;
    }
    if (personId !== "") {
      batch.person_id = personId;
    }
    onApply(batch);
  };

  return (
    <Card title={`${formatCount(transactionIds.length)} movimientos elegidos`}>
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
        <div className="cluster">
          <Button
            busy={busy}
            disabled={nothing}
            onClick={apply}
          >
            Aplicar a los elegidos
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
