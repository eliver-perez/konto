import { useCallback, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { LoadMore } from "../../components/LoadMore";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import type { Column } from "../../components/Table";
import { usePagedList } from "../../hooks/usePagedList";
import { listCfdi } from "../../lib/cfdiEndpoints";
import {
  CFDI_DIRECTION_LABELS,
  CFDI_STATUS_TONES,
  cfdiAmount,
  cfdiCounterpart,
  cfdiDate,
  cfdiStatusLabel,
  cfdiTitle,
} from "../../lib/cfdiLabels";
import type {
  CfdiDocument,
  CfdiFilter,
  CfdiMonthTotals,
  CfdiUploadSummary,
} from "../../lib/cfdiTypes";
import { formatDate, monthOf, todayInZone } from "../../lib/dates";
import type { Page } from "../../lib/types";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { CfdiCard } from "./CfdiCard";
import { CfdiFilters } from "./CfdiFilters";
import { CfdiTotalsCard } from "./CfdiTotalsCard";
import { cfdiParams, readCfdiFilter } from "./cfdiFilter";
import { UploadCfdiDialog } from "./UploadCfdiDialog";

/** Texto de la lista vacía según los filtros. */
function emptyText(filter: CfdiFilter): string {
  if (filter.direction !== "" || filter.status !== "" || filter.kind !== "") {
    return "No hay CFDI que coincidan con los filtros.";
  }
  return filter.month === ""
    ? "Todavía no hay CFDI en este espacio. Sube tus XML o un ZIP."
    : "No hay CFDI de este mes.";
}

/**
 * CFDI del espacio (sección 11 y paso 9 del prompt de la etapa 7): la lista con filtros por mes,
 * sentido, estado y tipo, los totales del mes y la subida de XML o ZIP. En escritorio es una
 * tabla; en el celular, tarjetas que abren el detalle. Los filtros viven en la dirección.
 */
export function CfdiPage() {
  const space = useCurrentSpace();
  const [params, setParams] = useSearchParams();
  const query = params.toString();
  const currentMonth = monthOf(todayInZone(space.timezone));
  const filter = useMemo(
    () => readCfdiFilter(new URLSearchParams(query), currentMonth),
    [query, currentMonth],
  );
  const [uploading, setUploading] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [totals, setTotals] = useState<CfdiMonthTotals | null>(null);
  const canCapture = space.role !== "viewer";

  // Los totales llegan con la primera página; se guardan aparte porque la lista solo conserva los
  // elementos.
  const fetchPage = useCallback(
    async (cursor: string): Promise<Page<CfdiDocument>> => {
      const page = await listCfdi(space.id, filter, cursor);
      if (cursor === "") {
        setTotals(page.totals);
      }
      return page;
    },
    [space.id, filter],
  );
  const list = usePagedList(fetchPage);

  /** Cambia los filtros en la dirección; la lista se vuelve a pedir desde la primera página. */
  const applyFilter = (next: CfdiFilter) => {
    setParams(cfdiParams(next, currentMonth), { replace: true });
  };

  /** Al terminar una subida, avisa y vuelve a leer la lista. */
  const handleUploaded = (summary: CfdiUploadSummary) => {
    setUploading(false);
    if (summary.new > 0 || summary.duplicates > 0) {
      setMessage(
        summary.unknown > 0
          ? "Listo. Algunos CFDI no tienen sentido: ábrelos y di si los emitiste o los recibiste."
          : "Listo: los CFDI quedaron guardados.",
      );
    }
    list.reload();
  };

  const columns: ReadonlyArray<Column<CfdiDocument>> = [
    {
      key: "date",
      header: "Fecha",
      render: (item) => <span className="nowrap">{formatDate(cfdiDate(item))}</span>,
    },
    {
      key: "document",
      header: "Comprobante",
      render: (item) => <Link to={`/cfdi/${item.id}`}>{cfdiTitle(item)}</Link>,
    },
    {
      key: "counterpart",
      header: "Emisor o receptor",
      render: (item) => {
        const counterpart = cfdiCounterpart(item);
        return (
          <span className="stack stack--tight">
            <span>{counterpart.name}</span>
            <span className="muted">{counterpart.rfc}</span>
          </span>
        );
      },
    },
    {
      key: "direction",
      header: "Sentido",
      render: (item) =>
        item.direction === null ? (
          <Badge tone="warning">Sin sentido</Badge>
        ) : (
          CFDI_DIRECTION_LABELS[item.direction]
        ),
    },
    {
      key: "status",
      header: "Estado",
      render: (item) => (
        <span className="cluster cluster--tight">
          <Badge tone={CFDI_STATUS_TONES[item.status]}>{cfdiStatusLabel(item)}</Badge>
          {item.status === "partial" && (
            <span className="muted">
              Le faltan{" "}
              <Money
                cents={item.balance_cents}
                currency={item.currency}
              />
            </span>
          )}
          {item.status !== "linked" && item.status !== "ignored" && item.proposal != null && (
            <span className="muted">Hay un movimiento que coincide</span>
          )}
        </span>
      ),
    },
    {
      key: "amount",
      header: "Importe",
      align: "right",
      render: (item) => {
        const amount = cfdiAmount(item);
        return (
          <Money
            cents={amount.cents}
            currency={amount.currency}
            baseCurrency={space.base_currency}
          />
        );
      },
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title="CFDI"
        lead={space.name}
        actions={
          canCapture ? <Button onClick={() => setUploading(true)}>Subir CFDI</Button> : undefined
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      <CfdiFilters
        filter={filter}
        currentMonth={currentMonth}
        onChange={applyFilter}
      />
      {filter.month !== "" && totals !== null && totals.month === filter.month && !list.loading && (
        <CfdiTotalsCard totals={totals} />
      )}
      {list.error !== null ? (
        <ErrorState
          message={list.error.message}
          onRetry={list.reload}
        />
      ) : list.loading && list.items.length === 0 ? (
        <Loading />
      ) : (
        <DataList
          caption="CFDI"
          columns={columns}
          rows={list.items}
          rowKey={(item) => item.id}
          empty={emptyText(filter)}
          renderCard={(item) => (
            <CfdiCard
              document={item}
              baseCurrency={space.base_currency}
            />
          )}
          cardLink={(item) => `/cfdi/${item.id}`}
        />
      )}
      <LoadMore
        hasMore={list.hasMore}
        loadingMore={list.loadingMore}
        error={list.moreError?.message ?? null}
        onLoadMore={list.loadMore}
      />
      {uploading && (
        <UploadCfdiDialog
          spaceId={space.id}
          onClose={() => setUploading(false)}
          onDone={handleUploaded}
        />
      )}
    </div>
  );
}
