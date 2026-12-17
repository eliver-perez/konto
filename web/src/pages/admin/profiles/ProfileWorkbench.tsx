import { useEffect, useState } from "react";

import { Card } from "../../../components/Card";
import { ConfirmDialog } from "../../../components/ConfirmDialog";
import { Loading } from "../../../components/Loading";
import { Notice } from "../../../components/Notice";
import { useSubmit } from "../../../hooks/useSubmit";
import { toApiError } from "../../../lib/api";
import {
  discardProfileDraft,
  exportProfile,
  fetchProfileVersion,
  forgetTestText,
  publishProfile,
  saveProfileDraft,
  testRules,
} from "../../../lib/profileEndpoints";
import type { ProfileDetail, ProfileKind, TestResult, TestText } from "../../../lib/profileTypes";
import { downloadJSON, exportFileName, parseRules, rulesText } from "./profileText";
import { ProfileVersions } from "./ProfileVersions";
import { PublishDialog } from "./PublishDialog";
import { RulesEditor } from "./RulesEditor";
import { TesterResult } from "./TesterResult";
import { TesterText } from "./TesterText";
import { TesterUploadCard } from "./TesterUploadCard";

/** Espera desde el último cambio de las reglas hasta leer de nuevo, para no leer en cada tecla. */
const LIVE_DELAY_MS = 400;

/** Resultado en vivo para un texto, unas reglas y una clase de cuenta (su clave). */
interface LiveResult {
  key: string;
  result: TestResult | null;
  error: string | null;
}

/** Propiedades de ProfileWorkbench. */
interface ProfileWorkbenchProps {
  profile: ProfileDetail;
  /** Se llama con el perfil como quedó tras guardar, publicar o descartar. */
  onChange: (profile: ProfileDetail) => void;
  onMessage: (text: string) => void;
}

/**
 * Mesa de trabajo de un perfil (sección 10.8): el PDF de prueba con su texto numerado, el editor
 * de reglas y el resultado en vivo, que se vuelve a leer en el servidor con cada cambio sin
 * guardar nada. Desde aquí se guarda el borrador, se publica, se descarta y se trae una versión
 * anterior. Al salir, el servidor olvida el texto de prueba.
 */
export function ProfileWorkbench({ profile, onChange, onMessage }: ProfileWorkbenchProps) {
  const initial = rulesText(profile.draft_rules ?? profile.published_rules);
  const [text, setText] = useState(initial);
  const [savedText, setSavedText] = useState(initial);
  const [accountKind, setAccountKind] = useState<ProfileKind>(profile.kind ?? "credit_card");
  const [testText, setTestText] = useState<TestText | null>(null);
  const [live, setLive] = useState<LiveResult | null>(null);
  const [dialog, setDialog] = useState<"publish" | "discard" | null>(null);
  const submit = useSubmit();
  const token = testText?.token ?? "";
  const liveKey = `${token}|${accountKind}|${text}`;
  const jsonProblem = parseRules(text).problem;
  const dirty = text !== savedText;

  // Resultado en vivo: un rato después del último cambio, lee el texto con las reglas del editor.
  useEffect(() => {
    if (token === "") {
      return;
    }
    let active = true;
    const timer = window.setTimeout(() => {
      const parsed = parseRules(text);
      const key = `${token}|${accountKind}|${text}`;
      if (parsed.problem !== null) {
        setLive({
          key,
          result: { problems: [{ field: "", message: parsed.problem }], result: null },
          error: null,
        });
        return;
      }
      testRules(token, parsed.rules, profile.generic, accountKind).then(
        (result) => {
          if (active) {
            setLive({ key, result, error: null });
          }
        },
        (error: unknown) => {
          if (active) {
            setLive({ key, result: null, error: toApiError(error).message });
          }
        },
      );
    }, LIVE_DELAY_MS);
    return () => {
      active = false;
      window.clearTimeout(timer);
    };
  }, [token, text, accountKind, profile.generic]);

  // Al cambiar de PDF o salir de la pantalla, el servidor olvida el texto anterior.
  useEffect(() => {
    if (token === "") {
      return;
    }
    return () => {
      forgetTestText(token).catch(() => undefined);
    };
  }, [token]);

  /** Guarda el texto del editor como borrador y lo da por guardado. */
  const saveDraft = async (): Promise<ProfileDetail> => {
    const saved = await saveProfileDraft(profile.id, parseRules(text).rules);
    setSavedText(text);
    onChange(saved);
    return saved;
  };

  /** Guarda el borrador desde el botón. */
  const handleSave = () => {
    if (jsonProblem !== null) {
      submit.fail({ rules: jsonProblem });
      return;
    }
    void submit.run(async () => {
      await saveDraft();
      onMessage("El borrador quedó guardado.");
    });
  };

  /** Publica: guarda antes lo que no se ha guardado y deja el editor con lo publicado. */
  const handlePublish = (notes: string) => {
    void submit.run(async () => {
      if (dirty) {
        await saveDraft();
      }
      const published = await publishProfile(profile.id, notes);
      const publishedText = rulesText(published.published_rules);
      setText(publishedText);
      setSavedText(publishedText);
      setDialog(null);
      onChange(published);
      onMessage(
        `Se publicó la versión ${published.published_version}: las importaciones nuevas ya la usan.`,
      );
    });
  };

  /** Borra el borrador y deja en el editor la versión publicada. */
  const handleDiscard = () => {
    void submit.run(async () => {
      const discarded = await discardProfileDraft(profile.id);
      const publishedText = rulesText(discarded.published_rules);
      setText(publishedText);
      setSavedText(publishedText);
      setDialog(null);
      onChange(discarded);
      onMessage("Se borró el borrador; el editor tiene la versión publicada.");
    });
  };

  /** Pone en el editor las reglas de una versión publicada. */
  const loadVersion = (version: number) => {
    void submit.run(async () => {
      const found = await fetchProfileVersion(profile.id, version);
      setText(rulesText(found.rules));
      onMessage(
        `Las reglas de la versión ${version} están en el editor: guárdalas como borrador para publicarlas de nuevo.`,
      );
    });
  };

  /** Baja el archivo JSON de las reglas publicadas o del borrador. */
  const exportRules = (source: "published" | "draft") => {
    void submit.run(async () => {
      const file = await exportProfile(profile.id, source);
      downloadJSON(exportFileName(profile, file.version), file);
    });
  };

  const status = dirty
    ? "Cambios sin guardar."
    : profile.has_draft
      ? "Borrador guardado, sin publicar."
      : "Igual a la versión publicada.";
  const current = live !== null && live.key === liveKey ? live : null;

  return (
    <div className="stack">
      <TesterUploadCard
        text={testText}
        onText={(next) => {
          setTestText(next);
          setLive(null);
        }}
      />
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <div className="workbench">
        <section
          className="stack"
          aria-label="Texto extraído del PDF de prueba"
        >
          {testText === null ? (
            <p>Sube un PDF de prueba para ver su texto numerado y el resultado de las reglas.</p>
          ) : (
            <TesterText
              text={testText}
              reading={current?.result?.result ?? null}
            />
          )}
        </section>
        <RulesEditor
          text={text}
          onTextChange={setText}
          error={jsonProblem ?? submit.fields.rules ?? null}
          accountKind={accountKind}
          onAccountKindChange={setAccountKind}
          status={status}
          canSave={dirty && jsonProblem === null}
          canPublish={(dirty || profile.has_draft) && jsonProblem === null}
          canDiscard={profile.has_draft && profile.published_version > 0}
          busy={submit.busy}
          onSave={handleSave}
          onPublish={() => setDialog("publish")}
          onDiscard={() => setDialog("discard")}
        />
      </div>
      <Card title="Resultado">
        {testText === null ? (
          profile.draft_problems.length > 0 && !dirty ? (
            <TesterResult result={{ problems: profile.draft_problems, result: null }} />
          ) : (
            <p>El resultado aparece aquí cuando subas un PDF de prueba.</p>
          )
        ) : current === null ? (
          <Loading />
        ) : current.error !== null ? (
          <Notice tone="error">{current.error}</Notice>
        ) : current.result !== null ? (
          <TesterResult result={current.result} />
        ) : null}
      </Card>
      <ProfileVersions
        profile={profile}
        busy={submit.busy}
        onUse={loadVersion}
        onExport={exportRules}
      />
      {dialog === "publish" && (
        <PublishDialog
          version={profile.published_version + 1}
          busy={submit.busy}
          error={submit.error}
          fields={submit.fields}
          onClose={() => setDialog(null)}
          onPublish={handlePublish}
        />
      )}
      {dialog === "discard" && (
        <ConfirmDialog
          title="¿Descartar el borrador?"
          confirmLabel="Descartar"
          danger
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={handleDiscard}
          onCancel={() => setDialog(null)}
        >
          Se pierden los cambios del borrador y el editor vuelve a la versión{" "}
          {profile.published_version}.
        </ConfirmDialog>
      )}
    </div>
  );
}
