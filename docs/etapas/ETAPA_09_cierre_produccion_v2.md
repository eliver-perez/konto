# Etapa 9 — Cierre: guía de instalación de pruebas y producción, y versión 1.0.0

Versión al terminar: 1.0.0

Este prompt sustituye a `ETAPA_09_cierre_produccion.md`.

## Objetivo

Dejar listo todo lo necesario para que el propietario instale Konto por su cuenta en dos entornos del VPS: pruebas
(`konto-test.sicrat.com`) y producción (`konto.sicrat.com`), siguiendo una sola guía completa. Dejar el código listo
como versión 1.0.0.

Claude Code no entra al VPS ni espera al propietario: prepara los archivos y la guía, hace sus comprobaciones y
termina la etapa con su reporte. Si al instalar aparece un problema, el propietario lo trae en una sesión nueva.

## Secciones de la especificación que aplican

`docs/ESPECIFICACION.md`: 3.3, 17 (completa).

Decisiones del propietario para esta etapa:
- Se instalan pruebas y producción. Producción empieza con uso real, pero gradual.
- La copia de los respaldos fuera del VPS la hace el propietario a mano, cuando él decida. No hay descarga ni envío
  automático.
- El correo se configura después, cuando el propietario tenga los datos de su proveedor. Konto funciona sin él.
- Los perfiles de lectura de sus bancos los crea el propietario con sus estados de cuenta reales en el probador de
  `konto-test`, después de instalar.
- No se agregan pruebas automáticas dentro de un navegador.

## Pasos

1. **`deploy/` para producción**, a partir de lo que ya existe para pruebas, sin duplicar lo que se pueda compartir:
   unidades systemd `konto-prod-*`, sitio de Nginx para `konto.sicrat.com` (puerto `127.0.0.1:8721`), envoltura
   `/usr/local/bin/konto-prod`, ejemplos de configuración y base `konto_prod` con sus roles. Producción usa su propia
   `KONTO_DATA_KEY`, distinta a la de pruebas. La llave pública de `age` puede ser la misma.
2. **Diferencias de producción** revisadas y documentadas: `KONTO_ENV=prod`, HSTS, cookies `__Host-`, nada de lo que
   solo se admite en desarrollo, mismos límites de Nginx que en pruebas.
3. **Retención de respaldos**: como la copia fuera del VPS es manual y sin fecha fija, la retención en el VPS pasa a
   30 días por omisión (configurable) en los dos entornos. Estimar el espacio en disco con un respaldo de tamaño
   realista y anotarlo en la guía.
4. **Una sola guía completa** para el propietario (`docs/INSTALACION_VPS.md`), que sustituye a
   `docs/DEPLOY_TEST_UBUNTU_24_04.md` (borrarla o dejarla como enlace a la nueva). Debe poderse seguir de principio a
   fin sin ayuda, con comandos para copiar y una comprobación después de cada paso. Orden:
   1. Preparación común del VPS (paquetes, usuarios, carpetas, llaves de `age` generadas en la Mac).
   2. Instalar pruebas y comprobarlo.
   3. Instalar producción y comprobarlo.
   4. Comprobar que ADEL POS Cloud sigue funcionando igual.
   5. Crear el superadministrador en cada entorno.
   6. Primer respaldo y prueba de restauración en cada entorno.
   7. Instalar la app en iPhone y Android.

   Y secciones de consulta para después:
   - **Configurar el correo**: dónde van los datos del proveedor, qué reiniciar y cómo probar con
     `send-test-email`, con una nota sobre SPF, DKIM y DMARC del dominio remitente.
   - **Descargar respaldos a la Mac**: comando para copiar los respaldos cifrados, cómo comprobar que llegaron
     completos (SHA-256) y cómo probar que se restauran en la base local de la Mac con la llave privada, sin dejarla
     en disco.
   - **Actualizar a una versión nueva**: primero en pruebas, después en producción.
   - **Crear los perfiles de tus bancos**: remitir a `docs/PERFILES_DE_LECTURA.md`, con la indicación de hacerlo en
     `konto-test` con estados de cuenta reales en el probador, que no guarda el PDF.
   - **Si algo falla**: qué registros revisar (`journalctl`, Nginx), cómo volver a la versión anterior y qué copiar
     para pedir ayuda sin incluir contraseñas, llaves ni datos.
5. **Comprobaciones dentro de la guía** de todo lo que no se pudo probar en la Mac, cada una en el paso donde
   corresponde y con el resultado esperado:
   - systemd, temporizadores, `flock` y `mv -T` en Ubuntu;
   - Nginx escribe `X-Forwarded-For` y `KONTO_TRUSTED_PROXIES` lista solo al proxy (con una petición real);
   - `KONTO_DATA_KEY` de cada entorno y la llave privada de `age` guardadas en el gestor de contraseñas;
   - respaldo cifrado y restauración con el `age` de Ubuntu y bajo systemd, subiendo la llave privada solo a memoria;
   - importación de un PDF sintético con el Poppler y el Tesseract de Ubuntu (texto y OCR);
   - subida de un ZIP de CFDI sintéticos cerca del límite de 20 MB a través de Nginx;
   - borrado de PDF vencidos y de archivos huérfanos por el mantenimiento (con fechas forzadas en pruebas);
   - "Sistema" del panel en verde en cada entorno;
   - `systemd-analyze security` de cada servicio.
6. **Versión 1.0.0** en el código: número de versión, `README.md` al día (qué es Konto, cómo compilar, dónde están las
   guías) y un `CHANGELOG.md` breve por versión, de la 0.1.0 a la 1.0.0, a partir de `AVANCE.md`.
7. **Comprobaciones completas** de `CLAUDE.md`, prueba de la guía en lo que se pueda simular en la Mac (Nginx local,
   script de respaldo, restauración) y el paquete para el VPS armado con sus sumas.

## Criterios de aceptación

- Una sola guía permite instalar pruebas y producción en el mismo VPS, sin afectar a ADEL POS Cloud, e incluye las
  comprobaciones de todo lo que no se pudo probar en la Mac.
- La guía explica cómo descargar los respaldos a la Mac y restaurarlos ahí.
- El correo se puede configurar después sin compilar ni reinstalar.
- El código está listo como versión 1.0.0.

## Reporte

Según `CLAUDE.md`. El repositorio es público: confirmar que no entró nada de `.local/`, ningún dato real, ningún PDF
ni XML real y ninguna llave o contraseña, tampoco en `deploy/` ni en la guía.

Commit sugerido: `Etapa 9: guía de instalación de pruebas y producción, versión 1.0.0`. Indicar al propietario que
cree la etiqueta `v1.0.0` después de instalar y comprobar producción con la guía, no antes.
