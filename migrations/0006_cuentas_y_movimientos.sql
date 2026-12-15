-- Konto — migración 0006: catálogos, cuentas, tarjetas, categorías, movimientos e ingresos.
--
-- Crea las tablas de las secciones 7.3 a 7.5 de la especificación, sus reglas de seguridad por
-- fila y los datos iniciales de cada espacio (sección 7.10). Las decisiones están en D-037.
--
-- Reglas que quedan en la base, además de en la aplicación:
--
--   * todo lo de un espacio lo ve cualquiera con rol en él; las cuentas, tarjetas, categorías,
--     reglas, fuentes de ingreso y tipos de cambio los administra su Titular (sección 6.2);
--   * los movimientos los capturan el Titular y el Editor; el Editor solo cambia o borra los que
--     él capturó (created_by); nadie los borra físicamente: se marcan con deleted_at;
--   * una cuenta, una categoría, una persona, una fuente de ingreso o una transferencia que usa
--     un movimiento son siempre de su mismo espacio (llaves foráneas compuestas), y un plástico
--     es de la misma cuenta del movimiento;
--   * la categoría de un movimiento es del tipo que le corresponde (de gasto o de ingreso);
--   * las dos patas de una transferencia existen juntas, una sale y otra entra, en cuentas
--     distintas, y se borran juntas;
--   * los catálogos de bancos y monedas los lee cualquier sesión y los cambia la plataforma.

-- ---------------------------------------------------------------------------------------------
-- Apoyo
-- ---------------------------------------------------------------------------------------------

-- Espacios del cliente del alcance donde el usuario del alcance tiene alguno de los roles
-- pedidos, según konto_space_role (la única definición del rol, D-031).
--
-- Las políticas la llaman envuelta en un SELECT, «space_id = ANY ((SELECT
-- konto_spaces_with_role(…))::uuid[])»: así la base la calcula una sola vez por consulta
-- (InitPlan) en lugar de llamar a konto_space_role por cada fila (medición en D-037). La
-- conversión a uuid[] hace falta para que ANY reciba un arreglo y no una subconsulta.
CREATE FUNCTION konto_spaces_with_role(VARIADIC roles text[]) RETURNS uuid[]
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    RETURN ARRAY(
        SELECT s.id
        FROM spaces s
        WHERE s.client_id = konto_client_id()
          AND konto_space_role(s.id) = ANY (roles)
    );

-- ---------------------------------------------------------------------------------------------
-- Catálogos globales (sección 7.3)
-- ---------------------------------------------------------------------------------------------

-- Monedas. Los importes de Konto siempre se guardan en centésimas de la unidad («centavos»);
-- decimals solo dice cuántos decimales se muestran (0 o 2).
CREATE TABLE currencies (
    code        text        PRIMARY KEY,
    name        text        NOT NULL,
    symbol      text        NOT NULL,
    decimals    smallint    NOT NULL DEFAULT 2,
    -- Una moneda inactiva no se ofrece para cuentas ni movimientos nuevos.
    active      boolean     NOT NULL DEFAULT true,
    sort_order  integer     NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT currencies_code_format CHECK (code ~ '^[A-Z]{3}$'),
    CONSTRAINT currencies_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT currencies_symbol_not_blank CHECK (btrim(symbol) <> ''),
    CONSTRAINT currencies_decimals_valid CHECK (decimals IN (0, 2))
);

CREATE TRIGGER currencies_set_updated_at
    BEFORE UPDATE ON currencies
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO currencies (
    code,
    name,
    symbol,
    decimals,
    sort_order
)
VALUES
    ('MXN', 'Peso mexicano', '$', 2, 10),
    ('USD', 'Dólar estadounidense', 'US$', 2, 20),
    ('EUR', 'Euro', '€', 2, 30),
    ('CAD', 'Dólar canadiense', 'CA$', 2, 40);

-- La moneda base de cada espacio es una del catálogo.
ALTER TABLE spaces
    ADD CONSTRAINT spaces_base_currency_fk FOREIGN KEY (base_currency) REFERENCES currencies (code);

-- Bancos. «Otro» no es una fila: al dar de alta una cuenta se deja el banco vacío y se escribe
-- el nombre en bank_other_name (D-037).
CREATE TABLE banks (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text        NOT NULL,
    short_name  text        NOT NULL,
    -- Un banco inactivo no se ofrece para cuentas nuevas; las que ya lo usan lo conservan.
    active      boolean     NOT NULL DEFAULT true,
    sort_order  integer     NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT banks_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT banks_short_name_not_blank CHECK (btrim(short_name) <> '')
);

CREATE UNIQUE INDEX banks_name_unique ON banks (lower(name));

CREATE TRIGGER banks_set_updated_at
    BEFORE UPDATE ON banks
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO banks (
    name,
    short_name,
    sort_order
)
VALUES
    ('BBVA México', 'BBVA', 10),
    ('Banorte', 'Banorte', 20),
    ('Santander', 'Santander', 30),
    ('Banamex', 'Banamex', 40),
    ('HSBC', 'HSBC', 50),
    ('Scotiabank', 'Scotiabank', 60),
    ('Inbursa', 'Inbursa', 70),
    ('Banco Azteca', 'Azteca', 80),
    ('BanCoppel', 'BanCoppel', 90),
    ('Banregio', 'Banregio', 100),
    ('Hey Banco', 'Hey', 110),
    ('BanBajío', 'BanBajío', 120),
    ('Afirme', 'Afirme', 130),
    ('Invex', 'Invex', 140),
    ('American Express', 'Amex', 150),
    ('Nu', 'Nu', 160),
    ('Mercado Pago', 'Mercado Pago', 170),
    ('Stori', 'Stori', 180),
    ('Klar', 'Klar', 190),
    ('Liverpool', 'Liverpool', 200);

-- ---------------------------------------------------------------------------------------------
-- Cuentas y tarjetas (sección 7.4)
-- ---------------------------------------------------------------------------------------------

-- Cuentas de débito, efectivo y tarjetas de crédito. color es la clave de un color de la
-- paleta de la interfaz, como en las personas (D-017). La clase y la moneda no cambian después
-- del alta: cambiarían el sentido de los importes ya capturados.
CREATE TABLE accounts (
    id                     uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id              uuid        NOT NULL,
    space_id               uuid        NOT NULL,
    kind                   text        NOT NULL,
    name                   text        NOT NULL,
    bank_id                uuid        REFERENCES banks (id),
    bank_other_name        text,
    last4                  text,
    currency               text        NOT NULL REFERENCES currencies (code),
    -- Saldo al inicio del día opening_date. En una tarjeta de crédito es la deuda.
    opening_balance_cents  bigint      NOT NULL DEFAULT 0,
    opening_date           date        NOT NULL,
    owner_person_id        uuid,
    color                  text        NOT NULL,
    -- Solo de tarjetas de crédito (sección 9.1).
    credit_limit_cents     bigint,
    statement_day          smallint,
    payment_due_rule       text,
    payment_due_days       smallint,
    payment_due_day        smallint,
    -- Nulo mientras la cuenta está en uso. Una cuenta no se borra: se archiva.
    archived_at            timestamptz,
    created_by             uuid        REFERENCES users (id),
    updated_by             uuid        REFERENCES users (id),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT accounts_kind_valid CHECK (kind IN ('debit', 'cash', 'credit_card')),
    CONSTRAINT accounts_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT accounts_bank_other_name_not_blank CHECK (bank_other_name IS NULL OR btrim(bank_other_name) <> ''),
    CONSTRAINT accounts_one_bank CHECK (bank_id IS NULL OR bank_other_name IS NULL),
    CONSTRAINT accounts_last4_format CHECK (last4 IS NULL OR last4 ~ '^[0-9]{4}$'),
    CONSTRAINT accounts_color_format CHECK (color ~ '^[a-z]{3,16}$'),
    CONSTRAINT accounts_cash_has_no_bank CHECK (
        kind <> 'cash'
        OR (bank_id IS NULL AND bank_other_name IS NULL AND last4 IS NULL)
    ),
    CONSTRAINT accounts_card_fields_only_on_cards CHECK (
        kind = 'credit_card'
        OR (
            credit_limit_cents IS NULL
            AND statement_day IS NULL
            AND payment_due_rule IS NULL
            AND payment_due_days IS NULL
            AND payment_due_day IS NULL
        )
    ),
    CONSTRAINT accounts_card_has_cycle CHECK (
        kind <> 'credit_card'
        OR (statement_day IS NOT NULL AND payment_due_rule IS NOT NULL)
    ),
    CONSTRAINT accounts_credit_limit_not_negative CHECK (credit_limit_cents IS NULL OR credit_limit_cents >= 0),
    CONSTRAINT accounts_statement_day_valid CHECK (statement_day IS NULL OR statement_day BETWEEN 1 AND 31),
    CONSTRAINT accounts_payment_due_rule_valid CHECK (
        (payment_due_rule IS NULL AND payment_due_days IS NULL AND payment_due_day IS NULL)
        OR (
            payment_due_rule = 'days_after_statement'
            AND payment_due_days BETWEEN 1 AND 60
            AND payment_due_day IS NULL
        )
        OR (
            payment_due_rule = 'fixed_day'
            AND payment_due_day BETWEEN 1 AND 31
            AND payment_due_days IS NULL
        )
    ),
    CONSTRAINT accounts_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT accounts_owner_person_fk FOREIGN KEY (owner_person_id, space_id) REFERENCES people (id, space_id),
    -- Para las llaves foráneas compuestas de las tablas que apuntan a una cuenta.
    CONSTRAINT accounts_id_space_unique UNIQUE (id, space_id),
    CONSTRAINT accounts_id_kind_unique UNIQUE (id, kind)
);

-- Un espacio no tiene dos cuentas en uso con el mismo nombre (sin distinguir mayúsculas).
CREATE UNIQUE INDEX accounts_name_unique ON accounts (space_id, lower(name)) WHERE archived_at IS NULL;

CREATE TRIGGER accounts_set_updated_at
    BEFORE UPDATE ON accounts
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER accounts_set_row_actor
    BEFORE INSERT OR UPDATE ON accounts
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Plásticos de una tarjeta de crédito: el del titular y los adicionales, cada uno de una
-- persona del espacio. account_kind existe solo para que la llave foránea exija que la cuenta
-- sea una tarjeta.
CREATE TABLE card_plastics (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id      uuid        NOT NULL,
    space_id       uuid        NOT NULL,
    account_id     uuid        NOT NULL,
    account_kind   text        NOT NULL DEFAULT 'credit_card',
    person_id      uuid        NOT NULL,
    last4          text,
    is_additional  boolean     NOT NULL,
    label          text,
    -- Nulo mientras el plástico está en uso. Un plástico no se borra: se archiva.
    archived_at    timestamptz,
    created_by     uuid        REFERENCES users (id),
    updated_by     uuid        REFERENCES users (id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT card_plastics_account_kind_valid CHECK (account_kind = 'credit_card'),
    CONSTRAINT card_plastics_last4_format CHECK (last4 IS NULL OR last4 ~ '^[0-9]{4}$'),
    CONSTRAINT card_plastics_label_not_blank CHECK (label IS NULL OR btrim(label) <> ''),
    CONSTRAINT card_plastics_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT card_plastics_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT card_plastics_account_kind_fk FOREIGN KEY (account_id, account_kind) REFERENCES accounts (id, kind),
    CONSTRAINT card_plastics_person_fk FOREIGN KEY (person_id, space_id) REFERENCES people (id, space_id),
    -- Para que un movimiento solo apunte a un plástico de su propia cuenta.
    CONSTRAINT card_plastics_id_account_unique UNIQUE (id, account_id)
);

-- Una tarjeta tiene, cuando mucho, un plástico titular en uso.
CREATE UNIQUE INDEX card_plastics_one_holder ON card_plastics (account_id)
    WHERE NOT is_additional AND archived_at IS NULL;

CREATE INDEX card_plastics_account_id_idx ON card_plastics (account_id);

CREATE TRIGGER card_plastics_set_updated_at
    BEFORE UPDATE ON card_plastics
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER card_plastics_set_row_actor
    BEFORE INSERT OR UPDATE ON card_plastics
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Categorías (sección 7.5)
-- ---------------------------------------------------------------------------------------------

-- Categorías de gasto y de ingreso de un espacio, en dos niveles: una categoría puede tener
-- subcategorías del mismo tipo. Las de sistema (system_key) las crea Konto, no se archivan y
-- no cambian de clave. color e icon son claves de la paleta y de los íconos de la interfaz.
CREATE TABLE categories (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id    uuid        NOT NULL,
    space_id     uuid        NOT NULL,
    parent_id    uuid,
    name         text        NOT NULL,
    kind         text        NOT NULL,
    color        text        NOT NULL,
    icon         text,
    is_system    boolean     NOT NULL DEFAULT false,
    system_key   text,
    sort_order   integer     NOT NULL DEFAULT 0,
    -- Nulo mientras la categoría está en uso. Una categoría no se borra: se archiva.
    archived_at  timestamptz,
    created_by   uuid        REFERENCES users (id),
    updated_by   uuid        REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT categories_kind_valid CHECK (kind IN ('expense', 'income')),
    CONSTRAINT categories_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT categories_color_format CHECK (color ~ '^[a-z]{3,16}$'),
    CONSTRAINT categories_icon_format CHECK (icon IS NULL OR icon ~ '^[a-z][a-z_]{1,31}$'),
    CONSTRAINT categories_system_key_valid CHECK (
        system_key IS NULL OR system_key IN ('unrecorded', 'interest_fees', 'uncategorized')
    ),
    CONSTRAINT categories_system_has_key CHECK (is_system = (system_key IS NOT NULL)),
    CONSTRAINT categories_system_not_archived CHECK (NOT is_system OR archived_at IS NULL),
    CONSTRAINT categories_system_top_level CHECK (NOT is_system OR parent_id IS NULL),
    CONSTRAINT categories_not_own_parent CHECK (parent_id IS NULL OR parent_id <> id),
    CONSTRAINT categories_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    -- La categoría madre es del mismo espacio y del mismo tipo.
    CONSTRAINT categories_parent_fk FOREIGN KEY (parent_id, space_id, kind) REFERENCES categories (id, space_id, kind),
    -- Para las llaves foráneas compuestas de las tablas que apuntan a una categoría.
    CONSTRAINT categories_id_space_unique UNIQUE (id, space_id),
    CONSTRAINT categories_id_space_kind_unique UNIQUE (id, space_id, kind)
);

-- Cada categoría de sistema existe una vez por espacio.
CREATE UNIQUE INDEX categories_system_key_unique ON categories (space_id, system_key)
    WHERE system_key IS NOT NULL;

-- Dos categorías en uso con la misma madre (o las dos sin madre) y del mismo tipo no se llaman
-- igual.
CREATE UNIQUE INDEX categories_name_unique ON categories (
    space_id,
    kind,
    coalesce(parent_id, '00000000-0000-0000-0000-000000000000'::uuid),
    lower(name)
)
    WHERE archived_at IS NULL;

CREATE INDEX categories_space_id_idx ON categories (space_id);

CREATE TRIGGER categories_set_updated_at
    BEFORE UPDATE ON categories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER categories_set_row_actor
    BEFORE INSERT OR UPDATE ON categories
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Mantiene los dos niveles de categorías: una subcategoría no tiene subcategorías, y una
-- categoría que tiene subcategorías no puede volverse subcategoría. Corre como el dueño para
-- ver todas las categorías del espacio aunque la seguridad por fila no las mostrara.
CREATE FUNCTION categories_guard_levels() RETURNS trigger
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF NEW.parent_id IS NULL THEN
        RETURN NEW;
    END IF;
    IF EXISTS (
        SELECT 1
        FROM categories p
        WHERE p.id = NEW.parent_id
          AND p.parent_id IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'una subcategoría no puede tener subcategorías'
            USING ERRCODE = 'check_violation';
    END IF;
    IF TG_OP = 'UPDATE' AND EXISTS (
        SELECT 1
        FROM categories c
        WHERE c.parent_id = NEW.id
    ) THEN
        RAISE EXCEPTION 'una categoría con subcategorías no puede volverse subcategoría'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER categories_guard_levels
    BEFORE INSERT OR UPDATE OF parent_id ON categories
    FOR EACH ROW EXECUTE FUNCTION categories_guard_levels();

-- ---------------------------------------------------------------------------------------------
-- Fuentes de ingreso (sección 7.5)
-- ---------------------------------------------------------------------------------------------

-- De dónde entra el dinero (un sueldo, un cliente que paga honorarios) y cuánto se espera.
-- category_id y account_id son los valores que se proponen al capturar un ingreso de la fuente.
CREATE TABLE income_sources (
    id                     uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id              uuid        NOT NULL,
    space_id               uuid        NOT NULL,
    name                   text        NOT NULL,
    expected_amount_cents  bigint,
    frequency              text        NOT NULL,
    expected_day           smallint,
    is_business            boolean     NOT NULL DEFAULT false,
    category_id            uuid,
    account_id             uuid,
    -- Nulo mientras la fuente está en uso. Una fuente no se borra: se archiva.
    archived_at            timestamptz,
    created_by             uuid        REFERENCES users (id),
    updated_by             uuid        REFERENCES users (id),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT income_sources_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT income_sources_expected_not_negative CHECK (expected_amount_cents IS NULL OR expected_amount_cents >= 0),
    CONSTRAINT income_sources_frequency_valid CHECK (frequency IN ('weekly', 'biweekly', 'monthly', 'irregular')),
    CONSTRAINT income_sources_expected_day_valid CHECK (expected_day IS NULL OR expected_day BETWEEN 1 AND 31),
    CONSTRAINT income_sources_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT income_sources_category_fk FOREIGN KEY (category_id, space_id) REFERENCES categories (id, space_id),
    CONSTRAINT income_sources_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT income_sources_id_space_unique UNIQUE (id, space_id)
);

CREATE UNIQUE INDEX income_sources_name_unique ON income_sources (space_id, lower(name)) WHERE archived_at IS NULL;

CREATE TRIGGER income_sources_set_updated_at
    BEFORE UPDATE ON income_sources
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER income_sources_set_row_actor
    BEFORE INSERT OR UPDATE ON income_sources
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Movimientos y transferencias (sección 7.5)
-- ---------------------------------------------------------------------------------------------

-- Una transferencia entre dos cuentas del espacio: entre cuentas, pago de tarjeta o retiro de
-- efectivo. Sus dos patas son movimientos que apuntan a ella (transfer_id), uno que sale y
-- otro que entra; la base exige que existan juntas (transactions_check_transfer).
CREATE TABLE transfers (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid        NOT NULL,
    space_id    uuid        NOT NULL,
    kind        text        NOT NULL,
    created_by  uuid        REFERENCES users (id),
    updated_by  uuid        REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT transfers_kind_valid CHECK (kind IN ('transfer', 'card_payment', 'cash_withdrawal')),
    CONSTRAINT transfers_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT transfers_id_space_unique UNIQUE (id, space_id)
);

CREATE TRIGGER transfers_set_updated_at
    BEFORE UPDATE ON transfers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER transfers_set_row_actor
    BEFORE INSERT OR UPDATE ON transfers
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Movimientos. amount_cents es siempre positivo y está en la moneda de la cuenta; direction
-- dice si el dinero sale o entra. Si la operación fue en otra moneda, original_currency y
-- original_amount_cents guardan lo que se pagó y exchange_rate es amount / original.
--
-- category_kind no se escribe: se calcula del tipo, y con la llave foránea compuesta obliga a
-- que la categoría sea de gasto en gastos, devoluciones y ajustes, y de ingreso en ingresos.
-- Las columnas de periodos, MSI, importaciones, CFDI y recurrentes llegan con sus etapas.
CREATE TABLE transactions (
    id                     uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id              uuid          NOT NULL,
    space_id               uuid          NOT NULL,
    account_id             uuid          NOT NULL,
    date                   date          NOT NULL,
    description            text          NOT NULL DEFAULT '',
    merchant_key           text          NOT NULL DEFAULT '',
    notes                  text          NOT NULL DEFAULT '',
    direction              text          NOT NULL,
    amount_cents           bigint        NOT NULL,
    original_currency      text          REFERENCES currencies (code),
    original_amount_cents  bigint,
    exchange_rate          numeric(14,6),
    type                   text          NOT NULL,
    category_id            uuid,
    category_kind          text          GENERATED ALWAYS AS (
        CASE
            WHEN type IN ('expense', 'refund', 'adjustment') THEN 'expense'
            WHEN type = 'income' THEN 'income'
        END
    ) STORED,
    person_id              uuid,
    plastic_id             uuid,
    income_source_id       uuid,
    is_business            boolean       NOT NULL DEFAULT false,
    source                 text          NOT NULL,
    status                 text          NOT NULL,
    transfer_id            uuid,
    created_by             uuid          REFERENCES users (id),
    updated_by             uuid          REFERENCES users (id),
    -- Borrado lógico (sección 7): nadie borra un movimiento de la base desde la aplicación.
    deleted_at             timestamptz,
    created_at             timestamptz   NOT NULL DEFAULT now(),
    updated_at             timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT transactions_direction_valid CHECK (direction IN ('out', 'in')),
    CONSTRAINT transactions_amount_positive CHECK (amount_cents > 0),
    CONSTRAINT transactions_type_valid CHECK (
        type IN ('expense', 'income', 'transfer', 'card_payment', 'adjustment', 'refund')
    ),
    CONSTRAINT transactions_source_valid CHECK (
        source IN ('manual', 'quick', 'statement', 'cfdi', 'adjustment', 'installment')
    ),
    CONSTRAINT transactions_status_valid CHECK (status IN ('confirmed', 'to_identify')),
    -- Un gasto sale; un ingreso y una devolución entran. Ajustes y transferencias, según el caso.
    CONSTRAINT transactions_direction_by_type CHECK (
        (type <> 'expense' OR direction = 'out')
        AND (type NOT IN ('income', 'refund') OR direction = 'in')
    ),
    CONSTRAINT transactions_transfer_by_type CHECK (
        (type IN ('transfer', 'card_payment')) = (transfer_id IS NOT NULL)
    ),
    CONSTRAINT transactions_transfer_has_no_category CHECK (
        type NOT IN ('transfer', 'card_payment') OR category_id IS NULL
    ),
    CONSTRAINT transactions_income_source_only_on_income CHECK (income_source_id IS NULL OR type = 'income'),
    CONSTRAINT transactions_original_complete CHECK (
        (original_currency IS NULL AND original_amount_cents IS NULL AND exchange_rate IS NULL)
        OR (original_currency IS NOT NULL AND original_amount_cents > 0 AND exchange_rate > 0)
    ),
    CONSTRAINT transactions_description_length CHECK (char_length(description) <= 500),
    CONSTRAINT transactions_notes_length CHECK (char_length(notes) <= 2000),
    CONSTRAINT transactions_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT transactions_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT transactions_category_fk FOREIGN KEY (category_id, space_id, category_kind)
        REFERENCES categories (id, space_id, kind),
    CONSTRAINT transactions_person_fk FOREIGN KEY (person_id, space_id) REFERENCES people (id, space_id),
    CONSTRAINT transactions_plastic_fk FOREIGN KEY (plastic_id, account_id) REFERENCES card_plastics (id, account_id),
    CONSTRAINT transactions_income_source_fk FOREIGN KEY (income_source_id, space_id)
        REFERENCES income_sources (id, space_id),
    CONSTRAINT transactions_transfer_fk FOREIGN KEY (transfer_id, space_id) REFERENCES transfers (id, space_id),
    -- Para las llaves foráneas compuestas de las tablas que apuntan a un movimiento.
    CONSTRAINT transactions_id_space_unique UNIQUE (id, space_id)
);

-- Lista de movimientos de un espacio por fecha, los más recientes primero.
CREATE INDEX transactions_space_date_idx ON transactions (space_id, date DESC, id DESC)
    WHERE deleted_at IS NULL;

-- Saldo de una cuenta hasta una fecha.
CREATE INDEX transactions_account_date_idx ON transactions (account_id, date)
    WHERE deleted_at IS NULL;

-- Reglas de categorización y análisis por comercio.
CREATE INDEX transactions_merchant_key_idx ON transactions (space_id, merchant_key)
    WHERE deleted_at IS NULL;

-- Una transferencia tiene, cuando mucho, una pata que sale y una que entra.
CREATE UNIQUE INDEX transactions_transfer_leg_unique ON transactions (transfer_id, direction)
    WHERE transfer_id IS NOT NULL;

CREATE TRIGGER transactions_set_updated_at
    BEFORE UPDATE ON transactions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER transactions_set_row_actor
    BEFORE INSERT OR UPDATE ON transactions
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Revisa una transferencia completa: dos patas, una que sale y otra que entra, en cuentas
-- distintas, con el tipo que corresponde a su clase y las dos vivas o las dos borradas. Corre
-- como el dueño para contar las patas aunque la seguridad por fila no las mostrara.
CREATE FUNCTION konto_check_transfer(target uuid) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    transfer_kind text;
    legs record;
BEGIN
    SELECT t.kind
    INTO transfer_kind
    FROM transfers t
    WHERE t.id = target;
    IF NOT FOUND THEN
        RETURN;
    END IF;

    SELECT
        count(*) AS total,
        count(*) FILTER (WHERE x.direction = 'out') AS outgoing,
        count(*) FILTER (WHERE x.direction = 'in') AS incoming,
        count(*) FILTER (WHERE x.deleted_at IS NOT NULL) AS deleted,
        count(DISTINCT x.account_id) AS accounts,
        count(*) FILTER (
            WHERE x.type <> CASE transfer_kind WHEN 'card_payment' THEN 'card_payment' ELSE 'transfer' END
        ) AS wrong_type
    INTO legs
    FROM transactions x
    WHERE x.transfer_id = target;

    IF legs.total <> 2
        OR legs.outgoing <> 1
        OR legs.incoming <> 1
        OR legs.accounts <> 2
        OR legs.wrong_type <> 0
        OR legs.deleted NOT IN (0, 2)
    THEN
        RAISE EXCEPTION 'una transferencia necesita sus dos patas, en cuentas distintas, vivas o borradas juntas'
            USING ERRCODE = 'check_violation';
    END IF;
END;
$$;

-- Disparadores de la revisión. Son diferidos: corren al confirmar la transacción, cuando la
-- aplicación ya guardó las dos patas. La función corre como el dueño porque konto_check_transfer
-- no se le concede a la aplicación. transfer_id no cambia después del alta (no se concede).
CREATE FUNCTION transfers_check_complete() RETURNS trigger
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    IF TG_TABLE_NAME = 'transfers' THEN
        PERFORM konto_check_transfer(NEW.id);
    ELSE
        PERFORM konto_check_transfer(NEW.transfer_id);
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER transfers_check_complete
    AFTER INSERT ON transfers
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION transfers_check_complete();

CREATE CONSTRAINT TRIGGER transactions_check_transfer
    AFTER INSERT OR UPDATE ON transactions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    WHEN (NEW.transfer_id IS NOT NULL)
    EXECUTE FUNCTION transfers_check_complete();

-- ---------------------------------------------------------------------------------------------
-- Reglas de categorización, tipos de cambio y verificaciones de saldo
-- ---------------------------------------------------------------------------------------------

-- Reglas de categorización (sección 8.5). Se aplican en orden de priority (menor primero); la
-- primera que coincide propone categoría y, si las tiene, persona y negocio o personal. hits
-- cuenta cuántas veces se aplicó. Son configuración, no datos financieros: se pueden borrar.
CREATE TABLE categorization_rules (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id     uuid        NOT NULL,
    space_id      uuid        NOT NULL,
    match_type    text        NOT NULL,
    pattern       text        NOT NULL,
    account_id    uuid,
    category_id   uuid        NOT NULL,
    person_id     uuid,
    is_business   boolean,
    priority      integer     NOT NULL,
    hits          integer     NOT NULL DEFAULT 0,
    created_from  text        NOT NULL,
    created_by    uuid        REFERENCES users (id),
    updated_by    uuid        REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT categorization_rules_match_type_valid CHECK (match_type IN ('contains', 'starts_with', 'regex')),
    CONSTRAINT categorization_rules_pattern_valid CHECK (btrim(pattern) <> '' AND char_length(pattern) <= 200),
    CONSTRAINT categorization_rules_hits_not_negative CHECK (hits >= 0),
    CONSTRAINT categorization_rules_created_from_valid CHECK (created_from IN ('manual', 'learned')),
    CONSTRAINT categorization_rules_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT categorization_rules_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT categorization_rules_category_fk FOREIGN KEY (category_id, space_id) REFERENCES categories (id, space_id),
    CONSTRAINT categorization_rules_person_fk FOREIGN KEY (person_id, space_id) REFERENCES people (id, space_id)
);

CREATE INDEX categorization_rules_space_priority_idx ON categorization_rules (space_id, priority, created_at);

CREATE TRIGGER categorization_rules_set_updated_at
    BEFORE UPDATE ON categorization_rules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER categorization_rules_set_row_actor
    BEFORE INSERT OR UPDATE ON categorization_rules
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Suma una aplicación al contador de una regla. Las reglas solo las cambia el Titular, pero se
-- aplican también cuando captura un Editor: esta función le deja tocar ese contador y nada
-- más, y solo en un espacio donde puede capturar.
CREATE FUNCTION konto_count_rule_hit(target_rule uuid) RETURNS void
    LANGUAGE sql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
BEGIN ATOMIC
    UPDATE categorization_rules
    SET hits = hits + 1
    WHERE id = target_rule
      AND space_id = ANY (konto_spaces_with_role('owner', 'editor'));
END;

-- Tipos de cambio manuales de un espacio (sección 8.3): unidades de la moneda base por unidad
-- de la moneda, en una fecha. Se usan en los reportes para los movimientos que no traen el suyo.
CREATE TABLE exchange_rates (
    id          uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid          NOT NULL,
    space_id    uuid          NOT NULL,
    currency    text          NOT NULL REFERENCES currencies (code),
    rate_date   date          NOT NULL,
    rate        numeric(14,6) NOT NULL,
    created_by  uuid          REFERENCES users (id),
    updated_by  uuid          REFERENCES users (id),
    created_at  timestamptz   NOT NULL DEFAULT now(),
    updated_at  timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT exchange_rates_rate_positive CHECK (rate > 0),
    CONSTRAINT exchange_rates_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT exchange_rates_one_per_day UNIQUE (space_id, currency, rate_date)
);

CREATE TRIGGER exchange_rates_set_updated_at
    BEFORE UPDATE ON exchange_rates
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TRIGGER exchange_rates_set_row_actor
    BEFORE INSERT OR UPDATE ON exchange_rates
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- Verificaciones de saldo (sección 8.4): el saldo real que vio el usuario, el que calculó Konto
-- y, si aceptó ajustar, el movimiento de ajuste. Son un registro: no se cambian después.
CREATE TABLE balance_checks (
    id                         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id                  uuid        NOT NULL,
    space_id                   uuid        NOT NULL,
    account_id                 uuid        NOT NULL,
    check_date                 date        NOT NULL,
    real_balance_cents         bigint      NOT NULL,
    computed_balance_cents     bigint      NOT NULL,
    difference_cents           bigint      NOT NULL,
    adjustment_transaction_id  uuid,
    created_by                 uuid        REFERENCES users (id),
    updated_by                 uuid        REFERENCES users (id),
    created_at                 timestamptz NOT NULL DEFAULT now(),
    updated_at                 timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT balance_checks_difference_consistent CHECK (
        difference_cents = real_balance_cents - computed_balance_cents
    ),
    CONSTRAINT balance_checks_space_fk FOREIGN KEY (space_id, client_id) REFERENCES spaces (id, client_id),
    CONSTRAINT balance_checks_account_fk FOREIGN KEY (account_id, space_id) REFERENCES accounts (id, space_id),
    CONSTRAINT balance_checks_adjustment_fk FOREIGN KEY (adjustment_transaction_id, space_id)
        REFERENCES transactions (id, space_id)
);

CREATE INDEX balance_checks_account_idx ON balance_checks (account_id, check_date DESC, created_at DESC);

CREATE TRIGGER balance_checks_set_row_actor
    BEFORE INSERT ON balance_checks
    FOR EACH ROW EXECUTE FUNCTION set_row_actor();

-- ---------------------------------------------------------------------------------------------
-- Datos iniciales de un espacio (sección 7.10)
-- ---------------------------------------------------------------------------------------------

-- Crea las categorías iniciales de un espacio y su cuenta «Efectivo» en la moneda base. Es la
-- única lista de categorías iniciales: la usan el disparador de alta de espacios y esta misma
-- migración para los espacios que ya existían. No hace nada si el espacio ya tiene categorías.
-- No se le concede a la aplicación: solo la llama el disparador.
CREATE FUNCTION konto_seed_space(target uuid) RETURNS void
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    seeded record;
    parent uuid;
    expense_groups CONSTANT jsonb := '[
        {"name": "Vivienda", "color": "blue", "icon": "home",
         "children": ["Renta o hipoteca", "Mantenimiento", "Predial"]},
        {"name": "Servicios", "color": "amber", "icon": "bolt",
         "children": ["Luz", "Agua", "Gas", "Internet y teléfono"]},
        {"name": "Supermercado", "color": "green", "icon": "cart"},
        {"name": "Comida fuera", "color": "orange", "icon": "utensils",
         "children": ["Restaurantes", "Comida a domicilio", "Café y antojos"]},
        {"name": "Transporte", "color": "indigo", "icon": "car",
         "children": ["Gasolina", "Casetas", "Estacionamiento", "Taxi y apps", "Mantenimiento del auto"]},
        {"name": "Salud", "color": "red", "icon": "heart",
         "children": ["Consultas", "Farmacia", "Seguro médico"]},
        {"name": "Educación", "color": "purple", "icon": "book"},
        {"name": "Entretenimiento", "color": "pink", "icon": "ticket"},
        {"name": "Suscripciones", "color": "teal", "icon": "repeat"},
        {"name": "Ropa y cuidado personal", "color": "purple", "icon": "shirt"},
        {"name": "Hogar y muebles", "color": "slate", "icon": "sofa"},
        {"name": "Mascotas", "color": "amber", "icon": "paw"},
        {"name": "Regalos", "color": "pink", "icon": "gift"},
        {"name": "Viajes", "color": "teal", "icon": "plane"},
        {"name": "Seguros", "color": "indigo", "icon": "shield"},
        {"name": "Impuestos", "color": "slate", "icon": "receipt"}
    ]';
    item jsonb;
    child text;
    item_order integer := 0;
    child_order integer;
BEGIN
    SELECT
        s.id,
        s.client_id,
        s.base_currency,
        s.timezone
    INTO seeded
    FROM spaces s
    WHERE s.id = target;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'el espacio no existe'
            USING ERRCODE = 'no_data_found';
    END IF;
    IF EXISTS (
        SELECT 1
        FROM categories c
        WHERE c.space_id = target
    ) THEN
        RETURN;
    END IF;

    -- Categorías de gasto, con sus subcategorías del mismo color.
    FOR item IN SELECT value FROM jsonb_array_elements(expense_groups) LOOP
        item_order := item_order + 10;
        parent := gen_random_uuid();
        INSERT INTO categories (
            id,
            client_id,
            space_id,
            name,
            kind,
            color,
            icon,
            sort_order
        )
        VALUES (
            parent,
            seeded.client_id,
            target,
            item ->> 'name',
            'expense',
            item ->> 'color',
            item ->> 'icon',
            item_order
        );
        child_order := 0;
        FOR child IN SELECT value FROM jsonb_array_elements_text(coalesce(item -> 'children', '[]')) LOOP
            child_order := child_order + 10;
            INSERT INTO categories (
                client_id,
                space_id,
                parent_id,
                name,
                kind,
                color,
                sort_order
            )
            VALUES (
                seeded.client_id,
                target,
                parent,
                child,
                'expense',
                item ->> 'color',
                child_order
            );
        END LOOP;
    END LOOP;

    -- Categorías de sistema, al final de la lista de gasto.
    INSERT INTO categories (
        client_id,
        space_id,
        name,
        kind,
        color,
        icon,
        is_system,
        system_key,
        sort_order
    )
    VALUES
        (seeded.client_id, target, 'Intereses y comisiones', 'expense', 'red', 'percent', true, 'interest_fees', 900),
        (seeded.client_id, target, 'Sin registrar', 'expense', 'slate', 'question', true, 'unrecorded', 910),
        (seeded.client_id, target, 'Sin categoría', 'expense', 'slate', 'tag', true, 'uncategorized', 920);

    -- Categorías de ingreso.
    INSERT INTO categories (
        client_id,
        space_id,
        name,
        kind,
        color,
        icon,
        sort_order
    )
    VALUES
        (seeded.client_id, target, 'Sueldo u honorarios', 'income', 'green', 'briefcase', 10),
        (seeded.client_id, target, 'Facturación', 'income', 'teal', 'invoice', 20),
        (seeded.client_id, target, 'Reembolsos', 'income', 'blue', 'undo', 30),
        (seeded.client_id, target, 'Intereses ganados', 'income', 'amber', 'coins', 40),
        (seeded.client_id, target, 'Otros ingresos', 'income', 'slate', 'plus', 50);

    -- La cuenta de efectivo, con saldo cero desde hoy (en la zona del espacio).
    INSERT INTO accounts (
        client_id,
        space_id,
        kind,
        name,
        currency,
        opening_balance_cents,
        opening_date,
        color
    )
    VALUES (
        seeded.client_id,
        target,
        'cash',
        'Efectivo',
        seeded.base_currency,
        0,
        (now() AT TIME ZONE seeded.timezone)::date,
        'green'
    );
END;
$$;

-- Al crear un espacio se siembran sus datos iniciales. Corre como el dueño para poder llamar
-- a konto_seed_space, que la aplicación no puede ejecutar por su cuenta.
CREATE FUNCTION spaces_seed_defaults() RETURNS trigger
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
BEGIN
    PERFORM konto_seed_space(NEW.id);
    RETURN NULL;
END;
$$;

CREATE TRIGGER spaces_seed_defaults
    AFTER INSERT ON spaces
    FOR EACH ROW EXECUTE FUNCTION spaces_seed_defaults();

-- Los espacios creados antes de esta migración reciben lo mismo.
SELECT konto_seed_space(s.id)
FROM spaces s
ORDER BY s.created_at;

-- ---------------------------------------------------------------------------------------------
-- Seguridad por fila
-- ---------------------------------------------------------------------------------------------

-- Catálogos: los lee cualquier sesión con alcance (de un cliente o de la plataforma); los
-- cambia la plataforma (el panel). No se borran: se desactivan.
ALTER TABLE currencies ENABLE ROW LEVEL SECURITY;

CREATE POLICY currencies_read ON currencies
    FOR SELECT
    USING (konto_client_id() IS NOT NULL OR konto_is_superadmin());

CREATE POLICY currencies_platform_insert ON currencies
    FOR INSERT
    WITH CHECK (konto_is_superadmin());

CREATE POLICY currencies_platform_update ON currencies
    FOR UPDATE
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

ALTER TABLE banks ENABLE ROW LEVEL SECURITY;

CREATE POLICY banks_read ON banks
    FOR SELECT
    USING (konto_client_id() IS NOT NULL OR konto_is_superadmin());

CREATE POLICY banks_platform_insert ON banks
    FOR INSERT
    WITH CHECK (konto_is_superadmin());

CREATE POLICY banks_platform_update ON banks
    FOR UPDATE
    USING (konto_is_superadmin())
    WITH CHECK (konto_is_superadmin());

-- Configuración del espacio (cuentas, plásticos, categorías, fuentes de ingreso, reglas y
-- tipos de cambio): la ve cualquier miembro y la administra el Titular.
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;

CREATE POLICY accounts_member_read ON accounts
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY accounts_owner_insert ON accounts
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY accounts_owner_update ON accounts
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

ALTER TABLE card_plastics ENABLE ROW LEVEL SECURITY;

CREATE POLICY card_plastics_member_read ON card_plastics
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY card_plastics_owner_insert ON card_plastics
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY card_plastics_owner_update ON card_plastics
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

ALTER TABLE categories ENABLE ROW LEVEL SECURITY;

CREATE POLICY categories_member_read ON categories
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY categories_owner_insert ON categories
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY categories_owner_update ON categories
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

ALTER TABLE income_sources ENABLE ROW LEVEL SECURITY;

CREATE POLICY income_sources_member_read ON income_sources
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY income_sources_owner_insert ON income_sources
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY income_sources_owner_update ON income_sources
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

ALTER TABLE categorization_rules ENABLE ROW LEVEL SECURITY;

CREATE POLICY categorization_rules_member_read ON categorization_rules
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY categorization_rules_owner_insert ON categorization_rules
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY categorization_rules_owner_update ON categorization_rules
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY categorization_rules_owner_delete ON categorization_rules
    FOR DELETE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

ALTER TABLE exchange_rates ENABLE ROW LEVEL SECURITY;

CREATE POLICY exchange_rates_member_read ON exchange_rates
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY exchange_rates_owner_insert ON exchange_rates
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY exchange_rates_owner_update ON exchange_rates
    FOR UPDATE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]))
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

CREATE POLICY exchange_rates_owner_delete ON exchange_rates
    FOR DELETE
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner'))::uuid[]));

-- Movimientos y transferencias: los ve cualquier miembro; los capturan el Titular y el
-- Editor. El Titular cambia cualquiera; el Editor, solo los que él capturó (sección 6.2). El
-- borrado es lógico (un cambio de deleted_at), así que no hay política de borrado.
ALTER TABLE transactions ENABLE ROW LEVEL SECURITY;

CREATE POLICY transactions_member_read ON transactions
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY transactions_capture_insert ON transactions
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

CREATE POLICY transactions_author_update ON transactions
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

ALTER TABLE transfers ENABLE ROW LEVEL SECURITY;

CREATE POLICY transfers_member_read ON transfers
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY transfers_capture_insert ON transfers
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- Verificaciones de saldo: las ve cualquier miembro y las hacen el Titular y el Editor, porque
-- su ajuste es un movimiento capturado (D-037).
ALTER TABLE balance_checks ENABLE ROW LEVEL SECURITY;

CREATE POLICY balance_checks_member_read ON balance_checks
    FOR SELECT
    USING (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[]));

CREATE POLICY balance_checks_capture_insert ON balance_checks
    FOR INSERT
    WITH CHECK (space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor'))::uuid[]));

-- La historia de un movimiento (sus registros en la bitácora, y los de su transferencia) la ve
-- cualquier miembro del espacio, igual que el movimiento (paso 8 del prompt: detalle con su
-- historial). El resto de la bitácora del espacio la sigue leyendo solo su Titular (0004).
CREATE POLICY audit_log_ledger_history_read ON audit_log
    FOR SELECT
    USING (
        entity IN ('transaction', 'transfer')
        AND space_id = ANY ((SELECT konto_spaces_with_role('owner', 'editor', 'viewer'))::uuid[])
    );

-- ---------------------------------------------------------------------------------------------
-- Permisos del rol de la aplicación
-- ---------------------------------------------------------------------------------------------
--
-- Por columna, como en la migración 0004: nadie mueve una fila a otro cliente o a otro
-- espacio, ni cambia la clase o la moneda de una cuenta, ni la clave de una categoría de
-- sistema. created_by y updated_by los fija set_row_actor.

GRANT SELECT ON currencies TO {{app_role}};

GRANT INSERT (
    code,
    name,
    symbol,
    decimals,
    active,
    sort_order
) ON currencies TO {{app_role}};

GRANT UPDATE (
    name,
    symbol,
    decimals,
    active,
    sort_order
) ON currencies TO {{app_role}};

GRANT SELECT ON banks TO {{app_role}};

GRANT INSERT (
    id,
    name,
    short_name,
    active,
    sort_order
) ON banks TO {{app_role}};

GRANT UPDATE (
    name,
    short_name,
    active,
    sort_order
) ON banks TO {{app_role}};

GRANT SELECT ON accounts TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    kind,
    name,
    bank_id,
    bank_other_name,
    last4,
    currency,
    opening_balance_cents,
    opening_date,
    owner_person_id,
    color,
    credit_limit_cents,
    statement_day,
    payment_due_rule,
    payment_due_days,
    payment_due_day
) ON accounts TO {{app_role}};

GRANT UPDATE (
    name,
    bank_id,
    bank_other_name,
    last4,
    opening_balance_cents,
    opening_date,
    owner_person_id,
    color,
    credit_limit_cents,
    statement_day,
    payment_due_rule,
    payment_due_days,
    payment_due_day,
    archived_at
) ON accounts TO {{app_role}};

GRANT SELECT ON card_plastics TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    account_id,
    person_id,
    last4,
    is_additional,
    label
) ON card_plastics TO {{app_role}};

GRANT UPDATE (
    person_id,
    last4,
    label,
    archived_at
) ON card_plastics TO {{app_role}};

GRANT SELECT ON categories TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    parent_id,
    name,
    kind,
    color,
    icon,
    sort_order
) ON categories TO {{app_role}};

GRANT UPDATE (
    parent_id,
    name,
    color,
    icon,
    sort_order,
    archived_at
) ON categories TO {{app_role}};

GRANT SELECT ON income_sources TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    name,
    expected_amount_cents,
    frequency,
    expected_day,
    is_business,
    category_id,
    account_id
) ON income_sources TO {{app_role}};

GRANT UPDATE (
    name,
    expected_amount_cents,
    frequency,
    expected_day,
    is_business,
    category_id,
    account_id,
    archived_at
) ON income_sources TO {{app_role}};

GRANT SELECT ON transfers TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    kind
) ON transfers TO {{app_role}};

GRANT SELECT ON transactions TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    account_id,
    date,
    description,
    merchant_key,
    notes,
    direction,
    amount_cents,
    original_currency,
    original_amount_cents,
    exchange_rate,
    type,
    category_id,
    person_id,
    plastic_id,
    income_source_id,
    is_business,
    source,
    status,
    transfer_id
) ON transactions TO {{app_role}};

-- source y transfer_id no cambian: de dónde vino un movimiento y a qué transferencia pertenece
-- se deciden al crearlo.
GRANT UPDATE (
    account_id,
    date,
    description,
    merchant_key,
    notes,
    direction,
    amount_cents,
    original_currency,
    original_amount_cents,
    exchange_rate,
    type,
    category_id,
    person_id,
    plastic_id,
    income_source_id,
    is_business,
    status,
    deleted_at
) ON transactions TO {{app_role}};

GRANT SELECT, DELETE ON categorization_rules TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    match_type,
    pattern,
    account_id,
    category_id,
    person_id,
    is_business,
    priority,
    created_from
) ON categorization_rules TO {{app_role}};

GRANT UPDATE (
    match_type,
    pattern,
    account_id,
    category_id,
    person_id,
    is_business,
    priority
) ON categorization_rules TO {{app_role}};

GRANT SELECT, DELETE ON exchange_rates TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    currency,
    rate_date,
    rate
) ON exchange_rates TO {{app_role}};

GRANT UPDATE (
    rate
) ON exchange_rates TO {{app_role}};

GRANT SELECT ON balance_checks TO {{app_role}};

GRANT INSERT (
    id,
    client_id,
    space_id,
    account_id,
    check_date,
    real_balance_cents,
    computed_balance_cents,
    difference_cents,
    adjustment_transaction_id
) ON balance_checks TO {{app_role}};

-- Funciones: solo las que la aplicación llama. Las de los disparadores y la de los datos
-- iniciales no se le conceden.
REVOKE EXECUTE ON FUNCTION konto_spaces_with_role(text[]) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_count_rule_hit(uuid) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_check_transfer(uuid) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION konto_seed_space(uuid) FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION categories_guard_levels() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION spaces_seed_defaults() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION transfers_check_complete() FROM PUBLIC;

GRANT EXECUTE ON FUNCTION konto_spaces_with_role(text[]) TO {{app_role}};

GRANT EXECUTE ON FUNCTION konto_count_rule_hit(uuid) TO {{app_role}};
