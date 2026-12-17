-- Konto — migración 0009: origen del pago mínimo y del pago para no generar intereses de un periodo
-- de tarjeta (etapa 6, paso 1 del prompt; D-062).
--
-- Los dos montos pueden faltar: entonces Konto los estima con los movimientos capturados y la
-- pantalla los marca como «Estimado». Cada uno guarda de dónde salió:
--
--   * estimated  lo calcula Konto al leer el periodo; en la base el monto queda nulo, porque la
--                estimación cambia con cada movimiento nuevo y no se guarda;
--   * manual     lo capturó o lo corrigió el usuario;
--   * statement  lo leyó Konto del estado de cuenta importado (etapa 6).
--
-- Regla que queda en la base, además de en la aplicación: un monto confirmado (manual o
-- statement) nunca vuelve a estimated; se corrige escribiendo el monto correcto.
--
-- Código de error propio nuevo (sigue a los de la 0008):
--   KT010  se intentó regresar a estimado un monto ya confirmado

ALTER TABLE card_periods
    ADD COLUMN minimum_payment_source text NOT NULL DEFAULT 'estimated',
    ADD COLUMN no_interest_payment_source text NOT NULL DEFAULT 'estimated';

-- Los montos que ya estaban capturados toman el origen del periodo (en la etapa 5 solo se
-- capturaban a mano).
UPDATE card_periods
SET minimum_payment_source = coalesce(source, 'manual')
WHERE minimum_payment_cents IS NOT NULL;

UPDATE card_periods
SET no_interest_payment_source = coalesce(source, 'manual')
WHERE no_interest_payment_cents IS NOT NULL;

-- El origen es uno de los tres, y un monto estimado no se guarda: nulo si y solo si es estimado.
ALTER TABLE card_periods
    ADD CONSTRAINT card_periods_minimum_source_valid CHECK (
        minimum_payment_source IN ('estimated', 'manual', 'statement')
        AND (minimum_payment_cents IS NULL) = (minimum_payment_source = 'estimated')
    ),
    ADD CONSTRAINT card_periods_no_interest_source_valid CHECK (
        no_interest_payment_source IN ('estimated', 'manual', 'statement')
        AND (no_interest_payment_cents IS NULL) = (no_interest_payment_source = 'estimated')
    );

-- Rechaza que un monto confirmado (manual o statement) regrese a estimado.
CREATE FUNCTION konto_keep_confirmed_card_payments() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF OLD.minimum_payment_source <> 'estimated' AND NEW.minimum_payment_source = 'estimated' THEN
        RAISE EXCEPTION 'El pago mínimo ya está confirmado: corrígelo con el monto correcto, no vuelve a estimarse.'
            USING ERRCODE = 'KT010';
    END IF;
    IF OLD.no_interest_payment_source <> 'estimated' AND NEW.no_interest_payment_source = 'estimated' THEN
        RAISE EXCEPTION 'El pago para no generar intereses ya está confirmado: corrígelo con el monto correcto, no vuelve a estimarse.'
            USING ERRCODE = 'KT010';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER card_periods_keep_confirmed_payments
    BEFORE UPDATE ON card_periods
    FOR EACH ROW EXECUTE FUNCTION konto_keep_confirmed_card_payments();

GRANT UPDATE (
    minimum_payment_source,
    no_interest_payment_source
) ON card_periods TO {{app_role}};
