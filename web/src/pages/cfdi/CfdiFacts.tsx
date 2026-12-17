import type { ReactNode } from "react";

import { Money } from "../../components/Money";
import { cfdiXmlUrl } from "../../lib/cfdiEndpoints";
import { CFDI_DIRECTION_LABELS, CFDI_KIND_LABELS } from "../../lib/cfdiLabels";
import type { CfdiDetail } from "../../lib/cfdiTypes";
import { formatDate } from "../../lib/dates";
import { formatRate } from "../../lib/format";

/** Propiedades de CfdiFacts. */
interface CfdiFactsProps {
  spaceId: string;
  document: CfdiDetail;
}

/**
 * Un renglón de la lista de datos: etiqueta y valor. Con wide ocupa todo el ancho en el celular,
 * para que un nombre largo o el folio fiscal no se partan a media palabra.
 */
function Item({
  label,
  wide = false,
  children,
}: {
  label: string;
  wide?: boolean;
  children: ReactNode;
}) {
  return (
    <div className={wide ? "facts__wide" : undefined}>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  );
}

/** Una parte del CFDI (emisor o receptor): nombre y RFC. */
function Party({ name, rfc }: { name: string; rfc: string }) {
  return (
    <>
      {name === "" ? rfc : name}
      {name !== "" && <span className="muted"> · {rfc}</span>}
    </>
  );
}

/**
 * Datos de un CFDI en su detalle: tipo y versión, emisor, receptor, fecha, folio fiscal, importes
 * (subtotal, descuento, impuestos trasladados y retenidos, total), moneda y tipo de cambio, método y
 * forma de pago, lo aplicado a una factura (a mano y por complementos) con lo que le falta, el pago
 * de un complemento y el archivo, que se descarga tal cual se subió.
 */
export function CfdiFacts({ spaceId, document }: CfdiFactsProps) {
  const foreign = document.currency !== "MXN" && document.currency !== "XXX";
  const isPayment = document.kind === "P";
  return (
    <dl className="facts">
      <Item label="Tipo">
        {CFDI_KIND_LABELS[document.kind]} · CFDI {document.version}
      </Item>
      <Item label="Sentido">
        {document.direction === null ? "Sin sentido" : CFDI_DIRECTION_LABELS[document.direction]}
      </Item>
      <Item
        label="Emisor"
        wide
      >
        <Party
          name={document.issuer_name}
          rfc={document.issuer_rfc}
        />
      </Item>
      <Item
        label="Receptor"
        wide
      >
        <Party
          name={document.receiver_name}
          rfc={document.receiver_rfc}
        />
      </Item>
      <Item label="Fecha del comprobante">{formatDate(document.issue_date)}</Item>
      <Item
        label="Folio fiscal (UUID)"
        wide
      >
        <span className="code">{document.uuid}</span>
      </Item>
      {!isPayment && (
        <>
          <Item label="Subtotal">
            <Money
              cents={document.subtotal_cents}
              currency={document.currency}
            />
          </Item>
          {document.discount_cents !== 0 && (
            <Item label="Descuento">
              <Money
                cents={document.discount_cents}
                currency={document.currency}
              />
            </Item>
          )}
          <Item label="Impuestos trasladados">
            <Money
              cents={document.taxes_cents}
              currency={document.currency}
            />
          </Item>
          {document.withheld_cents !== 0 && (
            <Item label="Impuestos retenidos">
              <Money
                cents={document.withheld_cents}
                currency={document.currency}
              />
            </Item>
          )}
          <Item label="Total">
            <Money
              cents={document.total_cents}
              currency={document.currency}
            />
            {foreign && (
              <>
                {" "}
                · 1 {document.currency} = {formatRate(document.exchange_rate)} MXN ·{" "}
                <Money
                  cents={document.total_base_cents}
                  currency="MXN"
                />
              </>
            )}
          </Item>
          <Item label="Método de pago">
            {document.payment_method === "PPD"
              ? "PPD: en parcialidades o diferido"
              : document.payment_method === "PUE"
                ? "PUE: en una sola exhibición"
                : "No lo dice"}
            {document.payment_form !== "" && ` · forma ${document.payment_form}`}
          </Item>
          <Item label="Aplicado">
            <Money
              cents={document.applied_cents}
              currency={document.currency}
            />
            {document.balance_cents > 0 ? (
              <>
                {" "}
                · le faltan{" "}
                <Money
                  cents={document.balance_cents}
                  currency={document.currency}
                />
              </>
            ) : (
              " · pagada"
            )}
            {document.paid_cents > 0 && (
              <>
                {" "}
                · por complementos{" "}
                <Money
                  cents={document.paid_cents}
                  currency={document.currency}
                />
              </>
            )}
          </Item>
        </>
      )}
      {isPayment && document.payment_date !== null && (
        <Item label="Pago">
          <Money
            cents={document.payment_amount_cents ?? 0}
            currency={document.payment_currency ?? "MXN"}
          />{" "}
          el {formatDate(document.payment_date)}
        </Item>
      )}
      <Item
        label="Archivo"
        wide
      >
        <a
          href={cfdiXmlUrl(spaceId, document.id)}
          download
        >
          Descargar XML
        </a>
        <span className="muted"> · {document.file_name}</span>
      </Item>
    </dl>
  );
}
