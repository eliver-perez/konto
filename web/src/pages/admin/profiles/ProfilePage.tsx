import { useCallback, useState } from "react";
import { useLocation, useParams } from "react-router";

import { Badge } from "../../../components/Badge";
import { Button } from "../../../components/Button";
import { ButtonLink } from "../../../components/ButtonLink";
import { Card } from "../../../components/Card";
import { ErrorState } from "../../../components/ErrorState";
import { Loading } from "../../../components/Loading";
import { Notice } from "../../../components/Notice";
import { useLoad } from "../../../hooks/useLoad";
import { fetchPanelCatalog } from "../../../lib/ledgerEndpoints";
import { fetchProfile } from "../../../lib/profileEndpoints";
import { ProfileEditDialog } from "./ProfileEditDialog";
import { profileScope, profileStatus } from "./profileText";
import { ProfileWorkbench } from "./ProfileWorkbench";

/** Lo que puede traer la navegación al llegar: el aviso de la pantalla anterior. */
interface ArrivalState {
  message?: string;
}

/**
 * Detalle de un perfil de lectura en el panel (secciones 10.3 y 10.8): sus datos, el probador con
 * el editor de reglas y el resultado en vivo, y sus versiones. Así se crea o ajusta un perfil sin
 * tocar código.
 */
export function ProfilePage() {
  const { id = "" } = useParams();
  const location = useLocation();
  const arrival = (location.state as ArrivalState | null)?.message ?? null;
  const load = useCallback(() => fetchProfile(id), [id]);
  const profile = useLoad(load);
  const catalog = useLoad(fetchPanelCatalog);
  const [message, setMessage] = useState<string | null>(arrival);
  const [editing, setEditing] = useState(false);

  if (profile.data === null) {
    return profile.error !== null ? (
      <ErrorState
        message={profile.error.message}
        onRetry={profile.reload}
      />
    ) : (
      <Loading />
    );
  }
  const current = profile.data;
  const status = profileStatus(current);

  return (
    <div className="stack">
      <div className="cluster">
        <ButtonLink
          to="/admin/perfiles"
          variant="secondary"
        >
          Perfiles
        </ButtonLink>
      </div>
      {message !== null && <Notice tone="success">{message}</Notice>}
      <Card
        title={current.name}
        actions={
          <Button
            variant="secondary"
            small
            disabled={catalog.data === null}
            onClick={() => setEditing(true)}
          >
            Cambiar datos
          </Button>
        }
      >
        <div className="stack stack--tight">
          <span className="cluster cluster--tight">
            <Badge tone={status.tone}>{status.label}</Badge>
            {current.has_draft && <Badge>Con borrador</Badge>}
            <span>{profileScope(current)}</span>
          </span>
          {current.generic && (
            <p className="small">
              El genérico lee lo que ningún otro perfil reconoce. Sus reglas solo admiten el idioma
              de los meses, el separador decimal y los formatos de fecha.
            </p>
          )}
          {current.notes !== "" && <p>{current.notes}</p>}
        </div>
      </Card>
      <ProfileWorkbench
        key={current.id}
        profile={current}
        onChange={profile.replace}
        onMessage={setMessage}
      />
      {editing && catalog.data !== null && (
        <ProfileEditDialog
          profile={current}
          banks={catalog.data.banks}
          onClose={() => setEditing(false)}
          onSaved={(saved) => {
            setEditing(false);
            profile.replace(saved);
            setMessage("Los datos del perfil quedaron guardados.");
          }}
        />
      )}
    </div>
  );
}
