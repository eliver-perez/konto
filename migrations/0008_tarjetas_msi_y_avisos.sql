-- Konto — migración 0008: periodos de tarjeta, meses sin intereses, abonos sin cuenta de origen y
-- preferencias de avisos (etapa 5, pasos 6 a 13 del prompt; sección 9 de la especificación).
-- El modelo está en D-060.
--
-- Reglas que quedan en la base, además de en la aplicación:
--
--   * los periodos de una tarjeta no se insertan ni se mueven a mano: los genera y los recalcula
--     la base (konto_ensure_card_periods y konto_recalculate_card_periods); la aplicación solo
--     captura sus datos (saldo al corte, mínimo, pago para no generar intereses, intereses,
--     comisiones y notas), y eso lo hacen el Titular y el Editor;
--   * un periodo, un plan de MSI y lo que apunta a ellos son de la misma tarjeta;
--   * una mensualidad de MSI es un movimiento de tipo «installment»: sale de la tarjeta, va ligada
--     a su plan, a su número y a su periodo, y no lleva categoría; la compra es un gasto ligado al
--     plan, uno por plan;
--   * un pago de tarjeta sin transferencia solo puede ser un abono que entra (pagado desde algo
--     que no se controla en Konto);
--   * cada quien ve y cambia solo sus preferencias de avisos y los avisos que se le mandaron.
--
-- Código de error propio nuevo (sigue a los de la 0007):
--   KT009  la tarjeta no existe o quien llama no tiene el rol necesario en su espacio

-- ---------------------------------------------------------------------------------------------
-- Fechas de los periodos (sección 9.2)
-- ---------------------------------------------------------------------------------------------

-- El primer día del mes de una fecha, corrido shift meses (1 es el siguiente, -1 el anterior).
CREATE FUNCTION konto_month_start(base date, shift integer) RETURNS date
    LANGUAGE sql
    IMMUTABLE
    SET search_path = pg_catalog, pg_temp
    RETURN (date_trunc('month', base::timestamp) + make_interval(months => shift))::date;

-- El día wanted del mes de una fecha, o el último día del mes si el mes es más corto: así se
-- calculan el corte (día 31 en febrero es el 28 o el 29) y el límite de pago de día fijo.
CREATE FUNCTION konto_day_in_month(base date, wanted integer) RETURNS date
    LANGUAGE sql
    IMMUTABLE
    SET search_path = pg_catalog, public, pg_temp
    RETURN konto_month_start(base, 0)
        + least(
            wanted,
            extract(day FROM konto_month_start(base, 1) - 1)::integer
        )
        - 1;

-- Límite de pago de un periodo a partir de su corte: unos días después del corte, o el primer
-- día fijo (o el último del mes, si es más corto) posterior al corte.
CREATE FUNCTION konto_card_due_date(statement_date date, rule text, due_days integer, due_day integer) RETURNS date
    LANGUAGE plpgsql
    IMMUTABLE
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    candidate date;
BEGIN
    IF rule = 'days_after_statement' THEN
        RETURN statement_date + due_days;
    END IF;
    candidate := konto_day_in_month(statement_date, due_day);
    IF candidate <= statement_date THEN
        candidate := konto_day_in_month(konto_month_start(statement_date, 1), due_day);
    END IF;
    RETURN candidate;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Periodos de tarjeta (sección 7.6)
-- ---------------------------------------------------------------------------------------------

-- Periodos de una tarjeta de crédito: del día siguiente al corte anterior hasta el corte, con su
-- límite de pago y los datos de su estado de cuenta. Nacen sin datos (source nulo); al capturar
-- sus datos a mano, source es «manual» (las importaciones de la etapa 6 pondrán «statement»). El
-- estado del periodo se calcula, no se guarda (sección 9.2, D-060).
--
-- La unicidad del corte se revisa al confirmar: el recálculo mueve varios periodos en su lugar y
-- a media sentencia dos pueden compartir fecha.
CREATE TABLE card_periods (
    id                         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id                  uuid        NOT NULL,
    space_id                   uuid        NOT NULL,
    account_id                 uuid        NOT NULL,
    account_kind               text        NOT NULL DEFAULT 'credit_card',
    period_start               date        NOT NULL,
    statement_date             date        NOT NULL,
    due_date                   date        NOT NULL,
    -- Saldo al corte: puede ser negativo (saldo a favor).
    statement_balance_cents    bigint,
    minimum_payment_cents      bigint,
    no_interest_payment_cents  bigint,
    interest_charged_cents     bigint,
    fees_charged_cents         bigint,
    source                     text,
    notes                      text        NOT NULL DEFAULT '',
    created_by                 uuid        REFERENCES users (id),
    updated_by                 uuid        REFERENCES users (id),
    created_at                 timestamptz NOT NULL DEFAULT now(),
    updated_at                 timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT card_periods_account_kind_valid CHECK (account_kind = 'credit_card'),
    CONSTRAINT card_periods_dates_ordered CHECK (period_start <= statement_date AND statement_date < due_date),
    CONSTRAINT card_periods_amounts_valid CHECK (
        (minimum_payment_cents IS NULL OR minimum_payment_cents >= 0)
        AND (no_interest_payment_cents IS NULL OR no_interest_payment_cents >= 0)
        AND (interest_charged_cents IS NULL OR interest_charged_cents >= 0)
        AND (fees_charged_cents IS NULL OR fees_charged_cents >= 0)
    ),
    CONSTRAINT card_periods_source_valid CHECK (source IS NULL OR source IN ('manual', 'statement')),
    CONSTRAINT card_periods_notes_length CHECK (char_length(notes) <= 2000),
    CONSTRAINT card_periods_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT card_periods_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT card_periods_account_kind_fk FOREIGN KEY (account_id, account_kind) REFERENCES accounts (id, kind),
    CONSTRAINT card_periods_one_per_statement UNIQUE (account_id, statement_date) DEFERRABLE INITIALLY DEFERRED,
    -- Para que un movimiento o un plan solo apunte a un periodo de su propia tarjeta.
    CONSTRAINT card_periods_id_account_unique UNIQUE (id, account_id)
);

CREATE INDEX card_periods_due_date_idx ON card_periods (space_id, due_date);

CREATE TRIGGER card_periods_set_updated_at
    BEFORE UPDATE ON card_periods
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER card_periods_set_row_actor
    BEFORE INSERT OR UPDATE ON card_periods
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Clase del candado consultivo que ordena la generación y el recálculo de los periodos de una
-- tarjeta (la 8723 es la de las verificaciones de saldo, D-045).
--
-- Genera los periodos que le faltan a una tarjeta: desde el que contiene el inicio de la cuenta
-- hasta el que contiene la fecha through. Si el inicio se movió antes del primer periodo, agrega
-- los anteriores. Corre como el dueño para que cualquier miembro del espacio (también el Lector,
-- que no inserta nada por su cuenta) vea los periodos al día; quién llama lo fija el alcance. Dos
-- llamadas simultáneas para la misma tarjeta corren una tras otra (candado consultivo).
CREATE FUNCTION konto_ensure_card_periods(target_account uuid, through date) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    card record;
    first_start date;
    first_statement date;
    last_statement date;
    next_statement date;
    previous_statement date;
    created integer := 0;
BEGIN
    SELECT
        a.id,
        a.client_id,
        a.space_id,
        a.opening_date,
        a.statement_day,
        a.payment_due_rule,
        a.payment_due_days,
        a.payment_due_day
    INTO card
    FROM accounts a
    WHERE a.id = target_account
      AND a.kind = 'credit_card'
      AND a.space_id = ANY (konto_spaces_with_role('owner', 'editor', 'viewer'));
    IF NOT FOUND THEN
        RAISE EXCEPTION 'la tarjeta no existe o no es de un espacio del usuario'
            USING ERRCODE = 'KT009';
    END IF;

    PERFORM pg_advisory_xact_lock(8724, hashtext(card.id::text));

    SELECT
        p.period_start,
        p.statement_date
    INTO first_start, first_statement
    FROM card_periods p
    WHERE p.account_id = card.id
    ORDER BY p.statement_date
    LIMIT 1;

    IF first_statement IS NULL THEN
        -- El primer periodo: el que contiene el inicio de la cuenta.
        next_statement := konto_day_in_month(card.opening_date, card.statement_day);
        IF next_statement < card.opening_date THEN
            next_statement := konto_day_in_month(konto_month_start(card.opening_date, 1), card.statement_day);
        END IF;
        previous_statement := konto_day_in_month(konto_month_start(next_statement, -1), card.statement_day);
        INSERT INTO card_periods (
            client_id,
            space_id,
            account_id,
            period_start,
            statement_date,
            due_date
        )
        VALUES (
            card.client_id,
            card.space_id,
            card.id,
            previous_statement + 1,
            next_statement,
            konto_card_due_date(next_statement, card.payment_due_rule, card.payment_due_days, card.payment_due_day)
        );
        first_start := previous_statement + 1;
        first_statement := next_statement;
    END IF;

    -- Hacia atrás, si el inicio de la cuenta quedó antes del primer periodo.
    WHILE first_start > card.opening_date LOOP
        created := created + 1;
        IF created > 1200 THEN
            RAISE EXCEPTION 'demasiados periodos por generar' USING ERRCODE = 'program_limit_exceeded';
        END IF;
        next_statement := first_start - 1;
        previous_statement := konto_day_in_month(konto_month_start(next_statement, -1), card.statement_day);
        INSERT INTO card_periods (
            client_id,
            space_id,
            account_id,
            period_start,
            statement_date,
            due_date
        )
        VALUES (
            card.client_id,
            card.space_id,
            card.id,
            previous_statement + 1,
            next_statement,
            konto_card_due_date(next_statement, card.payment_due_rule, card.payment_due_days, card.payment_due_day)
        );
        first_start := previous_statement + 1;
    END LOOP;

    -- Hacia adelante, hasta el periodo que contiene la fecha pedida.
    SELECT max(p.statement_date)
    INTO last_statement
    FROM card_periods p
    WHERE p.account_id = card.id;
    WHILE last_statement < through LOOP
        created := created + 1;
        IF created > 1200 THEN
            RAISE EXCEPTION 'demasiados periodos por generar' USING ERRCODE = 'program_limit_exceeded';
        END IF;
        next_statement := konto_day_in_month(konto_month_start(last_statement, 1), card.statement_day);
        INSERT INTO card_periods (
            client_id,
            space_id,
            account_id,
            period_start,
            statement_date,
            due_date
        )
        VALUES (
            card.client_id,
            card.space_id,
            card.id,
            last_statement + 1,
            next_statement,
            konto_card_due_date(next_statement, card.payment_due_rule, card.payment_due_days, card.payment_due_day)
        );
        last_statement := next_statement;
    END LOOP;
END;
$$;

-- Recalcula los periodos de una tarjeta cuyo corte no ha pasado (corte ≥ today, la fecha de hoy
-- en la zona del espacio, que manda la aplicación con su reloj) después de cambiar su día de corte
-- o la regla del límite de pago. Los periodos pasados no cambian. Cada periodo conserva su
-- identificador, así que las mensualidades de MSI que apuntan a él siguen ahí, y se mueven al
-- corte nuevo. El primer periodo recalculado va del día siguiente al último corte pasado hasta el
-- primer día de corte nuevo que no sea anterior a hoy. Lo llama el Titular al editar la tarjeta.
-- Devuelve cuántos periodos recalculó.
CREATE FUNCTION konto_recalculate_card_periods(target_account uuid, today date) RETURNS integer
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    card record;
    last_closed date;
    item record;
    start_date date;
    next_statement date;
    changed integer := 0;
BEGIN
    SELECT
        a.id,
        a.statement_day,
        a.payment_due_rule,
        a.payment_due_days,
        a.payment_due_day
    INTO card
    FROM accounts a
    WHERE a.id = target_account
      AND a.kind = 'credit_card'
      AND a.space_id = ANY (konto_spaces_with_role('owner'));
    IF NOT FOUND THEN
        RAISE EXCEPTION 'la tarjeta no existe o quien llama no es Titular de su espacio'
            USING ERRCODE = 'KT009';
    END IF;

    PERFORM pg_advisory_xact_lock(8724, hashtext(card.id::text));

    SELECT max(p.statement_date)
    INTO last_closed
    FROM card_periods p
    WHERE p.account_id = card.id
      AND p.statement_date < today;

    FOR item IN
        SELECT
            p.id,
            p.period_start
        FROM card_periods p
        WHERE p.account_id = card.id
          AND p.statement_date >= today
        ORDER BY p.statement_date
    LOOP
        IF next_statement IS NULL THEN
            start_date := coalesce(last_closed + 1, item.period_start);
            next_statement := konto_day_in_month(today, card.statement_day);
            IF next_statement < today OR next_statement < start_date THEN
                next_statement := konto_day_in_month(konto_month_start(today, 1), card.statement_day);
            END IF;
        ELSE
            start_date := next_statement + 1;
            next_statement := konto_day_in_month(konto_month_start(next_statement, 1), card.statement_day);
        END IF;
        UPDATE card_periods
        SET
            period_start = start_date,
            statement_date = next_statement,
            due_date = konto_card_due_date(next_statement, card.payment_due_rule, card.payment_due_days, card.payment_due_day)
        WHERE id = item.id;
        -- Las mensualidades se cargan en el corte de su periodo.
        UPDATE transactions
        SET date = next_statement
        WHERE card_period_id = item.id
          AND type = 'installment'
          AND date <> next_statement;
        changed := changed + 1;
    END LOOP;
    RETURN changed;
END;
$$;

-- ---------------------------------------------------------------------------------------------
-- Meses sin intereses (sección 9.3)
-- ---------------------------------------------------------------------------------------------

-- Planes de meses sin intereses. La compra misma (descripción, fecha, persona, categoría) es un
-- gasto ligado al plan; el plan guarda lo que hace falta para su calendario: total, meses,
-- mensualidad y el periodo de la primera mensualidad. La mensualidad es el total entre los meses
-- redondeado hacia abajo; la última absorbe la diferencia. El estado se calcula: cancelado
-- (cancelled_at), terminado (ya se cargó la última mensualidad) o activo (D-060). Un plan
-- capturado por error se borra (deleted_at), con su compra y sus mensualidades.
CREATE TABLE installment_plans (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id        uuid        NOT NULL,
    space_id         uuid        NOT NULL,
    account_id       uuid        NOT NULL,
    account_kind     text        NOT NULL DEFAULT 'credit_card',
    total_cents      bigint      NOT NULL,
    months           smallint    NOT NULL,
    monthly_cents    bigint      NOT NULL,
    first_period_id  uuid        NOT NULL,
    cancelled_at     timestamptz,
    deleted_at       timestamptz,
    created_by       uuid        REFERENCES users (id),
    updated_by       uuid        REFERENCES users (id),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT installment_plans_account_kind_valid CHECK (account_kind = 'credit_card'),
    CONSTRAINT installment_plans_months_valid CHECK (months BETWEEN 2 AND 60),
    CONSTRAINT installment_plans_total_positive CHECK (total_cents >= months),
    CONSTRAINT installment_plans_monthly_consistent CHECK (monthly_cents = total_cents / months),
    CONSTRAINT installment_plans_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT installment_plans_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT installment_plans_account_kind_fk FOREIGN KEY (account_id, account_kind) REFERENCES accounts (id, kind),
    CONSTRAINT installment_plans_first_period_fk FOREIGN KEY (first_period_id, account_id)
        REFERENCES card_periods (id, account_id),
    -- Para que la compra y las mensualidades sean de la misma tarjeta que el plan.
    CONSTRAINT installment_plans_id_account_unique UNIQUE (id, account_id)
);

CREATE INDEX installment_plans_account_idx ON installment_plans (account_id) WHERE deleted_at IS NULL;

CREATE TRIGGER installment_plans_set_updated_at
    BEFORE UPDATE ON installment_plans
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER installment_plans_set_row_actor
    BEFORE INSERT OR UPDATE ON installment_plans
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Movimientos: periodos, MSI y abonos sin cuenta de origen
-- ---------------------------------------------------------------------------------------------

ALTER TABLE transactions
    ADD COLUMN card_period_id uuid,
    ADD COLUMN installment_plan_id uuid,
    ADD COLUMN installment_number smallint;

-- El tipo nuevo «installment» es la mensualidad de un plan de MSI: no es gasto ni mueve el saldo
-- (la compra completa ya lo movió); es el calendario de cargos de la tarjeta (D-060).
ALTER TABLE transactions
    DROP CONSTRAINT transactions_type_valid,
    ADD CONSTRAINT transactions_type_valid CHECK (
        type IN ('expense', 'income', 'transfer', 'card_payment', 'adjustment', 'refund', 'installment')
    );

-- Una transferencia siempre tiene transferencia; un pago de tarjeta también, salvo el abono que
-- entra a la tarjeta desde algo que no se controla en Konto (sección 9.2). Ningún otro tipo
-- apunta a una transferencia.
ALTER TABLE transactions
    DROP CONSTRAINT transactions_transfer_by_type,
    ADD CONSTRAINT transactions_transfer_by_type CHECK (
        CASE type
            WHEN 'transfer' THEN transfer_id IS NOT NULL
            WHEN 'card_payment' THEN transfer_id IS NOT NULL OR direction = 'in'
            ELSE transfer_id IS NULL
        END
    );

ALTER TABLE transactions
    ADD CONSTRAINT transactions_installment_valid CHECK (
        (type = 'installment') = (installment_number IS NOT NULL)
        AND (type = 'installment') = (source = 'installment')
        AND (
            type <> 'installment'
            OR (
                installment_plan_id IS NOT NULL
                AND card_period_id IS NOT NULL
                AND installment_number BETWEEN 1 AND 60
                AND direction = 'out'
                AND category_id IS NULL
            )
        )
        AND (installment_plan_id IS NULL OR type IN ('expense', 'installment'))
    ),
    ADD CONSTRAINT transactions_card_period_fk FOREIGN KEY (card_period_id, account_id)
        REFERENCES card_periods (id, account_id),
    ADD CONSTRAINT transactions_installment_plan_fk FOREIGN KEY (installment_plan_id, account_id)
        REFERENCES installment_plans (id, account_id);

-- Un plan tiene una sola compra y cada mensualidad una sola vez.
CREATE UNIQUE INDEX transactions_one_purchase_per_plan ON transactions (installment_plan_id)
    WHERE installment_plan_id IS NOT NULL AND type = 'expense';

CREATE UNIQUE INDEX transactions_one_installment_number ON transactions (installment_plan_id, installment_number)
    WHERE installment_number IS NOT NULL;

CREATE INDEX transactions_card_period_idx ON transactions (card_period_id)
    WHERE card_period_id IS NOT NULL;

-- ---------------------------------------------------------------------------------------------
-- Avisos (secciones 7.9 y 13.2)
-- ---------------------------------------------------------------------------------------------

-- Preferencias de avisos de cada usuario por espacio y tipo. Sin fila, el aviso está activo con
-- sus valores por omisión (D-060). Los avisos de seguridad no están aquí: no se desactivan. Los
-- tipos crecen con las etapas siguientes (topes, recurrentes, resumen semanal, importaciones).
CREATE TABLE notification_prefs (
    client_id    uuid        NOT NULL,
    user_id      uuid        NOT NULL REFERENCES users (id),
    space_id     uuid        NOT NULL,
    kind         text        NOT NULL,
    enabled      boolean     NOT NULL,
    -- Para los avisos de pago: cuántos días antes del límite se avisa.
    days_before  smallint[],
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT notification_prefs_pkey PRIMARY KEY (user_id, space_id, kind),
    CONSTRAINT notification_prefs_kind_valid CHECK (kind IN ('payment_due')),
    CONSTRAINT notification_prefs_days_valid CHECK (
        (kind <> 'payment_due' AND days_before IS NULL)
        OR (
            kind = 'payment_due'
            AND days_before IS NOT NULL
            AND cardinality(days_before) BETWEEN 1 AND 3
            AND array_position(days_before, NULL) IS NULL
            AND 1 <= ALL (days_before)
            AND 15 >= ALL (days_before)
        )
    ),
    CONSTRAINT notification_prefs_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id)
);

CREATE TRIGGER notification_prefs_set_updated_at
    BEFORE UPDATE ON notification_prefs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Avisos de límite de pago ya mandados: uno por periodo, destinatario y umbral (días antes). Evita
-- repetirlos aunque el worker corra varias veces o se reinicie.
CREATE TABLE card_due_alerts_sent (
    client_id       uuid        NOT NULL,
    space_id        uuid        NOT NULL,
    card_period_id  uuid        NOT NULL REFERENCES card_periods (id),
    user_id         uuid        NOT NULL REFERENCES users (id),
    days_before     smallint    NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT card_due_alerts_sent_pkey PRIMARY KEY (card_period_id, user_id, days_before),
    CONSTRAINT card_due_alerts_sent_days_valid CHECK (days_before BETWEEN 1 AND 15),
    CONSTRAINT card_due_alerts_sent_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id)
);

-- Destinatarios posibles del aviso de límite de pago, para el worker (alcance de plataforma):
-- los Titulares y Editores activos de los espacios en uso de clientes activos que tienen alguna
-- tarjeta en uso y no desactivaron el aviso. Solo devuelve identificadores: ningún dato
-- financiero sale al alcance de plataforma. El worker después entra con el alcance de cada
-- destinatario, y ve solo lo que él puede ver (D-060).
CREATE FUNCTION konto_payment_alert_recipients() RETURNS TABLE (client_id uuid, user_id uuid, space_id uuid)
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
      AND (u.is_client_owner OR m.role IN ('owner', 'editor'))
      AND (u.totp_enabled OR NOT (c.require_2fa OR u.is_superadmin))
      AND EXISTS (
          SELECT 1
          FROM accounts a
          WHERE a.space_id = s.id
            AND a.kind = 'credit_card'
            AND a.archived_at IS NULL
      )
      AND NOT EXISTS (
          SELECT 1
          FROM notification_prefs p
          WHERE p.user_id = u.id
            AND p.space_id = s.id
            AND p.kind = 'payment_due'
            AND NOT p.enabled
      )
    ORDER BY
        u.client_id,
        u.id,
        s.id
$$;

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- Periodos: los ve cualquier miembro; sus datos los capturan el Titular y el Editor (son los de
-- un estado de cuenta). Se insertan y se mueven solo desde las funciones de arriba.
ALTER TABLE card_periods ENABLE ROW LEVEL SECURITY;

CREATE POLICY card_periods_member_read ON card_periods
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY card_periods_capture_update ON card_periods
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- Planes de MSI: los ve cualquier miembro y los capturan el Titular y el Editor; el Editor solo
-- cambia (cancela o borra) los que él capturó, igual que sus movimientos.
ALTER TABLE installment_plans ENABLE ROW LEVEL SECURITY;

CREATE POLICY installment_plans_member_read ON installment_plans
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY installment_plans_capture_insert ON installment_plans
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

CREATE POLICY installment_plans_author_update ON installment_plans
    FOR UPDATE
    USING (
        space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
        OR (
            space_id = ANY ((SELECT konto_spaces_with_role('editor'))::uuid[])
            AND created_by = (SELECT konto_user_id())
        )
    )
    WITH CHECK (
        space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[])
        OR (
            space_id = ANY ((SELECT konto_spaces_with_role('editor'))::uuid[])
            AND created_by = (SELECT konto_user_id())
        )
    );

-- Preferencias y avisos mandados: cada quien los suyos, en los espacios donde tiene rol.
ALTER TABLE notification_prefs ENABLE ROW LEVEL SECURITY;

CREATE POLICY notification_prefs_own ON notification_prefs
    FOR ALL
    USING (
        user_id = (SELECT konto_user_id())
        AND client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    )
    WITH CHECK (
        user_id = (SELECT konto_user_id())
        AND client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    );

ALTER TABLE card_due_alerts_sent ENABLE ROW LEVEL SECURITY;

CREATE POLICY card_due_alerts_sent_own_read ON card_due_alerts_sent
    FOR SELECT
    USING (
        user_id = (SELECT konto_user_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    );

CREATE POLICY card_due_alerts_sent_own_insert ON card_due_alerts_sent
    FOR INSERT
    WITH CHECK (
        user_id = (SELECT konto_user_id())
        AND client_id = (SELECT konto_client_id())
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[])
    );

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------

GRANT SELECT ON card_periods TO {{app_role}};

GRANT UPDATE (
    statement_balance_cents,
    minimum_payment_cents,
    no_interest_payment_cents,
    interest_charged_cents,
    fees_charged_cents,
    source,
    notes
) ON card_periods TO {{app_role}};

GRANT SELECT ON installment_plans TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    account_id,
    total_cents,
    months,
    monthly_cents,
    first_period_id
) ON installment_plans TO {{app_role}};

GRANT UPDATE (
    cancelled_at,
    deleted_at
) ON installment_plans TO {{app_role}};

-- La compra y las mensualidades nacen ligadas a su plan y a su periodo; eso no cambia después.
GRANT INSERT (
    card_period_id,
    installment_plan_id,
    installment_number
) ON transactions TO {{app_role}};

GRANT SELECT, INSERT, UPDATE, DELETE ON notification_prefs TO {{app_role}};

GRANT SELECT, INSERT ON card_due_alerts_sent TO {{app_role}};

REVOKE EXECUTE ON FUNCTION konto_ensure_card_periods(uuid, date) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_recalculate_card_periods(uuid, date) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_payment_alert_recipients() FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_ensure_card_periods(uuid, date) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_recalculate_card_periods(uuid, date) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_payment_alert_recipients() TO {{app_role}};
