import { useState } from "react";

import { Checkbox } from "../../components/Checkbox";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import type { NotificationPref } from "../../lib/types";

/** Propiedades de NoticeToggle. */
interface NoticeToggleProps {
  pref: NotificationPref;
  /** Qué hace el aviso, escrito como la casilla: «Avisarme cuando…». */
  label: string;
  /** Se llama con la configuración guardada. */
  onSaved: (pref: NotificationPref) => void;
}

/**
 * Casilla de un aviso sin días de anticipación (topes, recurrentes, resumen semanal): se guarda
 * al marcarla o desmarcarla. Mientras se guarda queda bloqueada; si falla, vuelve a como estaba y
 * muestra el error.
 */
export function NoticeToggle({ pref, label, onSaved }: NoticeToggleProps) {
  const [enabled, setEnabled] = useState(pref.enabled);
  const submit = useSubmit();

  /** Guarda el aviso con el valor nuevo de la casilla. */
  const handleChange = (checked: boolean) => {
    setEnabled(checked);
    void submit
      .run(async () => {
        const saved = await endpoints.setNotificationPref(pref.space_id, pref.kind, checked, []);
        setEnabled(saved.enabled);
        onSaved(saved);
      })
      .then((done) => {
        if (!done) {
          setEnabled(!checked);
        }
      });
  };

  return (
    <div className="stack stack--tight">
      <FormError error={submit.error} />
      <Checkbox
        checked={enabled}
        disabled={submit.busy}
        onCheckedChange={handleChange}
      >
        {label}
      </Checkbox>
    </div>
  );
}
