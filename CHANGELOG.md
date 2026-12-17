# Cambios por versión

Lo nuevo en cada versión de Konto, de la más reciente a la primera. El detalle de cada etapa (cómo probarla, las
comprobaciones y lo que quedó pendiente) está en [AVANCE.md](AVANCE.md), y las decisiones en
[docs/DECISIONS.md](docs/DECISIONS.md).

## 1.0.0 — 17 de diciembre de 2026 (etapa 9)

Primera versión para producción.

- Una sola guía de instalación, [docs/INSTALACION_VPS.md](docs/INSTALACION_VPS.md), para pruebas
  (`konto-test.sicrat.com`) y producción (`konto.sicrat.com`) en el mismo VPS, con una comprobación en cada paso y
  secciones de consulta: correo, descarga de respaldos a la Mac, actualizaciones, perfiles de los bancos y qué hacer
  si algo falla. Sustituye a `docs/DEPLOY_TEST_UBUNTU_24_04.md`.
- `deploy/` pasa a ser un juego de plantillas para los dos entornos (`deploy/render.sh`); el paquete del VPS trae
  las unidades, el sitio de Nginx y la configuración de cada uno, con horarios de mantenimiento y respaldo
  escalonados.
- Los respaldos se conservan 30 días por omisión (antes 14). `restore-test --no-owner` prueba en la Mac un respaldo
  del VPS.
- Material sintético para comprobar en el VPS la lectura de PDF por texto y OCR, y la subida de un ZIP de CFDI
  cerca del límite de 20 MB (`scripts/gen-samples`).

## 0.8.0 — 17 de diciembre de 2026 (etapa 8)

- Facturas con varios pagos: un depósito repartido entre facturas, parcialidades y pagos en otra moneda.
- Gastos recurrentes detectados solos, gastos fijos, gasto hormiga y fugas del mes.
- Tablero principal con filtros, comparación con el periodo anterior y gráficas.
- Topes por categoría con avisos al 80 % y al 100 %, avisos de recurrentes y resumen semanal.
- El mantenimiento borra los archivos cifrados que quedaron sin registro.
- Revisión de permisos de todas las rutas y límite general de la API en Nginx.

## 0.7.0 — 17 de diciembre de 2026 (etapa 7)

- CFDI 4.0 y 3.3 con complementos de pago: subida de XML y ZIP con resultado por archivo, clasificación por el RFC
  del espacio y liga con los movimientos.
- Vista de CFDI con filtros y totales del mes.
- El frontend se carga por secciones: la primera carga pesa menos.

## 0.6.0 — 16 de diciembre de 2026 (etapa 6)

Se publicó junto con la 0.7.0, en el mismo commit y sin etiqueta propia.

- Importación de estados de cuenta en PDF, guardados cifrados, leídos con `pdftotext` o con OCR.
- Perfiles de lectura por banco, con probador en el panel.
- Vista previa, conciliación con lo ya capturado y bandeja «Por identificar».

## 0.5.0 — 16 de diciembre de 2026 (etapa 5)

- Periodos de tarjeta, pago para no generar intereses, pagos y abonos con estado por periodo.
- Compras a meses sin intereses con sus mensualidades.
- Avisos de límite de pago por correo y «Mis avisos».
- Respaldos cifrados con `age`; la prueba de restauración pide la llave privada.

## 0.4.0 — 16 de diciembre de 2026 (etapa 4)

- Archivos de despliegue para el VPS: systemd endurecido, temporizadores de mantenimiento y respaldo, sitio de
  Nginx y guía de instalación de pruebas.
- Respaldo diario con prueba de restauración.
- La app se instala en el celular (PWA).
- Panel: pestañas «Correo» y «Sistema». Konto funciona sin servidor de correo.

## 0.3.0 — 15 de diciembre de 2026 (etapa 3)

- Catálogo de bancos y monedas.
- Cuentas y tarjetas con plásticos, saldo a hoy y verificación de saldo.
- Movimientos, transferencias, pagos de tarjeta, otra moneda, reglas de categorización e ingresos esperados contra
  recibidos.
- Captura rápida pensada para el celular.

## 0.2.0 — 15 de diciembre de 2026 (etapa 2)

- Espacios con miembros y roles, personas y bitácora del espacio.
- Configuración del cliente: invitaciones con límite, revocar acceso y exigir la verificación en dos pasos.
- La cola de correo guarda cifrado el contenido.

## 0.1.0 — 14 de diciembre de 2026 (etapa 1)

- Binario único con el frontend incrustado y base de datos con seguridad por fila.
- Acceso con contraseña, verificación en dos pasos, códigos de recuperación, dispositivo recordado, invitaciones y
  restablecimiento de contraseña.
- Cola de correo y panel de superadministrador con clientes, usuarios y bitácora.
- Tema claro y oscuro, y navegación para celular y escritorio.
