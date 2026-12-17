import { Button } from "../../../components/Button";
import { SelectField } from "../../../components/SelectField";
import { TextAreaField } from "../../../components/TextAreaField";
import type { ProfileKind } from "../../../lib/profileTypes";
import { PROFILE_KIND_LABELS } from "./profileText";

/** Propiedades de RulesEditor. */
interface RulesEditorProps {
  text: string;
  onTextChange: (text: string) => void;
  /** Problema del JSON o de las reglas al guardar; null si no hay. */
  error: string | null;
  accountKind: ProfileKind;
  onAccountKindChange: (kind: ProfileKind) => void;
  /** Estado del texto respecto a lo guardado, para el renglón de ayuda. */
  status: string;
  canSave: boolean;
  canPublish: boolean;
  canDiscard: boolean;
  busy: boolean;
  onSave: () => void;
  onPublish: () => void;
  onDiscard: () => void;
}

/**
 * Editor de las reglas de un perfil (sección 10.4) en JSON, con la clase de cuenta con que el
 * probador lee el texto y los botones para guardar el borrador, publicarlo o descartarlo. El
 * resultado en vivo lo arma ProfileWorkbench con cada cambio.
 */
export function RulesEditor({
  text,
  onTextChange,
  error,
  accountKind,
  onAccountKindChange,
  status,
  canSave,
  canPublish,
  canDiscard,
  busy,
  onSave,
  onPublish,
  onDiscard,
}: RulesEditorProps) {
  return (
    <div className="stack rules-editor">
      <TextAreaField
        label="Reglas (JSON)"
        value={text}
        onValueChange={onTextChange}
        code
        rows={24}
        hint={status}
        error={error ?? undefined}
      />
      <SelectField<ProfileKind>
        label="El probador lo lee como"
        value={accountKind}
        options={[
          { value: "credit_card", label: PROFILE_KIND_LABELS.credit_card },
          { value: "debit", label: PROFILE_KIND_LABELS.debit },
        ]}
        onValueChange={onAccountKindChange}
      />
      <div className="cluster">
        <Button
          busy={busy}
          disabled={!canSave}
          onClick={onSave}
        >
          Guardar borrador
        </Button>
        <Button
          variant="secondary"
          disabled={busy || !canPublish}
          onClick={onPublish}
        >
          Publicar
        </Button>
        <Button
          variant="secondary"
          disabled={busy || !canDiscard}
          onClick={onDiscard}
        >
          Descartar borrador
        </Button>
      </div>
    </div>
  );
}
