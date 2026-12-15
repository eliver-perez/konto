import { Button } from "../../components/Button";
import type { TransactionFilter } from "../../lib/ledgerTypes";
import type { ActiveFilter } from "../../lib/movements";

/** Propiedades de FilterSummary. */
interface FilterSummaryProps {
  filters: ReadonlyArray<ActiveFilter>;
  /** Quita un filtro. */
  onRemove: (key: keyof TransactionFilter) => void;
  /** Quita todos los filtros. */
  onClear: () => void;
}

/**
 * Resumen de los filtros activos encima de la lista de movimientos en el celular, donde los
 * campos quedan dentro del panel: cada filtro se ve como una etiqueta que se puede quitar.
 */
export function FilterSummary({ filters, onRemove, onClear }: FilterSummaryProps) {
  if (filters.length === 0) {
    return null;
  }
  return (
    <div
      className="filter-summary"
      aria-label="Filtros activos"
      role="group"
    >
      <ul className="filter-summary__list">
        {filters.map((filter) => (
          <li key={filter.key}>
            <button
              type="button"
              className="filter-chip"
              aria-label={`Quitar el filtro ${filter.label}`}
              onClick={() => onRemove(filter.key)}
            >
              {filter.label}
              <span aria-hidden="true">×</span>
            </button>
          </li>
        ))}
      </ul>
      {filters.length > 1 && (
        <Button
          variant="ghost"
          small
          onClick={onClear}
        >
          Quitar todos
        </Button>
      )}
    </div>
  );
}
