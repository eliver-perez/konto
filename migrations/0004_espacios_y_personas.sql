-- Konto — migración 0004: espacios, miembros con rol y personas.
--
-- Crea las tablas de la sección 7.2 de la especificación (spaces, space_members y people), la
-- función que da el rol efectivo de un usuario en un espacio (sección 6.2), sus políticas de
-- seguridad por fila y la bitácora por espacio (sección 14).
--
-- Reglas que quedan en la base, además de en la aplicación (D-031):
--
--   * un espacio lo ven solo quienes tienen rol en él; el titular del cliente es Titular de
--     todos los espacios de su cliente, sin necesidad de una fila en space_members;
--   * solo el titular del cliente crea, renombra y archiva espacios, y solo él da o quita el
--     rol Titular; un Titular de espacio administra a los Editores y Lectores, las personas y
--     la zona horaria;
--   * un espacio archivado solo lo ve el titular del cliente;
--   * estas tablas no tienen excepción de plataforma: el superadministrador no ve los espacios
--     de ningún cliente (sección 3.4).

-- ---------------------------------------------------------------------------------------------
-- Apoyo
-- ---------------------------------------------------------------------------------------------

-- Para que otras tablas puedan exigir, con una llave foránea compuesta, que el usuario al que
-- apuntan sea del mismo cliente que la fila.
ALTER TABLE users
    ADD CONSTRAINT users_id_client_unique UNIQUE (id, client_id);

-- Anota quién creó y quién modificó una fila: el usuario del alcance. Lo fija la base, no la
-- aplicación, así que con alcance de usuario no se puede escribir a nombre de otro. Sin
-- alcance de usuario (el rol dueño, por consola) se respeta lo que traiga la fila.
CREATE FUNCTION set_row_actor() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF konto_user_id() IS NOT NULL THEN
        IF TG_OP = 'INSERT' THEN
            NEW.created_by := konto_user_id();
        ELSE
            NEW.created_by := OLD.created_by;
        END IF;
        NEW.updated_by := konto_user_id();
    END IF;
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Espacios
-- ---------------------------------------------------------------------------------------------

-- La moneda base y el umbral de gasto hormiga quedan con su valor por omisión: se usan desde
-- las etapas de movimientos y de análisis.
CREATE TABLE spaces (
    id                           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id                    uuid        NOT NULL REFERENCES clients (id),
    name                         text        NOT NULL,
    base_currency                text        NOT NULL DEFAULT 'MXN',
    timezone                     text        NOT NULL DEFAULT 'America/Monterrey',
    ant_expense_threshold_cents  bigint      NOT NULL DEFAULT 20000,
    -- Nulo mientras el espacio está en uso. Un espacio no se borra: se archiva.
    archived_at                  timestamptz,
    created_by                   uuid        REFERENCES users (id),
    updated_by                   uuid        REFERENCES users (id),
    created_at                   timestamptz NOT NULL DEFAULT now(),
    updated_at                   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT spaces_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT spaces_base_currency_format CHECK (base_currency ~ '^[A-Z]{3}$'),
    CONSTRAINT spaces_timezone_not_blank CHECK (btrim(timezone) <> ''),
    CONSTRAINT spaces_ant_threshold_not_negative CHECK (ant_expense_threshold_cents >= 0),
    -- Para las llaves foráneas compuestas de las tablas del espacio.
    CONSTRAINT spaces_id_client_unique UNIQUE (id, client_id)
);

-- Un cliente no tiene dos espacios en uso con el mismo nombre (sin distinguir mayúsculas).
CREATE UNIQUE INDEX spaces_name_unique ON spaces (client_id, lower(name)) WHERE archived_at IS NULL;

CREATE INDEX spaces_client_id_idx ON spaces (client_id);

CREATE TRIGGER spaces_set_updated_at
    BEFORE UPDATE ON spaces
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER spaces_set_row_actor
    BEFORE INSERT OR UPDATE ON spaces
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Miembros de un espacio
-- ---------------------------------------------------------------------------------------------

-- Rol de un usuario en un espacio. El titular del cliente no necesita fila: es Titular de
-- todos los espacios de su cliente. Las llaves compuestas garantizan que el espacio y el
-- usuario sean del mismo cliente que la fila.
CREATE TABLE space_members (
    space_id    uuid        NOT NULL,
    user_id     uuid        NOT NULL,
    client_id   uuid        NOT NULL,
    role        text        NOT NULL,
    created_by  uuid        REFERENCES users (id),
    updated_by  uuid        REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, user_id),
    CONSTRAINT space_members_role_valid CHECK (role IN ('owner', 'editor', 'viewer')),
    CONSTRAINT space_members_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT space_members_user_fk FOREIGN KEY (user_id, client_id) REFERENCES users (id, client_id)
);

CREATE INDEX space_members_user_id_idx ON space_members (user_id);

CREATE TRIGGER space_members_set_updated_at
    BEFORE UPDATE ON space_members
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER space_members_set_row_actor
    BEFORE INSERT OR UPDATE ON space_members
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Personas
-- ---------------------------------------------------------------------------------------------

-- Personas a las que se atribuyen los movimientos de un espacio. Pueden estar ligadas a un
-- usuario del cliente o no (por ejemplo, un hijo). color es la clave de un color de la paleta
-- de la interfaz, no un valor CSS: la política de seguridad de contenido no admite estilos en
-- línea (D-017).
CREATE TABLE people (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id    uuid        NOT NULL,
    space_id     uuid        NOT NULL,
    name         text        NOT NULL,
    user_id      uuid,
    color        text        NOT NULL,
    -- Nulo mientras la persona está en uso. Una persona no se borra: se archiva.
    archived_at  timestamptz,
    created_by   uuid        REFERENCES users (id),
    updated_by   uuid        REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT people_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT people_color_format CHECK (color ~ '^[a-z]{3,16}$'),
    CONSTRAINT people_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    -- Solo se comprueba cuando hay usuario ligado.
    CONSTRAINT people_user_fk FOREIGN KEY (user_id, client_id) REFERENCES users (id, client_id),
    -- Para las llaves foráneas compuestas de las tablas que apunten a una persona.
    CONSTRAINT people_id_space_unique UNIQUE (id, space_id)
);

-- Un usuario tiene, cuando mucho, una persona en cada espacio.
CREATE UNIQUE INDEX people_user_unique ON people (space_id, user_id) WHERE user_id IS NOT NULL;

-- Un espacio no tiene dos personas en uso con el mismo nombre (sin distinguir mayúsculas).
CREATE UNIQUE INDEX people_name_unique ON people (space_id, lower(name)) WHERE archived_at IS NULL;

CREATE TRIGGER people_set_updated_at
    BEFORE UPDATE ON people
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER people_set_row_actor
    BEFORE INSERT OR UPDATE ON people
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Último espacio usado y bitácora por espacio
-- ---------------------------------------------------------------------------------------------

-- Último espacio que usó cada usuario, para abrirle ese la siguiente vez. Es solo una
-- preferencia: lo que el usuario puede ver lo deciden las políticas de más abajo.
ALTER TABLE users
    ADD COLUMN last_space_id uuid;

ALTER TABLE users
    ADD CONSTRAINT users_last_space_fk FOREIGN KEY (last_space_id, client_id)
        REFERENCES spaces (id, client_id)
        ON DELETE SET NULL (last_space_id);

-- La bitácora ya tenía la columna space_id; ahora se liga a los espacios. Un registro de un
-- espacio lleva siempre el cliente de ese espacio.
ALTER TABLE audit_log
    ADD CONSTRAINT audit_log_space_has_client CHECK (space_id IS NULL OR client_id IS NOT NULL);

ALTER TABLE audit_log
    ADD CONSTRAINT audit_log_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id);

CREATE INDEX audit_log_space_id_idx ON audit_log (space_id, created_at DESC, id DESC) WHERE space_id IS NOT NULL;

-- Cada registro lleva el momento en que se escribió, no el del inicio de su transacción. Una
-- sola operación puede dejar varios registros (agregar a un miembro también crea su persona):
-- con now() todos tendrían la misma hora y saldrían en la bitácora en un orden cualquiera.
ALTER TABLE audit_log
    ALTER COLUMN created_at SET DEFAULT clock_timestamp();

-- ---------------------------------------------------------------------------------------------
-- Rol efectivo en un espacio
-- ---------------------------------------------------------------------------------------------

-- Rol del usuario del alcance en un espacio: 'owner' (Titular), 'editor' o 'viewer' (Lector).
-- Devuelve NULL cuando no tiene ninguno, y entonces las políticas no le dejan ver nada del
-- espacio. Es la única definición del rol efectivo: la usan todas las políticas de las tablas
-- de un espacio y el servicio de autorización de la aplicación (internal/spaces).
--
--   * El usuario tiene que ser del cliente del alcance y estar activo, igual que su cliente.
--   * Si está obligado a tener la verificación en dos pasos (su cliente la exige, o es
--     superadministrador) y no la tiene activa, no tiene rol en ningún espacio hasta que la
--     active (sección 5.4). Es la misma regla de Identity.MustEnableTwoFactor en la aplicación.
--   * El espacio tiene que ser de ese cliente.
--   * El titular del cliente es siempre Titular. Los demás tienen el rol de space_members.
--   * En un espacio archivado solo conserva su rol el titular del cliente.
--
-- Es SECURITY DEFINER porque lee tablas a las que el propio usuario no llega completo (y para
-- que las políticas que la llaman no se llamen a sí mismas). Solo recibe el identificador del
-- espacio: de quién se pregunta lo fija el alcance, no un parámetro.
CREATE FUNCTION konto_space_role(target_space uuid) RETURNS text
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    RETURN (
        SELECT
            CASE
                WHEN u.is_client_owner THEN 'owner'
                WHEN s.archived_at IS NOT NULL THEN NULL
                ELSE (
                    SELECT m.role
                    FROM space_members m
                    WHERE m.space_id = s.id
                      AND m.user_id = u.id
                )
            END
        FROM users u
        JOIN clients c ON c.id = u.client_id
        JOIN spaces s ON s.client_id = u.client_id
        WHERE u.id = konto_user_id()
          AND u.client_id = konto_client_id()
          AND u.status = 'active'
          AND c.status = 'active'
          AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
          AND s.id = target_space
    );

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- Espacios: los ve quien tiene rol en ellos. Los crea el titular del cliente, en su cliente.
-- Los modifica quien es Titular del espacio; el disparador de abajo reserva el nombre y el
-- archivado al titular del cliente. No se borran.
--
-- Al crear un espacio la aplicación genera el identificador y no usa RETURNING: la política
-- de lectura pregunta por el rol con konto_space_role, que todavía no ve la fila que la misma
-- sentencia está insertando.
ALTER TABLE spaces ENABLE ROW LEVEL SECURITY;

CREATE POLICY spaces_member_read ON spaces
    FOR SELECT
    USING (konto_space_role(id) IS NOT NULL);

CREATE POLICY spaces_client_owner_insert ON spaces
    FOR INSERT
    WITH CHECK (
        client_id = konto_client_id()
        AND konto_is_client_owner()
    );

CREATE POLICY spaces_owner_update ON spaces
    FOR UPDATE
    USING (konto_space_role(id) = 'owner')
    WITH CHECK (konto_space_role(id) = 'owner');

-- Renombrar y archivar (o restaurar) un espacio es cosa del titular del cliente (sección
-- 15.3, configuración del cliente). Un Titular de espacio cambia lo demás, como la zona
-- horaria. Las políticas no pueden comparar el valor anterior con el nuevo, así que lo hace
-- este disparador. Deja pasar a quien no está sujeto a la seguridad por fila (el rol dueño).
-- Fija su search_path por lo mismo que users_guard_identity (migración 0002).
CREATE FUNCTION spaces_guard_client_owner_fields() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NOT row_security_active('public.spaces'::regclass) OR konto_is_client_owner() THEN
        RETURN NEW;
    END IF;
    IF NEW.name IS DISTINCT FROM OLD.name
        OR NEW.archived_at IS DISTINCT FROM OLD.archived_at
    THEN
        RAISE EXCEPTION 'solo el titular del cliente puede renombrar o archivar un espacio'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER spaces_guard_client_owner_fields
    BEFORE UPDATE ON spaces
    FOR EACH ROW EXECUTE FUNCTION spaces_guard_client_owner_fields();

-- Miembros: la lista completa la ve el Titular del espacio; cada quien ve su propia fila.
-- Agregar, cambiar o quitar miembros es del Titular del espacio, pero las filas con el rol
-- Titular (antes o después del cambio) solo las toca el titular del cliente (sección 6.2: «el
-- titular del cliente puede dar el rol Titular de un espacio a otro usuario de su cliente»).
ALTER TABLE space_members ENABLE ROW LEVEL SECURITY;

CREATE POLICY space_members_read ON space_members
    FOR SELECT
    USING (
        konto_space_role(space_id) = 'owner'
        OR (
            user_id = konto_user_id()
            AND konto_space_role(space_id) IS NOT NULL
        )
    );

CREATE POLICY space_members_owner_insert ON space_members
    FOR INSERT
    WITH CHECK (
        konto_space_role(space_id) = 'owner'
        AND (role <> 'owner' OR konto_is_client_owner())
    );

CREATE POLICY space_members_owner_update ON space_members
    FOR UPDATE
    USING (
        konto_space_role(space_id) = 'owner'
        AND (role <> 'owner' OR konto_is_client_owner())
    )
    WITH CHECK (
        konto_space_role(space_id) = 'owner'
        AND (role <> 'owner' OR konto_is_client_owner())
    );

CREATE POLICY space_members_owner_delete ON space_members
    FOR DELETE
    USING (
        konto_space_role(space_id) = 'owner'
        AND (role <> 'owner' OR konto_is_client_owner())
    );

-- Personas: las ve cualquier miembro del espacio; las administra el Titular. No se borran.
ALTER TABLE people ENABLE ROW LEVEL SECURITY;

CREATE POLICY people_member_read ON people
    FOR SELECT
    USING (konto_space_role(space_id) IS NOT NULL);

CREATE POLICY people_owner_insert ON people
    FOR INSERT
    WITH CHECK (konto_space_role(space_id) = 'owner');

CREATE POLICY people_owner_update ON people
    FOR UPDATE
    USING (konto_space_role(space_id) = 'owner')
    WITH CHECK (konto_space_role(space_id) = 'owner');

-- Bitácora. Con alcance de usuario cada quien escribe sus propios registros: los que no son
-- de un espacio (su cuenta y su cliente), como hasta ahora, y los de un espacio donde tiene
-- rol. La bitácora de un espacio la lee su Titular (sección 6.2). La plataforma sigue viendo
-- solo los registros sin espacio.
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
    );

CREATE POLICY audit_log_space_owner_read ON audit_log
    FOR SELECT
    USING (
        space_id IS NOT NULL
        AND client_id = konto_client_id()
        AND konto_space_role(space_id) = 'owner'
    );

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------
--
-- Por columna, para que ni un Titular pueda mover un espacio, un miembro o una persona a otro
-- cliente o a otro espacio. created_by y updated_by no se conceden: los fija set_row_actor.

GRANT SELECT ON spaces TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    name,
    timezone
) ON spaces TO {{app_role}};

GRANT UPDATE (
    name,
    timezone,
    archived_at
) ON spaces TO {{app_role}};

GRANT SELECT, DELETE ON space_members TO {{app_role}};

GRANT INSERT (
    space_id,
    user_id,
    client_id,
    role
) ON space_members TO {{app_role}};

GRANT UPDATE (
    role
) ON space_members TO {{app_role}};

GRANT SELECT ON people TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    name,
    user_id,
    color
) ON people TO {{app_role}};

GRANT UPDATE (
    name,
    user_id,
    color,
    archived_at
) ON people TO {{app_role}};

-- Bitácora: el rol de la aplicación escribe el contenido de un registro, pero no su
-- identificador ni su fecha, que los pone la base. Así ni un error de programación ni una
-- consulta a mano con ese rol dejan un registro con una fecha que no es la suya. Hasta ahora
-- el permiso de inserción era de la tabla completa (migración 0001).
REVOKE INSERT ON audit_log FROM {{app_role}};

GRANT INSERT (
    client_id,
    space_id,
    user_id,
    action,
    entity,
    entity_id,
    before,
    after,
    ip
) ON audit_log TO {{app_role}};

-- Cada usuario guarda su último espacio en su propia fila (la política de users solo le deja
-- la suya).
GRANT UPDATE (
    last_space_id
) ON users TO {{app_role}};

REVOKE EXECUTE ON FUNCTION konto_space_role(uuid) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_space_role(uuid) TO {{app_role}};
