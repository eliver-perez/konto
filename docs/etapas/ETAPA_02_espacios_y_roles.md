# Etapa 2 — Espacios, roles, usuarios del cliente, personas y bitácora

Versión al terminar: 0.2.0

## Objetivo

Que el titular de un cliente pueda crear espacios, invitar a sus usuarios (hasta el límite), asignarles rol por
espacio y registrar personas; y que todo cambio quede en la bitácora.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 2, 6 (completa), 7.2, 7.9 (solo `audit_log`), 14, 15.3 (selector de espacio,
configuración del espacio: personas y miembros; configuración del cliente; bitácora).

## Pasos

1. Migración: `spaces`, `space_members`, `people`, con `client_id` y RLS. Columna `require_2fa` de `clients`
   si no quedó en la etapa 1.
2. Servicio de autorización por espacio: una sola función que, dado usuario y espacio, devuelve el rol efectivo
   (el titular del cliente es siempre Titular). Todas las rutas de espacio la usan; nada de revisar roles a mano
   en cada controlador. Pruebas que cubran la tabla de la sección 6.2 completa.
3. Configuración del cliente (titular del cliente): crear, renombrar y archivar espacios; invitar usuarios
   respetando `max_extra_users`; revocar acceso; exigir 2FA a sus usuarios.
4. Configuración del espacio (Titular): miembros y roles, personas (con o sin usuario ligado, color), zona horaria.
   Al agregar un usuario se crea su persona ligada.
5. Selector de espacio en la barra superior; el último espacio usado se recuerda por usuario.
6. Bitácora general (`internal/audit`): si no quedó completa en la etapa 1, una función única para registrar
   cambios con antes y después, usada por todos los servicios. Vista de bitácora del espacio con filtros (sección 14).
7. Si `require_2fa` está activo, un usuario sin 2FA solo puede entrar a la pantalla para activarlo.
8. Pruebas y comprobaciones.

## Criterios de aceptación

- El titular crea dos espacios, invita a dos usuarios (el tercero se rechaza con mensaje claro), da a uno rol Editor
  en "Casa" y Lector en el otro espacio; cada usuario ve solo los espacios donde tiene rol.
- Revocar a un usuario cierra sus sesiones al instante.
- La bitácora muestra quién hizo cada cambio, con antes y después.
- Las pruebas de la tabla de permisos pasan.

## Fuera de esta etapa

Cuentas, movimientos y demás datos financieros.

## Reporte

Según `CLAUDE.md`. Commit sugerido: `Etapa 2: espacios, roles, personas y bitácora`; etiqueta `v0.2.0`.
