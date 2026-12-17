import { useCallback, useEffect, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { Button } from "../../components/Button";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { PageHeader } from "../../components/PageHeader";
import type { Column } from "../../components/Table";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { formatDateTime } from "../../lib/dates";
import { formatCount } from "../../lib/format";
import { listImports } from "../../lib/importEndpoints";
import type { StatementImport } from "../../lib/importTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { ImportStatusBadge } from "./ImportStatusBadge";
import { UploadStatementDialog } from "./UploadStatementDialog";

/** Cada cuánto se vuelve a pedir la lista mientras Konto lee alguna importación. */
const REFRESH_MS = 5000;

/** Dirección de la vista previa de una importación. */
export function importLink(item: StatementImport): string {
  return `/importaciones/${item.id}`;
}

/** Resumen de una importación para la lista: cuántos movimientos o el motivo del error. */
function importDetail(item: StatementImport): string {
  if (item.status === "failed") {
    return item.error;
  }
  if (item.status === "queued" || item.status === "processing") {
    return "Konto la está leyendo.";
  }
  if (item.status === "discarded") {
    return "Descartada.";
  }
  return `${formatCount(item.line_count)} movimientos leídos`;
}

/**
 * Importaciones de estados de cuenta del espacio (sección 10.1): las subidas, de la más reciente
 * a la más antigua, con su estado. Quien captura sube un PDF nuevo; cada importación abre su
 * vista previa. Mientras Konto lee alguna, la lista se actualiza sola. Con ?cuenta= (desde la
 * pantalla de una tarjeta) abre la subida con esa cuenta elegida.
 */
export function ImportsPage() {
  const space = useCurrentSpace();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const loadImports = useCallback(() => listImports(space.id), [space.id]);
  const imports = useLoad(loadImports);
  const options = useLedgerOptions(space.id);
  const canCapture = space.role !== "viewer";
  const presetAccount = params.get("cuenta") ?? "";
  const [uploading, setUploading] = useState(canCapture && presetAccount !== "");
  const reading = (imports.data?.items ?? []).some(
    (item) => item.status === "queued" || item.status === "processing",
  );
  const message = params.get("aviso");

  // Mientras alguna importación está en cola o en lectura, se vuelve a pedir la lista.
  const { reload } = imports;
  useEffect(() => {
    if (!reading) {
      return undefined;
    }
    const timer = window.setInterval(reload, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [reading, reload]);

  /** Cierra la subida y quita la cuenta elegida de la dirección. */
  const closeUpload = () => {
    setUploading(false);
    if (presetAccount !== "") {
      setParams({}, { replace: true });
    }
  };

  const columns: Column<StatementImport>[] = [
    {
      key: "file",
      header: "Archivo",
      card: "title",
      render: (item) => (
        <Link
          className="table__primary"
          to={importLink(item)}
        >
          {item.file_name || "Estado de cuenta"}
        </Link>
      ),
    },
    {
      key: "status",
      header: "Estado",
      card: "aside",
      render: (item) => <ImportStatusBadge status={item.status} />,
    },
    {
      key: "account",
      header: "Cuenta",
      render: (item) => item.account_name,
    },
    {
      key: "detail",
      header: "Detalle",
      render: (item) => <span className="small">{importDetail(item)}</span>,
    },
    {
      key: "uploaded",
      header: "Subida",
      render: (item) => <span className="small">{formatDateTime(item.created_at)}</span>,
    },
  ];

  return (
    <div className="page">
      <PageHeader
        title="Importaciones"
        lead="Estados de cuenta en PDF de tus tarjetas y cuentas de débito."
        actions={
          canCapture && (
            <Button
              onClick={() => setUploading(true)}
              disabled={options.data === null}
            >
              Subir estado de cuenta
            </Button>
          )
        }
      />
      {message !== null && <Notice tone="success">{message}</Notice>}
      {imports.data === null ? (
        imports.error !== null ? (
          <ErrorState
            message={imports.error.message}
            onRetry={imports.reload}
          />
        ) : (
          <Loading />
        )
      ) : (
        <DataList
          caption="Importaciones"
          columns={columns}
          rows={imports.data.items}
          rowKey={(item) => item.id}
          cardLink={importLink}
          empty="Todavía no has subido ningún estado de cuenta."
        />
      )}
      {uploading && options.data !== null && (
        <UploadStatementDialog
          spaceId={space.id}
          accounts={options.data.accounts}
          initialAccountId={presetAccount}
          onClose={closeUpload}
          onUploaded={(item) => navigate(importLink(item))}
        />
      )}
    </div>
  );
}
