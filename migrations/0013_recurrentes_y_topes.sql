-- Konto — migración 0013: cargos recurrentes, topes por categoría y los avisos que faltaban
-- (etapa 8, pasos 9 a 16 del prompt; secciones 7.9, 12 y 13 de la especificación). Las
-- decisiones de diseño están en D-081.
--
-- Reglas que quedan en la base, además de en la aplicación:
--
--   * una serie recurrente es de un espacio; la detectada es de un comercio (merchant_key) en una
--     cuenta, y hay una sola por comercio y cuenta: la ignorada se queda para no volver a
--     sugerirla. La manual (renta, colegiaturas) nace confirmada y puede no tener cuenta;
--   * los movimientos de una serie no se marcan: son los gastos vivos de su comercio y su cuenta
--     (D-081), así que una corrección del comercio o de la cuenta se refleja sola;
--   * un tope es de una categoría de gasto del espacio, uno por categoría; no se borra: se apaga;
--   * los avisos mandados (tope, recurrente y resumen semanal) quedan anotados por destinatario,
--     para no repetirlos aunque el worker corra varias veces;
--   * la Titular configura topes y series; cualquier miembro los ve.

-- ---------------------------------------------------------------------------------------------
-- Umbral de gasto hormiga (sección 12.3)
-- ---------------------------------------------------------------------------------------------

-- La columna existe desde la migración 0004 con su valor por omisión ($200); ahora la Titular
-- la cambia desde la configuración del espacio (la política spaces_owner_update ya lo limita a
-- ella).
GRANT UPDATE (
    ant_expense_threshold_cents
) ON spaces TO {{app_role}};

-- ---------------------------------------------------------------------------------------------
-- Series de cargos recurrentes (sección 12.2)
-- ---------------------------------------------------------------------------------------------

CREATE TABLE recurring_series (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id             uuid        NOT NULL,
    space_id              uuid        NOT NULL,
    -- Comercio normalizado (sección 12.1). Vacío solo en una serie manual sin comercio.
    merchant_key          text        NOT NULL DEFAULT '',
    -- Cuenta de la que salen los cargos. Una serie manual puede no tenerla todavía.
    account_id            uuid,
    frequency             text        NOT NULL,
    -- Importe típico (la mediana de los cargos) y el del último cargo, en la moneda de la cuenta
    -- (la base del espacio si no hay cuenta).
    typical_amount_cents  bigint      NOT NULL,
    last_amount_cents     bigint,
    -- Fecha del primer cargo que se le conoce: una serie que empezó en los últimos tres meses
    -- es «nueva» en el tablero de fugas (sección 12.4).
    first_date            date,
    last_date             date,
    next_expected_date    date,
    -- Cuántos cargos de los últimos 13 meses forman la serie (cero en una manual sin historial).
    charge_count          integer     NOT NULL DEFAULT 0,
    status                text        NOT NULL,
    source                text        NOT NULL,
    category_id           uuid,
    -- Siempre «expense»: sirve para que la llave foránea exija una categoría de gasto.
    category_kind         text        NOT NULL DEFAULT 'expense',
    -- Nombre con el que se muestra (el comercio renombrado por el usuario).
    name                  text        NOT NULL DEFAULT '',
    -- Cuándo cambió de estado por última vez (confirmar, ignorar, terminar o volver).
    status_changed_at     timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT recurring_series_frequency_valid CHECK (
        frequency IN ('weekly', 'biweekly', 'monthly', 'bimonthly', 'quarterly', 'yearly')
    ),
    CONSTRAINT recurring_series_status_valid CHECK (status IN ('suggested', 'confirmed', 'ignored', 'ended')),
    CONSTRAINT recurring_series_source_valid CHECK (source IN ('detected', 'manual')),
    CONSTRAINT recurring_series_typical_valid CHECK (
        typical_amount_cents > 0
        AND typical_amount_cents <= 1000000000000
    ),
    CONSTRAINT recurring_series_last_valid CHECK (last_amount_cents IS NULL OR last_amount_cents > 0),
    CONSTRAINT recurring_series_count_valid CHECK (charge_count >= 0),
    CONSTRAINT recurring_series_category_kind_valid CHECK (category_kind = 'expense'),
    CONSTRAINT recurring_series_name_length CHECK (char_length(name) <= 100),
    CONSTRAINT recurring_series_merchant_length CHECK (char_length(merchant_key) <= 200),
    -- Una detectada es siempre de un comercio y una cuenta. Una manual nace confirmada: no se
    -- sugiere ni se ignora.
    CONSTRAINT recurring_series_detected_has_merchant CHECK (
        source <> 'detected'
        OR (merchant_key <> '' AND account_id IS NOT NULL)
    ),
    CONSTRAINT recurring_series_manual_status CHECK (source <> 'manual' OR status IN ('confirmed', 'ended')),
    -- Para confirmarla hace falta su nombre (sección 12.2: se confirma con nombre y categoría).
    CONSTRAINT recurring_series_confirmed_named CHECK (status <> 'confirmed' OR btrim(name) <> ''),
    CONSTRAINT recurring_series_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT recurring_series_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT recurring_series_category_fk FOREIGN KEY (category_id, space_id, category_kind)
        REFERENCES categories (id, space_id, kind),
    CONSTRAINT recurring_series_id_space_unique UNIQUE (id, space_id)
);

-- Una sola serie detectada por comercio y cuenta: la detección la actualiza en lugar de crear
-- otra, y la ignorada sigue ahí para no volver a sugerirse.
CREATE UNIQUE INDEX recurring_series_detected_unique ON recurring_series (space_id, account_id, merchant_key)
    WHERE source = 'detected';

CREATE INDEX recurring_series_space_status_idx ON recurring_series (space_id, status);

CREATE TRIGGER recurring_series_set_updated_at
    BEFORE UPDATE ON recurring_series
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------------------------
-- Topes mensuales por categoría (sección 13.1)
-- ---------------------------------------------------------------------------------------------

CREATE TABLE budgets (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id            uuid        NOT NULL,
    space_id             uuid        NOT NULL,
    -- Categoría de gasto; el tope incluye sus subcategorías.
    category_id          uuid        NOT NULL,
    category_kind        text        NOT NULL DEFAULT 'expense',
    -- Tope del mes en la moneda base del espacio.
    monthly_limit_cents  bigint      NOT NULL,
    -- Porcentaje del primer aviso (el segundo es al 100 %).
    alert_at_percent     smallint    NOT NULL DEFAULT 80,
    -- Un tope no se borra: se apaga, y se vuelve a prender con la misma fila.
    active               boolean     NOT NULL DEFAULT true,
    created_by           uuid        REFERENCES users (id),
    updated_by           uuid        REFERENCES users (id),
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT budgets_limit_valid CHECK (
        monthly_limit_cents > 0
        AND monthly_limit_cents <= 1000000000000
    ),
    CONSTRAINT budgets_alert_percent_valid CHECK (alert_at_percent BETWEEN 1 AND 99),
    CONSTRAINT budgets_category_kind_valid CHECK (category_kind = 'expense'),
    CONSTRAINT budgets_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT budgets_category_fk FOREIGN KEY (category_id, space_id, category_kind)
        REFERENCES categories (id, space_id, kind),
    CONSTRAINT budgets_category_unique UNIQUE (space_id, category_id),
    CONSTRAINT budgets_id_space_unique UNIQUE (id, space_id)
);

CREATE TRIGGER budgets_set_updated_at
    BEFORE UPDATE ON budgets
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER budgets_set_row_actor
    BEFORE INSERT OR UPDATE ON budgets
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Avisos ya mandados (sección 13.2)
-- ---------------------------------------------------------------------------------------------

-- Avisos de tope: uno por tope, destinatario, mes y umbral (el porcentaje configurado o 100).
-- La especificación los anota por tope; aquí también por destinatario, porque cada Titular
-- recibe el suyo con su propio alcance (D-081).
CREATE TABLE budget_alerts_sent (
    client_id   uuid        NOT NULL,
    space_id    uuid        NOT NULL,
    budget_id   uuid        NOT NULL,
    user_id     uuid        NOT NULL REFERENCES users (id),
    -- Primer día del mes del aviso.
    month       date        NOT NULL,
    threshold   smallint    NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT budget_alerts_sent_pkey PRIMARY KEY (budget_id, user_id, month, threshold),
    CONSTRAINT budget_alerts_sent_threshold_valid CHECK (threshold BETWEEN 1 AND 100),
    CONSTRAINT budget_alerts_sent_month_valid CHECK (extract(day FROM month) = 1),
    CONSTRAINT budget_alerts_sent_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT budget_alerts_sent_budget_fk FOREIGN KEY (budget_id, space_id) REFERENCES budgets (id, space_id)
);

-- Avisos de una serie recurrente: nueva, subió de precio o no llegó. Uno por serie,
-- destinatario, tipo y fecha de referencia (la del cargo que subió o la del cargo esperado).
CREATE TABLE recurring_alerts_sent (
    client_id       uuid        NOT NULL,
    space_id        uuid        NOT NULL,
    series_id       uuid        NOT NULL,
    user_id         uuid        NOT NULL REFERENCES users (id),
    kind            text        NOT NULL,
    reference_date  date        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT recurring_alerts_sent_pkey PRIMARY KEY (series_id, user_id, kind, reference_date),
    CONSTRAINT recurring_alerts_sent_kind_valid CHECK (kind IN ('new', 'price_up', 'missing')),
    CONSTRAINT recurring_alerts_sent_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT recurring_alerts_sent_series_fk FOREIGN KEY (series_id, space_id)
        REFERENCES recurring_series (id, space_id)
);

-- Resúmenes semanales mandados: uno por destinatario, espacio y semana (el lunes que la abre).
CREATE TABLE weekly_summaries_sent (
    client_id   uuid        NOT NULL,
    space_id    uuid        NOT NULL,
    user_id     uuid        NOT NULL REFERENCES users (id),
    week_start  date        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT weekly_summaries_sent_pkey PRIMARY KEY (user_id, space_id, week_start),
    CONSTRAINT weekly_summaries_sent_monday CHECK (extract(isodow FROM week_start) = 1),
    CONSTRAINT weekly_summaries_sent_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id)
);

-- Los tipos de aviso nuevos que cada usuario activa o desactiva por espacio.
ALTER TABLE notification_prefs
    DROP CONSTRAINT notification_prefs_kind_valid;

ALTER TABLE notification_prefs
    ADD CONSTRAINT notification_prefs_kind_valid CHECK (
        kind IN ('payment_due', 'budget', 'recurring', 'weekly_summary')
    );

-- ---------------------------------------------------------------------------------------------
-- Funciones del worker (alcance de plataforma)
-- ---------------------------------------------------------------------------------------------

-- Igual que konto_payment_alert_recipients (migración 0008): solo devuelven identificadores. El
-- worker entra después con el alcance de cada destinatario y ve solo lo que él puede ver.

-- Un Titular de cada espacio en uso, para correr la detección de recurrentes con su alcance:
-- el titular del cliente si puede entrar y, si no, el primer Titular por rol que pueda. La
-- detección solo escribe series sugeridas del espacio; no queda a nombre de nadie.
CREATE FUNCTION konto_recurring_detection_targets() RETURNS TABLE (client_id uuid, user_id uuid, space_id uuid)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT DISTINCT ON (s.id)
        u.client_id,
        u.id,
        s.id
    FROM spaces s
    JOIN clients c
        ON c.id = s.client_id
    JOIN users u
        ON u.client_id = s.client_id
    LEFT JOIN space_members m
        ON m.space_id = s.id
        AND m.user_id = u.id
    WHERE konto_is_superadmin()
      AND c.status = 'active'
      AND s.archived_at IS NULL
      AND u.status = 'active'
      AND (u.is_client_owner OR m.role = 'owner')
      AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
    ORDER BY
        s.id,
        u.is_client_owner DESC,
        u.id
$$;

-- Titulares activos de los espacios en uso que tienen algún tope encendido y no apagaron el
-- aviso de topes.
CREATE FUNCTION konto_budget_alert_recipients() RETURNS TABLE (client_id uuid, user_id uuid, space_id uuid)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT
        u.client_id,
        u.id,
        s.id
    FROM users u
    JOIN clients c
        ON c.id = u.client_id
    JOIN spaces s
        ON s.client_id = u.client_id
    LEFT JOIN space_members m
        ON m.space_id = s.id
        AND m.user_id = u.id
    WHERE konto_is_superadmin()
      AND u.status = 'active'
      AND c.status = 'active'
      AND s.archived_at IS NULL
      AND (u.is_client_owner OR m.role = 'owner')
      AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
      AND EXISTS (
          SELECT 1
          FROM budgets b
          WHERE b.space_id = s.id
            AND b.active
      )
      AND NOT EXISTS (
          SELECT 1
          FROM notification_prefs p
          WHERE p.user_id = u.id
            AND p.space_id = s.id
            AND p.kind = 'budget'
            AND NOT p.enabled
      )
    ORDER BY
        u.client_id,
        u.id,
        s.id
$$;

-- Titulares activos de los espacios en uso con alguna serie sugerida o confirmada que no
-- apagaron el aviso de recurrentes.
CREATE FUNCTION konto_recurring_alert_recipients() RETURNS TABLE (client_id uuid, user_id uuid, space_id uuid)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT
        u.client_id,
        u.id,
        s.id
    FROM users u
    JOIN clients c
        ON c.id = u.client_id
    JOIN spaces s
        ON s.client_id = u.client_id
    LEFT JOIN space_members m
        ON m.space_id = s.id
        AND m.user_id = u.id
    WHERE konto_is_superadmin()
      AND u.status = 'active'
      AND c.status = 'active'
      AND s.archived_at IS NULL
      AND (u.is_client_owner OR m.role = 'owner')
      AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
      AND EXISTS (
          SELECT 1
          FROM recurring_series r
          WHERE r.space_id = s.id
            AND r.status IN ('suggested', 'confirmed')
      )
      AND NOT EXISTS (
          SELECT 1
          FROM notification_prefs p
          WHERE p.user_id = u.id
            AND p.space_id = s.id
            AND p.kind = 'recurring'
            AND NOT p.enabled
      )
    ORDER BY
        u.client_id,
        u.id,
        s.id
$$;

-- Destinatarios del resumen semanal: los Titulares que no lo apagaron y los Editores que lo
-- encendieron (sección 13.2: opcional para editores; sin fila, el Editor no lo recibe).
CREATE FUNCTION konto_weekly_summary_recipients() RETURNS TABLE (client_id uuid, user_id uuid, space_id uuid)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
    SELECT
        u.client_id,
        u.id,
        s.id
    FROM users u
    JOIN clients c
        ON c.id = u.client_id
    JOIN spaces s
        ON s.client_id = u.client_id
    LEFT JOIN space_members m
        ON m.space_id = s.id
        AND m.user_id = u.id
    LEFT JOIN notification_prefs p
        ON p.user_id = u.id
        AND p.space_id = s.id
        AND p.kind = 'weekly_summary'
    WHERE konto_is_superadmin()
      AND u.status = 'active'
      AND c.status = 'active'
      AND s.archived_at IS NULL
      AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
      AND (
          ((u.is_client_owner OR m.role = 'owner') AND coalesce(p.enabled, true))
          OR (NOT u.is_client_owner AND m.role = 'editor' AND coalesce(p.enabled, false))
      )
    ORDER BY
        u.client_id,
        u.id,
        s.id
$$;

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- Series: las ve cualquier miembro; las da de alta y las cambia la Titular (confirmar, ignorar,
-- terminar, alta manual). La detección del worker entra con el alcance de un Titular.
ALTER TABLE recurring_series ENABLE ROW LEVEL SECURITY;

CREATE POLICY recurring_series_member_read ON recurring_series
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY recurring_series_owner_insert ON recurring_series
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
    );

CREATE POLICY recurring_series_owner_update ON recurring_series
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

-- Topes: los ve cualquier miembro y los configura la Titular (sección 6.2).
ALTER TABLE budgets ENABLE ROW LEVEL SECURITY;

CREATE POLICY budgets_member_read ON budgets
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY budgets_owner_insert ON budgets
    FOR INSERT
    WITH CHECK (
        client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
    );

CREATE POLICY budgets_owner_update ON budgets
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

-- Avisos mandados: cada quien ve y anota los suyos, en los espacios donde el aviso le toca
-- (topes y recurrentes, Titulares; resumen semanal, Titulares y Editores).
ALTER TABLE budget_alerts_sent ENABLE ROW LEVEL SECURITY;

CREATE POLICY budget_alerts_sent_own_read ON budget_alerts_sent
    FOR SELECT
    USING (
        user_id = (SELECT konto_user_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    );

CREATE POLICY budget_alerts_sent_own_insert ON budget_alerts_sent
    FOR INSERT
    WITH CHECK (
        user_id = (SELECT konto_user_id())
        AND client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
    );

ALTER TABLE recurring_alerts_sent ENABLE ROW LEVEL SECURITY;

CREATE POLICY recurring_alerts_sent_own_read ON recurring_alerts_sent
    FOR SELECT
    USING (
        user_id = (SELECT konto_user_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    );

CREATE POLICY recurring_alerts_sent_own_insert ON recurring_alerts_sent
    FOR INSERT
    WITH CHECK (
        user_id = (SELECT konto_user_id())
        AND client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
    );

ALTER TABLE weekly_summaries_sent ENABLE ROW LEVEL SECURITY;

CREATE POLICY weekly_summaries_sent_own_read ON weekly_summaries_sent
    FOR SELECT
    USING (
        user_id = (SELECT konto_user_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    );

CREATE POLICY weekly_summaries_sent_own_insert ON weekly_summaries_sent
    FOR INSERT
    WITH CHECK (
        user_id = (SELECT konto_user_id())
        AND client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

GRANT SELECT ON recurring_series TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    merchant_key,
    account_id,
    frequency,
    typical_amount_cents,
    last_amount_cents,
    first_date,
    last_date,
    next_expected_date,
    charge_count,
    status,
    source,
    category_id,
    name,
    status_changed_at
) ON recurring_series TO {{app_role}};

-- El comercio, el origen y el espacio de una serie no cambian.
GRANT UPDATE (
    account_id,
    frequency,
    typical_amount_cents,
    last_amount_cents,
    first_date,
    last_date,
    next_expected_date,
    charge_count,
    status,
    category_id,
    name,
    status_changed_at
) ON recurring_series TO {{app_role}};

GRANT SELECT ON budgets TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    category_id,
    monthly_limit_cents,
    alert_at_percent,
    active
) ON budgets TO {{app_role}};

-- La categoría de un tope no cambia: para otra categoría, otro tope.
GRANT UPDATE (
    monthly_limit_cents,
    alert_at_percent,
    active
) ON budgets TO {{app_role}};

GRANT SELECT, INSERT ON budget_alerts_sent TO {{app_role}};

GRANT SELECT, INSERT ON recurring_alerts_sent TO {{app_role}};

GRANT SELECT, INSERT ON weekly_summaries_sent TO {{app_role}};

REVOKE EXECUTE ON FUNCTION konto_recurring_detection_targets() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_budget_alert_recipients() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_recurring_alert_recipients() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_weekly_summary_recipients() FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_recurring_detection_targets() TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_budget_alert_recipients() TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_recurring_alert_recipients() TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_weekly_summary_recipients() TO {{app_role}};
