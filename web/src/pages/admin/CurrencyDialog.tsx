import { useState } from "react";

import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { createCurrency, updateCurrency } from "../../lib/ledgerEndpoints";
import type { Currency, CurrencyInput } from "../../lib/ledgerTypes";

/** Propiedades de CurrencyDialog. */
interface CurrencyDialogProps {
  /** Moneda a editar. Sin ella, el diálogo agrega una. */
  currency?: Currency;
  /** Se llama al cancelar, o al guardar sin cambios. */
  onClose: () => void;
  /** Se llama con la moneda como quedó. */
  onSaved: (currency: Currency) => void;
}

/**
 * Diálogo del panel para agregar o editar una moneda del catálogo. El código ISO (tres
 * letras) solo se escribe al agregarla: los movimientos lo guardan y no cambia después.
 */
export function CurrencyDialog({ currency, onClose, onSaved }: CurrencyDialogProps) {
  const [code, setCode] = useState(currency?.code ?? "");
  const [name, setName] = useState(currency?.name ?? "");
  const [symbol, setSymbol] = useState(currency?.symbol ?? "");
  const [decimals, setDecimals] = useState(String(currency?.decimals ?? 2));
  const [active, setActive] = useState(currency?.active ?? true);
  const submit = useSubmit();

  /** Revisa lo evidente y manda el alta o los cambios. */
  const handleSubmit = () => {
    const places = Number(decimals);
    if (decimals.trim() === "" || !Number.isInteger(places)) {
      submit.fail({ decimals: "Escribe cuántos decimales usa (0 a 4)." });
      return;
    }
    if (currency === undefined) {
      const input: CurrencyInput = {
        code: code.trim().toUpperCase(),
        name: name.trim(),
        symbol: symbol.trim(),
        decimals: places,
        active,
      };
      void submit.run(async () => onSaved(await createCurrency(input)));
      return;
    }
    const changes: Partial<Omit<CurrencyInput, "code">> = {};
    if (name.trim() !== currency.name) changes.name = name.trim();
    if (symbol.trim() !== currency.symbol) changes.symbol = symbol.trim();
    if (places !== currency.decimals) changes.decimals = places;
    if (active !== currency.active) changes.active = active;
    if (Object.keys(changes).length === 0) {
      onClose();
      return;
    }
    void submit.run(async () => onSaved(await updateCurrency(currency.code, changes)));
  };

  return (
    <Dialog
      title={currency === undefined ? "Agregar moneda" : `Editar ${currency.code}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          {currency === undefined && (
            <Field
              label="Código"
              value={code}
              onValueChange={setCode}
              maxLength={3}
              autoComplete="off"
              hint="Tres letras, como «USD»."
              error={submit.fields.code}
            />
          )}
          <Field
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            error={submit.fields.name}
          />
          <Field
            label="Símbolo"
            value={symbol}
            onValueChange={setSymbol}
            maxLength={5}
            autoComplete="off"
            error={submit.fields.symbol}
          />
          <Field
            label="Decimales"
            value={decimals}
            onValueChange={setDecimals}
            inputMode="numeric"
            error={submit.fields.decimals}
          />
          <Checkbox
            checked={active}
            onCheckedChange={setActive}
          >
            Se ofrece en cuentas y movimientos
          </Checkbox>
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
            {currency === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
