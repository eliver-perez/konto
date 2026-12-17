import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { DataList } from "../../components/DataList";
import { Money } from "../../components/Money";
import type { Column } from "../../components/Table";
import { formatDate } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { TRANSACTION_SOURCE_LABELS } from "../../lib/ledgerLabels";
import type { Transaction } from "../../lib/ledgerTypes";
import { movementTitle, signedAmount } from "../../lib/movements";
import { missingText } from "./identifyRules";

/** Propiedades de ToIdentifyList. */
interface ToIdentifyListProps {
  items: ReadonlyArray<Transaction>;
  baseCurrency: string;
  /** Categoría de sistema «Sin categoría», que no cuenta como identificada. */
  uncategorizedId: string;
  /** Movimientos elegidos para la acción por lote. */
  selected: ReadonlySet<string>;
  /** Sin onToggle ni onIdentify (quien solo consulta) no hay acciones. */
  onToggle?: (transactionId: string, checked: boolean) => void;
  onIdentify?: (transaction: Transaction) => void;
}

/**
 * Lista de la bandeja «Por identificar» con el componente de lista de la etapa 3: tabla en el
 * escritorio y tarjetas en el celular. Cada movimiento dice qué le falta y de dónde vino; los que
 * quien usa la aplicación puede cambiar llevan la casilla para el lote y el botón «Identificar».
 */
export function ToIdentifyList({
  items,
  baseCurrency,
  uncategorizedId,
  selected,
  onToggle,
  onIdentify,
}: ToIdentifyListProps) {
  const columns: Column<Transaction>[] = [
    {
      key: "date",
      header: "Fecha",
      render: (item) => <span className="nowrap">{formatDate(item.date)}</span>,
    },
    {
      key: "description",
      header: "Descripción",
      card: "title",
      render: (item) => (
        <span className="stack stack--tight">
          <Link to={`/movimientos/${item.id}`}>{movementTitle(item)}</Link>
          <span className="cluster cluster--tight">
            <Badge tone="warning">{missingText(item, uncategorizedId)}</Badge>
            <span className="small">{TRANSACTION_SOURCE_LABELS[item.source]}</span>
          </span>
        </span>
      ),
    },
    {
      key: "category",
      header: "Categoría",
      render: (item) => (item.category_name === "" ? NO_VALUE : item.category_name),
    },
    { key: "account", header: "Cuenta", render: (item) => item.account_name },
    {
      key: "person",
      header: "Persona",
      render: (item) => (item.person_name === "" ? NO_VALUE : item.person_name),
    },
    {
      key: "amount",
      header: "Importe",
      align: "right",
      card: "aside",
      render: (item) => (
        <Money
          cents={signedAmount(item)}
          currency={item.account_currency}
          baseCurrency={baseCurrency}
          colored
        />
      ),
    },
  ];
  if (onToggle !== undefined && onIdentify !== undefined) {
    columns.push({
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (item) =>
        item.can_edit ? (
          <span className="cluster cluster--tight">
            <Checkbox
              checked={selected.has(item.id)}
              onCheckedChange={(checked) => onToggle(item.id, checked)}
            >
              Elegir
              <span className="visually-hidden">
                {" "}
                {movementTitle(item)} del {formatDate(item.date)}
              </span>
            </Checkbox>
            <Button
              variant="secondary"
              small
              onClick={() => onIdentify(item)}
            >
              Identificar
            </Button>
          </span>
        ) : (
          <span className="small">Lo identifica quien lo capturó o el Titular</span>
        ),
    });
  }

  return (
    <DataList
      caption="Movimientos por identificar"
      columns={columns}
      rows={[...items]}
      rowKey={(item) => item.id}
      empty="No hay movimientos por identificar. Todo tiene categoría y persona."
    />
  );
}
