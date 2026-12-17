import { Button } from "../../components/Button";
import { Money } from "../../components/Money";
import { SearchForm } from "../../components/SearchForm";
import type { CfdiAllocationInvoice } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";

/** Propiedades de AllocationOffered. */
interface AllocationOfferedProps {
  invoices: ReadonlyArray<CfdiAllocationInvoice>;
  search: string;
  busy: boolean;
  onSearch: (text: string) => void;
  onAdd: (invoice: CfdiAllocationInvoice) => void;
}

/**
 * Las facturas que se pueden agregar al reparto de un movimiento: las del mismo sentido con algo
 * por aplicar, de la fecha del movimiento hacia atrás, las más recientes primero. Se buscan por
 * folio, UUID, RFC o nombre.
 */
export function AllocationOffered({
  invoices,
  search,
  busy,
  onSearch,
  onAdd,
}: AllocationOfferedProps) {
  return (
    <div className="stack">
      <h3>Agregar facturas</h3>
      <SearchForm
        label="Buscar facturas"
        placeholder="Folio, RFC o nombre"
        initialText={search}
        onSearch={onSearch}
      />
      {invoices.length === 0 ? (
        <p className="muted">No hay más facturas con saldo que vayan con este movimiento.</p>
      ) : (
        <ul
          className="upload-results"
          aria-label="Facturas para agregar"
        >
          {invoices.map((invoice) => (
            <li
              key={invoice.document.id}
              className="upload-results__item cluster cluster--between"
            >
              <span className="stack stack--tight">
                <span>Factura {invoice.label}</span>
                <span className="muted">
                  {invoice.counterpart === "" ? "" : `${invoice.counterpart} · `}
                  {formatDate(invoice.document.issue_date)} · le faltan{" "}
                  <Money
                    cents={invoice.available_cents}
                    currency={invoice.document.currency}
                  />
                </span>
              </span>
              <Button
                small
                variant="secondary"
                disabled={busy}
                onClick={() => onAdd(invoice)}
              >
                Agregar
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
