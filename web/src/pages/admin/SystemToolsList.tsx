import { Badge } from "../../components/Badge";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { NO_VALUE } from "../../lib/format";
import type { SystemTool } from "../../lib/types";

/** Propiedades de SystemToolsList. */
interface SystemToolsListProps {
  tools: ReadonlyArray<SystemTool>;
}

/**
 * Herramientas para leer estados de cuenta en PDF (pdftotext, pdftoppm y tesseract): si se
 * encontraron, dónde y con qué versión, o por qué no. Se usan al importar estados de cuenta.
 */
export function SystemToolsList({ tools }: SystemToolsListProps) {
  const columns: Column<SystemTool>[] = [
    {
      key: "name",
      header: "Herramienta",
      card: "title",
      render: (tool) => <span className="table__primary">{tool.name}</span>,
    },
    {
      key: "found",
      header: "Estado",
      card: "aside",
      render: (tool) =>
        tool.found ? (
          <Badge tone="positive">Encontrada</Badge>
        ) : (
          <Badge tone="negative">No encontrada</Badge>
        ),
    },
    {
      key: "version",
      header: "Versión",
      render: (tool) => tool.version || tool.problem || NO_VALUE,
    },
    {
      key: "path",
      header: "Ruta",
      render: (tool) => <span className="small">{tool.path || NO_VALUE}</span>,
    },
  ];
  return (
    <DataList
      caption="Herramientas para leer PDF"
      columns={columns}
      rows={tools}
      rowKey={(tool) => tool.name}
      empty="No se revisó ninguna herramienta."
    />
  );
}
