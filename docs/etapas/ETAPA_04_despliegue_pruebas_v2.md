# Etapa 4 — Despliegue de pruebas en el VPS, respaldos, PWA y estado del sistema

Versión al terminar: 0.4.0

Este prompt sustituye a `ETAPA_04_despliegue_pruebas.md`. Empieza con dos ajustes a la etapa 3 y agrega al panel
la cola de correo y el estado del sistema.

## Objetivo

Dejar todo listo para que el propietario instale Konto en `konto-test.sicrat.com` y empiece a usarlo con la captura
manual, con respaldos diarios; que la web se pueda instalar como app en iPhone y Android; y que el panel muestre el
estado de la cola de correo y del sistema.

Claude Code no entra al VPS: escribe los archivos de `deploy/` y la guía; el propietario la ejecuta.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 3.3, 3.4, 5.5, 5.6, 13.2 (reintentos de la cola), 15.2, 16 (estado del sistema),
17 (completa).

Decisiones que hay que respetar: D-003, D-004, D-016 (dirección IP y `KONTO_TRUSTED_PROXIES`), D-027 (nota para la
etapa 4) y las de la cola de correo cifrada de la etapa 2. Las rutas nuevas van en la tabla única de rutas y las
migraciones ya publicadas no se editan.

## Pasos

### A. Ajustes a la etapa 3

1. **Fuente propuesta en la captura rápida de ingreso**: la fuente cuyo día esperado esté más cerca de hoy y que
   todavía no tenga ingreso registrado en el mes, en la zona horaria del espacio. Si no hay ninguna, la última que
   usó ese usuario. Si nunca ha usado una, ninguna seleccionada. Con prueba.
2. **Doble verificación de saldo**: escribir una prueba que sí reproduzca la carrera, con peticiones simultáneas,
   como las de la etapa 1 (`internal/auth/concurrency_integration_test.go`). Comprobar que falla sin la corrección
   (quitándola de forma temporal) y que pasa con ella. Si no falla sin la corrección, revisar si la protección es
   real y registrar lo que se encontró en `DECISIONS.md`.

### B. Correo sin servidor SMTP configurado

El propietario todavía no tiene los datos del SMTP. Konto debe desplegarse y funcionar sin ellos, y empezar a enviar
cuando se agreguen a `config.env` y se reinicie el worker, sin compilar de nuevo.

3. Si faltan las variables `KONTO_SMTP_*`, el worker no intenta enviar: los correos quedan pendientes sin gastar
   reintentos ni marcarse como fallidos, y el registro del worker lo dice una vez al arrancar. Al configurarse el
   SMTP y reiniciar, salen los pendientes que no hayan vencido (definir y documentar cuánto tiempo sigue vigente un
   correo pendiente; los enlaces que llevan ya tienen su propia caducidad).
4. Mientras no haya SMTP, el superadministrador necesita poder dar de alta clientes:
   - `konto admin create-superadmin` ya imprime el enlace.
   - En el panel, "Reenviar invitación" muestra el enlace nuevo una sola vez, para copiarlo, cuando no hay SMTP
     configurado. Solo para superadministradores, queda en la bitácora y el enlace anterior se anula como siempre.
   - El titular de un cliente no tiene esta opción: sus invitaciones esperan al SMTP.
5. `konto admin send-test-email --to` para comprobar el SMTP cuando se configure. Sin SMTP, explica qué falta.

### C. Panel: cola de correo y estado del sistema

6. **Cola de correo**: pendientes, enviados recientes y fallidos, con destinatario, tipo, intentos, fechas y error.
   Nunca descifra ni muestra el asunto ni el cuerpo. Acción "Reintentar" en fallidos (si siguen vigentes). Aviso
   visible cuando no hay SMTP configurado.
7. **Estado del sistema**: versión del binario, última migración aplicada, entorno, si hay SMTP configurado, si se
   encuentran `pdftotext`, `pdftoppm` y `tesseract` (con su versión; se usan en la etapa 6), espacio libre en
   `KONTO_DATA_DIR` y fecha del último respaldo correcto (si el respaldo deja una marca que Konto pueda leer).

### D. Despliegue

8. **`deploy/`**: unidades systemd (`konto-test-api.service`, `konto-test-worker.service`, y servicios con timer
   para mantenimiento y respaldo), sitio de Nginx para `konto-test.sicrat.com`, `config.env.example`,
   `owner.env.example` y la envoltura `/usr/local/bin/konto-test`, como en ADEL POS Cloud.
   - Nginx escribe él mismo el encabezado: `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`, y
     `KONTO_TRUSTED_PROXIES` lista solo al proxy (D-027).
   - `client_max_body_size 20m`.
   - Límites de peticiones en Nginx para las rutas de acceso, coherentes con los de Konto.
9. **`docs/DEPLOY_TEST_UBUNTU_24_04.md`**: guía paso a paso para el propietario, con comandos para copiar y una
   comprobación después de cada paso:
   - registro DNS `konto-test`, usuario de sistema, directorios y permisos;
   - base `konto_test` y sus roles en el clúster PostgreSQL 18 que ya existe, sin tocar las bases de ADEL POS Cloud;
   - instalación de `poppler-utils`, `tesseract-ocr` y `tesseract-ocr-spa`;
   - generación de `KONTO_DATA_KEY`, que también necesitan `konto worker` y `konto admin reset-2fa`, y cómo
     respaldarla fuera del VPS (sin ella no se pueden leer los archivos cifrados, los secretos de dos pasos ni los
     correos en cola);
   - SMTP: las variables quedan vacías en el primer despliegue. Sección aparte "Configurar el correo después" con
     los pasos para llenarlas, reiniciar el worker y probar con `send-test-email`;
   - compilación en la Mac, copia con `scp`, verificación SHA-256, instalación, `migrate` y `create-superadmin`;
   - Nginx, Certbot y renovación en seco;
   - verificación final: inicio de sesión, estado del sistema en el panel y `systemd-analyze security` de cada
     servicio.
10. **"Actualizar a una versión nueva"** en la guía: detener el worker, comprobar que la cola de correo no tenga
    pendientes (si los tiene, esperar o explicar qué pasa con ellos), respaldar, instalar el binario, `migrate`,
    arrancar y comprobar.
11. **Respaldo diario** (sección 17.3) y restauración probada en una base temporal, con el mismo script que usará el
    VPS. Ambos en la guía.
12. **`konto maintenance`** programado diario con su timer; revisar que cubra también lo de las etapas 2 y 3.
13. **PWA** (sección 15.2): manifiesto, íconos desde `docs/marca/` (incluido el de iOS), color de tema y un service
    worker que solo guarda la estructura de la app, nunca datos. La política de contenido ya permite el manifiesto
    (D-017). Instrucciones en la guía para instalarla en iPhone (Safari) y en Android (Chrome).
14. **Revisión para exponerla en internet**: encabezados, cookies `__Host-` y `Secure`, dirección IP real detrás de
    Nginx, límites de tamaño, errores que no filtran detalles internos.

### E. Cierre

15. Prueba de punta a punta: agregar los pasos de esta etapa que se puedan probar sin el VPS (correos que esperan sin
    SMTP y salen al configurarlo con el servidor SMTP de prueba local, enlace de invitación en el panel, cola y
    estado del sistema).
16. Pruebas y comprobaciones de `CLAUDE.md`.

## Criterios de aceptación

- Sin SMTP configurado, Konto arranca, el superadministrador da de alta un cliente copiando el enlace desde el panel,
  y los correos quedan pendientes sin marcarse como fallidos. Al configurar el SMTP de prueba y reiniciar el worker,
  salen.
- La cola y el estado del sistema se ven en el panel sin mostrar el contenido de ningún correo.
- La doble verificación de saldo tiene una prueba que falla sin la corrección.
- La guía se puede seguir sin conocer el proyecto y termina con Konto funcionando por HTTPS.
- El respaldo y la restauración están probados en la Mac con el mismo script que usará el VPS.
- La app se instala desde Safari en iPhone y desde Chrome en Android con el ícono de Konto.

## Fuera de esta etapa

Producción (`konto.sicrat.com`): después de la etapa 8, cuando el propietario lo decida.

## Reporte

Según `CLAUDE.md`, más la lista, en orden, de lo que el propietario debe hacer en el VPS. El repositorio es público:
confirmar que no entró nada de `.local/` ni datos reales, y que ningún archivo de `deploy/` trae contraseñas o llaves.
Commit sugerido: `Etapa 4: despliegue de pruebas, respaldos, PWA y estado del sistema`; etiqueta `v0.4.0`.
