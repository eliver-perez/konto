-- Konto — migración 0014: correcciones de la revisión independiente de permisos y seguridad por
-- fila del cierre de la etapa 8 (paso 20 del prompt), antes de la instalación en el VPS. Las
-- decisiones están en D-085.
--
-- Ninguna de estas reglas cambia lo que la aplicación ya hacía: la aplicación nunca escribe esos
-- valores. Son la defensa en profundidad de D-029: si una petición lograra correr SQL propio con
-- el alcance de un usuario, la base sola no debe dejarle
--
--   * ligar una importación de estado de cuenta a un archivo que no es un PDF de estado de cuenta
--     (por ejemplo, el XML de un CFDI), ni un CFDI a un archivo que no es XML de CFDI. Con un XML,
--     el error de la importación chocaba con la regla de que un XML no se borra, y la revisión de
--     la cola del worker se detenía para todos los clientes;
--   * generar periodos de tarjeta sin fin (un Lector, con una fecha muy lejana);
--   * dejar en la historia de un movimiento registros falsos siendo Lector;
--   * anotar un aviso de pago ya mandado con el periodo de otro espacio;
--   * anotar como «confirmada por» a otra persona;
--   * borrar las líneas de una importación ya confirmada, que sirven para reconocer los estados
--     de cuenta encimados;
--   * actuar como titular del cliente con el cliente suspendido o sin sus dos pasos, cuando se
--     los exigen;
--   * anotar intentos de acceso fallidos con el correo de otra persona (bloquearía su acceso) o
--     encolar correo a direcciones de fuera del cliente;
--   * dejar una serie recurrente con una fecha que haría que el worker diera vueltas de más.

-- ---------------------------------------------------------------------------------------------
-- Cada archivo, con el tipo que le toca
-- ---------------------------------------------------------------------------------------------

-- La llave foránea compuesta exige el tipo del archivo, igual que account_kind exige que una
-- cuenta sea tarjeta (migración 0006). file_kind existe solo para eso: tiene un único valor.
ALTER TABLE stored_files
    ADD CONSTRAINT stored_files_id_space_kind_unique UNIQUE (id, space_id, kind);

ALTER TABLE statement_imports
    ADD COLUMN file_kind text NOT NULL DEFAULT 'statement_pdf',
    ADD CONSTRAINT statement_imports_file_kind_valid CHECK (file_kind = 'statement_pdf');

ALTER TABLE statement_imports
    DROP CONSTRAINT statement_imports_file_fk,
    ADD CONSTRAINT statement_imports_file_fk FOREIGN KEY (file_id, space_id, file_kind)
        REFERENCES stored_files (id, space_id, kind);

ALTER TABLE cfdi_documents
    ADD COLUMN file_kind text NOT NULL DEFAULT 'cfdi_xml',
    ADD CONSTRAINT cfdi_documents_file_kind_valid CHECK (file_kind = 'cfdi_xml');

ALTER TABLE cfdi_documents
    DROP CONSTRAINT cfdi_documents_file_fk,
    ADD CONSTRAINT cfdi_documents_file_fk FOREIGN KEY (file_id, space_id, file_kind)
        REFERENCES stored_files (id, space_id, kind);

-- ---------------------------------------------------------------------------------------------
-- Periodos de tarjeta: hasta diez años adelante
-- ---------------------------------------------------------------------------------------------

-- konto_ensure_card_periods (migración 0008) corre como el dueño y la puede llamar el Lector,
-- para ver los periodos al día. Su tope de 1200 periodos es por llamada, así que llamadas
-- repetidas con fechas cada vez más lejanas llenarían la tabla. La aplicación pide como mucho
-- el periodo de la última mensualidad de una compra a meses (60 meses después de una fecha de a
-- lo más un año adelante): diez años sobran.
CREATE FUNCTION card_periods_guard_horizon() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NEW.statement_date > current_date + 3653 THEN
        RAISE EXCEPTION 'el periodo de la tarjeta cortaría a más de diez años de hoy'
            USING ERRCODE = 'program_limit_exceeded';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER card_periods_guard_horizon
    BEFORE INSERT ON card_periods
    FOR EACH ROW EXECUTE FUNCTION card_periods_guard_horizon();

-- ---------------------------------------------------------------------------------------------
-- Avisos de pago mandados: el periodo, del mismo espacio
-- ---------------------------------------------------------------------------------------------

ALTER TABLE card_periods
    ADD CONSTRAINT card_periods_id_space_unique UNIQUE (id, space_id);

ALTER TABLE card_due_alerts_sent
    DROP CONSTRAINT card_due_alerts_sent_card_period_id_fkey,
    ADD CONSTRAINT card_due_alerts_sent_period_fk FOREIGN KEY (card_period_id, space_id)
        REFERENCES card_periods (id, space_id);

-- ---------------------------------------------------------------------------------------------
-- Importaciones: quién confirma y qué líneas se borran
-- ---------------------------------------------------------------------------------------------

-- Quién confirmó una importación lo fija la base, como created_by y updated_by (set_row_actor,
-- migración 0004): el usuario del alcance cuando la importación pasa a confirmada. Cualquier
-- otro cambio conserva el valor anterior. Sin alcance de usuario (el rol dueño, por consola) se
-- respeta lo que traiga la fila.
CREATE FUNCTION statement_imports_set_confirmed_by() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF konto_user_id() IS NOT NULL THEN
        IF NEW.status = 'confirmed' AND OLD.status IS DISTINCT FROM 'confirmed' THEN
            NEW.confirmed_by := konto_user_id();
        ELSE
            NEW.confirmed_by := OLD.confirmed_by;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER statement_imports_set_confirmed_by
    BEFORE UPDATE ON statement_imports
    FOR EACH ROW EXECUTE FUNCTION statement_imports_set_confirmed_by();

-- La aplicación borra las líneas de una importación solo al volver a leerla (en proceso o en
-- revisión) y al descartarla (en revisión). Las de una importación confirmada se quedan: con su
-- huella se reconocen los movimientos de un estado de cuenta encimado.
DROP POLICY statement_import_lines_capture_delete ON statement_import_lines;

CREATE POLICY statement_import_lines_capture_delete ON statement_import_lines
    FOR DELETE
    USING (
        space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
        AND EXISTS (
            SELECT 1
            FROM statement_imports i
            WHERE i.id = statement_import_lines.import_id
              AND i.status IN ('queued', 'processing', 'review')
        )
    );

-- ---------------------------------------------------------------------------------------------
-- Bitácora: la historia de un movimiento la escriben quienes capturan
-- ---------------------------------------------------------------------------------------------

-- La misma política de la migración 0004, más una regla: los registros de movimientos y
-- transferencias, que cualquier miembro ve en el detalle del movimiento (migración 0006), solo
-- los deja un Titular o un Editor del espacio. El Lector no captura nada.
DROP POLICY audit_log_user_insert ON audit_log;

CREATE POLICY audit_log_user_insert ON audit_log
    FOR INSERT
    WITH CHECK (
        user_id = konto_user_id()
        AND client_id IS NOT DISTINCT FROM konto_client_id()
        AND EXISTS (
            SELECT 1
            FROM users
            WHERE users.id = audit_log.user_id
        )
        AND (
            space_id IS NULL
            OR konto_space_role(space_id) IS NOT NULL
        )
        AND (
            entity NOT IN ('transaction', 'transfer')
            OR konto_space_role(space_id) IN ('owner', 'editor')
        )
    );

-- ---------------------------------------------------------------------------------------------
-- Titular del cliente: activo, con su cliente activo y con sus dos pasos si se los exigen
-- ---------------------------------------------------------------------------------------------

-- Las mismas condiciones que konto_space_role (migración 0004) y que la aplicación (canAccess e
-- Identity.MustEnableTwoFactor). Antes solo revisaba que el usuario estuviera activo.
CREATE OR REPLACE FUNCTION konto_is_client_owner() RETURNS boolean
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    RETURN EXISTS (
        SELECT 1
        FROM users u
        JOIN clients c
            ON c.id = u.client_id
        WHERE u.id = konto_user_id()
          AND u.client_id = konto_client_id()
          AND u.is_client_owner
          AND u.status = 'active'
          AND c.status = 'active'
          AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
    );

-- El directorio del cliente (migración 0002), con las mismas condiciones para quien consulta.
-- La aplicación solo lo usa dentro de un espacio, que ya las exige.
CREATE OR REPLACE VIEW client_directory
    WITH (security_barrier = true)
AS
    SELECT
        u.id,
        u.client_id,
        u.name,
        u.email,
        u.status,
        u.is_client_owner
    FROM users u
    WHERE u.client_id = konto_client_id()
      AND EXISTS (
          SELECT 1
          FROM users me
          JOIN clients c
              ON c.id = me.client_id
          WHERE me.id = konto_user_id()
            AND me.client_id = u.client_id
            AND me.status = 'active'
            AND c.status = 'active'
            AND (me.totp_enabled OR NOT (c.require_2fa OR me.is_superadmin))
      );

-- ---------------------------------------------------------------------------------------------
-- Intentos de acceso y cola de correo con alcance de usuario
-- ---------------------------------------------------------------------------------------------

-- Mi cuenta anota sus fallos (contraseña o código) con el correo del propio usuario. Un intento
-- con el correo de otro contaría para el límite de esa persona y la podría bloquear. La
-- dirección IP no se puede comprobar en la base: la escribe la aplicación.
DROP POLICY login_attempts_user_insert ON login_attempts;

CREATE POLICY login_attempts_user_insert ON login_attempts
    FOR INSERT
    WITH CHECK (
        user_id = konto_user_id()
        AND NOT success
        AND EXISTS (
            SELECT 1
            FROM users
            WHERE users.id = login_attempts.user_id
              AND users.email = login_attempts.email
        )
    );

-- Con sesión se encolan avisos al propio usuario (cambio de contraseña, avisos del worker) y
-- las invitaciones del titular a usuarios de su cliente. Ningún correo va a una dirección que no
-- sea de un usuario del cliente: la cola no sirve para mandar correo a cualquiera.
DROP POLICY email_outbox_user_insert ON email_outbox;

CREATE POLICY email_outbox_user_insert ON email_outbox
    FOR INSERT
    WITH CHECK (
        status = 'pending'
        AND attempts = 0
        AND sent_at IS NULL
        AND (
            EXISTS (
                SELECT 1
                FROM users
                WHERE users.id = konto_user_id()
                  AND users.email = email_outbox.to_email
            )
            OR EXISTS (
                SELECT 1
                FROM client_directory d
                WHERE d.email = email_outbox.to_email
            )
        )
    );

-- ---------------------------------------------------------------------------------------------
-- Series recurrentes: una fecha razonable
-- ---------------------------------------------------------------------------------------------

-- La detección adelanta la fecha de una serie manual de una frecuencia en otra hasta hoy; con
-- una fecha del año 1 serían cientos de miles de vueltas por serie. La aplicación ya pide una
-- fecha de entre un año atrás y dos adelante; la base no acepta nada antes de 1990, como las
-- fechas de inicio de las cuentas.
ALTER TABLE recurring_series
    ADD CONSTRAINT recurring_series_next_date_valid CHECK (
        next_expected_date IS NULL OR next_expected_date >= DATE '1990-01-01'
    );
