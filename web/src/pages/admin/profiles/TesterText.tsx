import { classNames } from "../../../lib/classNames";
import type { TestReading, TestText } from "../../../lib/profileTypes";
import { lineKey } from "./profileText";

/** Propiedades de TesterText. */
interface TesterTextProps {
  text: TestText;
  /** Lo leído con las reglas actuales, para marcar los renglones; null si no hay. */
  reading: TestReading | null;
}

/** Qué se leyó de cada renglón, por su clave «página:renglón». */
type LineMark = "movement" | "summary" | "unread";

/** Texto que lee un lector de pantalla junto a un renglón marcado. */
const MARK_TEXT: Record<LineMark, string> = {
  movement: "movimiento leído",
  summary: "dato del resumen",
  unread: "no reconocido",
};

/** Marca los renglones de donde salió cada movimiento, cada dato del resumen y lo no reconocido. */
function marksOf(reading: TestReading | null): Map<string, LineMark> {
  const marks = new Map<string, LineMark>();
  if (reading === null) {
    return marks;
  }
  for (const ref of Object.values(reading.summary.found ?? {})) {
    marks.set(lineKey(ref.page, ref.line), "summary");
  }
  for (const line of reading.lines) {
    marks.set(lineKey(line.page, line.text_line), "movement");
  }
  for (const line of reading.unread) {
    marks.set(lineKey(line.page, line.line), "unread");
  }
  return marks;
}

/**
 * Texto extraído del PDF de prueba con su página y número de renglón (sección 10.8), los mismos
 * que usan los avisos y la lista de no reconocidos. Con las reglas actuales se marcan en color
 * los renglones leídos como movimiento, los del resumen y los que quedaron sin leer.
 */
export function TesterText({ text, reading }: TesterTextProps) {
  const marks = marksOf(reading);
  return (
    <div
      className="tester-text"
      role="region"
      aria-label="Texto extraído"
      tabIndex={0}
    >
      {text.pages.map((page) => (
        <div key={page.number}>
          <div className="tester-text__page">
            Página {page.number} ({page.method === "ocr" ? "OCR" : "texto"})
          </div>
          {page.lines.map((line, index) => {
            const mark = marks.get(lineKey(page.number, index + 1));
            return (
              <span
                key={index}
                className={classNames(
                  "tester-text__line",
                  mark !== undefined && `tester-text__line--${mark}`,
                )}
              >
                <span className="tester-text__number">{index + 1}</span>
                {line.text}
                {mark !== undefined && (
                  <span className="visually-hidden"> ({MARK_TEXT[mark]})</span>
                )}
              </span>
            );
          })}
        </div>
      ))}
    </div>
  );
}
