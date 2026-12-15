import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { createRule, testRule, updateRule } from "../../lib/ledgerEndpoints";
import { MATCH_TYPE_LABELS } from "../../lib/ledgerLabels";
import { accountOptions, anyCategoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { MatchType, Rule, RuleInput, RuleTest } from "../../lib/ledgerTypes";
import { RuleTestResult } from "./RuleTestResult";

/** Marca de negocio que propone la regla, como texto para la lista desplegable. */
type BusinessChoice = "" | "personal" | "business";

/** Ayuda del campo del texto según la forma de comparar. */
const PATTERN_HINTS: Record<MatchType, string> = {
  contains:
    "Busca palabras completas en el comercio, sin importar mayúsculas ni acentos. Los folios y fechas se ignoran.",
  starts_with: "El comercio empieza con este texto.",
  regex: "Expresión regular sobre la descripción completa, sin importar mayúsculas.",
};

/** Propiedades de RuleDialog. */
interface RuleDialogProps {
  spaceId: string;
  /** Regla a editar. Sin ella, el diálogo da de alta una. */
  rule?: Rule;
  /** Cuentas, categorías y personas del espacio. */
  options: LedgerOptions;
  onClose: () => void;
  onSaved: (rule: Rule) => void;
}

/** Convierte la marca de negocio de la regla en la opción de la lista. */
function businessChoice(value: boolean | null | undefined): BusinessChoice {
  if (value === true) {
    return "business";
  }
  return value === false ? "personal" : "";
}

/**
 * Diálogo para dar de alta o editar una regla de categorización (sección 8.5): cómo compara,
 * el texto, la categoría que propone y, si se quiere, la persona y la marca de negocio, y una
 * cuenta para limitarla. «Probar» la compara con los movimientos recientes sin guardar nada.
 */
export function RuleDialog({ spaceId, rule, options, onClose, onSaved }: RuleDialogProps) {
  const [matchType, setMatchType] = useState<MatchType>(rule?.match_type ?? "contains");
  const [pattern, setPattern] = useState(rule?.pattern ?? "");
  const [categoryId, setCategoryId] = useState(rule?.category_id ?? "");
  const [accountId, setAccountId] = useState(rule?.account_id ?? "");
  const [personId, setPersonId] = useState(rule?.person_id ?? "");
  const [business, setBusiness] = useState<BusinessChoice>(businessChoice(rule?.is_business));
  const [tested, setTested] = useState<RuleTest | null>(null);
  const submit = useSubmit();

  // La regla puede proponer una categoría de gasto o de ingreso; las de ingreso se marcan.
  const categories = anyCategoryOptions(options.categories, rule?.category_id);

  /** Los datos del formulario como los recibe el servidor. */
  const input = (): RuleInput => ({
    match_type: matchType,
    pattern: pattern.trim(),
    account_id: accountId,
    category_id: categoryId,
    person_id: personId,
    is_business: business === "" ? null : business === "business",
  });

  /** Prueba la regla como está escrita contra los movimientos recientes. */
  const handleTest = () => {
    setTested(null);
    void submit.run(async () => {
      setTested(await testRule(spaceId, input()));
    });
  };

  /** Guarda la regla. */
  const handleSubmit = () => {
    void submit.run(async () => {
      onSaved(
        rule === undefined
          ? await createRule(spaceId, input())
          : await updateRule(spaceId, rule.id, input()),
      );
    });
  };

  return (
    <Dialog
      title={rule === undefined ? "Agregar regla" : "Editar regla"}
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
            label="Cómo compara"
            value={matchType}
            options={(Object.keys(MATCH_TYPE_LABELS) as MatchType[]).map((value) => ({
              value,
              label: MATCH_TYPE_LABELS[value],
            }))}
            onValueChange={setMatchType}
            error={submit.fields.match_type}
          />
          <Field
            label="Texto"
            value={pattern}
            onValueChange={setPattern}
            maxLength={200}
            autoComplete="off"
            hint={PATTERN_HINTS[matchType]}
            error={submit.fields.pattern}
          />
          <SelectField
            label="Categoría que propone"
            value={categoryId}
            options={[{ value: "", label: "Elige una categoría" }, ...categories]}
            onValueChange={setCategoryId}
            error={submit.fields.category_id}
          />
          <SelectField
            label="Persona que propone"
            value={personId}
            options={[
              { value: "", label: "Ninguna" },
              ...personOptions(options.people, rule?.person_id ?? ""),
            ]}
            onValueChange={setPersonId}
            error={submit.fields.person_id}
          />
          <SelectField
            label="Negocio o personal"
            value={business}
            options={[
              { value: "", label: "No lo cambia" },
              { value: "personal", label: "Personal" },
              { value: "business", label: "Negocio" },
            ]}
            onValueChange={setBusiness}
            error={submit.fields.is_business}
          />
          <SelectField
            label="Solo en la cuenta"
            value={accountId}
            options={[
              { value: "", label: "Cualquier cuenta" },
              ...accountOptions(options.accounts, rule?.account_id ?? ""),
            ]}
            onValueChange={setAccountId}
            error={submit.fields.account_id}
          />
          {tested !== null && <RuleTestResult result={tested} />}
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
            variant="secondary"
            disabled={submit.busy}
            onClick={handleTest}
          >
            Probar
          </Button>
          <Button
            type="submit"
            busy={submit.busy}
          >
            {rule === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
