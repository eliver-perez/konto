-- Konto — migración 0003: la cola de correo guarda cifrados el asunto y los cuerpos.
--
-- Un correo en cola puede llevar un enlace de acceso (invitación o restablecimiento de
-- contraseña). Hasta la etapa 1 estaba en claro hasta que salía o fallaba (riesgo aceptado en
-- D-027); desde aquí el asunto y los dos cuerpos se guardan cifrados con la llave maestra
-- (internal/seal), ligados al identificador de su fila, y solo «konto worker» los descifra en
-- el momento de enviarlos. Ver D-030.
--
-- El destinatario, el tipo, el estado, los intentos y el error siguen en claro: son lo que el
-- worker necesita para trabajar y lo que el panel puede mostrar de la cola sin descifrar nada.

-- Los correos que estaban pendientes no se pueden cifrar aquí, porque la llave maestra solo la
-- tiene la aplicación. Se dan por fallidos: quien los esperaba pide otro (reenviar la
-- invitación, «olvidé mi contraseña»).
UPDATE email_outbox
SET
    status = 'failed',
    error = 'No se envió: estaba pendiente cuando la cola pasó a guardarse cifrada (migración 0003).'
WHERE status = 'pending';

ALTER TABLE email_outbox
    DROP COLUMN subject,
    DROP COLUMN body_html,
    DROP COLUMN body_text;

-- Nulos cuando el correo ya se envió o quedó como fallido: lo que no va a salir no se conserva.
ALTER TABLE email_outbox
    ADD COLUMN subject_enc bytea,
    ADD COLUMN body_html_enc bytea,
    ADD COLUMN body_text_enc bytea;

-- Un correo pendiente siempre está completo.
ALTER TABLE email_outbox
    ADD CONSTRAINT email_outbox_pending_is_complete CHECK (
        status <> 'pending'
        OR (
            subject_enc IS NOT NULL
            AND body_html_enc IS NOT NULL
            AND body_text_enc IS NOT NULL
        )
    );
