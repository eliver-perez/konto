-- Konto — migración 0007: el inicio de una cuenta y la captura de sus movimientos, uno tras otro
-- (etapa 5, paso 2 del prompt; D-058).
--
-- Si el Titular movía la fecha de inicio (opening_date) de una cuenta mientras alguien capturaba
-- en ella, el movimiento podía quedar antes del inicio nuevo: la captura revisaba la fecha antes
-- de que el cambio se confirmara, y la llave foránea del movimiento solo esperaba a que terminara
-- para insertarlo de todos modos (riesgo aceptado en D-045). La aplicación no podía cerrarlo
-- porque la seguridad por fila no deja al Editor bloquear la fila de la cuenta.
--
-- Desde aquí la base revisa cada movimiento vivo contra el inicio de su cuenta, con la fila de la
-- cuenta bloqueada para compartir (FOR SHARE) hasta el final de la transacción. La revisión corre
-- como el dueño, así que también vale para el Editor:
--
--   * una captura que llega mientras se cambia la cuenta espera a que el cambio termine y revisa
--     contra el inicio que quedó;
--   * un cambio de la cuenta (la aplicación la bloquea con FOR UPDATE) espera a que terminen las
--     capturas en curso, y su revisión del primer movimiento ya las ve;
--   * del lado de la cuenta, mover el inicio después de un movimiento vivo también se rechaza
--     aquí, además de en la aplicación.
--
-- Las capturas no se estorban entre sí: dos bloqueos para compartir son compatibles.
--
-- Códigos de error propios nuevos (siguen a los de la 0005):
--   KT007  un movimiento vivo quedaría antes del inicio de su cuenta
--   KT008  el inicio de una cuenta quedaría después de uno de sus movimientos vivos

-- Revisa que un movimiento vivo no sea anterior al inicio de su cuenta. Bloquea la fila de la
-- cuenta para compartir: así espera a un cambio de la cuenta en curso y lee el inicio que dejó
-- (cada consulta de la función toma una foto nueva de la base), y un cambio posterior espera a
-- que esta transacción termine. Los movimientos borrados no se revisan: el inicio se puede mover
-- después de ellos, y restaurarlos vuelve a pasar por aquí.
CREATE FUNCTION transactions_check_opening_date() RETURNS trigger
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    account record;
BEGIN
    IF NEW.deleted_at IS NOT NULL THEN
        RETURN NULL;
    END IF;

    SELECT
        a.name,
        a.opening_date
    INTO account
    FROM accounts a
    WHERE a.id = NEW.account_id
      AND a.space_id = NEW.space_id
    FOR SHARE;

    -- La llave foránea ya comprobó que la cuenta es del espacio del movimiento; buscarla también
    -- por espacio es una segunda barrera para nunca leer, bloquear ni nombrar una cuenta ajena.
    IF FOUND AND NEW.date < account.opening_date THEN
        RAISE EXCEPTION 'La cuenta «%» empieza el %: el movimiento no puede ser anterior.',
            account.name,
            to_char(account.opening_date, 'YYYY-MM-DD')
            USING ERRCODE = 'KT007';
    END IF;
    RETURN NULL;
END;
$$;

-- Corre después de insertar un movimiento o de cambiar su cuenta, su fecha o su borrado, al
-- final de cada sentencia: solo si la fila ya pasó la seguridad por fila, sus CHECK y sus llaves
-- foráneas, así que un intento sin permiso recibe el rechazo de permisos y no este. «UPDATE OF»
-- dispara aunque el valor no cambie si la columna va en el SET: la edición de un movimiento
-- también espera a un cambio de su cuenta en curso.
CREATE TRIGGER transactions_check_opening_date
    AFTER INSERT OR UPDATE OF account_id, date, deleted_at ON transactions
    FOR EACH ROW EXECUTE FUNCTION transactions_check_opening_date();

-- Revisa que el inicio de una cuenta no quede después de uno de sus movimientos vivos: el saldo
-- se calcula desde esa fecha y esos movimientos dejarían de contar. La fila ya está bloqueada
-- por el UPDATE cuando el disparador corre, así que las capturas en curso ya terminaron y esta
-- consulta las ve.
CREATE FUNCTION accounts_check_opening_date() RETURNS trigger
    LANGUAGE plpgsql
    SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
AS $$
DECLARE
    first_date date;
BEGIN
    IF NEW.opening_date <= OLD.opening_date THEN
        RETURN NEW;
    END IF;

    SELECT min(t.date)
    INTO first_date
    FROM transactions t
    WHERE t.account_id = NEW.id
      AND t.deleted_at IS NULL;

    IF first_date IS NOT NULL AND first_date < NEW.opening_date THEN
        RAISE EXCEPTION 'La cuenta tiene movimientos desde el %: el saldo inicial no puede ser posterior.',
            to_char(first_date, 'YYYY-MM-DD')
            USING ERRCODE = 'KT008';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER accounts_check_opening_date
    BEFORE UPDATE OF opening_date ON accounts
    FOR EACH ROW EXECUTE FUNCTION accounts_check_opening_date();

-- Funciones de disparador: la aplicación no las llama por su cuenta.
REVOKE EXECUTE ON FUNCTION transactions_check_opening_date() FROM PUBLIC;

REVOKE EXECUTE ON FUNCTION accounts_check_opening_date() FROM PUBLIC;
