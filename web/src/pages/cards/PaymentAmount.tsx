import { Badge } from "../../components/Badge";
import { Money } from "../../components/Money";
import type { PaymentSource } from "../../lib/ledgerTypes";

/** Propiedades de PaymentAmount. */
interface PaymentAmountProps {
  cents: number;
  /** Origen del monto: estimado por Konto, capturado a mano o leído del estado de cuenta. */
  source: PaymentSource;
  currency: string;
  baseCurrency: string;
}

/**
 * Pago mínimo o pago para no generar intereses de un periodo de tarjeta (D-062). Si lo estimó
 * Konto porque falta el estado de cuenta, va con otro estilo (cursiva y subrayado punteado) y
 * con la etiqueta «Estimado», para que nunca se confunda con un dato confirmado.
 */
export function PaymentAmount({ cents, source, currency, baseCurrency }: PaymentAmountProps) {
  const money = (
    <Money
      cents={cents}
      currency={currency}
      baseCurrency={baseCurrency}
    />
  );
  if (source !== "estimated") {
    return money;
  }
  return (
    <span className="estimated">
      <span className="estimated__amount">{money}</span>
      <Badge tone="warning">Estimado</Badge>
    </span>
  );
}
