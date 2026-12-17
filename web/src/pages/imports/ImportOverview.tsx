import { Card } from "../../components/Card";
import { Notice } from "../../components/Notice";
import { NO_VALUE, formatCount, formatMoney } from "../../lib/format";
import { EXTRACTION_LABELS } from "../../lib/importLabels";
import type { ImportWarning, StatementImport } from "../../lib/importTypes";

/** Propiedades de ImportOverview. */
interface ImportOverviewProps {
  item: StatementImport;
}

/** Dónde está un aviso en el PDF: «pág. 2, renglón 14», o vacío si no se sabe. */
function warningPlace(warning: ImportWarning): string {
  if (warning.page === undefined || warning.page === 0) {
    return "";
  }
  const line = warning.line === undefined || warning.line === 0 ? "" : `, renglón ${warning.line}`;
  return ` (pág. ${warning.page}${line})`;
}

/**
 * Encabezado de la vista previa (sección 10.7): archivo, cuenta, perfil y versión, método
 * (texto u OCR) y páginas; si las líneas cuadran con los totales del resumen; y los avisos de
 * la lectura. El de totales que no cuadran no se repite: la comparación se rehace con las
 * correcciones.
 */
export function ImportOverview({ item }: ImportOverviewProps) {
  const { totals, summary } = item;
  const warnings = item.warnings.filter((warning) => warning.code !== "totals_mismatch");
  const profile =
    item.profile_version === null
      ? item.profile_name || NO_VALUE
      : `${item.profile_name} · versión ${item.profile_version}`;
  return (
    <Card title="Lectura">
      <div className="stack">
        <dl className="details">
          <dt>Archivo</dt>
          <dd>{item.file_name || NO_VALUE}</dd>
          <dt>Cuenta</dt>
          <dd>{item.account_name}</dd>
          <dt>Perfil</dt>
          <dd>{profile}</dd>
          <dt>Método</dt>
          <dd>
            {item.extraction_method === null ? NO_VALUE : EXTRACTION_LABELS[item.extraction_method]}
            {item.page_count !== null && ` · ${formatCount(item.page_count)} páginas`}
          </dd>
          <dt>Cargos leídos</dt>
          <dd>{formatMoney(totals.charges_cents)}</dd>
          <dt>Abonos leídos</dt>
          <dd>{formatMoney(totals.credits_cents)}</dd>
        </dl>
        {!totals.checked && (
          <Notice>El estado de cuenta no trae totales de cargos y abonos para comparar.</Notice>
        )}
        {totals.checked && totals.balanced && (
          <Notice tone="success">
            Los movimientos cuadran con los totales del estado de cuenta.
          </Notice>
        )}
        {totals.checked && !totals.balanced && (
          <Notice
            tone="warning"
            title="Los movimientos no cuadran con los totales"
          >
            El estado de cuenta dice cargos por {formatMoney(summary.total_charges_cents ?? 0)} y
            abonos por {formatMoney(summary.total_credits_cents ?? 0)}. Revisa las líneas: puede
            faltar alguna o haber un importe mal leído.
          </Notice>
        )}
        {warnings.length > 0 && (
          <Notice
            tone="warning"
            title="Avisos de la lectura"
          >
            <ul className="stack">
              {warnings.map((warning, index) => (
                <li key={`${warning.code}-${index}`}>
                  {warning.message}
                  {warningPlace(warning)}
                </li>
              ))}
            </ul>
          </Notice>
        )}
      </div>
    </Card>
  );
}
