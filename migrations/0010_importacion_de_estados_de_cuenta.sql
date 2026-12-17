-- Konto — migración 0010: importación de estados de cuenta en PDF (etapa 6, pasos 4 a 14 del
-- prompt; secciones 7.7 y 10 de la especificación). El modelo está en D-066.
--
-- Reglas que quedan en la base, además de en la aplicación:
--
--   * los perfiles de lectura son globales: los ve cualquier usuario con cliente y solo los cambia
--     el superadministrador (alcance de plataforma); una versión publicada no se cambia nunca;
--   * un archivo, una importación y sus líneas son de un espacio: los ve cualquier miembro y los
--     capturan el Titular y el Editor;
--   * un mismo PDF (mismo SHA-256) no puede estar dos veces vivo en un espacio (en cola, en
--     proceso, en revisión o confirmado);
--   * una línea de estado de cuenta se liga a lo más a un movimiento vivo de su cuenta;
--   * la cola de importaciones la atiende el worker con alcance de plataforma, que solo ve
--     identificadores; procesa cada importación con el alcance de quien la subió.
--
-- Código de error propio nuevo (sigue a los de la 0009):
--   KT011  el movimiento no se puede ligar a la línea del estado de cuenta

-- ---------------------------------------------------------------------------------------------
-- Archivos subidos, cifrados (sección 5.6)
-- ---------------------------------------------------------------------------------------------

-- El archivo cifrado vive en KONTO_DATA_DIR/uploads/<path>; aquí van sus datos. Se borra del disco
-- cuando pasa delete_after (konto maintenance) y entonces se anota deleted_at.
CREATE TABLE stored_files (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id     uuid        NOT NULL,
    space_id      uuid        NOT NULL,
    kind          text        NOT NULL,
    path          text        NOT NULL,
    sha256        text        NOT NULL,
    size          bigint      NOT NULL,
    mime          text        NOT NULL,
    delete_after  timestamptz,
    deleted_at    timestamptz,
    created_by    uuid        REFERENCES users (id),
    updated_by    uuid        REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stored_files_kind_valid CHECK (kind IN ('statement_pdf', 'cfdi_xml')),
    -- Nombre al azar, sin carpetas: nada del usuario llega a la ruta.
    CONSTRAINT stored_files_path_valid CHECK (path ~ '^[0-9a-f]{32}\.bin$'),
    CONSTRAINT stored_files_sha256_valid CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    CONSTRAINT stored_files_size_valid CHECK (size > 0),
    CONSTRAINT stored_files_mime_valid CHECK (mime IN ('application/pdf', 'application/xml', 'text/xml')),
    CONSTRAINT stored_files_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT stored_files_id_space_unique UNIQUE (id, space_id)
);

CREATE UNIQUE INDEX stored_files_path_unique ON stored_files (path);

CREATE INDEX stored_files_delete_after_idx ON stored_files (delete_after)
    WHERE deleted_at IS NULL AND delete_after IS NOT NULL;

CREATE TRIGGER stored_files_set_updated_at
    BEFORE UPDATE ON stored_files
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER stored_files_set_row_actor
    BEFORE INSERT OR UPDATE ON stored_files
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Perfiles de lectura (secciones 10.3 y 10.4)
-- ---------------------------------------------------------------------------------------------

-- Un perfil: su banco, su tipo de cuenta, su borrador y cuál es su versión publicada vigente
-- (0 si nunca se ha publicado). El genérico no tiene banco ni tipo: intenta leer cualquiera.
CREATE TABLE statement_profiles (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    bank_id            uuid        REFERENCES banks (id),
    name               text        NOT NULL,
    kind               text,
    is_generic         boolean     NOT NULL DEFAULT false,
    active             boolean     NOT NULL DEFAULT true,
    notes              text        NOT NULL DEFAULT '',
    draft_rules        jsonb,
    published_version  integer     NOT NULL DEFAULT 0,
    created_by         uuid        REFERENCES users (id),
    updated_by         uuid        REFERENCES users (id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT statement_profiles_name_valid CHECK (btrim(name) <> '' AND char_length(name) <= 120),
    CONSTRAINT statement_profiles_kind_valid CHECK (kind IS NULL OR kind IN ('credit_card', 'debit')),
    CONSTRAINT statement_profiles_generic_shape CHECK (
        CASE
            WHEN is_generic THEN bank_id IS NULL AND kind IS NULL
            ELSE bank_id IS NOT NULL AND kind IS NOT NULL
        END
    ),
    CONSTRAINT statement_profiles_notes_length CHECK (char_length(notes) <= 2000),
    CONSTRAINT statement_profiles_draft_object CHECK (draft_rules IS NULL OR jsonb_typeof(draft_rules) = 'object'),
    CONSTRAINT statement_profiles_version_valid CHECK (published_version >= 0)
);

CREATE UNIQUE INDEX statement_profiles_one_generic ON statement_profiles (is_generic) WHERE is_generic;

CREATE UNIQUE INDEX statement_profiles_name_unique ON statement_profiles (bank_id, lower(name));

CREATE TRIGGER statement_profiles_set_updated_at
    BEFORE UPDATE ON statement_profiles
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER statement_profiles_set_row_actor
    BEFORE INSERT OR UPDATE ON statement_profiles
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Una versión publicada de un perfil. No se cambia ni se borra: las importaciones guardan con qué
-- versión se leyeron.
CREATE TABLE statement_profile_versions (
    profile_id    uuid        NOT NULL REFERENCES statement_profiles (id),
    version       integer     NOT NULL,
    rules         jsonb       NOT NULL,
    notes         text        NOT NULL DEFAULT '',
    published_by  uuid        REFERENCES users (id),
    published_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (profile_id, version),
    CONSTRAINT statement_profile_versions_version_valid CHECK (version > 0),
    CONSTRAINT statement_profile_versions_rules_object CHECK (jsonb_typeof(rules) = 'object'),
    CONSTRAINT statement_profile_versions_notes_length CHECK (char_length(notes) <= 2000)
);

-- La versión vigente de un perfil debe existir.
CREATE FUNCTION konto_check_profile_version() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NEW.published_version > 0 AND NOT EXISTS (
        SELECT 1
        FROM statement_profile_versions v
        WHERE v.profile_id = NEW.id
          AND v.version = NEW.published_version
    ) THEN
        RAISE EXCEPTION 'la versión % del perfil no existe', NEW.published_version
            USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END;
$$;

CREATE CONSTRAINT TRIGGER statement_profiles_version_exists
    AFTER INSERT OR UPDATE OF published_version ON statement_profiles
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION konto_check_profile_version();

-- ---------------------------------------------------------------------------------------------
-- Importaciones (secciones 7.7 y 10.1)
-- ---------------------------------------------------------------------------------------------

CREATE TABLE statement_imports (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id          uuid        NOT NULL,
    space_id           uuid        NOT NULL,
    account_id         uuid        NOT NULL,
    -- Perfil que eligió el usuario; nulo: Konto lo elige al leer (el del banco de la cuenta que se
    -- reconozca en el texto o, si ninguno, el genérico). profile_version es la que se usó.
    profile_id         uuid        REFERENCES statement_profiles (id),
    profile_version    integer,
    file_id            uuid        NOT NULL,
    file_sha256        text        NOT NULL,
    file_name          text        NOT NULL DEFAULT '',
    status             text        NOT NULL DEFAULT 'queued',
    extraction_method  text,
    page_count         integer,
    -- Texto extraído (páginas y renglones, con la confianza del OCR), cifrado con la llave maestra.
    text_enc           bytea,
    summary            jsonb       NOT NULL DEFAULT '{}',
    warnings           jsonb       NOT NULL DEFAULT '[]',
    error              text        NOT NULL DEFAULT '',
    attempts           smallint    NOT NULL DEFAULT 0,
    queued_at          timestamptz NOT NULL DEFAULT now(),
    started_at         timestamptz,
    finished_at        timestamptz,
    -- Periodo de la tarjeta que tomó los datos del resumen al confirmar.
    card_period_id     uuid,
    created_by         uuid        REFERENCES users (id),
    updated_by         uuid        REFERENCES users (id),
    confirmed_by       uuid        REFERENCES users (id),
    confirmed_at       timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT statement_imports_status_valid CHECK (
        status IN ('queued', 'processing', 'review', 'confirmed', 'failed', 'discarded')
    ),
    CONSTRAINT statement_imports_method_valid CHECK (extraction_method IS NULL OR extraction_method IN ('text', 'ocr')),
    CONSTRAINT statement_imports_sha256_valid CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    CONSTRAINT statement_imports_file_name_length CHECK (char_length(file_name) <= 200),
    CONSTRAINT statement_imports_error_length CHECK (char_length(error) <= 500),
    CONSTRAINT statement_imports_summary_object CHECK (jsonb_typeof(summary) = 'object'),
    CONSTRAINT statement_imports_warnings_array CHECK (jsonb_typeof(warnings) = 'array'),
    CONSTRAINT statement_imports_confirmed_complete CHECK ((status = 'confirmed') = (confirmed_at IS NOT NULL)),
    CONSTRAINT statement_imports_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT statement_imports_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT statement_imports_file_fk FOREIGN KEY (file_id, space_id) REFERENCES stored_files (id, space_id),
    CONSTRAINT statement_imports_version_fk FOREIGN KEY (profile_id, profile_version)
        REFERENCES statement_profile_versions (profile_id, version),
    CONSTRAINT statement_imports_card_period_fk FOREIGN KEY (card_period_id, account_id)
        REFERENCES card_periods (id, account_id),
    CONSTRAINT statement_imports_id_space_unique UNIQUE (id, space_id),
    CONSTRAINT statement_imports_id_account_unique UNIQUE (id, account_id)
);

-- Un mismo archivo no se importa dos veces en un espacio (sección 10.1, paso 2). Después de
-- descartarlo o si falló, se puede volver a subir.
CREATE UNIQUE INDEX statement_imports_one_live_file ON statement_imports (space_id, file_sha256)
    WHERE status IN ('queued', 'processing', 'review', 'confirmed');

CREATE INDEX statement_imports_queue_idx ON statement_imports (queued_at, id) WHERE status = 'queued';

CREATE INDEX statement_imports_space_idx ON statement_imports (space_id, created_at DESC);

CREATE TRIGGER statement_imports_set_updated_at
    BEFORE UPDATE ON statement_imports
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER statement_imports_set_row_actor
    BEFORE INSERT OR UPDATE ON statement_imports
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Una línea leída del estado de cuenta, con la propuesta de Konto y la decisión del usuario.
CREATE TABLE statement_import_lines (
    id                     uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id              uuid        NOT NULL,
    space_id               uuid        NOT NULL,
    import_id              uuid        NOT NULL,
    line_no                integer     NOT NULL,
    -- Dónde está en el texto extraído: página y renglón (desde 1).
    page                   integer     NOT NULL DEFAULT 1,
    text_line              integer     NOT NULL DEFAULT 0,
    date                   date        NOT NULL,
    description            text        NOT NULL,
    amount_cents           bigint      NOT NULL,
    direction              text        NOT NULL,
    -- movement: cargo o abono común; payment: pago a la tarjeta; installment: mensualidad de MSI.
    kind                   text        NOT NULL DEFAULT 'movement',
    original_currency      text        REFERENCES currencies (code),
    original_amount_cents  bigint,
    plastic_last4          text,
    installment_number     smallint,
    installment_months     smallint,
    confidence             real        NOT NULL DEFAULT 1,
    proposed_category_id   uuid,
    proposed_person_id     uuid,
    -- Movimiento que ya existe y que esta línea podría ser (un duplicado, una captura a mano o la
    -- mensualidad de un plan); match_reason dice por qué.
    match_transaction_id   uuid,
    match_reason           text,
    decision               text        NOT NULL DEFAULT 'import',
    line_hash              text        NOT NULL,
    -- Movimiento que creó o al que se unió al confirmar.
    transaction_id         uuid,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT statement_import_lines_line_no_valid CHECK (line_no > 0),
    CONSTRAINT statement_import_lines_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT statement_import_lines_amount_positive CHECK (amount_cents > 0),
    CONSTRAINT statement_import_lines_direction_valid CHECK (direction IN ('out', 'in')),
    CONSTRAINT statement_import_lines_kind_valid CHECK (kind IN ('movement', 'payment', 'installment')),
    CONSTRAINT statement_import_lines_original_complete CHECK (
        (original_currency IS NULL) = (original_amount_cents IS NULL)
        AND (original_amount_cents IS NULL OR original_amount_cents > 0)
    ),
    CONSTRAINT statement_import_lines_last4_format CHECK (plastic_last4 IS NULL OR plastic_last4 ~ '^[0-9]{4}$'),
    CONSTRAINT statement_import_lines_installment_valid CHECK (
        (installment_number IS NULL) = (installment_months IS NULL)
        AND (installment_number IS NULL OR (installment_number BETWEEN 1 AND 60 AND installment_months BETWEEN 1 AND 60
            AND installment_number <= installment_months))
    ),
    CONSTRAINT statement_import_lines_confidence_valid CHECK (confidence >= 0 AND confidence <= 1),
    CONSTRAINT statement_import_lines_match_reason_valid CHECK (
        (match_transaction_id IS NULL) = (match_reason IS NULL)
        AND (match_reason IS NULL OR match_reason IN ('duplicate', 'captured', 'payment', 'installment'))
    ),
    CONSTRAINT statement_import_lines_decision_valid CHECK (decision IN ('import', 'skip', 'merge')),
    CONSTRAINT statement_import_lines_merge_has_match CHECK (decision <> 'merge' OR match_transaction_id IS NOT NULL),
    CONSTRAINT statement_import_lines_hash_valid CHECK (line_hash ~ '^[0-9a-f]{64}$'),
    CONSTRAINT statement_import_lines_import_fk FOREIGN KEY (import_id, space_id)
        REFERENCES statement_imports (id, space_id),
    CONSTRAINT statement_import_lines_category_fk FOREIGN KEY (proposed_category_id, space_id)
        REFERENCES categories (id, space_id),
    CONSTRAINT statement_import_lines_person_fk FOREIGN KEY (proposed_person_id, space_id)
        REFERENCES people (id, space_id),
    CONSTRAINT statement_import_lines_match_fk FOREIGN KEY (match_transaction_id, space_id)
        REFERENCES transactions (id, space_id),
    CONSTRAINT statement_import_lines_transaction_fk FOREIGN KEY (transaction_id, space_id)
        REFERENCES transactions (id, space_id),
    CONSTRAINT statement_import_lines_number_unique UNIQUE (import_id, line_no)
);

CREATE TRIGGER statement_import_lines_set_updated_at
    BEFORE UPDATE ON statement_import_lines
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Un movimiento importado (o unido a una línea) recuerda de qué importación y de qué línea viene:
-- así una importación con periodos encimados reconoce lo que ya entró (sección 10.6).
ALTER TABLE transactions
    ADD COLUMN statement_import_id uuid,
    ADD COLUMN statement_line_hash text,
    ADD CONSTRAINT transactions_statement_import_fk FOREIGN KEY (statement_import_id, account_id)
        REFERENCES statement_imports (id, account_id),
    ADD CONSTRAINT transactions_statement_line_complete CHECK (
        (statement_import_id IS NULL) = (statement_line_hash IS NULL)
        AND (statement_line_hash IS NULL OR statement_line_hash ~ '^[0-9a-f]{64}$')
    );

CREATE UNIQUE INDEX transactions_statement_line_unique ON transactions (account_id, statement_line_hash)
    WHERE statement_line_hash IS NOT NULL AND deleted_at IS NULL;

-- El periodo recuerda de qué importación tomó sus datos (sección 7.6).
ALTER TABLE card_periods
    ADD COLUMN statement_import_id uuid,
    ADD CONSTRAINT card_periods_statement_import_fk FOREIGN KEY (statement_import_id, account_id)
        REFERENCES statement_imports (id, account_id);

-- Liga una línea de estado de cuenta a un movimiento que ya existía (decisión «unir»): solo anota
-- de qué importación y línea viene; su categoría, persona y demás datos no cambian. Corre como el
-- dueño porque el Editor solo puede cambiar los movimientos que él capturó (D-034) y aquí se
-- trata de reconocer que un movimiento ya estaba, no de editarlo. Revisa que quien llama sea
-- Titular o Editor del espacio y que el movimiento esté vivo, sea de la cuenta de la importación
-- y no esté ligado ya a otra línea.
CREATE FUNCTION konto_link_statement_line(target_transaction uuid, target_import uuid, hash text) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    linked integer;
BEGIN
    UPDATE transactions t
    SET
        statement_import_id = i.id,
        statement_line_hash = hash
    FROM statement_imports i
    WHERE t.id = target_transaction
      AND i.id = target_import
      AND t.account_id = i.account_id
      AND t.space_id = i.space_id
      AND t.deleted_at IS NULL
      AND t.statement_import_id IS NULL
      AND i.status = 'review'
      AND i.space_id = ANY (konto_spaces_with_role('owner', 'editor'));
    GET DIAGNOSTICS linked = ROW_COUNT;
    IF linked <> 1 THEN
        RAISE EXCEPTION 'El movimiento ya no se puede unir a esta línea: se borró, cambió de cuenta o ya está unido a otra.'
            USING ERRCODE = 'KT011';
    END IF;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Cola de importaciones (sección 10.1, pasos 3 y 4)
-- ---------------------------------------------------------------------------------------------

-- Aparta la siguiente importación en cola para el worker: la marca en proceso y devuelve solo
-- identificadores, con quién la subió para que el worker la procese con su alcance. Dos workers
-- (o dos lectores del mismo worker) nunca apartan la misma (SKIP LOCKED). Solo con alcance de
-- plataforma.
CREATE FUNCTION konto_claim_statement_import() RETURNS TABLE (import_id uuid, client_id uuid, space_id uuid, user_id uuid)
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NOT konto_is_superadmin() THEN
        RAISE EXCEPTION 'solo el sistema aparta importaciones' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY
    UPDATE statement_imports i
    SET
        status = 'processing',
        started_at = now(),
        finished_at = NULL,
        attempts = i.attempts + 1
    WHERE i.id = (
        SELECT q.id
        FROM statement_imports q
        WHERE q.status = 'queued'
        ORDER BY q.queued_at, q.id
        LIMIT 1
        FOR UPDATE SKIP LOCKED
    )
    RETURNING i.id, i.client_id, i.space_id, i.created_by;
END;
$$;

-- Termina una importación con error (sección 10.1). message es un texto fijo de la aplicación,
-- sin datos del estado de cuenta: es lo único que ve el superadministrador en el panel. Solo con
-- alcance de plataforma, porque quien la subió pudo perder su rol mientras se procesaba.
CREATE FUNCTION konto_fail_statement_import(target uuid, message text) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NOT konto_is_superadmin() THEN
        RAISE EXCEPTION 'solo el sistema termina importaciones con error' USING ERRCODE = '42501';
    END IF;
    UPDATE statement_imports
    SET
        status = 'failed',
        error = left(message, 500),
        finished_at = now()
    WHERE id = target
      AND status IN ('queued', 'processing');
    -- Si ya no estaba en cola ni en proceso (otro lector la terminó), no se toca su archivo.
    IF NOT FOUND THEN
        RETURN;
    END IF;
    -- El PDF de una importación fallida se borra en 30 días, como el de una confirmada.
    UPDATE stored_files f
    SET delete_after = coalesce(f.delete_after, now() + interval '30 days')
    FROM statement_imports i
    WHERE i.id = target
      AND f.id = i.file_id;
END;
$$;

-- Devuelve a la cola las importaciones que se quedaron en proceso más de stale_after (el worker
-- se detuvo a la mitad). Las que ya llevan max_attempts intentos quedan fallidas. Devuelve
-- cuántas regresaron a la cola. Solo con alcance de plataforma.
CREATE FUNCTION konto_requeue_stale_statement_imports(stale_after interval, max_attempts integer) RETURNS integer
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    requeued integer;
    stale record;
BEGIN
    IF NOT konto_is_superadmin() THEN
        RAISE EXCEPTION 'solo el sistema revisa la cola de importaciones' USING ERRCODE = '42501';
    END IF;
    FOR stale IN
        SELECT i.id
        FROM statement_imports i
        WHERE i.status = 'processing'
          AND i.started_at < now() - stale_after
          AND i.attempts >= max_attempts
        FOR UPDATE SKIP LOCKED
    LOOP
        PERFORM konto_fail_statement_import(stale.id, 'El proceso se interrumpió varias veces. Vuelve a subir el archivo.');
    END LOOP;
    UPDATE statement_imports i
    SET
        status = 'queued',
        queued_at = now()
    WHERE i.status = 'processing'
      AND i.started_at < now() - stale_after
      AND i.attempts < max_attempts;
    GET DIAGNOSTICS requeued = ROW_COUNT;
    RETURN requeued;
END;
$$;

-- La cola para el panel del superadministrador (sección 16): las importaciones en cola, en proceso
-- y las fallidas de los últimos 30 días, con el nombre del cliente y el error. Sin archivo, sin
-- espacio, sin cuenta y sin nada del estado de cuenta. Solo con alcance de plataforma.
CREATE FUNCTION konto_statement_import_queue() RETURNS TABLE (
    id uuid,
    client_name text,
    status text,
    attempts smallint,
    queued_at timestamptz,
    started_at timestamptz,
    finished_at timestamptz,
    error text
)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT
        i.id,
        c.name,
        i.status,
        i.attempts,
        i.queued_at,
        i.started_at,
        i.finished_at,
        i.error
    FROM statement_imports i
    JOIN clients c
        ON c.id = i.client_id
    WHERE konto_is_superadmin()
      AND (
          i.status IN ('queued', 'processing')
          OR (i.status = 'failed' AND i.finished_at > now() - interval '30 days')
      )
    ORDER BY
        CASE i.status WHEN 'processing' THEN 0 WHEN 'queued' THEN 1 ELSE 2 END,
        coalesce(i.finished_at, i.queued_at) DESC
    LIMIT 200;
$$;

-- Cuenta la cola para el estado del sistema: en cola, en proceso y fallidas en las últimas 24 horas.
CREATE FUNCTION konto_statement_import_counts() RETURNS TABLE (queued bigint, processing bigint, failed_recently bigint)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT
        count(*) FILTER (WHERE i.status = 'queued'),
        count(*) FILTER (WHERE i.status = 'processing'),
        count(*) FILTER (WHERE i.status = 'failed' AND i.finished_at > now() - interval '24 hours')
    FROM statement_imports i
    WHERE konto_is_superadmin();
$$;

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- Archivos, importaciones y líneas: los ve cualquier miembro del espacio y los capturan el
-- Titular y el Editor, como los movimientos.
ALTER TABLE stored_files ENABLE ROW LEVEL SECURITY;

CREATE POLICY stored_files_member_read ON stored_files
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY stored_files_capture_insert ON stored_files
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

CREATE POLICY stored_files_capture_update ON stored_files
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

ALTER TABLE statement_imports ENABLE ROW LEVEL SECURITY;

CREATE POLICY statement_imports_member_read ON statement_imports
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY statement_imports_capture_insert ON statement_imports
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

CREATE POLICY statement_imports_capture_update ON statement_imports
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

ALTER TABLE statement_import_lines ENABLE ROW LEVEL SECURITY;

CREATE POLICY statement_import_lines_member_read ON statement_import_lines
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY statement_import_lines_capture_insert ON statement_import_lines
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

CREATE POLICY statement_import_lines_capture_update ON statement_import_lines
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- Al volver a leer una importación en revisión (con otro perfil) se borran sus líneas.
CREATE POLICY statement_import_lines_capture_delete ON statement_import_lines
    FOR DELETE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- Perfiles: catálogo global, como los bancos. Los lee cualquier usuario con cliente (para elegir
-- uno al importar) y el panel; solo el panel los cambia.
ALTER TABLE statement_profiles ENABLE ROW LEVEL SECURITY;

CREATE POLICY statement_profiles_read ON statement_profiles
    FOR SELECT
    USING (konto_client_id() IS NOT NULL OR konto_is_superadmin());

CREATE POLICY statement_profiles_platform_insert ON statement_profiles
    FOR INSERT
    WITH CHECK (konto_is_superadmin());

CREATE POLICY statement_profiles_platform_update ON statement_profiles
    FOR UPDATE
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

ALTER TABLE statement_profile_versions ENABLE ROW LEVEL SECURITY;

CREATE POLICY statement_profile_versions_read ON statement_profile_versions
    FOR SELECT
    USING (konto_client_id() IS NOT NULL OR konto_is_superadmin());

CREATE POLICY statement_profile_versions_platform_insert ON statement_profile_versions
    FOR INSERT
    WITH CHECK (konto_is_superadmin());

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

GRANT SELECT ON stored_files TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    kind,
    path,
    sha256,
    size,
    mime,
    delete_after
) ON stored_files TO {{app_role}};

GRANT UPDATE (
    delete_after
) ON stored_files TO {{app_role}};

GRANT SELECT ON statement_profiles TO {{app_role}};

GRANT INSERT (
    id,
    bank_id,
    name,
    kind,
    active,
    notes,
    draft_rules
) ON statement_profiles TO {{app_role}};

GRANT UPDATE (
    bank_id,
    name,
    kind,
    active,
    notes,
    draft_rules,
    published_version
) ON statement_profiles TO {{app_role}};

GRANT SELECT, INSERT ON statement_profile_versions TO {{app_role}};

GRANT SELECT ON statement_imports TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    account_id,
    profile_id,
    file_id,
    file_sha256,
    file_name
) ON statement_imports TO {{app_role}};

GRANT UPDATE (
    profile_id,
    profile_version,
    status,
    extraction_method,
    page_count,
    text_enc,
    summary,
    warnings,
    error,
    queued_at,
    finished_at,
    card_period_id,
    confirmed_by,
    confirmed_at
) ON statement_imports TO {{app_role}};

GRANT SELECT, DELETE ON statement_import_lines TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    import_id,
    line_no,
    page,
    text_line,
    date,
    description,
    amount_cents,
    direction,
    kind,
    original_currency,
    original_amount_cents,
    plastic_last4,
    installment_number,
    installment_months,
    confidence,
    proposed_category_id,
    proposed_person_id,
    match_transaction_id,
    match_reason,
    decision,
    line_hash
) ON statement_import_lines TO {{app_role}};

GRANT UPDATE (
    date,
    description,
    amount_cents,
    direction,
    kind,
    proposed_category_id,
    proposed_person_id,
    match_transaction_id,
    match_reason,
    decision,
    transaction_id
) ON statement_import_lines TO {{app_role}};

-- Un movimiento importado nace ligado a su línea; uno que ya existía se liga con
-- konto_link_statement_line.
GRANT INSERT (
    statement_import_id,
    statement_line_hash
) ON transactions TO {{app_role}};

-- Al confirmar una importación, el periodo toma la fecha límite de pago del estado de cuenta (el
-- banco la recorre a día hábil); sus fechas de corte siguen siendo las del ciclo de la tarjeta.
GRANT UPDATE (
    statement_import_id,
    due_date
) ON card_periods TO {{app_role}};

REVOKE EXECUTE ON FUNCTION konto_check_profile_version() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_link_statement_line(uuid, uuid, text) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_claim_statement_import() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_fail_statement_import(uuid, text) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_requeue_stale_statement_imports(interval, integer) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_statement_import_queue() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_statement_import_counts() FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_link_statement_line(uuid, uuid, text) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_claim_statement_import() TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_fail_statement_import(uuid, text) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_requeue_stale_statement_imports(interval, integer) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_statement_import_queue() TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_statement_import_counts() TO {{app_role}};

-- ---------------------------------------------------------------------------------------------
-- Datos iniciales
-- ---------------------------------------------------------------------------------------------

-- El perfil genérico (sección 10.5), publicado en su versión 1. Sus reglas solo dicen el idioma de
-- los meses: el motor de Konto hace lo demás. Va al final porque el disparador que revisa la versión
-- vigente es diferido y, mientras tiene pendientes, la tabla no admite más cambios.
WITH generic AS (
    INSERT INTO statement_profiles (
        name,
        is_generic,
        notes,
        published_version
    )
    VALUES (
        'Genérico',
        true,
        'Intenta leer cualquier estado de cuenta: fechas al inicio del renglón, importes al final y frases comunes del resumen. Su resultado siempre pide revisar todos los movimientos.',
        1
    )
    RETURNING id
)
INSERT INTO statement_profile_versions (
    profile_id,
    version,
    rules,
    notes
)
SELECT
    generic.id,
    1,
    '{"month_names": "es", "decimal_separator": "."}'::jsonb,
    'Versión inicial'
FROM generic;
