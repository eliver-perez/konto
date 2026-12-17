import { Fragment } from "react";

import { Badge } from "../../../components/Badge";
import { Card } from "../../../components/Card";
import { DataList } from "../../../components/DataList";
import { Money } from "../../../components/Money";
import { Notice } from "../../../components/Notice";
import type { Column } from "../../../components/Table";
import { formatDate } from "../../../lib/dates";
import { formatCount, formatMoney } from "../../../lib/format";
import type { TestLine, TestResult, TestSummary } from "../../../lib/profileTypes";
import { SUMMARY_FIELD_LABELS } from "./profileText";

/** Propiedades de TesterResult. */
interface TesterResultProps {
  result: TestResult;
}

/** Valor de un dato del resumen para mostrarlo: fecha o importe. */
function summaryValue(summary: TestSummary, field: string): string | null {
  const values: Record<string, string | number | undefined> = {
    period_start: summary.period_start,
    statement_date: summary.statement_date,
    due_date: summary.due_date,
    opening_balance: summary.opening_balance_cents,
    statement_balance: summary.statement_balance_cents,
    minimum_payment: summary.minimum_payment_cents,
    no_interest_payment: summary.no_interest_payment_cents,
    total_charges: summary.total_charges_cents,
    total_credits: summary.total_credits_cents,
  };
  const value = values[field];
  if (value === undefined) {
    return null;
  }
  return typeof value === "number" ? formatMoney(value) : formatDate(value);
}

/** Columnas de los movimientos leídos. */
const LINE_COLUMNS: ReadonlyArray<Column<TestLine>> = [
  {
    key: "where",
    header: "Renglón",
    render: (line) => `${line.page}:${line.text_line}`,
  },
  {
    key: "date",
    header: "Fecha",
    render: (line) => <span className="nowrap">{formatDate(line.date)}</span>,
  },
  {
    key: "description",
    header: "Descripción",
    card: "title",
    render: (line) => {
      const details = [
        line.kind === "payment" ? "Pago" : "",
        line.installment_number !== undefined
          ? `${line.installment_number} de ${line.installment_months ?? "?"}`
          : "",
        line.original_currency !== undefined && line.original_amount_cents !== undefined
          ? formatMoney(line.original_amount_cents, line.original_currency, "MXN")
          : "",
        line.plastic_last4 !== undefined ? `plástico ${line.plastic_last4}` : "",
      ].filter((part) => part !== "");
      return (
        <span className="stack stack--tight">
          <span>{line.description}</span>
          {details.length > 0 && <span className="small">{details.join(" · ")}</span>}
        </span>
      );
    },
  },
  {
    key: "amount",
    header: "Importe",
    align: "right",
    card: "aside",
    render: (line) => (
      <Money
        cents={line.direction === "in" ? line.amount_cents : -line.amount_cents}
        colored
      />
    ),
  },
];

/**
 * Resultado en vivo del probador (sección 10.8): si las reglas tienen problemas, cuáles; si no,
 * si el texto tiene las marcas del perfil, qué datos del resumen se encontraron (y en qué
 * renglón), si los totales cuadran, los avisos, los movimientos leídos y los renglones de la
 * sección de movimientos que quedaron sin leer.
 */
export function TesterResult({ result }: TesterResultProps) {
  if (result.result === null) {
    return (
      <Notice
        tone="error"
        title="Las reglas tienen problemas"
      >
        <ul>
          {result.problems.map((problem, index) => (
            <li key={index}>
              {problem.field !== "" && <code>{problem.field}</code>}
              {problem.field !== "" && ": "}
              {problem.message}
            </li>
          ))}
        </ul>
      </Notice>
    );
  }
  const reading = result.result;
  const fields = Object.keys(SUMMARY_FIELD_LABELS);
  return (
    <div className="stack">
      <div className="cluster">
        {reading.detected ? (
          <Badge tone="positive">Formato reconocido</Badge>
        ) : (
          <Badge tone="warning">Formato no reconocido</Badge>
        )}
        {!reading.totals.checked ? (
          <Badge>Sin totales para comparar</Badge>
        ) : reading.totals.balanced ? (
          <Badge tone="positive">Los totales cuadran</Badge>
        ) : (
          <Badge tone="negative">Los totales no cuadran</Badge>
        )}
        <span>
          {formatCount(reading.lines.length)} movimientos · {formatCount(reading.unread.length)} sin
          leer
        </span>
      </div>
      {reading.warnings.length > 0 && (
        <Notice
          tone="warning"
          title="Avisos"
        >
          <ul>
            {reading.warnings.map((warning, index) => (
              <li key={index}>{warning.message}</li>
            ))}
          </ul>
        </Notice>
      )}
      <Card title="Resumen">
        <dl className="details">
          {fields.map((field) => {
            const value = summaryValue(reading.summary, field);
            const found = reading.summary.found?.[field];
            return (
              <Fragment key={field}>
                <dt>{SUMMARY_FIELD_LABELS[field]}</dt>
                <dd>
                  {value ?? "No se encontró"}
                  {found !== undefined && (
                    <span className="small">
                      {" "}
                      (renglón {found.page}:{found.line})
                    </span>
                  )}
                </dd>
              </Fragment>
            );
          })}
        </dl>
      </Card>
      <Card title="Movimientos leídos">
        <DataList
          caption="Movimientos leídos"
          columns={LINE_COLUMNS}
          rows={reading.lines}
          rowKey={(line) => `${line.page}:${line.text_line}`}
          empty="No se reconoció ningún movimiento."
        />
        <p className="small">
          Cargos {formatMoney(reading.totals.charges_cents)} · abonos{" "}
          {formatMoney(reading.totals.credits_cents)}
        </p>
      </Card>
      <Card title="Renglones sin leer">
        {reading.unread.length === 0 ? (
          <p>Todos los renglones de la sección de movimientos se reconocieron.</p>
        ) : (
          <ul className="stack stack--tight">
            {reading.unread.map((line) => (
              <li key={`${line.page}:${line.line}`}>
                <span className="small">
                  {line.page}:{line.line}
                </span>{" "}
                <code>{line.text}</code>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}
