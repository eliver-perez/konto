import { useState } from "react";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { Notice } from "../../components/Notice";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { timezoneOptions } from "../../lib/timezones";
import { useCurrentSpace, useSpaces } from "../../spaces/SpaceContext";
import { AntThresholdCard } from "./AntThresholdCard";

/**
 * Datos generales del espacio abierto (sección 15.3), para su Titular: su zona horaria (con ella
 * se decide en qué día cae cada movimiento y se muestran las fechas de la bitácora) y el umbral
 * de gasto hormiga. El nombre lo cambia el titular del cliente, en la configuración del cliente.
 */
export function SpaceGeneralPage() {
  const space = useCurrentSpace();
  const { reload } = useSpaces();
  const [timezone, setTimezone] = useState(space.timezone);
  const [saved, setSaved] = useState(false);
  const submit = useSubmit();

  /** Guarda la zona horaria y vuelve a leer los espacios, que la muestran. */
  const handleSubmit = () => {
    setSaved(false);
    void submit.run(async () => {
      await endpoints.setSpaceTimezone(space.id, timezone);
      setSaved(true);
      reload();
    });
  };

  return (
    <div className="stack">
      <h2>General</h2>
      <Card>
        <dl className="details">
          <dt>Nombre</dt>
          <dd>{space.name}</dd>
          <dt>Moneda base</dt>
          <dd>{space.base_currency}</dd>
        </dl>
        <p className="muted small">
          El nombre del espacio lo cambia el titular del cliente, en la configuración del cliente.
        </p>
      </Card>
      <Card title="Zona horaria">
        <Form onSubmit={handleSubmit}>
          {saved && <Notice tone="success">La zona horaria quedó guardada.</Notice>}
          <FormError error={submit.error} />
          <SelectField
            label="Zona horaria del espacio"
            value={timezone}
            options={timezoneOptions(space.timezone)}
            onValueChange={setTimezone}
            hint="Con ella se decide a qué día pertenece cada movimiento y se muestran las fechas de la bitácora."
            error={submit.fields.timezone}
          />
          <div>
            <Button
              type="submit"
              busy={submit.busy}
              disabled={timezone === space.timezone}
            >
              Guardar
            </Button>
          </div>
        </Form>
      </Card>
      <AntThresholdCard
        spaceId={space.id}
        currency={space.base_currency}
      />
    </div>
  );
}
