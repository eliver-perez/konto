import { useCallback, useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import type { Column } from "../../components/Table";
import { useLedgerOptions } from "../../hooks/useLedgerOptions";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { deleteRule, listRules, moveRule } from "../../lib/ledgerEndpoints";
import { MATCH_TYPE_LABELS } from "../../lib/ledgerLabels";
import type { Rule } from "../../lib/ledgerTypes";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { RuleDialog } from "./RuleDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog =
  { kind: "create" } | { kind: "edit"; rule: Rule } | { kind: "delete"; rule: Rule } | null;

/** Lo que la regla propone además de la categoría, en una línea. */
function ruleExtras(rule: Rule): string {
  const parts: string[] = [];
  if (rule.person_id !== null) {
    parts.push(rule.person_name);
  }
  if (rule.is_business !== null) {
    parts.push(rule.is_business ? "Negocio" : "Personal");
  }
  if (rule.account_id !== null) {
    parts.push(`Solo en ${rule.account_name}`);
  }
  return parts.join(" · ");
}

/**
 * Reglas de categorización del espacio (sección 8.5), para su Titular. Se prueban de arriba
 * abajo y la primera que coincide propone categoría, persona y negocio o personal; por eso se
 * pueden subir y bajar. Las aprendidas nacen de «¿aplicar a futuros?» en un movimiento.
 */
export function RulesPage() {
  const space = useCurrentSpace();
  const load = useCallback(() => listRules(space.id), [space.id]);
  const rules = useLoad(load);
  const options = useLedgerOptions(space.id);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer las reglas. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    rules.reload();
  };

  /** Sube o baja una regla y muestra el orden nuevo que devuelve el servidor. */
  const move = (rule: Rule, direction: "up" | "down") => {
    setMessage(null);
    void submit.run(async () => {
      rules.replace(await moveRule(space.id, rule.id, direction));
    });
  };

  /** Borra la regla confirmada. */
  const remove = (rule: Rule) => {
    void submit.run(async () => {
      await deleteRule(space.id, rule.id);
      handleDone(`La regla «${rule.pattern}» quedó borrada.`);
    });
  };

  if (rules.data === null || options.data === null) {
    const error = rules.error ?? options.error;
    return error !== null ? (
      <ErrorState
        message={error.message}
        onRetry={() => {
          rules.reload();
          options.reload();
        }}
      />
    ) : (
      <Loading />
    );
  }
  const list = rules.data.items;

  const columns: ReadonlyArray<Column<Rule>> = [
    {
      key: "pattern",
      header: "Si el comercio…",
      card: "title",
      render: (rule) => (
        <span className="cluster cluster--tight">
          <span>
            {MATCH_TYPE_LABELS[rule.match_type]} <strong>{rule.pattern}</strong>
          </span>
          {rule.created_from === "learned" && <Badge>Aprendida</Badge>}
        </span>
      ),
    },
    {
      key: "category",
      header: "Propone",
      render: (rule) => (
        <span className="stack stack--tight">
          <span>
            {rule.category_name}
            {rule.category_kind === "income" && " (ingreso)"}
          </span>
          {ruleExtras(rule) !== "" && <span className="muted">{ruleExtras(rule)}</span>}
        </span>
      ),
    },
    {
      key: "hits",
      header: "Usos",
      align: "right",
      card: "aside",
      render: (rule) => (rule.hits === 1 ? "1 uso" : `${rule.hits} usos`),
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (rule) => {
        const index = list.findIndex((item) => item.id === rule.id);
        return (
          <span className="cluster cluster--tight cluster--end">
            <Button
              variant="secondary"
              small
              disabled={submit.busy || index === 0}
              aria-label={`Subir la regla ${rule.pattern}`}
              onClick={() => move(rule, "up")}
            >
              Subir
            </Button>
            <Button
              variant="secondary"
              small
              disabled={submit.busy || index === list.length - 1}
              aria-label={`Bajar la regla ${rule.pattern}`}
              onClick={() => move(rule, "down")}
            >
              Bajar
            </Button>
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "edit", rule })}
            >
              Editar
            </Button>
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "delete", rule })}
            >
              Borrar
            </Button>
          </span>
        );
      },
    },
  ];

  return (
    <div className="stack">
      <div className="cluster cluster--between">
        <h2>Reglas de categorización</h2>
        <Button
          small
          onClick={() => setDialog({ kind: "create" })}
        >
          Agregar regla
        </Button>
      </div>
      <p className="muted">
        Al capturar un movimiento sin categoría, Konto prueba las reglas de arriba abajo y usa la
        primera que coincide. Las palabras de intereses y comisiones se reconocen siempre.
      </p>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <DataList
        caption="Reglas de categorización"
        columns={columns}
        rows={list}
        rowKey={(rule) => rule.id}
        empty="Todavía no hay reglas. Agrega una, o acepta «¿aplicar a futuros?» al corregir un movimiento."
      />
      {dialog?.kind === "create" && (
        <RuleDialog
          spaceId={space.id}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={() => handleDone("La regla quedó guardada.")}
        />
      )}
      {dialog?.kind === "edit" && (
        <RuleDialog
          spaceId={space.id}
          rule={dialog.rule}
          options={options.data}
          onClose={() => setDialog(null)}
          onSaved={() => handleDone("La regla quedó guardada.")}
        />
      )}
      {dialog?.kind === "delete" && (
        <ConfirmDialog
          title="Borrar regla"
          confirmLabel="Borrar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => remove(dialog.rule)}
          onCancel={() => setDialog(null)}
        >
          La regla «{dialog.rule.pattern}» dejará de proponer categoría. Los movimientos que ya
          categorizó no cambian.
        </ConfirmDialog>
      )}
    </div>
  );
}
