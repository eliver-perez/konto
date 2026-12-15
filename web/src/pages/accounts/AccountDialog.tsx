import { useState } from "react";

import { Button } from "../../components/Button";
import { ColorField } from "../../components/ColorField";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField, type SelectOption } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { centsToInput, parseAmount } from "../../lib/format";
import { createAccount, updateAccount } from "../../lib/ledgerEndpoints";
import { ACCOUNT_KIND_LABELS, LEDGER_COLORS } from "../../lib/ledgerLabels";
import { personOptions } from "../../lib/ledgerOptions";
import type {
  Account,
  AccountFields,
  AccountKind,
  Bank,
  Currency,
  PlasticInput,
} from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";
import { type CardCycle, CardCycleFields } from "./CardCycleFields";

/** Valor de la lista de bancos que pide escribir otro banco. */
const OTHER_BANK = "__other";

/** Propiedades de AccountDialog. */
interface AccountDialogProps {
  spaceId: string;
  /** Moneda base del espacio: la de las cuentas nuevas por omisión. */
  baseCurrency: string;
  /** Cuenta a editar. Sin ella, el diálogo da de alta una. */
  account?: Account;
  /** Clases que se pueden elegir en el alta (las tarjetas tienen su propia pantalla). */
  kinds: ReadonlyArray<AccountKind>;
  banks: ReadonlyArray<Bank>;
  currencies: ReadonlyArray<Currency>;
  people: ReadonlyArray<Person>;
  onClose: () => void;
  onSaved: (account: Account) => void;
}

/** Elige la opción de banco con la que arranca el formulario. */
function initialBank(account: Account | undefined): string {
  if (account?.bank_id) {
    return account.bank_id;
  }
  return account?.bank_other_name ? OTHER_BANK : "";
}

/**
 * Diálogo para dar de alta o editar una cuenta de débito, el efectivo o una tarjeta de crédito
 * (sección 7.4). La clase y la moneda solo se eligen en el alta. La edición manda todos los
 * datos, como el formulario (D-038). En el alta de una tarjeta se puede indicar de una vez el
 * plástico titular; los adicionales se agregan desde el detalle.
 */
export function AccountDialog({
  spaceId,
  baseCurrency,
  account,
  kinds,
  banks,
  currencies,
  people,
  onClose,
  onSaved,
}: AccountDialogProps) {
  const [kind, setKind] = useState<AccountKind>(account?.kind ?? kinds[0] ?? "debit");
  const [name, setName] = useState(account?.name ?? "");
  const [bank, setBank] = useState(initialBank(account));
  const [otherBank, setOtherBank] = useState(account?.bank_other_name ?? "");
  const [last4, setLast4] = useState(account?.last4 ?? "");
  const [currency, setCurrency] = useState(account?.currency ?? baseCurrency);
  const [opening, setOpening] = useState(centsToInput(account?.opening_balance_cents ?? 0));
  const [openingDate, setOpeningDate] = useState(account?.opening_date ?? "");
  const [owner, setOwner] = useState(account?.owner_person_id ?? "");
  const [color, setColor] = useState(account?.color ?? "");
  const [cycle, setCycle] = useState<CardCycle>({
    limit: centsToInput(account?.credit_limit_cents),
    statementDay: account?.statement_day ? String(account.statement_day) : "",
    rule: account?.payment_due_rule ?? "days_after_statement",
    dueDays: account?.payment_due_days ? String(account.payment_due_days) : "20",
    dueDay: account?.payment_due_day ? String(account.payment_due_day) : "",
  });
  const [holder, setHolder] = useState("");
  const [holderLast4, setHolderLast4] = useState("");
  const submit = useSubmit();
  const isCard = kind === "credit_card";

  const bankOptions: SelectOption<string>[] = [
    { value: "", label: "Sin banco" },
    ...banks
      .filter((item) => item.active || item.id === account?.bank_id)
      .map((item) => ({ value: item.id, label: item.short_name })),
    { value: OTHER_BANK, label: "Otro banco…" },
  ];
  const currencyOptions = currencies
    .filter((item) => item.active || item.code === currency)
    .map((item) => ({ value: item.code, label: `${item.code} · ${item.name}` }));

  /** Arma los datos de la cuenta; devuelve null y marca los campos si algo no se entiende. */
  const readFields = (): AccountFields | null => {
    const problems: Record<string, string> = {};
    const openingCents = parseAmount(opening === "" ? "0" : opening, true);
    if (openingCents === null) {
      problems.opening_balance_cents = "Escribe un importe, como 1500.00.";
    }
    const limit = cycle.limit.trim() === "" ? null : parseAmount(cycle.limit);
    if (isCard && cycle.limit.trim() !== "" && limit === null) {
      problems.credit_limit_cents = "Escribe un importe, como 50000.00.";
    }
    if (Object.keys(problems).length > 0) {
      submit.fail(problems);
      return null;
    }
    return {
      name: name.trim(),
      bank_id: kind === "cash" || bank === OTHER_BANK ? "" : bank,
      bank_other_name: kind !== "cash" && bank === OTHER_BANK ? otherBank.trim() : "",
      last4: kind === "cash" ? "" : last4.trim(),
      opening_balance_cents: openingCents ?? 0,
      opening_date: openingDate,
      owner_person_id: owner,
      color,
      credit_limit_cents: isCard ? limit : null,
      statement_day: isCard ? Number(cycle.statementDay) || 0 : 0,
      payment_due_rule: isCard ? cycle.rule : "",
      payment_due_days:
        isCard && cycle.rule === "days_after_statement" ? Number(cycle.dueDays) || 0 : 0,
      payment_due_day: isCard && cycle.rule === "fixed_day" ? Number(cycle.dueDay) || 0 : 0,
    };
  };

  /** Manda el alta o la edición completa. */
  const handleSubmit = () => {
    const fields = readFields();
    if (fields === null) {
      return;
    }
    if (account !== undefined) {
      void submit.run(async () => onSaved(await updateAccount(spaceId, account.id, fields)));
      return;
    }
    const plastics: PlasticInput[] =
      isCard && holder !== ""
        ? [{ person_id: holder, last4: holderLast4.trim(), label: "", is_additional: false }]
        : [];
    void submit.run(async () =>
      onSaved(await createAccount(spaceId, { ...fields, kind, currency, plastics })),
    );
  };

  const title =
    account === undefined
      ? isCard
        ? "Agregar tarjeta"
        : "Agregar cuenta"
      : `Editar ${account.name}`;

  return (
    <Dialog
      title={title}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          {account === undefined && kinds.length > 1 && (
            <SelectField
              label="Clase"
              value={kind}
              options={kinds.map((value) => ({ value, label: ACCOUNT_KIND_LABELS[value] }))}
              onValueChange={setKind}
              error={submit.fields.kind}
            />
          )}
          <Field
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            hint={isCard ? "Como la conoces, por ejemplo «Oro»." : undefined}
            error={submit.fields.name}
          />
          {kind !== "cash" && (
            <>
              <SelectField
                label="Banco"
                value={bank}
                options={bankOptions}
                onValueChange={setBank}
                error={submit.fields.bank_id}
              />
              {bank === OTHER_BANK && (
                <Field
                  label="Nombre del banco"
                  value={otherBank}
                  onValueChange={setOtherBank}
                  maxLength={100}
                  autoComplete="off"
                  error={submit.fields.bank_other_name}
                />
              )}
              <Field
                label="Últimos 4 dígitos"
                value={last4}
                onValueChange={setLast4}
                inputMode="numeric"
                maxLength={4}
                autoComplete="off"
                hint="Opcional. Solo para reconocerla; nunca el número completo."
                error={submit.fields.last4}
              />
            </>
          )}
          {account === undefined && (
            <SelectField
              label="Moneda"
              value={currency}
              options={currencyOptions}
              onValueChange={setCurrency}
              error={submit.fields.currency}
            />
          )}
          <Field
            label={isCard ? "Deuda inicial" : "Saldo inicial"}
            value={opening}
            onValueChange={setOpening}
            inputMode="decimal"
            autoComplete="off"
            hint={isCard ? "Lo que debías ese día." : "Lo que había ese día."}
            error={submit.fields.opening_balance_cents}
          />
          <Field
            label="Desde"
            type="date"
            value={openingDate}
            onValueChange={setOpeningDate}
            hint="Día del saldo inicial. Vacío es hoy; los movimientos se capturan desde ese día."
            error={submit.fields.opening_date}
          />
          {isCard && (
            <CardCycleFields
              value={cycle}
              onChange={setCycle}
              errors={submit.fields}
            />
          )}
          {isCard && account === undefined && (
            <>
              <SelectField
                label="Titular del plástico"
                value={holder}
                options={[{ value: "", label: "Lo indico después" }, ...personOptions(people)]}
                onValueChange={setHolder}
                hint="Quien trae la tarjeta principal. Los adicionales se agregan después."
                error={submit.fields.plastics}
              />
              {holder !== "" && (
                <Field
                  label="Últimos 4 del plástico titular"
                  value={holderLast4}
                  onValueChange={setHolderLast4}
                  inputMode="numeric"
                  maxLength={4}
                  autoComplete="off"
                  error={submit.fields["plastics.0.last4"]}
                />
              )}
            </>
          )}
          {!isCard && (
            <SelectField
              label="De quién es"
              value={owner}
              options={[{ value: "", label: "Compartida" }, ...personOptions(people, owner)]}
              onValueChange={setOwner}
              error={submit.fields.owner_person_id}
            />
          )}
          <ColorField
            label="Color"
            value={color}
            colors={LEDGER_COLORS}
            onValueChange={setColor}
            allowAutomatic={account === undefined}
            error={submit.fields.color}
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
            {account === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
