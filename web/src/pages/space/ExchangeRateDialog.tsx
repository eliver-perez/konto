import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { todayInZone } from "../../lib/dates";
import { setExchangeRate } from "../../lib/ledgerEndpoints";
import type { Currency, ExchangeRate } from "../../lib/ledgerTypes";

/** Propiedades de ExchangeRateDialog. */
interface ExchangeRateDialogProps {
  spaceId: string;
  /** Moneda base del espacio: el tipo de cambio dice cuántas unidades de ella vale 1 de otra. */
  baseCurrency: string;
  /** Zona horaria del espacio, para proponer la fecha de hoy. */
  timeZone: string;
  /** Monedas activas del catálogo que no son la base. */
  currencies: ReadonlyArray<Currency>;
  onClose: () => void;
  onSaved: (rate: ExchangeRate) => void;
}

/**
 * Diálogo para registrar el tipo de cambio de una moneda en un día. Si ya había uno ese día,
 * lo reemplaza. Konto lo usa para pasar a la moneda base los importes de cuentas en otra
 * moneda (D-042); los movimientos capturados con su propio tipo de cambio no cambian.
 */
export function ExchangeRateDialog({
  spaceId,
  baseCurrency,
  timeZone,
  currencies,
  onClose,
  onSaved,
}: ExchangeRateDialogProps) {
  const [currency, setCurrency] = useState(currencies[0]?.code ?? "");
  const [date, setDate] = useState(todayInZone(timeZone));
  const [rate, setRate] = useState("");
  const submit = useSubmit();

  /** Guarda el tipo de cambio. */
  const handleSubmit = () => {
    void submit.run(async () => {
      onSaved(await setExchangeRate(spaceId, currency, date, rate.trim().replace(",", ".")));
    });
  };

  return (
    <Dialog
      title="Registrar tipo de cambio"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <SelectField
            label="Moneda"
            value={currency}
            options={currencies.map((item) => ({
              value: item.code,
              label: `${item.code} · ${item.name}`,
            }))}
            onValueChange={setCurrency}
            error={submit.fields.currency}
          />
          <Field
            label="Fecha"
            type="date"
            value={date}
            onValueChange={setDate}
            error={submit.fields.rate_date}
          />
          <Field
            label="Tipo de cambio"
            value={rate}
            onValueChange={setRate}
            inputMode="decimal"
            autoComplete="off"
            hint={`Cuántos ${baseCurrency} vale 1 ${currency}. Hasta 6 decimales.`}
            error={submit.fields.rate}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            disabled={submit.busy}
            onClick={onClose}
          >
            Cancelar
          </Button>
          <Button
            type="submit"
            busy={submit.busy}
          >
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
