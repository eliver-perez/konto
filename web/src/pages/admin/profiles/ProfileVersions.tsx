import { Button } from "../../../components/Button";
import { Card } from "../../../components/Card";
import { DataList } from "../../../components/DataList";
import type { Column } from "../../../components/Table";
import { formatDateTime } from "../../../lib/dates";
import type { ProfileDetail, ProfileVersion } from "../../../lib/profileTypes";

/** Propiedades de ProfileVersions. */
interface ProfileVersionsProps {
  profile: ProfileDetail;
  busy: boolean;
  /** Pone las reglas de una versión en el editor. */
  onUse: (version: number) => void;
  /** Baja el archivo de las reglas publicadas o del borrador. */
  onExport: (source: "published" | "draft") => void;
}

/**
 * Versiones publicadas de un perfil, de la más nueva a la más vieja, con quién la publicó y sus
 * notas. Cualquiera se puede llevar al editor para volver a ella (se publica como versión nueva).
 * Aquí también se exporta el perfil a JSON.
 */
export function ProfileVersions({ profile, busy, onUse, onExport }: ProfileVersionsProps) {
  const columns: ReadonlyArray<Column<ProfileVersion>> = [
    {
      key: "version",
      header: "Versión",
      card: "title",
      render: (item) =>
        item.version === profile.published_version
          ? `Versión ${item.version} (vigente)`
          : `Versión ${item.version}`,
    },
    {
      key: "published",
      header: "Publicada",
      render: (item) =>
        `${formatDateTime(item.published_at)}${item.published_by_name === "" ? "" : ` · ${item.published_by_name}`}`,
    },
    { key: "notes", header: "Notas", render: (item) => item.notes || "Sin notas" },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (item) => (
        <Button
          variant="secondary"
          small
          disabled={busy}
          onClick={() => onUse(item.version)}
        >
          Llevar al editor
        </Button>
      ),
    },
  ];

  return (
    <Card
      title="Versiones"
      actions={
        <span className="cluster cluster--tight">
          <Button
            variant="secondary"
            small
            disabled={busy || profile.published_version === 0}
            onClick={() => onExport("published")}
          >
            Exportar la publicada
          </Button>
          <Button
            variant="secondary"
            small
            disabled={busy || !profile.has_draft}
            onClick={() => onExport("draft")}
          >
            Exportar el borrador
          </Button>
        </span>
      }
    >
      <DataList
        caption="Versiones publicadas"
        columns={columns}
        rows={profile.versions}
        rowKey={(item) => String(item.version)}
        empty="Todavía no se publica ninguna versión: las importaciones no usan este perfil."
      />
    </Card>
  );
}
