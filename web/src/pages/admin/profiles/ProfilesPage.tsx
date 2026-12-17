import { useState } from "react";
import { Link, useNavigate } from "react-router";

import { Badge } from "../../../components/Badge";
import { Button } from "../../../components/Button";
import { DataList } from "../../../components/DataList";
import { ErrorState } from "../../../components/ErrorState";
import { Loading } from "../../../components/Loading";
import type { Column } from "../../../components/Table";
import { useLoad } from "../../../hooks/useLoad";
import { formatDateTime } from "../../../lib/dates";
import { fetchPanelCatalog } from "../../../lib/ledgerEndpoints";
import { listProfiles } from "../../../lib/profileEndpoints";
import type { StatementProfile } from "../../../lib/profileTypes";
import { ProfileCreateDialog } from "./ProfileCreateDialog";
import { ProfileImportCard } from "./ProfileImportCard";
import { profileScope, profileStatus } from "./profileText";

/**
 * Perfiles de lectura del panel (secciones 10.3 y 16): el genérico y los de cada banco, con la
 * versión que usan las importaciones y si tienen borrador. Desde aquí se crea uno nuevo o se
 * importa su archivo JSON; el detalle tiene el editor y el probador.
 */
export function ProfilesPage() {
  const profiles = useLoad(listProfiles);
  const catalog = useLoad(fetchPanelCatalog);
  const navigate = useNavigate();
  const [creating, setCreating] = useState(false);

  /** Abre el detalle de un perfil con un aviso. */
  const openProfile = (id: string, message: string) => {
    void navigate(`/admin/perfiles/${id}`, { state: { message } });
  };

  const columns: ReadonlyArray<Column<StatementProfile>> = [
    {
      key: "name",
      header: "Perfil",
      card: "title",
      render: (profile) => (
        <span className="stack stack--tight">
          <Link to={`/admin/perfiles/${profile.id}`}>{profile.name}</Link>
          <span className="small">{profileScope(profile)}</span>
        </span>
      ),
    },
    {
      key: "status",
      header: "Publicado",
      card: "aside",
      render: (profile) => {
        const status = profileStatus(profile);
        return (
          <span className="cluster cluster--tight">
            <Badge tone={status.tone}>{status.label}</Badge>
            {profile.has_draft && <Badge>Con borrador</Badge>}
          </span>
        );
      },
    },
    {
      key: "updated",
      header: "Último cambio",
      render: (profile) => formatDateTime(profile.updated_at),
    },
  ];

  return (
    <div className="stack">
      <div className="cluster">
        <Button
          disabled={catalog.data === null}
          onClick={() => setCreating(true)}
        >
          Nuevo perfil
        </Button>
      </div>
      {profiles.data === null ? (
        profiles.error !== null ? (
          <ErrorState
            message={profiles.error.message}
            onRetry={profiles.reload}
          />
        ) : (
          <Loading />
        )
      ) : (
        <DataList
          caption="Perfiles de lectura"
          columns={columns}
          rows={profiles.data.items}
          rowKey={(profile) => profile.id}
          empty="No hay perfiles de lectura."
        />
      )}
      <ProfileImportCard
        onImported={(result) =>
          openProfile(
            result.profile.id,
            result.created
              ? "Se creó el perfil con las reglas del archivo como borrador."
              : "Las reglas del archivo quedaron como borrador de este perfil.",
          )
        }
      />
      {creating && catalog.data !== null && (
        <ProfileCreateDialog
          banks={catalog.data.banks}
          onClose={() => setCreating(false)}
          onCreated={(profile) =>
            openProfile(profile.id, "Perfil creado. Sube un PDF de prueba y ajusta las reglas.")
          }
        />
      )}
    </div>
  );
}
