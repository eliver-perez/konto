-- Konto — migración 0011: CFDI (etapa 7, pasos 3 a 9 del prompt; secciones 7.8, 11 y 15.3 de la
-- especificación). El modelo está en D-076.
--
-- Reglas que quedan en la base, además de en la aplicación:
--
--   * los RFC de un espacio los ven sus miembros y los administra su Titular;
--   * un CFDI, su archivo y los pagos de su complemento son de un espacio: los ve cualquier miembro
--     y los capturan el Titular y el Editor;
--   * un folio fiscal (UUID) está una sola vez en un espacio;
--   * un movimiento se liga a lo más con un CFDI, y solo un CFDI con sentido conocido (emitido o
--     recibido) se liga;
--   * los XML de CFDI se conservan siempre: tienen valor fiscal (sección 5.6);
--   * al borrar un movimiento, el CFDI ligado vuelve a quedar pendiente;
--   * un CFDI solo se liga con un movimiento vivo de su propio espacio.
--
-- Código de error propio nuevo (sigue a los de la 0010):
--   KT012  el movimiento no se puede ligar al CFDI: no está en el espacio o está borrado

-- ---------------------------------------------------------------------------------------------
-- Los XML de CFDI no se borran (sección 5.6)
-- ---------------------------------------------------------------------------------------------

ALTER TABLE stored_files
    ADD CONSTRAINT stored_files_cfdi_kept CHECK (
        kind <> 'cfdi_xml' OR (delete_after IS NULL AND deleted_at IS NULL)
    );

-- ---------------------------------------------------------------------------------------------
-- RFC del espacio (secciones 7.8 y 15.3)
-- ---------------------------------------------------------------------------------------------

-- Un RFC del espacio: con ellos se sabe si un CFDI lo emitió el espacio (ingreso) o lo recibió
-- (gasto). name es la razón social o el nombre, opcional, para reconocerlo en la lista.
CREATE TABLE space_tax_ids (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid        NOT NULL,
    space_id    uuid        NOT NULL,
    rfc         text        NOT NULL,
    name        text        NOT NULL DEFAULT '',
    created_by  uuid        REFERENCES users (id),
    updated_by  uuid        REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    -- Persona moral (12) o física (13). Los genéricos del SAT (público en general y extranjero)
    -- no identifican a nadie.
    CONSTRAINT space_tax_ids_rfc_format CHECK (rfc ~ '^[A-ZÑ&]{3,4}[0-9]{6}[A-Z0-9]{3}$'),
    CONSTRAINT space_tax_ids_rfc_not_generic CHECK (rfc NOT IN ('XAXX010101000', 'XEXX010101000')),
    CONSTRAINT space_tax_ids_name_length CHECK (char_length(name) <= 300),
    CONSTRAINT space_tax_ids_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT space_tax_ids_rfc_unique UNIQUE (space_id, rfc)
);

CREATE TRIGGER space_tax_ids_set_updated_at
    BEFORE UPDATE ON space_tax_ids
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER space_tax_ids_set_row_actor
    BEFORE INSERT OR UPDATE ON space_tax_ids
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- CFDI (secciones 7.8 y 11)
-- ---------------------------------------------------------------------------------------------

-- Un CFDI leído de su XML. Los importes van en la moneda del comprobante; exchange_rate es su
-- tipo de cambio a pesos (1 en pesos). En un complemento de pago (kind P) el comprobante va en
-- ceros y lo pagado está en payment_*: la fecha del primer pago, su moneda y la suma de los pagos.
--
-- direction: issued (lo emitió el espacio: ingreso) o received (lo recibió: gasto); nula si
-- ningún RFC del espacio coincide (o coinciden los dos) y hay que preguntar.
--
-- status: pending (falta ligarlo, esperar su complemento o decir su sentido), linked (ligado a un
-- movimiento o, una factura PPD, saldada por sus complementos de pago) o ignored.
CREATE TABLE cfdi_documents (
    id                    uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id             uuid          NOT NULL,
    space_id              uuid          NOT NULL,
    uuid                  text          NOT NULL,
    version               text          NOT NULL,
    kind                  text          NOT NULL,
    series                text          NOT NULL DEFAULT '',
    folio                 text          NOT NULL DEFAULT '',
    issuer_rfc            text          NOT NULL,
    issuer_name           text          NOT NULL DEFAULT '',
    receiver_rfc          text          NOT NULL,
    receiver_name         text          NOT NULL DEFAULT '',
    issue_date            date          NOT NULL,
    currency              text          NOT NULL,
    exchange_rate         numeric(14,6) NOT NULL DEFAULT 1,
    subtotal_cents        bigint        NOT NULL DEFAULT 0,
    discount_cents        bigint        NOT NULL DEFAULT 0,
    -- Impuestos trasladados (IVA, IEPS) y retenidos (ISR, IVA): total = subtotal - descuento +
    -- trasladados - retenidos.
    taxes_cents           bigint        NOT NULL DEFAULT 0,
    withheld_cents        bigint        NOT NULL DEFAULT 0,
    total_cents           bigint        NOT NULL DEFAULT 0,
    payment_method        text,
    payment_form          text          NOT NULL DEFAULT '',
    payment_date          date,
    payment_currency      text,
    payment_amount_cents  bigint,
    file_id               uuid          NOT NULL,
    file_name             text          NOT NULL DEFAULT '',
    direction             text,
    transaction_id        uuid,
    status                text          NOT NULL DEFAULT 'pending',
    created_by            uuid          REFERENCES users (id),
    updated_by            uuid          REFERENCES users (id),
    created_at            timestamptz   NOT NULL DEFAULT now(),
    updated_at            timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT cfdi_documents_uuid_format CHECK (
        uuid ~ '^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$'
    ),
    CONSTRAINT cfdi_documents_version_valid CHECK (version IN ('3.3', '4.0')),
    CONSTRAINT cfdi_documents_kind_valid CHECK (kind IN ('I', 'E', 'P')),
    CONSTRAINT cfdi_documents_series_length CHECK (char_length(series) <= 25),
    CONSTRAINT cfdi_documents_folio_length CHECK (char_length(folio) <= 40),
    CONSTRAINT cfdi_documents_issuer_rfc_format CHECK (issuer_rfc ~ '^[A-ZÑ&]{3,4}[0-9]{6}[A-Z0-9]{3}$'),
    CONSTRAINT cfdi_documents_receiver_rfc_format CHECK (receiver_rfc ~ '^[A-ZÑ&]{3,4}[0-9]{6}[A-Z0-9]{3}$'),
    CONSTRAINT cfdi_documents_names_length CHECK (char_length(issuer_name) <= 300 AND char_length(receiver_name) <= 300),
    -- XXX es la «moneda» de un complemento de pago.
    CONSTRAINT cfdi_documents_currency_format CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT cfdi_documents_exchange_rate_positive CHECK (exchange_rate > 0),
    CONSTRAINT cfdi_documents_amounts_not_negative CHECK (
        subtotal_cents >= 0 AND discount_cents >= 0 AND taxes_cents >= 0 AND withheld_cents >= 0 AND total_cents >= 0
    ),
    CONSTRAINT cfdi_documents_payment_method_valid CHECK (payment_method IS NULL OR payment_method IN ('PUE', 'PPD')),
    CONSTRAINT cfdi_documents_payment_form_length CHECK (char_length(payment_form) <= 2),
    -- Solo un complemento de pago lleva datos del pago, y siempre los lleva; no tiene método de pago.
    CONSTRAINT cfdi_documents_payment_shape CHECK (
        CASE
            WHEN kind = 'P' THEN payment_date IS NOT NULL
                AND payment_currency ~ '^[A-Z]{3}$'
                AND payment_amount_cents >= 0
                AND payment_method IS NULL
            ELSE payment_date IS NULL AND payment_currency IS NULL AND payment_amount_cents IS NULL
        END
    ),
    CONSTRAINT cfdi_documents_file_name_length CHECK (char_length(file_name) <= 200),
    CONSTRAINT cfdi_documents_direction_valid CHECK (direction IS NULL OR direction IN ('issued', 'received')),
    CONSTRAINT cfdi_documents_status_valid CHECK (status IN ('pending', 'linked', 'ignored')),
    -- Ligado a un movimiento es «ligado»; sin movimiento, solo una factura PPD saldada por sus
    -- complementos de pago está ligada. Sin sentido conocido no se liga.
    CONSTRAINT cfdi_documents_link_consistent CHECK (
        (transaction_id IS NULL OR status = 'linked')
        AND (status <> 'linked' OR transaction_id IS NOT NULL OR (kind IN ('I', 'E') AND payment_method = 'PPD'))
        AND (transaction_id IS NULL OR direction IS NOT NULL)
    ),
    CONSTRAINT cfdi_documents_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT cfdi_documents_file_fk FOREIGN KEY (file_id, space_id) REFERENCES stored_files (id, space_id),
    CONSTRAINT cfdi_documents_transaction_fk FOREIGN KEY (transaction_id, space_id)
        REFERENCES transactions (id, space_id),
    CONSTRAINT cfdi_documents_uuid_unique UNIQUE (space_id, uuid),
    CONSTRAINT cfdi_documents_id_space_unique UNIQUE (id, space_id)
);

-- Un movimiento se liga a lo más con un CFDI.
CREATE UNIQUE INDEX cfdi_documents_one_per_transaction ON cfdi_documents (transaction_id)
    WHERE transaction_id IS NOT NULL;

-- La vista de CFDI: por mes, de lo más reciente a lo más antiguo.
CREATE INDEX cfdi_documents_space_date_idx ON cfdi_documents (space_id, issue_date DESC, id DESC);

CREATE TRIGGER cfdi_documents_set_updated_at
    BEFORE UPDATE ON cfdi_documents
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER cfdi_documents_set_row_actor
    BEFORE INSERT OR UPDATE ON cfdi_documents
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Un documento relacionado de un complemento de pago: qué factura (por su UUID) se pagó, cuánto,
-- en qué parcialidad y cuánto quedó a deber (ImpSaldoInsoluto). related_document_id es la factura
-- cuando está en el espacio; el complemento puede llegar antes que ella. Los importes van en la
-- moneda de la factura.
CREATE TABLE cfdi_payments (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id               uuid        NOT NULL,
    space_id                uuid        NOT NULL,
    payment_document_id     uuid        NOT NULL,
    position                integer     NOT NULL,
    related_uuid            text        NOT NULL,
    related_document_id     uuid,
    payment_date            date        NOT NULL,
    currency                text        NOT NULL,
    installment             integer,
    previous_balance_cents  bigint,
    paid_cents              bigint      NOT NULL,
    balance_cents           bigint,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT cfdi_payments_position_valid CHECK (position > 0),
    CONSTRAINT cfdi_payments_uuid_format CHECK (
        related_uuid ~ '^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$'
    ),
    CONSTRAINT cfdi_payments_currency_format CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT cfdi_payments_installment_valid CHECK (installment IS NULL OR installment > 0),
    CONSTRAINT cfdi_payments_amounts_valid CHECK (
        paid_cents >= 0
        AND (previous_balance_cents IS NULL OR previous_balance_cents >= 0)
        AND (balance_cents IS NULL OR balance_cents >= 0)
    ),
    CONSTRAINT cfdi_payments_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT cfdi_payments_document_fk FOREIGN KEY (payment_document_id, space_id)
        REFERENCES cfdi_documents (id, space_id),
    CONSTRAINT cfdi_payments_related_fk FOREIGN KEY (related_document_id, space_id)
        REFERENCES cfdi_documents (id, space_id),
    CONSTRAINT cfdi_payments_position_unique UNIQUE (payment_document_id, position)
);

CREATE INDEX cfdi_payments_related_uuid_idx ON cfdi_payments (space_id, related_uuid);

CREATE INDEX cfdi_payments_related_document_idx ON cfdi_payments (related_document_id)
    WHERE related_document_id IS NOT NULL;

-- Dice si una factura PPD ya está saldada por los complementos de pago del espacio: algún pago
-- dejó el saldo en cero o lo pagado cubre el total. Un complemento ignorado (cancelado o ajeno)
-- no cuenta. Corre con los permisos de quien llama.
CREATE FUNCTION konto_cfdi_settled(document_id uuid, total bigint) RETURNS boolean
    LANGUAGE sql
    STABLE
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT count(*) > 0
        AND (coalesce(bool_or(p.balance_cents = 0), false) OR coalesce(sum(p.paid_cents), 0) >= total)
    FROM cfdi_payments p
    JOIN cfdi_documents payment
        ON payment.id = p.payment_document_id
    WHERE p.related_document_id = document_id
      AND payment.status <> 'ignored'
$$;

-- Al borrar un movimiento (borrado lógico), el CFDI ligado se suelta: vuelve a pendiente, salvo
-- una factura PPD que sus complementos ya saldaron. Corre con los permisos de quien borra: el
-- Titular o el Editor que capturó el movimiento, que pueden cambiar los CFDI del espacio.
CREATE FUNCTION konto_release_cfdi_on_delete() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    UPDATE cfdi_documents d
    SET
        transaction_id = NULL,
        status = CASE
            WHEN d.kind IN ('I', 'E') AND d.payment_method = 'PPD'
                AND konto_cfdi_settled(d.id, d.total_cents) THEN 'linked'
            ELSE 'pending'
        END
    WHERE d.transaction_id = NEW.id;
    RETURN NULL;
END;
$$;

CREATE TRIGGER transactions_release_cfdi
    AFTER UPDATE OF deleted_at ON transactions
    FOR EACH ROW
    WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL)
    EXECUTE FUNCTION konto_release_cfdi_on_delete();

-- Antes de guardar la liga de un CFDI con un movimiento, revisa que el movimiento esté vivo y sea
-- del mismo espacio, y lo aparta (FOR SHARE) hasta el final de la transacción: un borrado que
-- llega a la vez espera, y su disparador suelta el CFDI ya ligado; si el borrado llegó antes, la
-- liga se rechaza. Es SECURITY DEFINER porque el Editor puede ligar un movimiento que capturó otra
-- persona y la seguridad por fila no le deja apartarlo; no expone nada: solo dice sí o no.
CREATE FUNCTION konto_check_cfdi_transaction() RETURNS trigger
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

CREATE TRIGGER cfdi_documents_check_transaction
    BEFORE INSERT OR UPDATE OF transaction_id ON cfdi_documents
    FOR EACH ROW
    WHEN (NEW.transaction_id IS NOT NULL)
    EXECUTE FUNCTION konto_check_cfdi_transaction();

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- RFC: los ve cualquier miembro (para saber el sentido de un CFDI); los agrega y los quita el
-- Titular. No se editan: un RFC mal escrito se quita y se vuelve a agregar.
ALTER TABLE space_tax_ids ENABLE ROW LEVEL SECURITY;

CREATE POLICY space_tax_ids_member_read ON space_tax_ids
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY space_tax_ids_owner_insert ON space_tax_ids
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
    );

CREATE POLICY space_tax_ids_owner_delete ON space_tax_ids
    FOR DELETE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

-- CFDI y pagos de sus complementos: los ve cualquier miembro; los capturan el Titular y el
-- Editor. No se borran.
ALTER TABLE cfdi_documents ENABLE ROW LEVEL SECURITY;

CREATE POLICY cfdi_documents_member_read ON cfdi_documents
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY cfdi_documents_capture_insert ON cfdi_documents
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

CREATE POLICY cfdi_documents_capture_update ON cfdi_documents
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

ALTER TABLE cfdi_payments ENABLE ROW LEVEL SECURITY;

CREATE POLICY cfdi_payments_member_read ON cfdi_payments
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY cfdi_payments_capture_insert ON cfdi_payments
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

CREATE POLICY cfdi_payments_capture_update ON cfdi_payments
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

GRANT SELECT, DELETE ON space_tax_ids TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    rfc,
    name
) ON space_tax_ids TO {{app_role}};

GRANT SELECT ON cfdi_documents TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    uuid,
    version,
    kind,
    series,
    folio,
    issuer_rfc,
    issuer_name,
    receiver_rfc,
    receiver_name,
    issue_date,
    currency,
    exchange_rate,
    subtotal_cents,
    discount_cents,
    taxes_cents,
    withheld_cents,
    total_cents,
    payment_method,
    payment_form,
    payment_date,
    payment_currency,
    payment_amount_cents,
    file_id,
    file_name,
    direction,
    status
) ON cfdi_documents TO {{app_role}};

-- Lo leído del XML no cambia: solo el sentido (la respuesta a la pregunta), la liga y el estado.
GRANT UPDATE (
    direction,
    transaction_id,
    status
) ON cfdi_documents TO {{app_role}};

GRANT SELECT ON cfdi_payments TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    payment_document_id,
    position,
    related_uuid,
    related_document_id,
    payment_date,
    currency,
    installment,
    previous_balance_cents,
    paid_cents,
    balance_cents
) ON cfdi_payments TO {{app_role}};

-- La factura de un pago se resuelve cuando llega (si el complemento llegó antes).
GRANT UPDATE (
    related_document_id
) ON cfdi_payments TO {{app_role}};

REVOKE EXECUTE ON FUNCTION konto_release_cfdi_on_delete() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_check_cfdi_transaction() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_cfdi_settled(uuid, bigint) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_cfdi_settled(uuid, bigint) TO {{app_role}};
