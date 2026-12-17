import { useCallback, useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";

import { Button } from "../../components/Button";
import { ButtonLink } from "../../components/ButtonLink";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import {
  confirmImport,
  discardImport,
  fetchImport,
  listImportLines,
  rematchImport,
  updateImportLines,
} from "../../lib/importEndpoints";
import type { ImportLine, ImportLinesBatch } from "../../lib/importTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { BatchBar } from "./BatchBar";
import { ConfirmImportText } from "./ConfirmImportText";
import { ImportLinesList } from "./ImportLinesList";
import { ImportOverview } from "./ImportOverview";
import { ImportStatusBadge } from "./ImportStatusBadge";
import { ImportSummaryCard } from "./ImportSummaryCard";
import { LineDialog } from "./LineDialog";
import { SummaryDialog } from "./SummaryDialog";

/** Cada cuánto se vuelve a pedir la importación mientras Konto la lee. */
const REFRESH_MS = 5000;

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  | { kind: "summary" }
  | { kind: "line"; line: ImportLine }
  | { kind: "confirm" }
  | { kind: "discard" }
  | null;

/**
 * Vista previa de una importación (sección 10.7): lo que leyó el perfil, el resumen, las líneas
 * con lo que propone la conciliación, correcciones por línea y por lote, y los botones Confirmar,
 * Guardar para después y Descartar. Mientras Konto la lee se actualiza sola; confirmada o
 * descartada solo se consulta. Llega aquí también el enlace del correo (?espacio=).
 */
export function ImportPreviewPage() {
  const { id = "" } = useParams();
  const space = useCurrentSpace();
  const navigate = useNavigate();
  const loadImport = useCallback(() => fetchImport(space.id, id), [space.id, id]);
  const item = useLoad(loadImport);
  const loadLines = useCallback(() => listImportLines(space.id, id), [space.id, id]);
  const lines = useLoad(loadLines);
  const options = useLedgerOptions(space.id);
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();
  const status = item.data?.status;
  const reading = status === "queued" || status === "processing";

  // Mientras Konto la lee, se vuelve a pedir; al quedar en revisión se piden sus líneas.
  const { reload: reloadItem } = item;
  const { reload: reloadLines } = lines;
  useEffect(() => {
    if (!reading) {
      return undefined;
    }
    const timer = window.setInterval(reloadItem, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [reading, reloadItem]);
  useEffect(() => {
    if (status === "review") {
      reloadLines();
    }
  }, [status, reloadLines]);

  if (item.data === null) {
    return item.error !== null ? (
      <ErrorState
        message={item.error.message}
        onRetry={item.reload}
      />
    ) : (
      <Loading />
    );
  }
  const current = item.data;
  const editable = current.status === "review" && space.role !== "viewer";
  const rows = lines.data?.items ?? [];
  const orphanInstallments = rows.filter(
    (line) => line.kind === "installment" && line.match === null && line.decision === "import",
  );

  /** Marca o desmarca una línea para las acciones por lote. */
  const toggle = (lineId: string, checked: boolean) => {
    setSelected((previous) => {
      const next = new Set(previous);
      if (checked) {
        next.add(lineId);
      } else {
        next.delete(lineId);
      }
      return next;
    });
  };

  /** Sustituye una línea corregida en la lista y vuelve a leer los totales. */
  const lineSaved = (saved: ImportLine) => {
    setDialog(null);
    lines.replace({ items: rows.map((line) => (line.id === saved.id ? saved : line)) });
    item.reload();
  };

  /** Aplica una acción por lote y avisa cuántas líneas cambiaron. */
  const applyBatch = (batch: ImportLinesBatch) => {
    void submit.run(async () => {
      const result = await updateImportLines(space.id, current.id, batch);
      setSelected(new Set());
      setMessage(
        result.skipped === 0
          ? `Se cambiaron ${result.updated} líneas.`
          : `Se cambiaron ${result.updated} líneas; en ${result.skipped} no aplicaba.`,
      );
      lines.reload();
    });
  };

  /** Vuelve a conciliar las líneas sin parecido (después de crear un plan de MSI). */
  const rematch = () => {
    void submit.run(async () => {
      lines.replace(await rematchImport(space.id, current.id));
      setMessage("Se volvieron a conciliar las líneas por importar.");
    });
  };

  /** Confirma la importación y se queda en la pantalla para ver el resultado. */
  const confirm = () => {
    void submit.run(async () => {
      item.replace(await confirmImport(space.id, current.id));
      setDialog(null);
      setSelected(new Set());
      setMessage("Importación confirmada: los movimientos ya están en la cuenta.");
      lines.reload();
    });
  };

  /** Descarta la importación y vuelve a la lista. */
  const discard = () => {
    void submit.run(async () => {
      await discardImport(space.id, current.id);
      navigate(`/importaciones?aviso=${encodeURIComponent("La importación quedó descartada.")}`);
    });
  };

  return (
    <div className="page">
      <PageHeader
        title={current.file_name || "Estado de cuenta"}
        lead={<ImportStatusBadge status={current.status} />}
        actions={
          <ButtonLink
            to="/importaciones"
            variant="secondary"
          >
            Importaciones
          </ButtonLink>
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      {reading && (
        <Notice>
          Konto está leyendo el estado de cuenta. Te avisaremos por correo cuando esté listo; esta
          pantalla se actualiza sola.
        </Notice>
      )}
      {current.status === "failed" && (
        <Notice
          tone="error"
          title="No se pudo leer el estado de cuenta"
        >
          {current.error}
        </Notice>
      )}
      {current.status === "confirmed" && (
        <Notice tone="success">
          Confirmada: los movimientos ya están en {current.account_name}.{" "}
          <Link to={`/movimientos?account_id=${current.account_id}`}>Ver los movimientos</Link>
          {" · "}
          <Link to={`/por-identificar?cuenta=${current.account_id}`}>
            Ver los que faltan por identificar
          </Link>
        </Notice>
      )}
      {current.status !== "queued" &&
        current.status !== "processing" &&
        current.status !== "failed" && (
          <>
            <ImportOverview item={current} />
            <ImportSummaryCard
              summary={current.summary}
              card={current.account_kind === "credit_card"}
              onEdit={editable ? () => setDialog({ kind: "summary" }) : undefined}
            />
            {editable && orphanInstallments.length > 0 && (
              <Notice
                tone="warning"
                title="Mensualidades sin plan de MSI"
              >
                {orphanInstallments.length === 1
                  ? "Una mensualidad no tiene plan: se importará como gasto del mes."
                  : `${orphanInstallments.length} mensualidades no tienen plan: se importarán como gasto del mes.`}{" "}
                Si quieres ver el compromiso, crea el plan en la tarjeta y vuelve a conciliar.{" "}
                <Button
                  variant="secondary"
                  small
                  busy={submit.busy}
                  onClick={rematch}
                >
                  Volver a conciliar
                </Button>
              </Notice>
            )}
            {editable && selected.size > 0 && options.data !== null && (
              <BatchBar
                lineIds={[...selected]}
                categories={options.data.categories}
                people={options.data.people}
                busy={submit.busy}
                onApply={applyBatch}
                onClear={() => setSelected(new Set())}
              />
            )}
            {lines.data === null ? (
              lines.error !== null ? (
                <ErrorState
                  message={lines.error.message}
                  onRetry={lines.reload}
                />
              ) : (
                <Loading />
              )
            ) : (
              <ImportLinesList
                lines={rows}
                selected={selected}
                onToggle={editable ? toggle : undefined}
                onEdit={editable ? (line) => setDialog({ kind: "line", line }) : undefined}
              />
            )}
          </>
        )}
      {(editable || (space.role !== "viewer" && (reading || current.status === "failed"))) && (
        <div className="cluster">
          {editable && (
            <>
              <Button
                onClick={() => setDialog({ kind: "confirm" })}
                disabled={lines.data === null}
              >
                Confirmar importación
              </Button>
              <ButtonLink
                to={`/importaciones?aviso=${encodeURIComponent("La importación sigue en revisión: retómala cuando quieras.")}`}
                variant="secondary"
              >
                Guardar para después
              </ButtonLink>
            </>
          )}
          {current.status !== "processing" && (
            <Button
              variant="danger"
              onClick={() => setDialog({ kind: "discard" })}
            >
              Descartar
            </Button>
          )}
        </div>
      )}
      {dialog?.kind === "summary" && (
        <SummaryDialog
          spaceId={space.id}
          item={current}
          onClose={() => setDialog(null)}
          onSaved={(saved) => {
            setDialog(null);
            item.replace(saved);
          }}
        />
      )}
      {dialog?.kind === "line" && options.data !== null && (
        <LineDialog
          spaceId={space.id}
          importId={current.id}
          accountKind={current.account_kind}
          line={dialog.line}
          categories={options.data.categories}
          people={options.data.people}
          onClose={() => setDialog(null)}
          onSaved={lineSaved}
        />
      )}
      {dialog?.kind === "confirm" && (
        <ConfirmDialog
          title="¿Confirmar la importación?"
          confirmLabel="Confirmar importación"
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={confirm}
          onCancel={() => setDialog(null)}
        >
          <ConfirmImportText
            item={current}
            lines={rows}
          />
        </ConfirmDialog>
      )}
      {dialog?.kind === "discard" && (
        <ConfirmDialog
          title="¿Descartar la importación?"
          confirmLabel="Descartar"
          danger
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={discard}
          onCancel={() => setDialog(null)}
        >
          <p>
            Se borran las líneas leídas y el PDF. No se crea ningún movimiento. Puedes volver a
            subir el mismo archivo después.
          </p>
        </ConfirmDialog>
      )}
    </div>
  );
}
