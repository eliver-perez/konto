import { Button } from "../../components/Button";
import { MonthNav } from "../../components/MonthNav";
import { SelectField, type SelectOption } from "../../components/SelectField";
import type { CfdiFilter } from "../../lib/cfdiTypes";

/** Opciones del filtro de sentido. */
const DIRECTION_OPTIONS: ReadonlyArray<SelectOption<CfdiFilter["direction"]>> = [
  { value: "", label: "Todos" },
  { value: "issued", label: "Emitidos" },
  { value: "received", label: "Recibidos" },
  { value: "unknown", label: "Sin sentido (hay que decirlo)" },
];

/** Opciones del filtro de estado. */
const STATUS_OPTIONS: ReadonlyArray<SelectOption<CfdiFilter["status"]>> = [
  { value: "", label: "Todos" },
  { value: "pending", label: "Pendientes" },
  { value: "partial", label: "Pagadas en parte" },
  { value: "linked", label: "Pagadas o ligados" },
  { value: "ignored", label: "Ignorados" },
];

/** Opciones del filtro de tipo de comprobante. */
const KIND_OPTIONS: ReadonlyArray<SelectOption<CfdiFilter["kind"]>> = [
  { value: "", label: "Todos" },
  { value: "I", label: "Facturas" },
  { value: "E", label: "Notas de crédito" },
  { value: "P", label: "Complementos de pago" },
];

/** Propiedades de CfdiFilters. */
interface CfdiFiltersProps {
  filter: CfdiFilter;
  /** Mes actual, en la zona del espacio: a él vuelve «Ver por mes». */
  currentMonth: string;
  onChange: (filter: CfdiFilter) => void;
}

/**
 * Filtros de la lista de CFDI: el mes (con flechas, o todos los meses), el sentido, el estado y el
 * tipo de comprobante. Caben en el celular porque son listas desplegables apiladas.
 */
export function CfdiFilters({ filter, currentMonth, onChange }: CfdiFiltersProps) {
  return (
    <div className="stack">
      <div className="cluster cluster--between">
        {filter.month === "" ? (
          <span className="muted">Todos los meses</span>
        ) : (
          <MonthNav
            month={filter.month}
            onChange={(month) => onChange({ ...filter, month })}
          />
        )}
        <Button
          variant="secondary"
          small
          onClick={() => onChange({ ...filter, month: filter.month === "" ? currentMonth : "" })}
        >
          {filter.month === "" ? "Ver por mes" : "Ver todos los meses"}
        </Button>
      </div>
      <div className="filters">
        <SelectField
          label="Sentido"
          value={filter.direction}
          options={DIRECTION_OPTIONS}
          onValueChange={(direction) => onChange({ ...filter, direction })}
        />
        <SelectField
          label="Estado"
          value={filter.status}
          options={STATUS_OPTIONS}
          onValueChange={(status) => onChange({ ...filter, status })}
        />
        <SelectField
          label="Tipo"
          value={filter.kind}
          options={KIND_OPTIONS}
          onValueChange={(kind) => onChange({ ...filter, kind })}
        />
      </div>
    </div>
  );
}
