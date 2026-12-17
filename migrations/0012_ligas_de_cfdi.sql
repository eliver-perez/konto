-- Konto — migración 0012: ligas de muchos a muchos entre CFDI y movimientos, pagos en otra moneda
-- y complementos inconsistentes (etapa 8, pasos 1 a 4 del prompt; secciones 7.8 y 11 de la
-- especificación). El modelo está en D-079, que sustituye la liga única de D-076.
--
-- Reglas que quedan en la base, además de en la aplicación:
--
--   * una liga une una factura con un movimiento vivo de su mismo espacio, con lo aplicado a la
--     factura (en su moneda) y lo que toma del movimiento (en la moneda de su cuenta);
--   * una liga es manual o de un complemento de pago; la de un complemento es de un documento
--     relacionado (una línea de cfdi_payments) y cada línea se liga con un solo movimiento; su
--     factura puede faltar todavía en Konto;
--   * una factura se liga a mano una sola vez con cada movimiento (el importe se corrige);
--   * al borrar un movimiento se quitan sus ligas y sus CFDI recalculan su estado;
--   * el estado de un CFDI sigue a lo aplicado (konto_cfdi_refresh): pendiente, pagado en parte
--     (solo facturas), ligado o ignorado.
--
-- Esta migración retira cfdi_documents.transaction_id, sus disparadores y konto_cfdi_settled
-- (migración 0011); las ligas que había se conservan como ligas nuevas.
--
-- Código de error propio que cambia de tabla (antes lo daba la liga en cfdi_documents):
--   KT012  el movimiento no se puede ligar al CFDI: no está en el espacio o está borrado

-- ---------------------------------------------------------------------------------------------
-- Cada pago del complemento (sección 11; guía de llenado del complemento de pagos 2.0)
-- ---------------------------------------------------------------------------------------------

-- De cada documento relacionado se guarda ahora también su Pago: el número del Pago dentro del
-- complemento, su moneda (MonedaP), su monto (Monto) y su tipo de cambio a pesos (TipoCambioP), y
-- la EquivalenciaDR: cuántas unidades de la moneda de la factura vale una unidad de la moneda del
-- pago (1 si son la misma).
ALTER TABLE cfdi_payments
    ADD COLUMN payment_number        integer,
    ADD COLUMN payment_currency      text,
    ADD COLUMN payment_amount_cents  bigint,
    ADD COLUMN payment_exchange_rate numeric(14,6),
    ADD COLUMN equivalence           numeric(28,10);

-- Los pagos leídos antes de esta migración no guardaron su Pago. Se reconstruye de lo que hay:
-- los documentos de una misma fecha son un Pago; su moneda y su monto son los del complemento si
-- tiene un solo Pago, y la suma de lo pagado si tiene varios. La equivalencia es 1 en la misma
-- moneda; en otra, solo se sabe si el Pago tiene un documento (lo pagado entre el monto). Sin
-- equivalencia, el Pago no se convierte solo y su liga se hace a mano (D-079).
WITH numbered AS (
    SELECT
        p.id,
        p.payment_document_id,
        p.currency,
        p.paid_cents,
        dense_rank() OVER (PARTITION BY p.payment_document_id ORDER BY p.payment_date) AS number
    FROM cfdi_payments p
),
grouped AS (
    SELECT
        n.id,
        n.number,
        n.currency,
        n.paid_cents,
        max(n.number) OVER (PARTITION BY n.payment_document_id) AS payments,
        count(*) OVER (PARTITION BY n.payment_document_id, n.number) AS lines,
        sum(n.paid_cents) OVER (PARTITION BY n.payment_document_id, n.number) AS paid,
        d.payment_currency,
        d.payment_amount_cents
    FROM numbered n
    JOIN cfdi_documents d
        ON d.id = n.payment_document_id
)
UPDATE cfdi_payments p
SET
    payment_number = g.number,
    payment_currency = g.payment_currency,
    payment_amount_cents = CASE
        WHEN g.payments = 1 THEN g.payment_amount_cents
        ELSE g.paid::bigint
    END,
    payment_exchange_rate = CASE
        WHEN g.payment_currency = 'MXN' THEN 1
    END,
    equivalence = CASE
        WHEN g.currency = g.payment_currency THEN 1
        WHEN g.payments = 1 AND g.lines = 1 AND g.paid_cents > 0 AND g.payment_amount_cents > 0
            THEN round(g.paid_cents::numeric / g.payment_amount_cents, 10)
    END
FROM grouped g
WHERE g.id = p.id;

ALTER TABLE cfdi_payments
    ALTER COLUMN payment_number SET NOT NULL,
    ALTER COLUMN payment_currency SET NOT NULL,
    ALTER COLUMN payment_amount_cents SET NOT NULL,
    ADD CONSTRAINT cfdi_payments_payment_valid CHECK (
        payment_number > 0
        AND payment_currency ~ '^[A-Z]{3}$'
        AND payment_amount_cents >= 0
        AND (payment_exchange_rate IS NULL OR payment_exchange_rate > 0)
        AND (equivalence IS NULL OR equivalence > 0)
    ),
    ADD CONSTRAINT cfdi_payments_id_space_unique UNIQUE (id, space_id);

-- Un complemento cuyos importes no cuadran (la equivalencia, el saldo insoluto o el monto contra
-- lo pagado, con la tolerancia de la guía) se guarda con el motivo y no aplica sus importes.
ALTER TABLE cfdi_documents
    ADD COLUMN payment_error text,
    ADD CONSTRAINT cfdi_documents_payment_error_valid CHECK (
        payment_error IS NULL OR (kind = 'P' AND char_length(payment_error) BETWEEN 1 AND 500)
    );

-- ---------------------------------------------------------------------------------------------
-- Ligas entre facturas y movimientos (D-079)
-- ---------------------------------------------------------------------------------------------

-- Una liga entre una factura (I o E) y un movimiento. applied_cents es lo que se aplica a la
-- factura, en su moneda; transaction_cents, lo que toma del movimiento, en la moneda de su
-- cuenta; equivalence, cuántas unidades de la moneda de la factura vale una de la del movimiento
-- (applied / transaction, como la EquivalenciaDR).
--
-- source: manual (la hizo una persona) o complement (la respalda el documento relacionado
-- payment_line_id de un complemento de pago). La de un complemento puede no tener factura
-- todavía: se le asigna cuando llega.
CREATE TABLE cfdi_links (
    id                 uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id          uuid          NOT NULL,
    space_id           uuid          NOT NULL,
    document_id        uuid,
    transaction_id     uuid          NOT NULL,
    applied_cents      bigint        NOT NULL,
    transaction_cents  bigint        NOT NULL,
    equivalence        numeric(28,10) NOT NULL,
    source             text          NOT NULL,
    payment_line_id    uuid,
    created_by         uuid          REFERENCES users (id),
    updated_by         uuid          REFERENCES users (id),
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT cfdi_links_source_valid CHECK (source IN ('manual', 'complement')),
    CONSTRAINT cfdi_links_source_shape CHECK (
        CASE source
            WHEN 'manual' THEN document_id IS NOT NULL AND payment_line_id IS NULL
            ELSE payment_line_id IS NOT NULL
        END
    ),
    -- El tope de los movimientos (10,000,000,000.00). Alguno de los dos importes es mayor que
    -- cero: una factura en ceros ligada antes de esta migración conserva su liga.
    CONSTRAINT cfdi_links_amounts_valid CHECK (
        applied_cents BETWEEN 0 AND 1000000000000
        AND transaction_cents BETWEEN 0 AND 1000000000000
        AND applied_cents + transaction_cents > 0
    ),
    CONSTRAINT cfdi_links_equivalence_positive CHECK (equivalence > 0),
    CONSTRAINT cfdi_links_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT cfdi_links_document_fk FOREIGN KEY (document_id, space_id)
        REFERENCES cfdi_documents (id, space_id),
    CONSTRAINT cfdi_links_transaction_fk FOREIGN KEY (transaction_id, space_id)
        REFERENCES transactions (id, space_id),
    CONSTRAINT cfdi_links_payment_line_fk FOREIGN KEY (payment_line_id, space_id)
        REFERENCES cfdi_payments (id, space_id),
    -- Cada documento relacionado de un complemento se paga con un solo movimiento.
    CONSTRAINT cfdi_links_payment_line_unique UNIQUE (payment_line_id)
);

-- Una factura se liga a mano una sola vez con cada movimiento: el importe se corrige en la liga.
CREATE UNIQUE INDEX cfdi_links_manual_unique ON cfdi_links (document_id, transaction_id)
    WHERE source = 'manual';

CREATE INDEX cfdi_links_document_idx ON cfdi_links (document_id)
    WHERE document_id IS NOT NULL;

CREATE INDEX cfdi_links_transaction_idx ON cfdi_links (transaction_id);

CREATE TRIGGER cfdi_links_set_updated_at
    BEFORE UPDATE ON cfdi_links
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER cfdi_links_set_row_actor
    BEFORE INSERT OR UPDATE ON cfdi_links
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Las ligas que había (una por movimiento) pasan a la tabla nueva
-- ---------------------------------------------------------------------------------------------

-- Una factura ligada: liga manual por su total contra todo el movimiento, como se entendía.
INSERT INTO cfdi_links (
    client_id,
    space_id,
    document_id,
    transaction_id,
    applied_cents,
    transaction_cents,
    equivalence,
    source,
    created_by,
    updated_by,
    created_at,
    updated_at
)
SELECT
    d.client_id,
    d.space_id,
    d.id,
    d.transaction_id,
    d.total_cents,
    t.amount_cents,
    CASE
        WHEN d.total_cents > 0 THEN round(d.total_cents::numeric / t.amount_cents, 10)
        ELSE 1
    END,
    'manual',
    d.updated_by,
    d.updated_by,
    d.updated_at,
    d.updated_at
FROM cfdi_documents d
JOIN transactions t
    ON t.id = d.transaction_id
WHERE d.kind IN ('I', 'E')
  AND d.transaction_id IS NOT NULL;

-- Un complemento de pago ligado: una liga por cada documento relacionado con algo pagado. El
-- movimiento se reparte entre ellos en proporción a lo pagado; los centavos que sobran del
-- redondeo van al último, así que las partes suman el movimiento completo.
WITH lines AS (
    SELECT
        p.id AS line_id,
        p.client_id,
        p.space_id,
        p.related_document_id,
        p.paid_cents,
        d.transaction_id,
        d.updated_by,
        d.updated_at,
        t.amount_cents AS movement_cents,
        sum(p.paid_cents) OVER (PARTITION BY p.payment_document_id ORDER BY p.position) AS running,
        sum(p.paid_cents) OVER (PARTITION BY p.payment_document_id) AS total
    FROM cfdi_payments p
    JOIN cfdi_documents d
        ON d.id = p.payment_document_id
    JOIN transactions t
        ON t.id = d.transaction_id
    WHERE d.kind = 'P'
      AND d.transaction_id IS NOT NULL
      AND p.paid_cents > 0
),
shares AS (
    SELECT
        l.*,
        (floor(l.movement_cents::numeric * l.running / l.total)
            - floor(l.movement_cents::numeric * (l.running - l.paid_cents) / l.total))::bigint AS cents
    FROM lines l
)
INSERT INTO cfdi_links (
    client_id,
    space_id,
    document_id,
    transaction_id,
    applied_cents,
    transaction_cents,
    equivalence,
    source,
    payment_line_id,
    created_by,
    updated_by,
    created_at,
    updated_at
)
SELECT
    s.client_id,
    s.space_id,
    s.related_document_id,
    s.transaction_id,
    s.paid_cents,
    s.cents,
    CASE
        WHEN s.cents > 0 THEN round(s.paid_cents::numeric / s.cents, 10)
        ELSE 1
    END,
    'complement',
    s.line_id,
    s.updated_by,
    s.updated_by,
    s.updated_at,
    s.updated_at
FROM shares s;

-- ---------------------------------------------------------------------------------------------
-- Se retira la liga única de la migración 0011
-- ---------------------------------------------------------------------------------------------

DROP TRIGGER transactions_release_cfdi ON transactions;

DROP FUNCTION konto_release_cfdi_on_delete();

DROP TRIGGER cfdi_documents_check_transaction ON cfdi_documents;

DROP FUNCTION konto_check_cfdi_transaction();

ALTER TABLE cfdi_documents
    DROP CONSTRAINT cfdi_documents_link_consistent,
    DROP CONSTRAINT cfdi_documents_status_valid;

DROP INDEX cfdi_documents_one_per_transaction;

ALTER TABLE cfdi_documents
    DROP COLUMN transaction_id;

DROP FUNCTION konto_cfdi_settled(uuid, bigint);

-- pending: nada aplicado (o, un complemento, algún pago sin movimiento); partial: una factura con
-- algo aplicado y saldo por cubrir; linked: una factura cubierta o un complemento con todos sus
-- pagos ligados; ignored: no cuenta.
ALTER TABLE cfdi_documents
    ADD CONSTRAINT cfdi_documents_status_valid CHECK (
        status IN ('pending', 'partial', 'linked', 'ignored')
        AND (status <> 'partial' OR kind IN ('I', 'E'))
    );

-- ---------------------------------------------------------------------------------------------
-- Saldo y estado de un CFDI
-- ---------------------------------------------------------------------------------------------

-- Lo aplicado a una factura, en su moneda: sus ligas manuales más lo pagado en los complementos
-- del espacio que no están ignorados ni tienen error. Las ligas de complemento no suman aparte:
-- su importe es el de su documento relacionado, que ya cuenta. Corre con los permisos de quien
-- llama.
CREATE FUNCTION konto_cfdi_applied(target uuid) RETURNS bigint
    LANGUAGE sql
    STABLE
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT (
        coalesce((
            SELECT sum(l.applied_cents)
            FROM cfdi_links l
            WHERE l.document_id = target
              AND l.source = 'manual'
        ), 0)
        + coalesce((
            SELECT sum(p.paid_cents)
            FROM cfdi_payments p
            JOIN cfdi_documents payment
                ON payment.id = p.payment_document_id
            WHERE p.related_document_id = target
              AND payment.status <> 'ignored'
              AND payment.payment_error IS NULL
        ), 0)
    )::bigint
$$;

-- Recalcula el estado de unos CFDI (los ignorados no cambian). Una factura está ligada si lo
-- aplicado cubre su total (o, en ceros, si tiene una liga), pagada en parte si tiene algo y
-- pendiente si nada. Un complemento está ligado si cada documento relacionado con algo pagado
-- tiene su movimiento y no tiene error. Corre con los permisos de quien llama: el Titular o el
-- Editor.
CREATE FUNCTION konto_cfdi_refresh(targets uuid[]) RETURNS void
    LANGUAGE sql
    SET search_path = pg_catalog, public, pg_temp
AS $$
    UPDATE cfdi_documents d
    SET status = next.status
    FROM (
        SELECT
            c.id,
            CASE
                WHEN c.kind = 'P' THEN
                    CASE
                        WHEN c.payment_error IS NULL
                            AND EXISTS (
                                SELECT 1
                                FROM cfdi_payments p
                                WHERE p.payment_document_id = c.id
                                  AND p.paid_cents > 0
                            )
                            AND NOT EXISTS (
                                SELECT 1
                                FROM cfdi_payments p
                                WHERE p.payment_document_id = c.id
                                  AND p.paid_cents > 0
                                  AND NOT EXISTS (
                                        SELECT 1
                                        FROM cfdi_links l
                                        WHERE l.payment_line_id = p.id
                                  )
                            )
                        THEN 'linked'
                        ELSE 'pending'
                    END
                WHEN applied.cents >= c.total_cents
                    AND (c.total_cents > 0 OR EXISTS (
                        SELECT 1
                        FROM cfdi_links l
                        WHERE l.document_id = c.id
                    ))
                    THEN 'linked'
                WHEN applied.cents > 0 THEN 'partial'
                ELSE 'pending'
            END AS status
        FROM cfdi_documents c
        CROSS JOIN LATERAL (
            SELECT konto_cfdi_applied(c.id) AS cents
        ) applied
        WHERE c.id = ANY (targets)
          AND c.status <> 'ignored'
    ) next
    WHERE d.id = next.id
      AND d.status <> next.status
$$;

-- Con las ligas ya copiadas, cada CFDI toma el estado de lo aplicado. Una factura PPD que la
-- 0011 daba por saldada porque un complemento dejó el saldo en cero, pero cuyos pagos en Konto
-- no cubren su total, queda pagada en parte: la pantalla avisa que el saldo anterior no cuadra
-- (puede faltar un complemento).
SELECT konto_cfdi_refresh(array_agg(id))
FROM cfdi_documents;

-- Al borrar un movimiento (borrado lógico) se quitan sus ligas, y sus facturas y complementos
-- recalculan su estado. Restaurarlo no las vuelve a crear. Corre con los permisos de quien
-- borra: el Titular o el Editor que capturó el movimiento, que pueden cambiar los CFDI del
-- espacio.
CREATE FUNCTION konto_release_cfdi_links_on_delete() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    touched uuid[];
BEGIN
    WITH removed AS (
        DELETE FROM cfdi_links l
        WHERE l.transaction_id = NEW.id
        RETURNING
            l.document_id,
            l.payment_line_id
    )
    SELECT array_agg(DISTINCT ids.id)
    INTO touched
    FROM (
        SELECT r.document_id AS id
        FROM removed r
        WHERE r.document_id IS NOT NULL
        UNION
        SELECT p.payment_document_id
        FROM removed r
        JOIN cfdi_payments p
            ON p.id = r.payment_line_id
    ) ids;
    IF touched IS NOT NULL THEN
        PERFORM konto_cfdi_refresh(touched);
    END IF;
    RETURN NULL;
END;
$$;

CREATE TRIGGER transactions_release_cfdi_links
    AFTER UPDATE OF deleted_at ON transactions
    FOR EACH ROW
    WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL)
    EXECUTE FUNCTION konto_release_cfdi_links_on_delete();

-- Antes de guardar una liga, revisa que el movimiento esté vivo y sea del mismo espacio, y lo
-- aparta (FOR SHARE) hasta el final de la transacción: un borrado que llega a la vez espera, y su
-- disparador quita la liga ya guardada; si el borrado llegó antes, la liga se rechaza. Es
-- SECURITY DEFINER porque el Editor puede ligar un movimiento que capturó otra persona y la
-- seguridad por fila no le deja apartarlo; no expone nada: solo dice sí o no. El movimiento de
-- una liga no cambia (no hay permiso de UPDATE sobre transaction_id): se quita y se crea otra.
CREATE FUNCTION konto_check_cfdi_link() RETURNS trigger
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    PERFORM 1
    FROM transactions t
    WHERE t.id = NEW.transaction_id
      AND t.space_id = NEW.space_id
      AND t.deleted_at IS NULL
    FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'El movimiento ya no se puede ligar al CFDI: se borró o no es de este espacio.'
            USING ERRCODE = 'KT012';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER cfdi_links_check_transaction
    BEFORE INSERT ON cfdi_links
    FOR EACH ROW
    EXECUTE FUNCTION konto_check_cfdi_link();

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- Ligas: las ve cualquier miembro; las crean, corrigen y quitan el Titular y el Editor (la liga
-- no edita el movimiento, así que el Editor liga movimientos de otros, como en D-077).
ALTER TABLE cfdi_links ENABLE ROW LEVEL SECURITY;

CREATE POLICY cfdi_links_member_read ON cfdi_links
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY cfdi_links_capture_insert ON cfdi_links
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

CREATE POLICY cfdi_links_capture_update ON cfdi_links
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

CREATE POLICY cfdi_links_capture_delete ON cfdi_links
    FOR DELETE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

GRANT SELECT, DELETE ON cfdi_links TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    document_id,
    transaction_id,
    applied_cents,
    transaction_cents,
    equivalence,
    source,
    payment_line_id
) ON cfdi_links TO {{app_role}};

-- Se corrige el importe de una liga manual y se asigna la factura de una liga de complemento
-- cuando llega.
GRANT UPDATE (
    document_id,
    applied_cents,
    transaction_cents,
    equivalence
) ON cfdi_links TO {{app_role}};

-- El motivo del error de un complemento es parte de lo leído del XML.
GRANT INSERT (
    payment_error
) ON cfdi_documents TO {{app_role}};

GRANT INSERT (
    payment_number,
    payment_currency,
    payment_amount_cents,
    payment_exchange_rate,
    equivalence
) ON cfdi_payments TO {{app_role}};

REVOKE EXECUTE ON FUNCTION konto_release_cfdi_links_on_delete() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_check_cfdi_link() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_cfdi_applied(uuid) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_cfdi_refresh(uuid[]) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_cfdi_applied(uuid) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_cfdi_refresh(uuid[]) TO {{app_role}};
