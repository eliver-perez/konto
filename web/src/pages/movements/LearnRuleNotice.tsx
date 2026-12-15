import { Button } from "../../components/Button";
import { Notice } from "../../components/Notice";
import { useSubmit } from "../../hooks/useSubmit";
import { learnRule } from "../../lib/ledgerEndpoints";
import type { Rule, Transaction } from "../../lib/ledgerTypes";

/** Propiedades de LearnRuleNotice. */
interface LearnRuleNoticeProps {
  spaceId: string;
  /** Movimiento cuya categoría se acaba de corregir. */
  transaction: Transaction;
  /** Se llama con la regla creada o actualizada. */
  onLearned: (rule: Rule) => void;
  onDismiss: () => void;
}

/**
 * Pregunta «¿aplicar a futuros movimientos de <comercio>?» después de que el Titular corrige la
 * categoría de un movimiento (sección 8.5). Si acepta, Konto crea o actualiza la regla aprendida
 * del comercio, que se prueba antes que las demás (D-041).
 */
export function LearnRuleNotice({
  spaceId,
  transaction,
  onLearned,
  onDismiss,
}: LearnRuleNoticeProps) {
  const submit = useSubmit();

  /** Crea la regla aprendida del comercio del movimiento. */
  const learn = () => {
    void submit.run(async () => {
      onLearned(await learnRule(spaceId, transaction.id));
    });
  };

  return (
    <Notice title={`¿Aplicar a futuros movimientos de ${transaction.merchant_key}?`}>
      <p>Los próximos movimientos de ese comercio irán a «{transaction.category_name}».</p>
      {submit.error !== null && <p role="alert">{submit.error.message}</p>}
      <div className="cluster cluster--tight">
        <Button
          small
          busy={submit.busy}
          onClick={learn}
        >
          Sí, crear la regla
        </Button>
        <Button
          variant="secondary"
          small
          disabled={submit.busy}
          onClick={onDismiss}
        >
          No, solo este
        </Button>
      </div>
    </Notice>
  );
}
