-- Konto — migración 0001: plataforma y acceso.
--
-- Crea las tablas de plataforma (clientes, usuarios y todo lo del acceso, sección 7.1 de la
-- especificación), la cola de correo y la bitácora (sección 7.9), los permisos del rol de la
-- aplicación y la seguridad por fila (sección 3.4).
--
-- El texto {{app_role}} se sustituye por el nombre del rol de la aplicación (el usuario de
-- KONTO_DATABASE_URL) al aplicar la migración. Ver internal/db/migrate.go.

-- Nadie más que el dueño crea objetos en el esquema public.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;

-- ---------------------------------------------------------------------------------------------
-- Funciones de apoyo
-- ---------------------------------------------------------------------------------------------

-- Cliente de la transacción en curso: el valor de konto.client_id, que la aplicación fija con
-- SET LOCAL al abrir cada transacción. Si no se fijó, devuelve NULL, y las políticas de
-- seguridad por fila no dejan pasar ninguna fila.
CREATE FUNCTION konto_client_id() RETURNS uuid
    LANGUAGE sql
    STABLE
    RETURN nullif(current_setting('konto.client_id', true), '')::uuid;

-- Dice si la transacción en curso tiene alcance de plataforma (konto.is_superadmin = 'on'):
-- peticiones del superadministrador en el panel y procesos del propio sistema (acceso, cola
-- de correo). Las tablas financieras nunca consultan esta función.
CREATE FUNCTION konto_is_superadmin() RETURNS boolean
    LANGUAGE sql
    STABLE
    RETURN coalesce(current_setting('konto.is_superadmin', true), '') = 'on';

-- Mantiene updated_at al día en cada modificación.
CREATE FUNCTION set_updated_at() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Clientes
-- ---------------------------------------------------------------------------------------------

CREATE TABLE clients (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text        NOT NULL,
    status           text        NOT NULL DEFAULT 'active',
    max_extra_users  integer     NOT NULL DEFAULT 2,
    require_2fa      boolean     NOT NULL DEFAULT false,
    timezone         text        NOT NULL DEFAULT 'America/Monterrey',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT clients_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT clients_status_valid CHECK (status IN ('active', 'suspended')),
    CONSTRAINT clients_max_extra_users_range CHECK (max_extra_users BETWEEN 0 AND 50)
);

-- No se admiten dos clientes con el mismo nombre (sin distinguir mayúsculas).
CREATE UNIQUE INDEX clients_name_unique ON clients (lower(name));

CREATE TRIGGER clients_set_updated_at
    BEFORE UPDATE ON clients
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------------------------
-- Usuarios
-- ---------------------------------------------------------------------------------------------

CREATE TABLE users (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Nulo solo para superadministradores que no pertenecen a ningún cliente.
    client_id            uuid        REFERENCES clients (id),
    email                text        NOT NULL,
    name                 text        NOT NULL,
    -- Nulo mientras el usuario no acepta su invitación.
    password_hash        text,
    is_superadmin        boolean     NOT NULL DEFAULT false,
    is_client_owner      boolean     NOT NULL DEFAULT false,
    status               text        NOT NULL DEFAULT 'invited',
    -- Secreto TOTP en uso, cifrado con la llave maestra (sección 5.6).
    totp_secret_enc      bytea,
    -- Secreto TOTP en proceso de activación: pasa a totp_secret_enc al confirmar el primer código.
    totp_pending_enc     bytea,
    totp_enabled         boolean     NOT NULL DEFAULT false,
    -- Último intervalo de 30 segundos aceptado: un código TOTP no se acepta dos veces.
    totp_last_step       bigint,
    failed_attempts      integer     NOT NULL DEFAULT 0,
    locked_until         timestamptz,
    password_changed_at  timestamptz,
    last_login_at        timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_unique UNIQUE (email),
    CONSTRAINT users_email_normalized CHECK (email = lower(btrim(email)) AND email <> ''),
    CONSTRAINT users_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT users_status_valid CHECK (status IN ('invited', 'active', 'disabled')),
    CONSTRAINT users_client_or_superadmin CHECK (client_id IS NOT NULL OR is_superadmin),
    CONSTRAINT users_owner_has_client CHECK (NOT is_client_owner OR client_id IS NOT NULL),
    CONSTRAINT users_active_has_password CHECK (status <> 'active' OR password_hash IS NOT NULL),
    CONSTRAINT users_totp_enabled_has_secret CHECK (NOT totp_enabled OR totp_secret_enc IS NOT NULL),
    CONSTRAINT users_failed_attempts_not_negative CHECK (failed_attempts >= 0)
);

-- Cada cliente tiene un solo titular.
CREATE UNIQUE INDEX users_one_owner_per_client ON users (client_id) WHERE is_client_owner;

CREATE INDEX users_client_id_idx ON users (client_id);

CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Un usuario nunca cambia de cliente. Lo único permitido es asignar cliente a quien no tenía
-- (el superadministrador que pasa a ser titular de su propio cliente).
CREATE FUNCTION users_keep_client() RETURNS trigger
    LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.client_id IS NOT NULL AND NEW.client_id IS DISTINCT FROM OLD.client_id THEN
        RAISE EXCEPTION 'un usuario no puede cambiar de cliente'
            USING ERRCODE = 'integrity_constraint_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_keep_client
    BEFORE UPDATE OF client_id ON users
    FOR EACH ROW EXECUTE FUNCTION users_keep_client();

-- ---------------------------------------------------------------------------------------------
-- Acceso: códigos de recuperación, sesiones, dispositivos y enlaces de un solo uso
-- ---------------------------------------------------------------------------------------------

-- Códigos de recuperación de la verificación en dos pasos. Solo se guarda su hash SHA-256.
CREATE TABLE user_recovery_codes (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash   bytea       NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT user_recovery_codes_hash_unique UNIQUE (code_hash)
);

CREATE INDEX user_recovery_codes_user_id_idx ON user_recovery_codes (user_id);

-- Sesiones abiertas. De la cookie solo se guarda el hash SHA-256 de su valor.
CREATE TABLE sessions (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash    bytea       NOT NULL,
    csrf_token    text        NOT NULL,
    -- Verdadero entre la contraseña correcta y el código de dos pasos: la sesión todavía no
    -- da acceso a nada más que a enviar ese código.
    pending_2fa   boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL,
    ip            inet,
    user_agent    text        NOT NULL DEFAULT '',
    revoked_at    timestamptz,
    CONSTRAINT sessions_token_hash_unique UNIQUE (token_hash)
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- Dispositivos recordados por 90 días: mientras el registro sea válido, en ese navegador no
-- se pide el código de dos pasos.
CREATE TABLE trusted_devices (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash    bytea       NOT NULL,
    label         text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz NOT NULL,
    last_used_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT trusted_devices_token_hash_unique UNIQUE (token_hash)
);

CREATE INDEX trusted_devices_user_id_idx ON trusted_devices (user_id);

-- Navegadores desde los que el usuario ya inició sesión alguna vez. Sirve solo para avisar
-- por correo cuando entra desde uno nuevo; no da ningún acceso.
CREATE TABLE known_devices (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash    bytea       NOT NULL,
    label         text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT known_devices_user_token_unique UNIQUE (user_id, token_hash)
);

-- Enlaces de un solo uso: invitaciones y restablecimiento de contraseña.
CREATE TABLE auth_tokens (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind        text        NOT NULL,
    token_hash  bytea       NOT NULL,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT auth_tokens_kind_valid CHECK (kind IN ('invitation', 'password_reset')),
    CONSTRAINT auth_tokens_token_hash_unique UNIQUE (token_hash)
);

CREATE INDEX auth_tokens_user_id_idx ON auth_tokens (user_id);

-- Intentos de acceso, para los límites por dirección IP y por correo (sección 5.3). No es
-- un dato de ningún cliente: se anota también cuando el correo no existe.
CREATE TABLE login_attempts (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at  timestamptz NOT NULL DEFAULT now(),
    kind        text        NOT NULL,
    email       text        NOT NULL DEFAULT '',
    user_id     uuid        REFERENCES users (id) ON DELETE CASCADE,
    ip          inet,
    success     boolean     NOT NULL,
    CONSTRAINT login_attempts_kind_valid CHECK (kind IN ('password', 'two_factor', 'password_reset_request'))
);

CREATE INDEX login_attempts_ip_idx ON login_attempts (ip, created_at);

CREATE INDEX login_attempts_email_idx ON login_attempts (email, created_at);

-- ---------------------------------------------------------------------------------------------
-- Cola de correo
-- ---------------------------------------------------------------------------------------------

-- Correos por enviar. La API los encola y «konto worker» los envía. Al enviarse, el cuerpo se
-- vacía: trae enlaces de un solo uso que no deben quedarse guardados.
CREATE TABLE email_outbox (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    to_email         text        NOT NULL,
    subject          text        NOT NULL,
    body_html        text        NOT NULL,
    body_text        text        NOT NULL,
    kind             text        NOT NULL,
    status           text        NOT NULL DEFAULT 'pending',
    attempts         integer     NOT NULL DEFAULT 0,
    next_attempt_at  timestamptz NOT NULL DEFAULT now(),
    sent_at          timestamptz,
    error            text        NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT email_outbox_status_valid CHECK (status IN ('pending', 'sent', 'failed'))
);

CREATE INDEX email_outbox_pending_idx ON email_outbox (next_attempt_at) WHERE status = 'pending';

CREATE TRIGGER email_outbox_set_updated_at
    BEFORE UPDATE ON email_outbox
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------------------------
-- Bitácora
-- ---------------------------------------------------------------------------------------------

-- Solo inserción: el rol de la aplicación no tiene UPDATE ni DELETE sobre esta tabla.
-- client_id es nulo en las acciones de plataforma. space_id se liga a los espacios cuando
-- existan (etapa 2); mientras tanto siempre es nulo.
CREATE TABLE audit_log (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid        REFERENCES clients (id),
    space_id    uuid,
    user_id     uuid        REFERENCES users (id),
    action      text        NOT NULL,
    entity      text        NOT NULL DEFAULT '',
    entity_id   uuid,
    before      jsonb,
    after       jsonb,
    ip          inet,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_log_created_at_idx ON audit_log (created_at DESC, id DESC);

CREATE INDEX audit_log_client_id_idx ON audit_log (client_id, created_at DESC);

CREATE INDEX audit_log_user_id_idx ON audit_log (user_id, created_at DESC);

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila (sección 3.4)
-- ---------------------------------------------------------------------------------------------
--
-- Dos alcances:
--   * de cliente:    konto.client_id = '<id>'. Ve solo las filas de ese cliente.
--   * de plataforma: konto.is_superadmin = 'on'. Ve las tablas de plataforma completas.
-- Sin ninguno de los dos, ninguna política deja pasar filas.
--
-- El rol dueño (migraciones, administración por consola y mantenimiento) no está sujeto a
-- estas políticas, porque es el propietario de las tablas.

-- Clientes: cada cliente lee su propia fila; solo la plataforma los crea y modifica.
ALTER TABLE clients ENABLE ROW LEVEL SECURITY;

CREATE POLICY clients_own_row ON clients
    FOR SELECT
    USING (id = konto_client_id());

CREATE POLICY clients_platform ON clients
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

-- Usuarios: los de su cliente, o todos con alcance de plataforma.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;

CREATE POLICY users_client ON users
    USING (client_id = konto_client_id())
    WITH CHECK (client_id = konto_client_id());

CREATE POLICY users_platform ON users
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

-- Tablas de acceso de cada usuario. No llevan client_id: una fila se ve cuando se ve a su
-- usuario, y la tabla users ya aplica su propia política. Así nunca quedan desalineadas.
ALTER TABLE user_recovery_codes ENABLE ROW LEVEL SECURITY;

CREATE POLICY user_recovery_codes_via_user ON user_recovery_codes
    USING (EXISTS (SELECT 1 FROM users WHERE users.id = user_recovery_codes.user_id))
    WITH CHECK (EXISTS (SELECT 1 FROM users WHERE users.id = user_recovery_codes.user_id));

ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;

CREATE POLICY sessions_via_user ON sessions
    USING (EXISTS (SELECT 1 FROM users WHERE users.id = sessions.user_id))
    WITH CHECK (EXISTS (SELECT 1 FROM users WHERE users.id = sessions.user_id));

ALTER TABLE trusted_devices ENABLE ROW LEVEL SECURITY;

CREATE POLICY trusted_devices_via_user ON trusted_devices
    USING (EXISTS (SELECT 1 FROM users WHERE users.id = trusted_devices.user_id))
    WITH CHECK (EXISTS (SELECT 1 FROM users WHERE users.id = trusted_devices.user_id));

ALTER TABLE known_devices ENABLE ROW LEVEL SECURITY;

CREATE POLICY known_devices_via_user ON known_devices
    USING (EXISTS (SELECT 1 FROM users WHERE users.id = known_devices.user_id))
    WITH CHECK (EXISTS (SELECT 1 FROM users WHERE users.id = known_devices.user_id));

ALTER TABLE auth_tokens ENABLE ROW LEVEL SECURITY;

CREATE POLICY auth_tokens_via_user ON auth_tokens
    USING (EXISTS (SELECT 1 FROM users WHERE users.id = auth_tokens.user_id))
    WITH CHECK (EXISTS (SELECT 1 FROM users WHERE users.id = auth_tokens.user_id));

-- Intentos de acceso y cola de correo: solo con alcance de plataforma.
ALTER TABLE login_attempts ENABLE ROW LEVEL SECURITY;

CREATE POLICY login_attempts_platform ON login_attempts
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

ALTER TABLE email_outbox ENABLE ROW LEVEL SECURITY;

CREATE POLICY email_outbox_platform ON email_outbox
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

-- Bitácora: cada cliente lee y escribe la suya. La plataforma solo ve y escribe registros
-- sin espacio (clientes, usuarios y accesos): todo lo financiero pertenece a un espacio, así
-- que el superadministrador no puede leer la bitácora financiera de ningún cliente.
ALTER TABLE audit_log ENABLE ROW LEVEL SECURITY;

CREATE POLICY audit_log_client_read ON audit_log
    FOR SELECT
    USING (client_id = konto_client_id());

CREATE POLICY audit_log_client_insert ON audit_log
    FOR INSERT
    WITH CHECK (client_id = konto_client_id());

CREATE POLICY audit_log_platform_read ON audit_log
    FOR SELECT
    USING (konto_is_superadmin() AND space_id IS NULL);

CREATE POLICY audit_log_platform_insert ON audit_log
    FOR INSERT
    WITH CHECK (konto_is_superadmin() AND space_id IS NULL);

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------
--
-- El rol de la aplicación no es dueño de nada y no puede cambiar el esquema. Recibe solo lo
-- que la API y el worker necesitan.

GRANT SELECT, INSERT, UPDATE ON clients TO {{app_role}};

-- Usuarios: la aplicación no puede escribir la columna is_superadmin, ni al crear ni al
-- modificar. Los superadministradores solo se crean por consola («konto admin»), con el rol
-- dueño. Tampoco puede borrar usuarios.
GRANT SELECT ON users TO {{app_role}};

GRANT INSERT (
    client_id,
    email,
    name,
    password_hash,
    is_client_owner,
    status
) ON users TO {{app_role}};

GRANT UPDATE (
    client_id,
    email,
    name,
    password_hash,
    is_client_owner,
    status,
    totp_secret_enc,
    totp_pending_enc,
    totp_enabled,
    totp_last_step,
    failed_attempts,
    locked_until,
    password_changed_at,
    last_login_at
) ON users TO {{app_role}};

GRANT SELECT, INSERT, UPDATE, DELETE ON user_recovery_codes TO {{app_role}};

GRANT SELECT, INSERT, UPDATE ON sessions TO {{app_role}};

GRANT SELECT, INSERT, UPDATE, DELETE ON trusted_devices TO {{app_role}};

GRANT SELECT, INSERT, UPDATE ON known_devices TO {{app_role}};

GRANT SELECT, INSERT, UPDATE, DELETE ON auth_tokens TO {{app_role}};

-- Intentos de acceso: un intento se anota al llegar (para el límite por dirección IP) y se
-- completa con su resultado después de verificar la contraseña. Nada más se puede modificar.
GRANT SELECT, INSERT ON login_attempts TO {{app_role}};

GRANT UPDATE (
    email,
    user_id,
    success
) ON login_attempts TO {{app_role}};

GRANT SELECT, INSERT, UPDATE ON email_outbox TO {{app_role}};

-- Bitácora: solo lectura e inserción.
GRANT SELECT, INSERT ON audit_log TO {{app_role}};
