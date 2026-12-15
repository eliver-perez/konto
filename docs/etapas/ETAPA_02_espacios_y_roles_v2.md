# Etapa 2 — Espacios, roles, usuarios del cliente, personas y bitácora

Versión al terminar: 0.2.0

Este prompt sustituye a `ETAPA_02_espacios_y_roles.md`. Incluye los pendientes que dejó la etapa 1
(D-016, D-026 y D-027) y el cifrado de los correos en cola.

## Objetivo

Que el titular de un cliente pueda crear espacios, invitar a sus usuarios (hasta el límite), asignarles rol por
espacio y registrar personas; que todo cambio quede en la bitácora; y cerrar los pendientes de seguridad de la
etapa 1 antes de que existan datos financieros.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 2, 5.4, 6 (completa), 7.2, 7.9 (solo `audit_log` y `email_outbox`), 14, 15.3
(selector de espacio, configuración del espacio: personas y miembros; configuración del cliente; bitácora; Mi cuenta).

Decisiones de la etapa 1 que hay que respetar: D-005, D-006, D-008, D-016, D-026 y D-027. El propietario aceptó
las reglas de D-026 y los riesgos de D-027 tal como están.

## Reglas para las migraciones

La migración 0001 ya está publicada en la etiqueta v0.1.0: no se vuelve a editar. Todo cambio de esquema de esta
etapa va en migraciones nuevas (0002 en adelante).

## Pasos

1. **Migración de espacios**: `spaces`, `space_members`, `people`, con `client_id` y seguridad por fila.
2. **Servicio de autorización por espacio.** Una sola función que, dado un usuario y un espacio, devuelve el rol
   efectivo; el titular del cliente es siempre Titular. Todas las rutas de espacio la usan: no se revisan roles a
   mano en cada controlador. Pruebas que cubran completa la tabla de la sección 6.2.
3. **Revisión de dos pasos en las rutas de la aplicación** (pendiente de D-016). Todas las rutas de espacio y las
   que se agreguen en las etapas siguientes pasan por una revisión que responde `two_factor_setup_required`
   mientras `Identity.MustEnableTwoFactor()` sea verdadero. Debe quedar en un solo lugar, para que una ruta
   nueva no pueda olvidarla, con una prueba que lo confirme.
4. **Exigir dos pasos a un cliente** (pendiente de D-027). Ruta y opción en la configuración del cliente para que
   su titular active `clients.require_2fa`. Con la opción activa, un usuario sin dos pasos solo puede entrar a la
   pantalla para activarlos.
5. **Protección entre usuarios del mismo cliente** (pendiente de D-027). La seguridad por fila aísla por cliente,
   no por usuario. Además de revisarlo en la aplicación, protegerlo también en la base:
   - Solo el propio usuario puede leer o cambiar sus credenciales: contraseña, secretos de dos pasos, códigos de
     recuperación, sesiones, dispositivos recordados y enlaces.
   - El titular del cliente solo puede, sobre sus usuarios, lo que la sección 6.3 permite: invitar, reenviar la
     invitación, desactivar o revocar el acceso (lo que cierra sesiones y olvida dispositivos) y asignar roles.
     Nunca leer ni cambiar sus credenciales.
   - El diseño de la protección en la base es libre (por ejemplo, fijar también el usuario con `SET LOCAL` y
     usarlo en las políticas, o permisos por columna). Registrarlo en `DECISIONS.md` con su motivo.
   - Pruebas de integración: con el alcance de un usuario no se pueden leer ni modificar las credenciales de otro
     usuario del mismo cliente, ni siquiera con una consulta escrita a mano en la prueba.
6. **Configuración del cliente** (titular del cliente): crear, renombrar y archivar espacios; invitar usuarios
   respetando `max_extra_users`; revocar acceso; exigir dos pasos.
7. **Configuración del espacio** (Titular): miembros y roles, personas (con o sin usuario ligado, con color), zona
   horaria. Al agregar un usuario a un espacio se crea su persona ligada si no existe.
8. **Selector de espacio** en la barra superior. Se recuerda el último espacio usado por cada usuario.
9. **Bitácora del espacio**: si la función única de `internal/audit` no quedó completa en la etapa 1, completarla
   (antes y después de los campos que cambiaron). Vista para el Titular con filtros por fecha, usuario, tipo de
   entidad y acción (sección 14). Las fechas de las vistas de espacio se muestran en la zona horaria del espacio
   (D-020).
10. **Cambiar de app autenticadora sin desactivar los dos pasos.** Pantalla en Mi cuenta que usa la ruta que ya
    existe (`POST /account/2fa/setup`, D-026): pide contraseña y un código vigente, muestra el QR nuevo y lo
    confirma. Mientras no se confirme, el secreto anterior sigue valiendo.
11. **Cifrar los correos en cola** (endurecimiento de D-027). `body_html`, `body_text` y `subject` de
    `email_outbox` se guardan cifrados con `internal/seal`, ligados a la fila (dato autenticado con el id del
    correo), y se descifran solo en el momento de enviarlos. El destinatario puede quedar en claro, porque el
    worker y el panel lo necesitan. El panel muestra el estado de la cola sin descifrar cuerpos. Los correos que
    `.local/mail/` escribe en desarrollo siguen en claro. Prueba: en la base no aparece texto legible del correo
    ni del enlace que lleva.
12. **Prueba de punta a punta**: agregar a `internal/e2e` los pasos de esta etapa: el titular crea dos espacios,
    invita a dos usuarios, el tercero se rechaza, asigna roles, y cada usuario ve solo sus espacios; activar
    `require_2fa` obliga a activar los dos pasos.
13. **Pruebas y comprobaciones** de `CLAUDE.md`. Revisión final con un agente independiente enfocada en el
    servicio de autorización, la protección entre usuarios y la revisión de dos pasos de las rutas (opcional, si
    ahorra trabajo).

## Criterios de aceptación

- El titular crea dos espacios, invita a dos usuarios (el tercero se rechaza con un mensaje claro), da a uno el rol
  Editor en "Casa" y Lector en el otro espacio; cada usuario ve solo los espacios donde tiene rol.
- Revocar a un usuario cierra sus sesiones al instante.
- Con `require_2fa` activo, un usuario sin dos pasos no llega a ninguna ruta de espacio hasta activarlos.
- Un usuario no puede leer ni cambiar las credenciales de otro de su mismo cliente, ni por la API ni con una
  consulta directa con el rol de la aplicación.
- Se puede cambiar de app autenticadora sin perder el acceso.
- En `email_outbox` no hay asuntos ni cuerpos legibles.
- La bitácora muestra quién hizo cada cambio, con antes y después.
- Las pruebas de la tabla de permisos pasan.

## Fuera de esta etapa

Cuentas, movimientos y demás datos financieros.

## Reporte

Según `CLAUDE.md`. El repositorio es público: confirmar en el reporte que no entró nada de `.local/` ni datos
reales. Commit sugerido: `Etapa 2: espacios, roles, personas y bitácora`; etiqueta `v0.2.0`.
