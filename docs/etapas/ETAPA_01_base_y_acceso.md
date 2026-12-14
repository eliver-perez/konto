# Etapa 1 — Base del proyecto, autenticación y superadministrador

Versión al terminar: 0.1.0

## Objetivo

Dejar el proyecto funcionando de punta a punta en la Mac: binario de Go con sus subcomandos, migraciones,
frontend React incrustado, inicio de sesión seguro con 2FA, y el panel de superadministrador para crear clientes
con su titular.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 3 (completa), 4, 5 (completa), 6.1, 6.3, 7.1, 15.1, 15.2 (solo diseño responsivo
y navegación; la PWA es de la etapa 4), 16 (solo clientes, usuarios y bitácora de plataforma), 17.1, 18 (lo que
aplique a esta etapa).

## Pasos

1. Estructura del repositorio (sección 4): `go.mod` con Go 1.27.3, `.gitignore` (incluye `.local/`, `web/dist/`,
   `web/node_modules/`, binarios), `README.md` breve, `AVANCE.md`, `docs/DECISIONS.md`, `docs/REANUDAR.md`.
2. `scripts/`: crear y destruir la base local `konto_dev` en PostgreSQL 18 de la Mac con sus dos roles
   (`konto_owner_dev`, `konto_app_dev`), contraseñas en `.local/`. Script `scripts/build.sh` que compila el
   frontend y el binario. Script `scripts/dev.sh` que arranca la API con recarga del frontend (Vite en modo
   desarrollo con proxy a la API).
3. Configuración (`internal/config`) leyendo variables y archivos `.env` (sección 17.1). Validar al arrancar y
   fallar con mensaje claro si falta algo.
4. Migraciones incrustadas y `konto migrate` (con tabla de control de versiones; solo hacia adelante).
   Primera migración: tablas de la sección 7.1, `audit_log` (7.9), roles y permisos, RLS (sección 3.4) con las
   políticas de plataforma.
5. `internal/db`: función para ejecutar una petición dentro de una transacción que fija `konto.client_id` y
   `konto.is_superadmin` con `SET LOCAL`. Prueba de integración: un cliente no ve filas de otro; sin fijar
   `konto.client_id` no se ve nada.
6. Autenticación (sección 5): Argon2id, lista de contraseñas comunes, sesiones con cookie y CSRF, límites de
   intentos y bloqueo, 2FA TOTP con QR y códigos de recuperación, dispositivo recordado 90 días, restablecimiento
   de contraseña, invitaciones. Cifrado AES-256-GCM para el secreto TOTP (sección 5.6).
7. Correo mínimo para esta etapa: tabla `email_outbox`, envío por SMTP desde `konto worker`, y en desarrollo un
   modo que escribe los correos en `.local/mail/` en lugar de enviarlos (para probar invitaciones y
   restablecimientos sin servicio externo).
8. `konto admin create-superadmin --email --name`: crea el primer superadministrador e imprime un enlace de
   invitación de un solo uso para definir contraseña y activar 2FA.
9. API y frontend de: inicio de sesión, 2FA, recuperación, aceptar invitación, Mi cuenta (contraseña, 2FA,
   sesiones, dispositivos recordados).
10. Panel `/admin`: clientes (alta con titular, suspender, reactivar, límite de usuarios) y usuarios
    (desactivar, cerrar sesiones, restablecer 2FA, reenviar invitación, desbloquear). Exige 2FA activo.
11. Bitácora: escribir los eventos de acceso y de plataforma de esta etapa; vista de bitácora de plataforma en el panel.
12. Frontend base: tema con la paleta y Nunito Sans local (sección 15.1), modo claro y oscuro, logotipo de
    `docs/marca/`, navegación responsiva vacía (las secciones financieras muestran "Próximamente"), componentes
    base reutilizables (botón, campo, tabla, aviso, diálogo, formato de dinero y fechas es-MX).
13. Encabezados de seguridad (sección 5.5) y página de "frontend no compilado" para `go build` sin `web/dist`.
14. Pruebas (sección 18) y comprobaciones de `CLAUDE.md`. Revisión final con un agente independiente enfocado en
    seguridad de la autenticación (opcional, si ahorra trabajo).

## Criterios de aceptación

- `scripts/build.sh` produce un binario único que sirve la API y el frontend.
- Desde cero: crear la base, `konto migrate`, `konto admin create-superadmin`, abrir el enlace, definir contraseña,
  activar 2FA, entrar al panel, crear un cliente con su titular, abrir la invitación del titular (desde
  `.local/mail/`), definir su contraseña y entrar a su vista (vacía por ahora).
- Con "recordar este dispositivo" no se pide el código durante 90 días; al cambiar la contraseña se vuelve a pedir.
- 5 intentos fallidos bloquean 15 minutos y llega el correo de aviso.
- El superadministrador sin 2FA no puede entrar a `/admin`.
- Las pruebas de RLS pasan.

## Fuera de esta etapa

Espacios, roles por espacio y todo lo financiero. Despliegue en el VPS (etapa 4).

## Reporte

Según `CLAUDE.md`. Mensaje de commit sugerido con la forma:
`Etapa 1: base del proyecto, acceso con 2FA y panel de clientes` y etiqueta `v0.1.0`.
