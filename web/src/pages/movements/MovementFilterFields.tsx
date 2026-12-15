import { Field } from "../../components/Field";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { accountOptions, anyCategoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { TransactionFilter } from "../../lib/ledgerTypes";
import {
  BUSINESS_FILTER_OPTIONS,
  SOURCE_FILTER_OPTIONS,
  STATUS_FILTER_OPTIONS,
  TYPE_FILTER_OPTIONS,
} from "../../lib/movements";

/** Propiedades de MovementFilterFields. */
interface MovementFilterFieldsProps {
  filter: TransactionFilter;
  /** Cuentas, categorías y personas del espacio. */
  options: LedgerOptions;
  /** Se llama con el filtro que cambió y su valor nuevo. */
  onChange: (key: keyof TransactionFilter, value: string) => void;
}

/**
 * Campos de los filtros de la lista de movimientos (fecha, cuenta, categoría, persona, tipo,
 * negocio o personal, origen y estado). Se usan en línea en escritorio y dentro del panel de
 * filtros en el celular. La búsqueda por texto va aparte.
 */
export function MovementFilterFields({ filter, options, onChange }: MovementFilterFieldsProps) {
  return (
    <>
      <Field
        label="Desde"
        type="date"
        value={filter.from}
        onValueChange={(value) => onChange("from", value)}
      />
      <Field
        label="Hasta"
        type="date"
        value={filter.to}
        onValueChange={(value) => onChange("to", value)}
      />
      <SelectField
        label="Cuenta"
        value={filter.account_id}
        options={[
          { value: "", label: "Todas" },
          ...accountOptions(options.accounts, filter.account_id),
        ]}
        onValueChange={(value) => onChange("account_id", value)}
      />
      <SelectField
        label="Categoría"
        value={filter.category_id}
        options={[
          { value: "", label: "Todas" },
          ...anyCategoryOptions(options.categories, filter.category_id),
        ]}
        onValueChange={(value) => onChange("category_id", value)}
      />
      <SelectField
        label="Persona"
        value={filter.person_id}
        options={[
          { value: "", label: "Todas" },
          ...personOptions(options.people, filter.person_id),
        ]}
        onValueChange={(value) => onChange("person_id", value)}
      />
      <SelectField
        label="Tipo"
        value={filter.type}
        options={TYPE_FILTER_OPTIONS}
        onValueChange={(value) => onChange("type", value)}
      />
      <SelectField
        label="Negocio o personal"
        value={filter.is_business}
        options={BUSINESS_FILTER_OPTIONS}
        onValueChange={(value) => onChange("is_business", value)}
      />
      <SelectField
        label="Origen"
        value={filter.source}
        options={SOURCE_FILTER_OPTIONS}
        onValueChange={(value) => onChange("source", value)}
      />
      <SelectField
        label="Estado"
        value={filter.status}
        options={STATUS_FILTER_OPTIONS}
        onValueChange={(value) => onChange("status", value)}
      />
    </>
  );
}
