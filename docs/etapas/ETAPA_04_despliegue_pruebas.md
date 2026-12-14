# Etapa 4 — Despliegue de pruebas en el VPS, respaldos y PWA

Versión al terminar: 0.4.0

## Objetivo

Dejar todo listo para que el propietario instale Konto en `konto-test.sicrat.com` y empiece a usarlo con la captura
manual, con respaldos diarios, y que la web se pueda instalar como app en iPhone y Android.

Claude Code no entra al VPS: escribe los archivos de `deploy/` y la guía; el propietario la ejecuta.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 3.3, 3.4, 5.5, 5.6, 15.2, 17 (completa).

## Pasos

1. `deploy/`: unidades systemd (`konto-test-api.service`, `konto-test-worker.service`, timers y servicios de
   mantenimiento y respaldo), sitio de Nginx para `konto-test.sicrat.com`, `config.env.example`,
   `owner.env.example`, envoltura `/usr/local/bin/konto-test` como en ADEL POS Cloud.
2. `docs/DEPLOY_TEST_UBUNTU_24_04.md`: guía paso a paso para el propietario, con comandos copiables y
   comprobaciones después de cada paso:
   - registro DNS `konto-test`, usuario de sistema, directorios y permisos;
   - base `konto_test` y roles en el clúster PostgreSQL 18 existente (sin tocar las bases de ADEL POS Cloud);
   - instalación de `poppler-utils`, `tesseract-ocr` y `tesseract-ocr-spa` (se usarán en la etapa 6);
   - generación de `KONTO_DATA_KEY` y cómo respaldarla fuera del VPS;
   - SMTP de AIDEX/sicrat (el propietario pone los datos);
   - compilación en la Mac, copia con `scp`, verificación SHA-256, instalación, `migrate`, `create-superadmin`;
   - Nginx, Certbot, renovación en seco;
   - verificación final (inicio de sesión, envío de correo de prueba, endurecimiento con `systemd-analyze security`).
3. Comando `konto admin send-test-email --to` para comprobar el SMTP.
4. Respaldo diario (sección 17.3) y procedimiento de restauración probado en una base temporal; ambos en la guía.
   Sección "Actualizar a una versión nueva" en la guía.
5. `konto maintenance`: limpieza de sesiones, tokens vencidos, archivos con `delete_after` vencido, correos enviados
   de más de 90 días.
6. PWA (sección 15.2): manifiesto, íconos desde `docs/marca/` (incluido el ícono para iOS), color de tema, service
   worker que solo guarda la estructura de la app. Instrucciones para instalarla en iPhone y en Android dentro de
   la guía.
7. Revisión de seguridad para exponerla en internet: encabezados, cookies `Secure`, proxies confiables para la IP
   real, límites de tamaño, errores que no filtran detalles internos.
8. Comprobaciones.

## Criterios de aceptación

- La guía se puede seguir sin conocimiento previo del proyecto y termina con Konto funcionando por HTTPS.
- El respaldo y la restauración están probados en la Mac con el mismo script que usará el VPS.
- La app se instala desde Safari en iPhone y desde Chrome en Android con el ícono de Konto.

## Fuera de esta etapa

Producción (`konto.sicrat.com`): se hará después de la etapa 8, cuando el propietario lo decida.

## Reporte

Según `CLAUDE.md`, más la lista de lo que el propietario debe hacer en el VPS en orden.
Commit sugerido: `Etapa 4: despliegue de pruebas, respaldos y PWA`; etiqueta `v0.4.0`.
