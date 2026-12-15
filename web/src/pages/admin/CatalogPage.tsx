import { useCallback, useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { fetchPanelCatalog } from "../../lib/ledgerEndpoints";
import type { Bank, Currency } from "../../lib/ledgerTypes";
import { BankDialog } from "./BankDialog";
import { CurrencyDialog } from "./CurrencyDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog = { kind: "bank"; bank?: Bank } | { kind: "currency"; currency?: Currency } | null;

/** Insignia de un elemento del catálogo: activo o inactivo. */
function ActiveBadge({ active }: { active: boolean }) {
  return active ? <Badge tone="positive">Activo</Badge> : <Badge tone="warning">Inactivo</Badge>;
}

/**
 * Catálogo global de bancos y monedas del panel (paso 6 del prompt de la etapa 3). Lo ven
 * todos los clientes al dar de alta cuentas y capturar en otra moneda. Nada se borra: un
 * elemento inactivo deja de ofrecerse, pero las cuentas y movimientos que ya lo usan lo
 * conservan.
 */
export function CatalogPage() {
  const catalog = useLoad(fetchPanelCatalog);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);

  /** Cierra el diálogo, avisa del resultado y vuelve a leer el catálogo. */
  const handleDone = useCallback(
    (text: string) => {
      setDialog(null);
      setMessage(text);
      catalog.reload();
    },
    [catalog],
  );

  if (catalog.data === null) {
    return catalog.error !== null ? (
      <ErrorState
        message={catalog.error.message}
        onRetry={catalog.reload}
      />
    ) : (
      <Loading />
    );
  }

  const bankColumns: ReadonlyArray<Column<Bank>> = [
    {
      key: "short_name",
      header: "Banco",
      render: (bank) => (
        <span>
          <span className="table__primary">{bank.short_name}</span>
          <br />
          <span className="table__secondary">{bank.name}</span>
        </span>
      ),
    },
    {
      key: "status",
      header: "Estado",
      card: "aside",
      render: (bank) => <ActiveBadge active={bank.active} />,
    },
    { key: "order", header: "Orden", align: "right", render: (bank) => bank.sort_order },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (bank) => (
        <Button
          variant="secondary"
          small
          onClick={() => setDialog({ kind: "bank", bank })}
        >
          Editar
        </Button>
      ),
    },
  ];

  const currencyColumns: ReadonlyArray<Column<Currency>> = [
    {
      key: "code",
      header: "Moneda",
      render: (currency) => (
        <span>
          <span className="table__primary">{currency.code}</span>
          <br />
          <span className="table__secondary">{currency.name}</span>
        </span>
      ),
    },
    {
      key: "status",
      header: "Estado",
      card: "aside",
      render: (currency) => <ActiveBadge active={currency.active} />,
    },
    { key: "symbol", header: "Símbolo", render: (currency) => currency.symbol },
    {
      key: "decimals",
      header: "Decimales",
      align: "right",
      render: (currency) => currency.decimals,
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (currency) => (
        <Button
          variant="secondary"
          small
          onClick={() => setDialog({ kind: "currency", currency })}
        >
          Editar
        </Button>
      ),
    },
  ];

  return (
    <div className="stack">
      {message !== null && <Notice tone="success">{message}</Notice>}
      <Card
        title="Bancos"
        actions={
          <Button
            small
            onClick={() => setDialog({ kind: "bank" })}
          >
            Agregar banco
          </Button>
        }
      >
        <DataList
          caption="Bancos del catálogo"
          columns={bankColumns}
          rows={catalog.data.banks}
          rowKey={(bank) => bank.id}
          empty="El catálogo no tiene bancos."
        />
      </Card>
      <Card
        title="Monedas"
        actions={
          <Button
            small
            onClick={() => setDialog({ kind: "currency" })}
          >
            Agregar moneda
          </Button>
        }
      >
        <DataList
          caption="Monedas del catálogo"
          columns={currencyColumns}
          rows={catalog.data.currencies}
          rowKey={(currency) => currency.code}
          empty="El catálogo no tiene monedas."
        />
      </Card>
      {dialog?.kind === "bank" && (
        <BankDialog
          bank={dialog.bank}
          onClose={() => setDialog(null)}
          onSaved={(bank) => handleDone(`${bank.short_name} quedó guardado en el catálogo.`)}
        />
      )}
      {dialog?.kind === "currency" && (
        <CurrencyDialog
          currency={dialog.currency}
          onClose={() => setDialog(null)}
          onSaved={(currency) => handleDone(`${currency.code} quedó guardada en el catálogo.`)}
        />
      )}
    </div>
  );
}
