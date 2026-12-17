import { useState } from "react";

import { Button } from "../../../components/Button";
import { Card } from "../../../components/Card";
import { FileField } from "../../../components/FileField";
import { Notice } from "../../../components/Notice";
import { useSubmit } from "../../../hooks/useSubmit";
import { formatDateTime } from "../../../lib/dates";
import { extractTestText } from "../../../lib/profileEndpoints";
import type { TestText } from "../../../lib/profileTypes";
import { numberedText } from "./profileText";

/** Propiedades de TesterUploadCard. */
interface TesterUploadCardProps {
  /** Texto del PDF de prueba que se está usando; null si todavía no se sube uno. */
  text: TestText | null;
  onText: (text: TestText) => void;
}

/**
 * Subida del PDF de prueba del probador (sección 10.8). El servidor extrae el texto (con OCR si
 * hace falta), no guarda el PDF y conserva el texto solo en memoria por una hora. El botón de
 * copiar pone el texto numerado en el portapapeles, para pedir ayuda con un perfil sin compartir
 * el PDF.
 */
export function TesterUploadCard({ text, onText }: TesterUploadCardProps) {
  const [file, setFile] = useState<File | null>(null);
  const [copied, setCopied] = useState<string | null>(null);
  const submit = useSubmit();

  /** Sube el PDF elegido y entrega su texto. */
  const readPDF = () => {
    if (file === null) {
      submit.fail({ file: "Elige el PDF de prueba." });
      return;
    }
    void submit.run(async () => {
      onText(await extractTestText(file));
      setCopied(null);
    });
  };

  /** Copia el texto numerado al portapapeles. */
  const copyText = () => {
    if (text === null) {
      return;
    }
    const failed = "El navegador no dejó copiar: selecciona el texto y cópialo a mano.";
    if (navigator.clipboard === undefined) {
      setCopied(failed);
      return;
    }
    navigator.clipboard.writeText(numberedText(text)).then(
      () => setCopied("El texto quedó en el portapapeles."),
      () => setCopied(failed),
    );
  };

  return (
    <Card title="Probador">
      <div className="stack">
        <FileField
          label="PDF de prueba"
          accept="application/pdf"
          onFileChange={setFile}
          hint="No se guarda: Konto solo conserva su texto en memoria mientras pruebas."
          error={submit.fields.file ?? submit.error?.message}
        />
        <div className="cluster">
          <Button
            variant={text === null ? "primary" : "secondary"}
            busy={submit.busy}
            onClick={readPDF}
          >
            {text === null ? "Leer el PDF" : "Leer otro PDF"}
          </Button>
          {text !== null && (
            <Button
              variant="secondary"
              onClick={copyText}
            >
              Copiar el texto
            </Button>
          )}
        </div>
        {text !== null && (
          <p className="small">
            {text.file_name} · {text.page_count} {text.page_count === 1 ? "página" : "páginas"}{" "}
            leídas {text.method === "ocr" ? "con OCR" : "del texto del PDF"} · se olvida a las{" "}
            {formatDateTime(text.expires_at)}
          </p>
        )}
        {copied !== null && <Notice>{copied}</Notice>}
      </div>
    </Card>
  );
}
