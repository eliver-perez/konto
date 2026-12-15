-- Konto — migración 0005: ajustes a lo que el titular hace con su cliente (etapa 3, parte A).
--
-- Tres reglas nuevas que decidió el propietario (D-036):
--
--   * el titular solo puede exigir la verificación en dos pasos si él ya la tiene activa;
--   * puede cancelar una invitación pendiente: la cuenta invitada desaparece, su lugar se libera
--     y su correo queda libre para invitarlo otra vez o para otro cliente;
--   * un cliente envía cuando mucho 10 invitaciones al día (contando reenvíos y las que manda
--     restaurar el acceso de quien nunca aceptó), en la zona horaria del cliente.
--
-- Las funciones de la migración 0002 se reemplazan con CREATE OR REPLACE: conservan su firma y
-- sus permisos. La 0002 ya está publicada y no se edita.
--
-- Códigos de error propios nuevos (siguen a los de la 0002):
--   KT005  el titular quiere exigir los dos pasos sin tenerlos activos
--   KT006  el cliente ya envió hoy el máximo de invitaciones

-- ---------------------------------------------------------------------------------------------
-- Exigir dos pasos
-- ---------------------------------------------------------------------------------------------

-- Activa o desactiva la exigencia de dos pasos para todos los usuarios del cliente (sección
-- 5.4). Devuelve el valor anterior, para la bitácora. Activarla exige que el titular ya tenga
-- los dos pasos: nadie le exige a su equipo lo que él no cumple, y así la exigencia nunca deja
-- al titular fuera de su propia configuración. Quitarla siempre se puede.
CREATE OR REPLACE FUNCTION konto_owner_set_require_2fa(required boolean) RETURNS boolean
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    previous boolean;
    owner_has_it boolean;
BEGIN
    PERFORM konto_require_client_owner();

    SELECT c.require_2fa
    INTO STRICT previous
    FROM clients c
    WHERE c.id = konto_client_id()
    FOR UPDATE;

    IF required AND NOT previous THEN
        SELECT u.totp_enabled
        INTO STRICT owner_has_it
        FROM users u
        WHERE u.id = konto_user_id();

        IF NOT owner_has_it THEN
            RAISE EXCEPTION 'el titular debe tener activa la verificación en dos pasos para exigirla'
                USING ERRCODE = 'KT005';
        END IF;
    END IF;

    UPDATE clients
    SET require_2fa = required
    WHERE id = konto_client_id();

    RETURN previous;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Tope diario de invitaciones
-- ---------------------------------------------------------------------------------------------

-- Un renglón por cada invitación que el titular envió: al invitar, al reenviar y al restaurar
-- el acceso de quien nunca aceptó. Solo sirve para contar las del día; no guarda a quién se
-- envió, de modo que cancelar una invitación no devuelve su envío al tope.
--
-- Nadie la lee ni la escribe directamente: lo hace konto_owner_issue_invitation, que corre
-- como el dueño. El rol de la aplicación no tiene permisos sobre ella, y su única política no
-- deja pasar ninguna fila, por si algún día se le concediera alguno.
CREATE TABLE invitation_sends (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id  uuid        NOT NULL REFERENCES clients (id),
    sent_at    timestamptz NOT NULL
);

CREATE INDEX invitation_sends_client_idx ON invitation_sends (client_id, sent_at);

ALTER TABLE invitation_sends ENABLE ROW LEVEL SECURITY;

CREATE POLICY invitation_sends_closed ON invitation_sends
    USING (false)
    WITH CHECK (false);

-- Deja listo el enlace de invitación de un usuario del cliente que todavía no la acepta. La
-- aplicación genera el token y pasa solo su hash; el enlace anterior deja de valer.
--
-- Solo sirve para cuentas en estado «invitado», que todavía no tienen credenciales, y nunca
-- para la de un superadministrador (migración 0002).
--
-- Cuenta el envío contra el tope de 10 por día del cliente. El día es el del cliente (su zona
-- horaria) a la hora que pasa la aplicación (issued_at). La fila del cliente se bloquea antes
-- que la del usuario, en el mismo orden que las demás funciones del titular, para que dos
-- envíos simultáneos cuenten uno después del otro.
CREATE OR REPLACE FUNCTION konto_owner_issue_invitation(
    target_user uuid,
    new_token_hash bytea,
    valid_until timestamptz,
    issued_at timestamptz
) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    daily_limit CONSTANT integer := 10;
    zone text;
    local_day timestamp;
    sent_today integer;
    subject record;
BEGIN
    PERFORM konto_require_client_owner();

    IF new_token_hash IS NULL OR octet_length(new_token_hash) <> 32 THEN
        RAISE EXCEPTION 'el hash del enlace no tiene la forma esperada'
            USING ERRCODE = 'invalid_parameter_value';
    END IF;
    IF issued_at IS NULL THEN
        RAISE EXCEPTION 'falta la hora del envío'
            USING ERRCODE = 'invalid_parameter_value';
    END IF;

    SELECT c.timezone
    INTO STRICT zone
    FROM clients c
    WHERE c.id = konto_client_id()
    FOR UPDATE;

    SELECT
        u.status,
        u.is_superadmin
    INTO subject
    FROM users u
    WHERE u.id = target_user
      AND u.client_id = konto_client_id()
    FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'el usuario no existe en este cliente'
            USING ERRCODE = 'KT002';
    END IF;
    IF subject.is_superadmin OR subject.status <> 'invited' THEN
        RAISE EXCEPTION 'el usuario no tiene una invitación pendiente que pueda dejar su titular'
            USING ERRCODE = 'KT003';
    END IF;

    -- Del inicio del día del cliente al inicio del siguiente, contados en su zona horaria (un
    -- día con cambio de horario no dura 24 horas).
    local_day := date_trunc('day', issued_at AT TIME ZONE zone);

    SELECT count(*)
    INTO sent_today
    FROM invitation_sends s
    WHERE s.client_id = konto_client_id()
      AND s.sent_at >= (local_day AT TIME ZONE zone)
      AND s.sent_at < ((local_day + interval '1 day') AT TIME ZONE zone);

    IF sent_today >= daily_limit THEN
        RAISE EXCEPTION 'el cliente ya envió hoy las % invitaciones del día', daily_limit
            USING ERRCODE = 'KT006';
    END IF;

    DELETE FROM auth_tokens
    WHERE user_id = target_user
      AND kind = 'invitation'
      AND used_at IS NULL;

    INSERT INTO auth_tokens (
        user_id,
        kind,
        token_hash,
        expires_at,
        created_at
    )
    VALUES (
        target_user,
        'invitation',
        new_token_hash,
        valid_until,
        issued_at
    );

    INSERT INTO invitation_sends (
        client_id,
        sent_at
    )
    VALUES (
        konto_client_id(),
        issued_at
    );
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Cancelar una invitación pendiente
-- ---------------------------------------------------------------------------------------------

-- Cancela la invitación de un usuario del cliente que todavía no la acepta: su cuenta deja de
-- existir. Con eso el enlace ya no sirve (sus enlaces se borran con la cuenta), su lugar en el
-- límite de usuarios se libera y su correo queda libre (users_email_unique).
--
-- Solo aplica a una cuenta en estado «invitado» y sin contraseña: nunca entró a Konto, así que
-- no tiene nada capturado. Lo que la apuntaba se resuelve así:
--   * sus roles en los espacios se quitan;
--   * sus personas se conservan sin usuario ligado (pudieron recibir movimientos);
--   * los registros de bitácora a su nombre (intentos de acceso con su correo) se conservan
--     sin usuario; siguen ligados a la cuenta por entity_id;
--   * sus sesiones, dispositivos, enlaces e intentos de acceso se borran con ella (ON DELETE
--     CASCADE desde la migración 0001).
--
-- Bloquea la fila del cliente antes que la del usuario, igual que las demás funciones del
-- titular. No aplica al titular ni a un superadministrador.
CREATE FUNCTION konto_owner_cancel_invitation(target_user uuid) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    subject record;
BEGIN
    PERFORM konto_require_client_owner();

    PERFORM 1
    FROM clients c
    WHERE c.id = konto_client_id()
    FOR UPDATE;

    SELECT
        u.status,
        u.is_client_owner,
        u.is_superadmin,
        u.password_hash IS NOT NULL AS has_password
    INTO subject
    FROM users u
    WHERE u.id = target_user
      AND u.client_id = konto_client_id()
    FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'el usuario no existe en este cliente'
            USING ERRCODE = 'KT002';
    END IF;
    IF subject.is_client_owner
        OR subject.is_superadmin
        OR subject.status <> 'invited'
        OR subject.has_password
    THEN
        RAISE EXCEPTION 'el usuario no tiene una invitación pendiente que se pueda cancelar'
            USING ERRCODE = 'KT003';
    END IF;

    DELETE FROM space_members
    WHERE user_id = target_user;

    UPDATE people
    SET user_id = NULL
    WHERE user_id = target_user;

    UPDATE audit_log
    SET user_id = NULL
    WHERE user_id = target_user;

    DELETE FROM users
    WHERE id = target_user;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

REVOKE EXECUTE ON FUNCTION konto_owner_cancel_invitation(uuid) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_owner_cancel_invitation(uuid) TO {{app_role}};
