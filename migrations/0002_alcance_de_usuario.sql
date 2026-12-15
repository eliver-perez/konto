-- Konto — migración 0002: alcance de usuario y protección entre usuarios de un mismo cliente.
--
-- Hasta la etapa 1 la seguridad por fila aislaba por cliente: una transacción con el alcance
-- de un cliente veía completas las filas de todos sus usuarios, credenciales incluidas (nota
-- de la etapa 2 en D-027). Esta migración agrega al alcance el usuario que hace la petición
-- (konto.user_id) y cambia las políticas para que:
--
--   * cada usuario lea y cambie solo su propia fila de users y sus propias credenciales
--     (códigos de recuperación, sesiones, dispositivos y enlaces);
--   * los demás usuarios de su cliente se vean solo por vistas sin columnas secretas;
--   * el titular del cliente haga sobre sus usuarios lo que permite la sección 6.3 (invitar,
--     reenviar la invitación, revocar y restaurar el acceso) y exija los dos pasos, únicamente
--     por medio de funciones que comprueban quién las llama y que nunca leen ni cambian las
--     credenciales de una cuenta activa.
--
-- El alcance de plataforma (D-005) no cambia. El diseño y sus límites están en D-029.

-- ---------------------------------------------------------------------------------------------
-- Usuario del alcance
-- ---------------------------------------------------------------------------------------------

-- Usuario de la transacción en curso: el valor de konto.user_id, que la aplicación fija junto
-- con konto.client_id al abrir la transacción de una petición con sesión. Si no se fijó,
-- devuelve NULL.
CREATE FUNCTION konto_user_id() RETURNS uuid
    LANGUAGE sql
    STABLE
    RETURN nullif(current_setting('konto.user_id', true), '')::uuid;

-- Los dos disparadores de la migración 0001 no fijaban search_path. No resuelven nombres de
-- tablas ni de tipos, pero se les fija igual para que la regla no tenga excepciones: toda
-- función plpgsql del esquema corre con un search_path propio y no con el de quien la dispara
-- (lo comprueba la prueba TestFunctionsFixTheirSearchPath). Las funciones en SQL de arriba no
-- lo necesitan: su cuerpo (RETURN …) se analiza al crearlas, no al llamarlas.
ALTER FUNCTION set_updated_at() SET search_path = pg_catalog, public, pg_temp;

ALTER FUNCTION users_keep_client() SET search_path = pg_catalog, public, pg_temp;

-- ---------------------------------------------------------------------------------------------
-- Usuarios: cada quien su fila
-- ---------------------------------------------------------------------------------------------

DROP POLICY users_client ON users;

-- Con alcance de usuario solo se ve la fila propia, y solo si el cliente del alcance es el
-- del usuario: un alcance armado con otro cliente no ve nada. No hay política de inserción:
-- con alcance de usuario no se crean usuarios (el titular invita con su función).
CREATE POLICY users_self_read ON users
    FOR SELECT
    USING (
        id = konto_user_id()
        AND client_id IS NOT DISTINCT FROM konto_client_id()
    );

CREATE POLICY users_self_update ON users
    FOR UPDATE
    USING (
        id = konto_user_id()
        AND client_id IS NOT DISTINCT FROM konto_client_id()
    )
    WITH CHECK (
        id = konto_user_id()
        AND client_id IS NOT DISTINCT FROM konto_client_id()
    );

-- Las tablas de acceso (user_recovery_codes, sessions, trusted_devices, known_devices y
-- auth_tokens) no cambian: su política es «la fila se ve si se ve a su usuario» (D-006), y
-- como ahora solo se ve la fila propia, quedan aisladas por usuario.

-- A un usuario desactivado lo pudo desactivar la plataforma (el superadministrador en el
-- panel) o el titular de su cliente, al revocarle el acceso (sección 6.3). Esta marca
-- distingue los dos casos, porque el titular solo deshace lo que él hizo: sin ella podía
-- «restaurar» a quien había desactivado el superadministrador. Es falsa en quien no está
-- desactivado y en quien desactivó la plataforma, que es el caso de todos los usuarios que ya
-- existían: hasta la versión 0.1.0 el titular no podía revocar.
ALTER TABLE users
    ADD COLUMN revoked_by_owner boolean NOT NULL DEFAULT false;

ALTER TABLE users
    ADD CONSTRAINT users_revoked_by_owner_is_disabled CHECK (NOT revoked_by_owner OR status = 'disabled');

-- Sobre su propia fila el usuario cambia sus credenciales (contraseña, dos pasos, bloqueo),
-- pero no quién es: con alcance de usuario no se pueden cambiar el cliente, el correo, el
-- nombre, el estado (ni quién se lo quitó) ni la marca de titular. Las políticas no pueden
-- comparar el valor anterior con el nuevo, así que lo hace este disparador.
--
-- Se deja pasar a quien no está sujeto a la seguridad por fila (el rol dueño y las funciones
-- del titular de más abajo, que corren como el dueño) y al alcance de plataforma, que es el
-- que usan el panel y la aceptación de la invitación.
--
-- Corre con los permisos de quien modifica la fila, pero con su propio search_path: con el de
-- quien la dispara, «regclass» y los nombres de las funciones se resolverían en los esquemas
-- que esa sesión eligiera (los temporales incluidos).
CREATE FUNCTION users_guard_identity() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF konto_is_superadmin() OR NOT row_security_active('public.users'::regclass) THEN
        RETURN NEW;
    END IF;
    IF NEW.client_id IS DISTINCT FROM OLD.client_id
        OR NEW.email IS DISTINCT FROM OLD.email
        OR NEW.name IS DISTINCT FROM OLD.name
        OR NEW.status IS DISTINCT FROM OLD.status
        OR NEW.revoked_by_owner IS DISTINCT FROM OLD.revoked_by_owner
        OR NEW.is_client_owner IS DISTINCT FROM OLD.is_client_owner
    THEN
        RAISE EXCEPTION 'con alcance de usuario no se pueden cambiar el cliente, el correo, el nombre, el estado ni la marca de titular'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_guard_identity
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION users_guard_identity();

-- ---------------------------------------------------------------------------------------------
-- Clientes: su fila la leen solo sus usuarios
-- ---------------------------------------------------------------------------------------------

DROP POLICY clients_own_row ON clients;

-- La subconsulta pasa por la política de users: solo encuentra al usuario del alcance.
CREATE POLICY clients_member_read ON clients
    FOR SELECT
    USING (
        id = konto_client_id()
        AND EXISTS (
            SELECT 1
            FROM users
            WHERE users.id = konto_user_id()
              AND users.client_id = clients.id
        )
    );

-- ---------------------------------------------------------------------------------------------
-- Lo que una petición con alcance de usuario puede dejar escrito
-- ---------------------------------------------------------------------------------------------

-- Intentos de acceso: Mi cuenta anota los fallos al confirmar la contraseña o un código. Solo
-- se insertan los propios; leerlos sigue siendo cosa del alcance de plataforma.
CREATE POLICY login_attempts_user_insert ON login_attempts
    FOR INSERT
    WITH CHECK (
        user_id = konto_user_id()
        AND EXISTS (
            SELECT 1
            FROM users
            WHERE users.id = login_attempts.user_id
        )
    );

-- Cola de correo: una petición con sesión encola avisos (cambio de contraseña, invitación),
-- pero no lee ni modifica la cola.
CREATE POLICY email_outbox_user_insert ON email_outbox
    FOR INSERT
    WITH CHECK (
        status = 'pending'
        AND attempts = 0
        AND sent_at IS NULL
        AND EXISTS (
            SELECT 1
            FROM users
            WHERE users.id = konto_user_id()
        )
    );

-- Bitácora: con alcance de usuario cada quien escribe sus propios registros, a nombre propio
-- y de su cliente. Ya no hay lectura por cliente: los registros sin espacio (accesos y
-- usuarios) son la bitácora de plataforma, y los de un espacio los leerá su Titular cuando
-- existan los espacios (migración 0004).
DROP POLICY audit_log_client_read ON audit_log;

DROP POLICY audit_log_client_insert ON audit_log;

CREATE POLICY audit_log_user_insert ON audit_log
    FOR INSERT
    WITH CHECK (
        space_id IS NULL
        AND user_id = konto_user_id()
        AND client_id IS NOT DISTINCT FROM konto_client_id()
        AND EXISTS (
            SELECT 1
            FROM users
            WHERE users.id = audit_log.user_id
        )
    );

-- ---------------------------------------------------------------------------------------------
-- El titular del cliente
-- ---------------------------------------------------------------------------------------------
--
-- Las funciones de esta sección son SECURITY DEFINER: corren como el rol dueño, que no está
-- sujeto a la seguridad por fila, y por eso cada una empieza por comprobar quién la llama.
-- Todas fijan search_path para no resolver nombres en esquemas ajenos.
--
-- Códigos de error propios (SQLSTATE), que internal/platform convierte en mensajes:
--   KT001  el cliente ya tiene el máximo de usuarios adicionales
--   KT002  el usuario indicado no existe en el cliente
--   KT003  el usuario no está en un estado que admita la operación
--   KT004  al usuario lo desactivó la plataforma: su titular no puede restaurarle el acceso
-- Cuando quien llama no es el titular responden 42501 (insufficient_privilege).

-- Dice si el usuario del alcance es el titular, activo, del cliente del alcance.
CREATE FUNCTION konto_is_client_owner() RETURNS boolean
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    RETURN EXISTS (
        SELECT 1
        FROM users u
        WHERE u.id = konto_user_id()
          AND u.client_id = konto_client_id()
          AND u.is_client_owner
          AND u.status = 'active'
    );

-- Detiene la operación si el usuario del alcance no es el titular del cliente.
CREATE FUNCTION konto_require_client_owner() RETURNS void
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NOT konto_is_client_owner() THEN
        RAISE EXCEPTION 'solo el titular del cliente puede hacer esta operación'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
END;
$$;

-- Directorio del cliente: lo que cualquier usuario activo puede saber de los demás usuarios
-- de su cliente (para mostrar quién hizo algo o elegir a quién dar un rol). No trae nada del
-- acceso. La vista corre con los permisos del dueño; su filtro hace el aislamiento, y
-- security_barrier impide que una condición de quien consulta se evalúe antes que él.
CREATE VIEW client_directory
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
          WHERE me.id = konto_user_id()
            AND me.client_id = u.client_id
            AND me.status = 'active'
      );

-- Usuarios del cliente como los ve su titular en la configuración del cliente: además del
-- directorio, si tienen los dos pasos activos, hasta cuándo vale su invitación pendiente y,
-- de los desactivados, si fue el titular quien les revocó el acceso (solo a esos se lo puede
-- restaurar). Tampoco trae credenciales.
CREATE VIEW client_users
    WITH (security_barrier = true)
AS
    SELECT
        u.id,
        u.client_id,
        u.name,
        u.email,
        u.status,
        u.is_client_owner,
        u.revoked_by_owner,
        u.totp_enabled AS two_factor_enabled,
        u.created_at,
        (
            SELECT max(t.expires_at)
            FROM auth_tokens t
            WHERE t.user_id = u.id
              AND t.kind = 'invitation'
              AND t.used_at IS NULL
        ) AS invitation_expires_at
    FROM users u
    WHERE u.client_id = konto_client_id()
      AND konto_is_client_owner();

-- Activa o desactiva la exigencia de dos pasos para todos los usuarios del cliente (sección
-- 5.4). Devuelve el valor anterior, para la bitácora.
CREATE FUNCTION konto_owner_set_require_2fa(required boolean) RETURNS boolean
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    previous boolean;
BEGIN
    PERFORM konto_require_client_owner();

    SELECT c.require_2fa
    INTO STRICT previous
    FROM clients c
    WHERE c.id = konto_client_id()
    FOR UPDATE;

    UPDATE clients
    SET require_2fa = required
    WHERE id = konto_client_id();

    RETURN previous;
END;
$$;

-- Da de alta, como invitado, a un usuario adicional del cliente, respetando su límite
-- (clients.max_extra_users). Devuelve el identificador del usuario nuevo. Un correo que ya
-- tiene cuenta choca con la restricción users_email_unique.
CREATE FUNCTION konto_owner_invite_user(new_email text, new_name text) RETURNS uuid
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    allowed integer;
    extra integer;
    new_id uuid;
BEGIN
    PERFORM konto_require_client_owner();

    -- El candado sobre la fila del cliente ordena las altas simultáneas: sin él, dos
    -- invitaciones a la vez contarían lo mismo y pasarían las dos.
    SELECT c.max_extra_users
    INTO STRICT allowed
    FROM clients c
    WHERE c.id = konto_client_id()
    FOR UPDATE;

    SELECT count(*)
    INTO extra
    FROM users u
    WHERE u.client_id = konto_client_id()
      AND NOT u.is_client_owner
      AND u.status <> 'disabled';

    IF extra >= allowed THEN
        RAISE EXCEPTION 'el cliente ya tiene el máximo de usuarios adicionales (%)', allowed
            USING ERRCODE = 'KT001';
    END IF;

    INSERT INTO users (
        client_id,
        email,
        name,
        status
    )
    VALUES (
        konto_client_id(),
        new_email,
        new_name,
        'invited'
    )
    RETURNING id INTO new_id;

    RETURN new_id;
END;
$$;

-- Deja listo el enlace de invitación de un usuario del cliente que todavía no la acepta. La
-- aplicación genera el token y pasa solo su hash; el enlace anterior deja de valer.
--
-- Solo sirve para cuentas en estado «invitado», que todavía no tienen credenciales: el
-- titular nunca puede poner un enlace a una cuenta activa. Tampoco a la de un
-- superadministrador, igual que no puede revocarla ni restaurarla: esa cuenta es de la
-- plataforma aunque pertenezca a su cliente.
CREATE FUNCTION konto_owner_issue_invitation(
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
    subject record;
BEGIN
    PERFORM konto_require_client_owner();

    IF new_token_hash IS NULL OR octet_length(new_token_hash) <> 32 THEN
        RAISE EXCEPTION 'el hash del enlace no tiene la forma esperada'
            USING ERRCODE = 'invalid_parameter_value';
    END IF;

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
END;
$$;

-- Revoca el acceso de un usuario del cliente (sección 6.3): lo desactiva, cierra sus sesiones,
-- olvida sus dispositivos recordados y anula sus enlaces pendientes. Devuelve cuántas sesiones
-- cerró. No aplica al propio titular ni a un superadministrador. Deja la marca de que fue el
-- titular quien lo desactivó, que es lo que después le permite restaurarlo.
--
-- La hora es obligatoria: con un valor nulo las sesiones se contarían como cerradas y
-- seguirían abiertas.
CREATE FUNCTION konto_owner_revoke_access(target_user uuid, at_moment timestamptz) RETURNS integer
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    subject record;
    closed integer;
BEGIN
    PERFORM konto_require_client_owner();

    IF at_moment IS NULL THEN
        RAISE EXCEPTION 'falta la hora en la que se revoca el acceso'
            USING ERRCODE = 'invalid_parameter_value';
    END IF;

    SELECT
        u.status,
        u.is_client_owner,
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
    IF subject.is_client_owner OR subject.is_superadmin OR subject.status = 'disabled' THEN
        RAISE EXCEPTION 'a este usuario no se le puede revocar el acceso'
            USING ERRCODE = 'KT003';
    END IF;

    UPDATE users
    SET
        status = 'disabled',
        revoked_by_owner = true
    WHERE id = target_user;

    UPDATE sessions
    SET revoked_at = at_moment
    WHERE user_id = target_user
      AND revoked_at IS NULL;
    GET DIAGNOSTICS closed = ROW_COUNT;

    DELETE FROM trusted_devices
    WHERE user_id = target_user;

    DELETE FROM auth_tokens
    WHERE user_id = target_user
      AND used_at IS NULL;

    RETURN closed;
END;
$$;

-- Devuelve el acceso a un usuario al que el titular se lo había revocado, si cabe en el
-- límite de usuarios adicionales. Vuelve a «activo» si ya tenía contraseña o a «invitado» si
-- nunca aceptó su invitación (y entonces hay que mandarle una nueva). Devuelve el estado en
-- que quedó.
--
-- El titular solo deshace lo que él hizo: a quien desactivó la plataforma (el
-- superadministrador en el panel) solo lo reactiva la plataforma, y aquí se rechaza con KT004.
CREATE FUNCTION konto_owner_restore_access(target_user uuid) RETURNS text
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    allowed integer;
    extra integer;
    subject record;
    restored text;
BEGIN
    PERFORM konto_require_client_owner();

    SELECT c.max_extra_users
    INTO STRICT allowed
    FROM clients c
    WHERE c.id = konto_client_id()
    FOR UPDATE;

    SELECT
        u.status,
        u.is_client_owner,
        u.is_superadmin,
        u.revoked_by_owner
    INTO subject
    FROM users u
    WHERE u.id = target_user
      AND u.client_id = konto_client_id()
    FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'el usuario no existe en este cliente'
            USING ERRCODE = 'KT002';
    END IF;
    IF subject.is_client_owner OR subject.is_superadmin OR subject.status <> 'disabled' THEN
        RAISE EXCEPTION 'a este usuario no se le puede restaurar el acceso'
            USING ERRCODE = 'KT003';
    END IF;
    IF NOT subject.revoked_by_owner THEN
        RAISE EXCEPTION 'al usuario lo desactivó la plataforma: su titular no puede restaurarle el acceso'
            USING ERRCODE = 'KT004';
    END IF;

    SELECT count(*)
    INTO extra
    FROM users u
    WHERE u.client_id = konto_client_id()
      AND NOT u.is_client_owner
      AND u.status <> 'disabled';

    IF extra >= allowed THEN
        RAISE EXCEPTION 'el cliente ya tiene el máximo de usuarios adicionales (%)', allowed
            USING ERRCODE = 'KT001';
    END IF;

    UPDATE users
    SET
        status = CASE WHEN password_hash IS NULL THEN 'invited' ELSE 'active' END,
        revoked_by_owner = false
    WHERE id = target_user
    RETURNING status INTO restored;

    RETURN restored;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

-- La marca de quién revocó el acceso la escribe el panel junto con el estado (alcance de
-- plataforma). Con alcance de usuario no se puede cambiar: lo impide users_guard_identity.
GRANT UPDATE (
    revoked_by_owner
) ON users TO {{app_role}};

GRANT SELECT ON client_directory TO {{app_role}};

GRANT SELECT ON client_users TO {{app_role}};

-- Las funciones nuevas no quedan abiertas a PUBLIC: solo las ejecuta el rol de la aplicación.
-- konto_require_client_owner no se le concede: solo la usan las funciones de arriba.
REVOKE EXECUTE ON FUNCTION konto_is_client_owner() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_require_client_owner() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_owner_set_require_2fa(boolean) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_owner_invite_user(text, text) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_owner_issue_invitation(uuid, bytea, timestamptz, timestamptz) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_owner_revoke_access(uuid, timestamptz) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_owner_restore_access(uuid) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_is_client_owner() TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_owner_set_require_2fa(boolean) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_owner_invite_user(text, text) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_owner_issue_invitation(uuid, bytea, timestamptz, timestamptz) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_owner_revoke_access(uuid, timestamptz) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_owner_restore_access(uuid) TO {{app_role}};
