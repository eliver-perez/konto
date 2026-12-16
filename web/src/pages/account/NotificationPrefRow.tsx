import { useState } from "react";

import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { SPACE_ROLE_LABELS } from "../../lib/labels";
import type { NotificationPref } from "../../lib/types";

/** Propiedades de NotificationPrefRow. */
interface NotificationPrefRowProps {
  pref: NotificationPref;
  /** Se llama con la configuración guardada. */
  onSaved: (pref: NotificationPref) => void;
}

/**
 * Lee los días de anticipación escritos como «5, 1» o «5 1». Devuelve null si alguno no es un
 * número entero; los límites los revisa el servidor, que también quita los repetidos.
 */
export function parseDays(text: string): number[] | null {
  const parts = text.split(/[\s,]+/).filter((part) => part !== "");
  if (parts.some((part) => !/^\d+$/.test(part))) {
    return null;
  }
  return parts.map((part) => Number(part));
}

/**
 * Aviso de pago de tarjeta en un espacio: activarlo o no y con cuántos días de anticipación.
 * Solo lo recibe quien captura (Titular o Editor); al Lector se le explica por qué no.
 */
export function NotificationPrefRow({ pref, onSaved }: NotificationPrefRowProps) {
  const [enabled, setEnabled] = useState(pref.enabled);
  const [days, setDays] = useState(pref.days_before.join(", "));
  const submit = useSubmit();
  const role = SPACE_ROLE_LABELS[pref.role];

  /** Revisa los días y guarda la configuración del aviso. */
  const handleSubmit = () => {
    const parsed = parseDays(days);
    if (parsed === null || parsed.length === 0) {
      submit.fail({ days_before: "Escribe uno o más días, como 5, 1." });
      return;
    }
    void submit.run(async () => {
      const saved = await endpoints.setNotificationPref(pref.space_id, pref.kind, enabled, parsed);
      setDays(saved.days_before.join(", "));
      onSaved(saved);
    });
  };

  return (
    <section className="stack stack--tight">
      <h3>
        {pref.space_name} <span className="muted">· {role}</span>
      </h3>
      {!pref.available ? (
        <p className="muted">
          Como {role.toLowerCase()} no recibes avisos de pago de este espacio: solo los recibe quien
          captura.
        </p>
      ) : (
        <Form onSubmit={handleSubmit}>
          <FormError error={submit.error} />
          <Checkbox
            checked={enabled}
            onCheckedChange={setEnabled}
          >
            Avisarme antes del límite de pago de las tarjetas
          </Checkbox>
          <Field
            label={`Días antes del límite (${pref.space_name})`}
            value={days}
            onValueChange={setDays}
            inputMode="numeric"
            autoComplete="off"
            hint="Hasta 3 avisos, de 1 a 15 días antes. Por ejemplo: 5, 1."
            error={submit.fields.days_before}
          />
          <div className="cluster">
            <Button
              type="submit"
              variant="secondary"
              busy={submit.busy}
            >
              Guardar
            </Button>
          </div>
        </Form>
      )}
    </section>
  );
}
